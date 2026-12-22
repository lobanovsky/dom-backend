package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"
	_ "time/tzdata" // часовой пояс расписания не зависит от tzdata в образе

	"golang.org/x/crypto/bcrypt"

	"dom-backend/internal/auth"
	"dom-backend/internal/config"
	"dom-backend/internal/db"
	"dom-backend/internal/httpapi"
	"dom-backend/internal/logx"
	"dom-backend/internal/mailfetch"
	"dom-backend/internal/mailsync"
	"dom-backend/internal/receipts"
	"dom-backend/internal/registryimport"
	"dom-backend/internal/residentmail"
	"dom-backend/internal/sberapi"
	"dom-backend/internal/sbersync"
	"dom-backend/internal/store"
)

func main() {
	// LOG_FILE (необязательно): журнал ещё и в файл с ротацией; читается до загрузки конфига, чтобы ошибки конфига тоже попали в журнал.
	log, closeLog := logx.New(os.Getenv("LOG_FILE"))
	slog.SetDefault(log)
	if err := run(log); err != nil {
		log.Error("fatal", "err", err)
		closeLog()
		os.Exit(1)
	}
	closeLog()
}

func run(log *slog.Logger) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	if err := db.Migrate(cfg.DatabaseURL); err != nil {
		return err
	}
	pool, err := db.NewPool(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()

	users := store.NewUsers(pool)
	if err := seedAdmin(ctx, users, cfg, log); err != nil {
		return err
	}
	a := auth.New(users, cfg.AdminSessionSecret, cfg.SessionTTL)
	gate := store.NewGate(pool, store.NewHTTPGateAccessSyncer(os.Getenv("ELDES_API_URL"), os.Getenv("GATE_ACCESS_INTEGRATION_TOKEN")))
	if dispatcher := store.NewBotNotificationDispatcher(pool, os.Getenv("BOT_NOTIFICATION_URL"), os.Getenv("BOT_NOTIFICATION_TOKEN"), log); dispatcher != nil {
		go dispatcher.Run(ctx)
	} else {
		log.Info("MAX notifications are disabled (BOT_NOTIFICATION_URL or BOT_NOTIFICATION_TOKEN is empty)")
	}
	go func() {
		ticker := time.NewTicker(time.Minute)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				work, cancel := context.WithTimeout(ctx, 45*time.Second)
				if e := gate.ProcessExpiredServiceAccesses(work); e != nil {
					log.Error("служебные доступы: ошибка обработки сроков", "err", e)
				}
				cancel()
			}
		}
	}()

	premises := store.NewPremisesStore(pool)
	ownerships := store.NewOwnerships(pool)
	accounts := store.NewAccounts(pool)
	meterReadings := store.NewMeterReadings(pool)
	go func() {
		moscow := time.FixedZone("Europe/Moscow", 3*60*60)
		lastRunDate := ""
		lastUnconfiguredLogDate := ""
		apply := func() {
			now := time.Now().In(moscow)
			date := now.Format("2006-01-02")
			if now.Day() < 20 || date == lastRunDate {
				return
			}
			work, cancel := context.WithTimeout(ctx, time.Minute)
			result, err := meterReadings.ApplyBrokenDefaultReadings(work)
			cancel()
			if err != nil {
				log.Error("расчётные показания сломанных счётчиков: ошибка", "err", err)
				return
			}
			if result.Unconfigured == 0 {
				lastRunDate = date
			}
			if result.Applied > 0 {
				log.Info("расчётные показания сломанных счётчиков", "added", result.Applied, "skipped", result.Skipped)
			}
			if result.Unconfigured > 0 && lastUnconfiguredLogDate != date {
				log.Info("для сломанных счётчиков не задан средний расход", "count", result.Unconfigured)
				lastUnconfiguredLogDate = date
			}
		}
		apply()
		ticker := time.NewTicker(time.Hour)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				apply()
			}
		}
	}()
	calculator := store.NewCalculator(pool)
	go calculator.RunBilling(ctx, log)
	accountServices := store.NewAccountServices(pool)
	tariffs := store.NewTariffs(pool)
	paymentRules := store.NewPaymentRules(pool)

	// После каждой загрузки платежей (почта, банк) сразу определяем лицевые счета и категории по правилам.
	assignments := store.NewAssignments(pool)
	autoAssign := func(ctx context.Context) {
		res, err := assignments.ApplyAuto(context.WithoutCancel(ctx))
		if err != nil {
			log.Error("auto assign failed", "err", err)
			return
		}
		for direction, r := range res {
			log.Info("auto assign", "direction", direction, "run", r.RunID, "candidates", r.Candidates, "new", r.New, "changed", r.Changed, "unresolved", r.Unresolved)
		}
	}

	sberStore := store.NewSber(pool)
	if err := sberStore.AbortUnfinished(ctx); err != nil {
		return err
	}
	bankStatements := store.NewBankStatements(pool)
	var syncer httpapi.SberSyncer
	sberInfo := httpapi.SberInfo{Ctx: ctx, Days: cfg.Sber.SyncDays}
	if cfg.Sber.Enabled() {
		sc, certExpires, err := newSberSyncer(cfg.Sber, sberStore, bankStatements, log)
		if err != nil {
			return err
		}
		sc.AfterImport = autoAssign
		syncer = sc
		sberInfo.Configured, sberInfo.CertExpires, sberInfo.SyncAt, sberInfo.SyncTZ = true, &certExpires, cfg.Sber.SyncAt, cfg.Sber.SyncLocation.String()
		go sc.Run(ctx, cfg.Sber.SyncAt, cfg.Sber.SyncLocation, cfg.Sber.SyncDays)
	} else {
		log.Info("sber api is not configured (SBER_CLIENT_ID is empty)")
	}

	mailStore := store.NewMail(pool)
	if err := mailStore.AbortUnfinished(ctx); err != nil {
		return err
	}
	var mailSyncer httpapi.MailSyncer
	mailInfo := httpapi.MailInfo{Ctx: ctx}
	if cfg.Mail.Enabled() {
		ms, err := newMailSyncer(cfg.Mail, mailStore, store.NewPaymentRegistries(pool), log)
		if err != nil {
			return err
		}
		ms.AfterImport = autoAssign
		mailSyncer = ms
		mailInfo.Configured, mailInfo.User, mailInfo.Folder, mailInfo.SinceDays = true, cfg.Mail.User, cfg.Mail.Folder, cfg.Mail.SinceDays
		if cfg.Mail.SyncEvery > 0 {
			mailInfo.Every = cfg.Mail.SyncEvery.String()
		}
		go ms.Run(ctx, cfg.Mail.SyncEvery)
	} else {
		log.Info("mail import is not configured (MAIL_USER is empty)")
	}

	residentConfig, err := residentmail.Load()
	if err != nil {
		return err
	}
	var sendHotWaterReport func(context.Context, time.Time, []byte) error
	if residentConfig.Enabled() {
		sendHotWaterReport = residentConfig.SendHotWaterReport
	}
	residents := store.NewResidents(pool)
	if residentConfig.Enabled() {
		go func() {
			ticker := time.NewTicker(time.Second)
			defer ticker.Stop()
			for {
				select {
				case <-ctx.Done():
					return
				case <-ticker.C:
					if e := residents.FlushMailing(ctx, residentConfig.SendMailing); e != nil && ctx.Err() == nil {
						log.Error("Ошибка очереди рассылок")
					}
				}
			}
		}()
		go func() {
			ticker := time.NewTicker(5 * time.Second)
			defer ticker.Stop()
			for {
				select {
				case <-ctx.Done():
					return
				case <-ticker.C:
					work, cancel := context.WithTimeout(ctx, 20*time.Second)
					if e := residents.FlushMail(work, residentConfig.Send); e != nil {
						log.Error("resident mail delivery failed", "err", e)
					}
					cancel()
				}
			}
		}()
	}
	srv := &http.Server{
		Addr: cfg.ListenAddr,
		Handler: httpapi.NewRouter(httpapi.Deps{
			Auth:                 a,
			Residents:            residents,
			ResidentRequests:     residents,
			Gate:                 gate,
			EldesReadToken:       os.Getenv("ELDES_ACCESS_READ_TOKEN"),
			EldesHistoryURL:      "http://eldes-api:8080",
			EldesHistoryToken:    os.Getenv("ELDES_HISTORY_READ_TOKEN"),
			ResidentOptions:      httpapi.ResidentOptions{BaseURL: residentConfig.BaseURL, MailEnabled: residentConfig.Enabled()},
			Users:                users,
			Organizations:        store.NewOrganizations(pool),
			Buildings:            store.NewBuildings(pool),
			OwnersRegistry:       store.NewOwnersRegistry(pool),
			PersonsReport:        store.NewPersonsReport(pool),
			Premises:             premises,
			Persons:              store.NewPersons(pool),
			LegalEntities:        store.NewLegalEntities(pool),
			Ownerships:           ownerships,
			Residencies:          store.NewResidencies(pool),
			Accounts:             accounts,
			Holders:              store.NewAccountHolders(pool),
			Importer:             store.NewImporter(pool),
			Meters:               store.NewMeters(pool),
			MeterReadings:        meterReadings,
			MeterReadingExport:   meterReadings,
			Electricity:          store.NewElectricity(pool),
			Water:                store.NewWater(pool),
			Debtors:              store.NewDebtors(pool),
			SendHotWaterReport:   sendHotWaterReport,
			AccountServices:      accountServices,
			AccountServiceBulk:   accountServices,
			Services:             store.NewServices(pool),
			ServiceTariffs:       store.NewServiceTariffs(pool),
			ServiceNorms:         store.NewServiceNorms(pool),
			Tariffs:              tariffs,
			TariffPrices:         store.NewTariffPrices(pool),
			Calculator:           calculator,
			MeterReadingImporter: meterReadings,
			Properties:           store.NewProperties(pool),
			PaymentRegistries:    store.NewPaymentRegistries(pool),
			PaymentExports:       store.NewPaymentExports(pool),
			AdjustmentRegistries: store.NewAdjustmentRegistries(pool),
			Counterparties:       store.NewCounterparties(pool),
			BankStatements:       bankStatements,
			Sber:                 sberStore,
			SberSyncer:           syncer,
			SberInfo:             sberInfo,
			Mail:                 mailStore,
			MailSyncer:           mailSyncer,
			MailInfo:             mailInfo,
			PaymentRules:         paymentRules,
			RuleOrder:            paymentRules,
			Assignments:          assignments,
			BankAccounts:         store.NewBankAccounts(pool),
			PaymentCategories:    store.NewPaymentCategories(pool),
			PremisesKinds:        store.NewPremisesKinds(pool),
			Kinships:             store.NewKinships(pool),
			Transfers:            store.NewIncomingPayments(pool),
			IncomingPayments:     store.NewIncomingPayments(pool),
			OutgoingPayments:     store.NewOutgoingPayments(pool),
			PremisesOwnerships:   ownerships,
			PremisesAccounts:     accounts,
			Receipts:             receipts.New("/receipts"),
		}),
		ReadHeaderTimeout: 10 * time.Second,
	}

	errCh := make(chan error, 1)
	go func() {
		log.Info("listening", "addr", cfg.ListenAddr)
		errCh <- srv.ListenAndServe()
	}()

	select {
	case err := <-errCh:
		if !errors.Is(err, http.ErrServerClosed) {
			return err
		}
	case <-ctx.Done():
		log.Info("shutting down")
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return srv.Shutdown(shutdownCtx)
}

// newSberSyncer собирает клиент Sber API (mTLS, токены в БД) и синхронизатор выписок.
func newSberSyncer(c config.Sber, sber *store.Sber, statements *store.BankStatements, log *slog.Logger) (*sbersync.Syncer, time.Time, error) {
	secret, err := os.ReadFile(c.ClientSecretFile)
	if err != nil {
		return nil, time.Time{}, err
	}
	httpClient, certExpires, err := sberapi.NewHTTPClient(sberapi.TLSFiles{P12: c.TLSP12, PasswordFile: c.TLSP12PassFile, CADir: c.CADir})
	if err != nil {
		return nil, time.Time{}, err
	}
	if left := time.Until(certExpires); left < 30*24*time.Hour {
		log.Warn("sber client certificate expires soon", "expires", certExpires.Format("2006-01-02"))
	}
	client := sberapi.New(sberapi.Config{BaseURL: c.BaseURL, ClientID: c.ClientID, ClientSecret: strings.TrimSpace(string(secret))}, httpClient, sber, log)
	return &sbersync.Syncer{Source: client, Statements: statements, Journal: sber, Tokens: sber, Log: log}, certExpires, nil
}

// newMailSyncer собирает забор реестров из почты: пароль читается из файла и больше нигде не хранится.
func newMailSyncer(c config.Mail, journal *store.Mail, registries *store.PaymentRegistries, log *slog.Logger) (*mailsync.Syncer, error) {
	pass, err := os.ReadFile(c.PasswordFile)
	if err != nil {
		return nil, err
	}
	return &mailsync.Syncer{
		Mailbox:   mailsync.IMAP{Config: mailfetch.Config{Addr: c.Addr, User: c.User, Password: strings.TrimSpace(string(pass)), Folder: c.Folder, From: c.From}},
		Importer:  registryimport.Importer{Store: registries},
		Journal:   journal,
		Folder:    c.Folder,
		SinceDays: c.SinceDays,
		Log:       log,
	}, nil
}

// seedAdmin создаёт первого администратора из ADMIN_USERNAME/ADMIN_PASSWORD_HASH, пока в БД нет ни одного пользователя.
// Позже эти переменные ни на что не влияют: пользователи и пароли ведутся в БД (страница «Пользователи»).
func seedAdmin(ctx context.Context, users *store.Users, cfg config.Config, log *slog.Logger) error {
	if cfg.AdminUsername != "" && cfg.AdminPasswordHash != "" {
		if _, err := bcrypt.Cost([]byte(cfg.AdminPasswordHash)); err != nil {
			return fmt.Errorf("ADMIN_PASSWORD_HASH is not a bcrypt hash: %w", err)
		}
		created, err := users.EnsureAdmin(ctx, cfg.AdminUsername, cfg.AdminPasswordHash)
		if err != nil {
			return err
		}
		if created {
			log.Info("first admin created from ADMIN_USERNAME", "username", cfg.AdminUsername)
		}
	}
	list, err := users.List(ctx)
	if err != nil {
		return err
	}
	if len(list) == 0 {
		return errors.New("no users: set ADMIN_USERNAME and ADMIN_PASSWORD_HASH to create the first admin")
	}
	return nil
}
