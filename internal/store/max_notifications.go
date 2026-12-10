package store

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"math"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type BotNotificationDispatcher struct {
	pool   *pgxpool.Pool
	url    string
	token  string
	client *http.Client
	log    *slog.Logger
}

type botNotification struct {
	ID   int64           `json:"id"`
	Type string          `json:"type"`
	Data json.RawMessage `json:"data"`
}

func NewBotNotificationDispatcher(pool *pgxpool.Pool, endpoint, token string, log *slog.Logger) *BotNotificationDispatcher {
	endpoint = strings.TrimSpace(endpoint)
	token = strings.TrimSpace(token)
	if endpoint == "" || token == "" {
		return nil
	}
	return &BotNotificationDispatcher{
		pool: pool, url: endpoint, token: token,
		client: &http.Client{Timeout: 10 * time.Second}, log: log,
	}
}

func (d *BotNotificationDispatcher) Run(ctx context.Context) {
	if d == nil {
		return
	}
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		default:
		}
		if err := d.deliverOne(ctx); err != nil {
			d.log.Warn("ошибка отправки уведомления MAX", "err", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (d *BotNotificationDispatcher) deliverOne(ctx context.Context) error {
	tx, err := d.pool.Begin(ctx)
	if err != nil {
		return mapErr(err)
	}
	defer rollback(ctx, tx)
	var notification botNotification
	var payload []byte
	err = tx.QueryRow(ctx, `SELECT id,event_type,payload FROM max_notification_outbox
		WHERE sent_at IS NULL AND next_attempt_at<=now() ORDER BY id LIMIT 1
		FOR UPDATE SKIP LOCKED`).Scan(&notification.ID, &notification.Type, &payload)
	if err == pgx.ErrNoRows {
		return tx.Commit(ctx)
	}
	if err != nil {
		return mapErr(err)
	}
	if _, err = tx.Exec(ctx, `UPDATE max_notification_outbox SET attempts=attempts+1,
		next_attempt_at=now()+interval '1 minute' WHERE id=$1`, notification.ID); err != nil {
		return mapErr(err)
	}
	if err = tx.Commit(ctx); err != nil {
		return mapErr(err)
	}
	notification.Data = payload
	body, err := json.Marshal(notification)
	if err != nil {
		return d.fail(ctx, notification.ID, err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, d.url, bytes.NewReader(body))
	if err != nil {
		return d.fail(ctx, notification.ID, err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+d.token)
	res, err := d.client.Do(req)
	if err != nil {
		return d.fail(ctx, notification.ID, err)
	}
	defer res.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(res.Body, 4096))
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return d.fail(ctx, notification.ID, fmt.Errorf("bot returned HTTP %d", res.StatusCode))
	}
	_, err = d.pool.Exec(ctx, `UPDATE max_notification_outbox SET sent_at=now(),last_error=''
		WHERE id=$1 AND sent_at IS NULL`, notification.ID)
	return mapErr(err)
}

func (d *BotNotificationDispatcher) fail(ctx context.Context, id int64, cause error) error {
	var attempts int
	if err := d.pool.QueryRow(ctx, `SELECT attempts FROM max_notification_outbox WHERE id=$1`, id).Scan(&attempts); err != nil {
		return mapErr(err)
	}
	delay := time.Duration(math.Min(float64(time.Hour), float64(15*time.Second)*math.Pow(2, float64(min(attempts, 8)))))
	message := cause.Error()
	if len(message) > 500 {
		message = message[:500]
	}
	_, err := d.pool.Exec(ctx, `UPDATE max_notification_outbox SET next_attempt_at=now()+$2::interval,last_error=$3 WHERE id=$1 AND sent_at IS NULL`, id, delay.String(), message)
	return mapErr(err)
}

func queueGateNotification(ctx context.Context, tx pgx.Tx, groupID int64) error {
	_, err := tx.Exec(ctx, `INSERT INTO max_notification_outbox(event_type,entity_id,payload)
		SELECT 'gate_request',g.group_id,jsonb_build_object(
			'request_id',g.group_id,
			'resident_name',concat_ws(' ',person.last_name,person.first_name,person.middle_name),
			'recipient_name',min(g.recipient_name),
			'zone',min(g.zone),
			'premises',jsonb_agg(DISTINCT concat_ws(' ',COALESCE(kind.name,p.kind),'№',p.number,'·',b.address) ORDER BY concat_ws(' ',COALESCE(kind.name,p.kind),'№',p.number,'·',b.address)),
			'vehicles',(SELECT COALESCE(jsonb_agg(DISTINCT concat(catalog.plate_number,
				CASE WHEN btrim(catalog.brand)<>'' THEN ' ('||btrim(catalog.brand)||')' ELSE '' END)
				ORDER BY concat(catalog.plate_number,CASE WHEN btrim(catalog.brand)<>'' THEN ' ('||btrim(catalog.brand)||')' ELSE '' END)),'[]'::jsonb)
				FROM gate_requests request
				JOIN gate_request_vehicles request_vehicle ON request_vehicle.request_id=request.id
				JOIN gate_vehicles vehicle ON vehicle.id=request_vehicle.vehicle_id
				JOIN gate_vehicle_catalog catalog ON catalog.id=vehicle.catalog_id
				WHERE request.group_id=g.group_id AND catalog.plate_number<>''),
			'description',min(NULLIF(g.comment,''))
		)
		FROM gate_requests g JOIN persons person ON person.id=g.person_id
		JOIN premises p ON p.id=g.premises_id JOIN buildings b ON b.id=p.building_id
		LEFT JOIN premises_kinds kind ON kind.code=p.kind
		WHERE g.group_id=$1 GROUP BY g.group_id,person.id
		ON CONFLICT(event_type,entity_id) DO NOTHING`, groupID)
	return mapErr(err)
}
