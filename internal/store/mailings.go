package store

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/mail"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

var mailingUUID = regexp.MustCompile(`^[a-fA-F0-9]{8}(-[a-fA-F0-9]{4}){3}-[a-fA-F0-9]{12}$`)

type Mailing struct {
	Building int64    `json:"building_id"`
	Kinds    []string `json:"kinds"`
	Subject  string   `json:"subject"`
	Body     string   `json:"body"`
	Request  string   `json:"request_id"`
	Preview  string   `json:"preview"`
}
type MailingAudience struct {
	Count      int    `json:"count"`
	Missing    int    `json:"missing"`
	Duplicates int    `json:"duplicates"`
	Preview    string `json:"preview"`
	ID         int64  `json:"id,omitempty"`
}

func (s *Residents) Mailing(ctx context.Context, user int64, m Mailing, send bool) (MailingAudience, error) {
	var result MailingAudience
	if m.Building <= 0 || len(m.Kinds) == 0 || len(m.Kinds) > 3 {
		return result, invalid("Выберите дом и группы получателей")
	}
	for _, k := range m.Kinds {
		switch k {
		case "apartment", "parking_space", "commercial":
		default:
			return result, invalid("Неизвестный вид помещения")
		}
	}
	m.Subject = strings.TrimSpace(m.Subject)
	m.Body = strings.TrimSpace(m.Body)
	if m.Subject == "" || strings.ContainsAny(m.Subject, "\r\n\x00") || utf8.RuneCountInString(m.Subject) > 180 || m.Body == "" || strings.ContainsRune(m.Body, 0) || utf8.RuneCountInString(m.Body) > 20000 {
		return result, invalid("Проверьте тему и текст письма")
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return result, err
	}
	defer rollback(ctx, tx)
	rows, err := tx.Query(ctx, `SELECT count(*),lower(btrim(coalesce(f.emails[1],'')))
 FROM ownerships o JOIN premises p ON p.id=o.premises_id JOIN buildings b ON b.id=p.building_id
 JOIN organizations g ON g.id=b.organization_id
 LEFT JOIN persons f ON f.id=o.person_id LEFT JOIN legal_entities l ON l.id=o.legal_entity_id
 WHERE p.building_id=$1 AND p.kind=ANY($2) AND p.deleted_at IS NULL AND b.deleted_at IS NULL
 AND g.deleted_at IS NULL AND o.deleted_at IS NULL AND f.deleted_at IS NULL AND l.deleted_at IS NULL
 AND (now() AT TIME ZONE 'Europe/Moscow')::date BETWEEN o.valid_from AND coalesce(o.valid_to,'infinity'::date)
 GROUP BY o.person_id,o.legal_entity_id,f.emails[1]`, m.Building, m.Kinds)
	if err != nil {
		return result, err
	}
	defer rows.Close()
	seen := map[string]bool{}
	var addresses []string
	for rows.Next() {
		var email string
		var links int
		if err = rows.Scan(&links, &email); err != nil {
			return result, err
		}
		addr, e := mail.ParseAddress(email)
		if e != nil || addr.Address != email || strings.ContainsAny(email, "\r\n") {
			result.Missing++
			continue
		}
		result.Duplicates += links - 1
		if seen[email] {
			result.Duplicates++
			continue
		}
		seen[email] = true
		addresses = append(addresses, email)
	}
	if err = rows.Err(); err != nil {
		return result, err
	}
	sort.Strings(addresses)
	result.Count = len(addresses)
	previous := m.Preview
	m.Preview = ""
	data, err := json.Marshal([]any{user, m, addresses})
	if err != nil {
		return result, err
	}
	result.Preview = fmt.Sprintf("%x", sha256.Sum256(data))
	if !send {
		return result, nil
	}
	if previous != result.Preview || result.Count == 0 {
		return result, invalid("Проверьте получателей и повторите предпросмотр")
	}
	if !mailingUUID.MatchString(m.Request) {
		return result, invalid("Повторите предпросмотр")
	}
	err = tx.QueryRow(ctx, `INSERT INTO resident_mailings(request_id,author_id,building_id,kinds,subject,body) VALUES($1::text::uuid,$2,$3,$4,$5,$6) ON CONFLICT DO NOTHING RETURNING id`, m.Request, user, m.Building, m.Kinds, m.Subject, m.Body).Scan(&result.ID)
	if errors.Is(err, pgx.ErrNoRows) {
		return result, invalid("Рассылка уже создана. Проверьте историю.")
	}
	if err != nil {
		return result, err
	}
	if _, err = tx.Exec(ctx, `INSERT INTO resident_mailing_queue(mailing_id,email) SELECT $1,unnest($2::text[])`, result.ID, addresses); err != nil {
		return result, err
	}
	return result, tx.Commit(ctx)
}

func (s *Residents) Mailings(ctx context.Context) ([]json.RawMessage, error) {
	return queryJSONRows(ctx, s.pool, `SELECT jsonb_build_object('id',m.id,'subject',m.subject,'created_at',m.created_at,'author',u.username,
 'building',coalesce(b.name,b.address),'kinds',m.kinds,'total',count(*),'sent',count(q.sent_at),
 'failed',count(*) FILTER(WHERE q.sent_at IS NULL AND q.attempts>=3))
 FROM resident_mailings m JOIN resident_mailing_queue q ON m.id=q.mailing_id JOIN users u ON u.id=m.author_id JOIN buildings b ON b.id=m.building_id
 GROUP BY m.id,u.username,b.id ORDER BY m.id DESC LIMIT 50`)
}

type MailingDetails struct {
	Body       string   `json:"body"`
	Recipients []string `json:"recipients"`
}

// Показываем адреса на момент создания рассылки, даже если собственники сменили email.
func (s *Residents) MailingDetails(ctx context.Context, id int64) (MailingDetails, error) {
	var result MailingDetails
	err := s.pool.QueryRow(ctx, `SELECT m.body, ARRAY(
 SELECT q.email FROM resident_mailing_queue q WHERE q.mailing_id=m.id ORDER BY q.email
 ) FROM resident_mailings m WHERE m.id=$1`, id).Scan(&result.Body, &result.Recipients)
	return result, mapErr(err)
}

// Независимая очередь не задерживает ссылки для входа в кабинет.
func (s *Residents) FlushMailing(ctx context.Context, send func(context.Context, string, string, string) error) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer rollback(ctx, tx)
	var id int64
	var email, subject, body string
	err = tx.QueryRow(ctx, `SELECT q.mailing_id,q.email,m.subject,m.body FROM resident_mailing_queue q JOIN resident_mailings m ON m.id=q.mailing_id
 WHERE q.sent_at IS NULL AND q.attempts<3 AND q.next_attempt_at<=now() ORDER BY q.next_attempt_at,q.mailing_id,q.email LIMIT 1 FOR UPDATE OF q SKIP LOCKED`).Scan(&id, &email, &subject, &body)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	work, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	ok := send(work, email, subject, body) == nil
	_, err = tx.Exec(ctx, `UPDATE resident_mailing_queue SET sent_at=CASE WHEN $3 THEN clock_timestamp() END,attempts=attempts+1,next_attempt_at=clock_timestamp()+interval '5 minutes' WHERE mailing_id=$1 AND email=$2`, id, email, ok)
	if err != nil {
		return err
	}
	return tx.Commit(ctx)
}
