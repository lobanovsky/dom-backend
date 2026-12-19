package store

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"strings"
	"time"

	"dom-backend/internal/calc"
	"dom-backend/internal/model"
	"github.com/jackc/pgx/v5"
)

type BillingRequest struct {
	Month    string `json:"month"`
	Building int64  `json:"building_id"`
	Purpose  string `json:"purpose"`
	Period   int64  `json:"period_id"`
	Account  int64  `json:"account_id"`
	Action   string `json:"action"`
	Reason   string `json:"reason"`
}

const billingEligible = ` FROM personal_accounts a JOIN premises p ON p.id=a.premises_id
 JOIN buildings b ON b.id=p.building_id JOIN organizations o ON o.id=b.organization_id
 WHERE a.deleted_at IS NULL AND p.deleted_at IS NULL AND b.deleted_at IS NULL AND o.deleted_at IS NULL
 AND a.opened_at < $1::date + interval '1 month' AND (a.closed_at IS NULL OR a.closed_at >= $1::date)`

// Вся группа заданий ставится в очередь одной транзакцией.
func (c *Calculator) QueueBilling(ctx context.Context, v BillingRequest, user int64) ([]int64, error) {
	v.Reason = strings.TrimSpace(v.Reason)
	if v.Period < 0 || v.Building < 0 || v.Account < 0 || (v.Purpose != "" && v.Purpose != "utilities" && v.Purpose != "capital_repair") {
		return nil, invalid("Некорректные параметры начисления")
	}
	tx, err := c.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer rollback(ctx, tx)
	var ids []int64
	if v.Period == 0 {
		month, e := time.Parse("2006-01", v.Month)
		if e != nil || v.Action != "all" || v.Account != 0 {
			return nil, invalid("Выберите расчётный месяц")
		}
		rows, e := tx.Query(ctx, `INSERT INTO billing_periods(building_id,month,purpose)
 SELECT DISTINCT b.id,$1::date,a.purpose`+billingEligible+`
 AND ($2::bigint=0 OR b.id=$2) AND ($3::text='' OR a.purpose=$3)
 ORDER BY 1,3 ON CONFLICT(building_id,month,purpose) DO UPDATE SET month=excluded.month
 WHERE billing_periods.closed_at IS NULL RETURNING id`, month, v.Building, v.Purpose)
		if e != nil {
			return nil, mapErr(e)
		}
		ids, e = pgx.CollectRows(rows, pgx.RowTo[int64])
		if e != nil {
			return nil, e
		}
		if len(ids) == 0 {
			return nil, invalid("Нет открытых периодов с действующими лицевыми счетами")
		}
	} else {
		switch v.Action {
		case "all", "errors", "single", "close", "reopen":
		default:
			return nil, invalid("Неизвестная операция")
		}
		if (v.Action == "single") != (v.Account > 0) || v.Action == "reopen" && v.Reason == "" {
			return nil, invalid("Проверьте лицевой счёт и основание операции")
		}
		ids = []int64{v.Period}
	}
	var runs []int64
	for _, id := range ids {
		var run int64
		err = tx.QueryRow(ctx, `INSERT INTO billing_runs(period_id,action,account_id,author_id,reason)
 SELECT id,$2,NULLIF($3::bigint,0),$4,$5 FROM billing_periods WHERE id=$1 AND (closed_at IS NOT NULL)=($2='reopen')
 RETURNING id`, id, v.Action, v.Account, user, v.Reason).Scan(&run)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, invalid("Состояние периода изменилось. Обновите список.")
		}
		if err != nil {
			if errors.Is(mapErr(err), ErrConflict) {
				return nil, invalid("Для периода уже выполняется операция")
			}
			return nil, mapErr(err)
		}
		if _, err = tx.Exec(ctx, `INSERT INTO billing_progress(run_id) VALUES($1)`, run); err != nil {
			return nil, err
		}
		runs = append(runs, run)
	}
	return runs, tx.Commit(ctx)
}

type billingJob struct {
	ID, Period, Building, Account int64
	Month                         model.Date
	Action, Purpose               string
	Closed                        bool
}

func (c *Calculator) RunBilling(ctx context.Context, log *slog.Logger) {
	for ctx.Err() == nil {
		work, cancel := context.WithTimeout(ctx, 30*time.Minute)
		found, err := c.processBilling(work)
		cancel()
		if err != nil && ctx.Err() == nil {
			log.Error("Ошибка фонового расчёта", "error", err)
		}
		if found && err == nil {
			continue
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(2 * time.Second):
		}
	}
}

// Блокировка задания живёт до фиксации расчёта. После остановки процесса оно доступно повторно.
func (c *Calculator) processBilling(ctx context.Context) (bool, error) {
	tx, err := c.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead})
	if err != nil {
		return false, err
	}
	defer rollback(ctx, tx)
	var j billingJob
	err = tx.QueryRow(ctx, `SELECT r.id,p.id,p.building_id,coalesce(r.account_id,0),p.month,r.action,p.purpose,p.closed_at IS NOT NULL
 FROM billing_runs r JOIN billing_periods p ON p.id=r.period_id WHERE r.finished_at IS NULL
 ORDER BY r.id LIMIT 1 FOR NO KEY UPDATE OF r SKIP LOCKED`).Scan(&j.ID, &j.Period, &j.Building, &j.Account, &j.Month, &j.Action, &j.Purpose, &j.Closed)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	sub, err := tx.Begin(ctx)
	if err != nil {
		return true, err
	}
	err = c.executeBilling(ctx, sub, j)
	var failure *string
	var technical error
	if err != nil {
		if e := sub.Rollback(ctx); e != nil {
			return true, e
		}
		msg := "Расчёт прерван. Предыдущие версии сохранены."
		if errors.Is(err, ErrInvalid) {
			msg = err.Error()
		} else {
			technical = err
		}
		failure = &msg
	} else if err = sub.Commit(ctx); err != nil {
		return true, err
	}
	if _, err = tx.Exec(ctx, `UPDATE billing_runs SET finished_at=clock_timestamp(),failure=$2 WHERE id=$1`, j.ID, failure); err != nil {
		return true, err
	}
	if err = tx.Commit(ctx); err != nil {
		return true, err
	}
	return true, technical
}

type billingInput struct {
	ID   int64
	Info json.RawMessage
}

const billingInfo = `SELECT a.id,jsonb_build_object('number',a.number,'purpose',a.purpose,'premises',p.number,'kind',p.kind,
 'area',p.total_area,'address',b.address,'organization',jsonb_build_object('name',o.name,'inn',o.inn,'kpp',o.kpp,'ogrn',o.ogrn),
 'owners',(SELECT string_agg(coalesce(l.name,concat_ws(' ',f.last_name,f.first_name,f.middle_name)),', ' ORDER BY x.id)
 FROM ownerships x LEFT JOIN persons f ON f.id=x.person_id LEFT JOIN legal_entities l ON l.id=x.legal_entity_id
 WHERE x.premises_id=p.id AND x.deleted_at IS NULL AND x.valid_from<$1::date+interval '1 month' AND (x.valid_to IS NULL OR x.valid_to>=$1)),
 'holders',(SELECT string_agg(coalesce(l.name,concat_ws(' ',f.last_name,f.first_name,f.middle_name)),', ' ORDER BY x.id)
 FROM account_holders x LEFT JOIN persons f ON f.id=x.person_id LEFT JOIN legal_entities l ON l.id=x.legal_entity_id
 WHERE x.account_id=a.id AND x.deleted_at IS NULL AND x.valid_from<$1::date+interval '1 month' AND (x.valid_to IS NULL OR x.valid_to>=$1)))` + billingEligible + `
 AND b.id=$2 AND a.purpose=$3 ORDER BY a.id`

func billingInputs(ctx context.Context, tx pgx.Tx, j billingJob) ([]billingInput, error) {
	rows, err := tx.Query(ctx, billingInfo, j.Month, j.Building, j.Purpose)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[billingInput])
}

func billingSnapshot(ctx context.Context, tx pgx.Tx, a billingInput, month model.Date) (calc.Result, []byte, string, error) {
	var in calc.Input
	reader := Calculator{db: tx, snapshot: &in}
	result, err := reader.AccountCalculation(ctx, a.ID, month)
	if err != nil {
		return result, nil, "", err
	}
	// Приборы, не участвующие в услугах счёта, не меняют версию расчёта.
	resources := map[string]bool{}
	for _, s := range in.Services {
		if s.Method == "individual_meter" {
			resources[s.MeterResource] = true
		}
	}
	meters := in.Meters
	in.Meters = nil
	for _, m := range meters {
		if resources[m.Resource] {
			in.Meters = append(in.Meters, m)
		}
	}
	raw, err := json.Marshal(map[string]any{"algorithm": 1, "info": a.Info, "input": in})
	return result, raw, fmt.Sprintf("%x", sha256.Sum256(raw)), err
}

type billingSaved struct {
	ID, Account         int64
	Fingerprint, Status string
}

func billingCurrent(ctx context.Context, tx pgx.Tx, id int64) (map[int64]billingSaved, error) {
	rows, err := tx.Query(ctx, `SELECT id,account_id,fingerprint,status FROM billing_calculations WHERE period_id=$1 AND current_version`, id)
	if err != nil {
		return nil, err
	}
	all, err := pgx.CollectRows(rows, pgx.RowToStructByPos[billingSaved])
	out := map[int64]billingSaved{}
	for _, v := range all {
		out[v.Account] = v
	}
	return out, err
}

func (c *Calculator) executeBilling(ctx context.Context, tx pgx.Tx, j billingJob) error {
	if j.Closed != (j.Action == "reopen") {
		return invalid("Состояние периода изменилось")
	}
	if j.Action == "reopen" {
		if _, err := tx.Exec(ctx, `UPDATE billing_periods SET closed_at=NULL WHERE id=$1`, j.Period); err != nil {
			return err
		}
	} else {
		inputs, err := billingInputs(ctx, tx, j)
		if err != nil {
			return err
		}
		current, err := billingCurrent(ctx, tx, j.Period)
		if err != nil {
			return err
		}
		found := false
		for i, a := range inputs {
			if i%25 == 0 && c.pool.Config().MaxConns > 1 {
				if _, err = c.pool.Exec(ctx, `UPDATE billing_progress SET processed=$2,total=$3 WHERE run_id=$1`, j.ID, i, len(inputs)); err != nil {
					return err
				}
			}
			old := current[a.ID]
			delete(current, a.ID)
			if j.Action == "single" && a.ID != j.Account {
				continue
			}
			found = true
			result, snap, hash, err := billingSnapshot(ctx, tx, a, j.Month)
			if err != nil {
				return err
			}
			if j.Action == "close" {
				if old.Status != "ready" || old.Fingerprint != hash {
					return invalid("Есть ошибки, новые или устаревшие счета. Пересчитайте период.")
				}
				continue
			}
			if j.Action == "errors" && old.Status == "ready" && old.Fingerprint == hash {
				continue
			}
			if err = saveBilling(ctx, tx, j, result, snap, hash); err != nil {
				return err
			}
		}
		if !found {
			return invalid("В периоде нет подходящих лицевых счетов")
		}
		if j.Action == "close" {
			if len(current) > 0 {
				return invalid("Состав лицевых счетов изменился. Пересчитайте период.")
			}
			if _, err = tx.Exec(ctx, `UPDATE billing_periods SET closed_at=clock_timestamp() WHERE id=$1`, j.Period); err != nil {
				return err
			}
		} else if j.Action != "single" {
			for _, old := range current {
				if _, err = tx.Exec(ctx, `UPDATE billing_calculations SET current_version=false WHERE id=$1`, old.ID); err != nil {
					return err
				}
			}
		}
	}
	_, err := tx.Exec(ctx, `INSERT INTO billing_events(run_id,versions) SELECT $1,coalesce(jsonb_object_agg(account_id,id),'{}') FROM billing_calculations WHERE period_id=$2 AND current_version`, j.ID, j.Period)
	return err
}

func saveBilling(ctx context.Context, tx pgx.Tx, j billingJob, r calc.Result, snap []byte, hash string) error {
	status := "ready"
	if !r.Complete {
		status = "error"
	}
	if len(r.Lines) == 0 {
		status = "empty"
	}
	if _, err := tx.Exec(ctx, `UPDATE billing_calculations SET current_version=false WHERE period_id=$1 AND account_id=$2 AND current_version`, j.Period, r.AccountID); err != nil {
		return err
	}
	var id int64
	err := tx.QueryRow(ctx, `INSERT INTO billing_calculations(period_id,account_id,run_id,version,status,cents,fingerprint,snapshot,result)
 SELECT $1,$2,$3,coalesce(max(version),0)+1,$4,$5,$6,$7,$8 FROM billing_calculations WHERE period_id=$1 AND account_id=$2 RETURNING id`,
		j.Period, r.AccountID, j.ID, status, int64(math.Round(r.Total*100)), hash, snap, r).Scan(&id)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO billing_lines(calculation_id,service_id,cents,detail)
 SELECT $1,(x->>'service_id')::bigint,round((x->>'amount')::numeric*100),x FROM jsonb_array_elements($2::jsonb) x`, id, r.Lines)
	return err
}
