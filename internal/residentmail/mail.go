// Package residentmail отправляет ссылки кабинета по SMTP с обязательным TLS.
package residentmail

import (
	"context"
	"crypto/tls"
	"encoding/base64"
	"fmt"
	"mime"
	"mime/quotedprintable"
	"net"
	"net/mail"
	"net/smtp"
	"net/url"
	"os"
	"strings"
	"time"
)

const auditBCC = "dom@mr17dom1.ru"

type Config struct {
	BaseURL, Addr, Username, Password, From string
	ImplicitTLS                             bool
}

func Load() (Config, error) {
	c := Config{BaseURL: strings.TrimRight(os.Getenv("RESIDENT_BASE_URL"), "/"), Addr: os.Getenv("RESIDENT_SMTP_ADDR"), Username: os.Getenv("MAIL_USER"), From: os.Getenv("RESIDENT_MAIL_FROM"), ImplicitTLS: os.Getenv("RESIDENT_SMTP_TLS") == "implicit"}
	if c.Addr == "" {
		return c, nil
	}
	u, e := url.Parse(c.BaseURL)
	if e != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.Path != "" {
		return c, fmt.Errorf("RESIDENT_BASE_URL must be an HTTPS origin")
	}
	if a, e := mail.ParseAddress(c.From); e != nil || a.Address != c.From {
		return c, fmt.Errorf("RESIDENT_MAIL_FROM must be an email address")
	}
	if _, _, e = net.SplitHostPort(c.Addr); e != nil {
		return c, fmt.Errorf("RESIDENT_SMTP_ADDR must be host:port")
	}
	if f := os.Getenv("MAIL_PASSWORD_FILE"); f != "" {
		b, e := os.ReadFile(f)
		if e != nil {
			return c, fmt.Errorf("cannot read MAIL_PASSWORD_FILE")
		}
		c.Password = strings.TrimSpace(string(b))
	}
	if c.Username != "" && c.Password == "" {
		return c, fmt.Errorf("MAIL_PASSWORD_FILE is required for SMTP with MAIL_USER")
	}
	return c, nil
}
func (c Config) Enabled() bool { return c.Addr != "" }
func (c Config) Send(ctx context.Context, to, link, firstName, middleName string) error {
	subject := base64.StdEncoding.EncodeToString([]byte(`Личный кабинет ТСН "МР17дом1"`))
	greeting := strings.TrimSpace(firstName + " " + middleName)
	if greeting == "" {
		greeting = "собственник"
	}
	headers := []string{
		"From: " + c.From,
		"To: " + to,
		"Subject: =?UTF-8?B?" + subject + "?=",
		"MIME-Version: 1.0",
		"Content-Type: text/plain; charset=UTF-8",
		"Content-Transfer-Encoding: 8bit",
	}
	body := []string{
		"Здравствуйте, " + greeting + "!",
		"",
		"Вам доступен личный кабинет собственника ТСН «МР17дом1».",
		"",
		"В личном кабинете можно:",
		"— управлять доступом во двор и паркинг;",
		"— передавать показания счётчиков.",
		"Функционал кабинета будет расширяться.",
		"",
		"Задайте пароль по ссылке:",
		link,
		"",
		"Пользуйтесь кабинетом — мы создали его для вашего удобства.",
		"",
		"С уважением,",
		"Правление ТСН «МР17ДОМ1»",
		"Наш сайт http://mr17dom1.ru",
	}
	msg := strings.Join(headers, "\r\n") + "\r\n\r\n" + strings.Join(body, "\r\n") + "\r\n"
	return c.sendMessage(ctx, []string{to}, []byte(msg))
}

func (c Config) sendMessage(ctx context.Context, recipients []string, msg []byte) error {
	return c.deliver(ctx, append(append([]string(nil), recipients...), auditBCC), msg)
}

func (c Config) SendMailing(ctx context.Context, to, subject, body string) error {
	if strings.ContainsAny(to+subject, "\r\n") {
		return fmt.Errorf("invalid mailing header")
	}
	var msg strings.Builder
	fmt.Fprintf(&msg, "From: %s\r\nTo: %s\r\nSubject: %s\r\nDate: %s\r\nMIME-Version: 1.0\r\nContent-Type: text/plain; charset=UTF-8\r\nContent-Transfer-Encoding: quoted-printable\r\n\r\n", c.From, to, mime.BEncoding.Encode("UTF-8", subject), time.Now().Format(time.RFC1123Z))
	w := quotedprintable.NewWriter(&msg)
	if _, err := w.Write([]byte(body)); err != nil {
		return err
	}
	if err := w.Close(); err != nil {
		return err
	}
	return c.deliver(ctx, []string{to}, []byte(msg.String()))
}

func (c Config) deliver(ctx context.Context, recipients []string, msg []byte) error {
	host, _, err := net.SplitHostPort(c.Addr)
	if err != nil {
		return err
	}
	dial := net.Dialer{Timeout: 10 * time.Second}
	var conn net.Conn
	tlsConfig := &tls.Config{ServerName: host, MinVersion: tls.VersionTLS12}
	if c.ImplicitTLS {
		conn, err = (&tls.Dialer{NetDialer: &dial, Config: tlsConfig}).DialContext(ctx, "tcp", c.Addr)
	} else {
		conn, err = dial.DialContext(ctx, "tcp", c.Addr)
	}
	if err != nil {
		return fmt.Errorf("SMTP connect: %w", err)
	}
	defer conn.Close()
	deadline := time.Now().Add(15 * time.Second)
	if d, ok := ctx.Deadline(); ok && d.Before(deadline) {
		deadline = d
	}
	if err = conn.SetDeadline(deadline); err != nil {
		return fmt.Errorf("SMTP set deadline: %w", err)
	}
	client, err := smtp.NewClient(conn, host)
	if err != nil {
		return fmt.Errorf("SMTP greeting: %w", err)
	}
	defer client.Close()
	if !c.ImplicitTLS {
		if ok, _ := client.Extension("STARTTLS"); !ok {
			return fmt.Errorf("SMTP STARTTLS negotiation: server does not advertise STARTTLS")
		}
		if err = client.StartTLS(tlsConfig); err != nil {
			return fmt.Errorf("SMTP STARTTLS: %w", err)
		}
	}
	if c.Username != "" {
		if err = client.Auth(smtp.PlainAuth("", c.Username, c.Password, host)); err != nil {
			return fmt.Errorf("SMTP authentication: %w", err)
		}
	}
	if err = client.Mail(c.From); err != nil {
		return fmt.Errorf("SMTP envelope sender: %w", err)
	}
	for _, recipient := range recipients {
		if err = client.Rcpt(recipient); err != nil {
			return fmt.Errorf("SMTP recipient: %w", err)
		}
	}
	w, err := client.Data()
	if err != nil {
		return fmt.Errorf("SMTP begin message: %w", err)
	}
	if _, err = w.Write(msg); err != nil {
		return fmt.Errorf("SMTP write message: %w", err)
	}
	if err = w.Close(); err != nil {
		return fmt.Errorf("SMTP server rejected message data: %w", err)
	}
	// После подтверждения DATA письмо принято, даже если соединение оборвалось на QUIT.
	_ = client.Quit()
	return nil
}
