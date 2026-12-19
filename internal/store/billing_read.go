package store

import (
	"context"
	"encoding/json"
	"time"

	"dom-backend/internal/calc"
	"github.com/jackc/pgx/v5"
)

func queryJSONRows(ctx context.Context, q queryer, sql string, args ...any) ([]json.RawMessage, error) {
	rows, err := q.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[json.RawMessage])
}

func (c *Calculator) BillingPeriods(ctx context.Context) ([]json.RawMessage, error) {
	return queryJSONRows(ctx, c.pool, `SELECT to_jsonb(p)||jsonb_build_object('building',coalesce(nullif(b.name,''),b.address),
 'accounts',count(c.id),'ready',count(c.id) FILTER(WHERE c.status='ready'),
 'cents',coalesce(sum(c.cents) FILTER(WHERE c.status='ready'),0),
 'run',(SELECT to_jsonb(r)||jsonb_build_object('processed',g.processed,'total',g.total,'author',u.username)
 FROM billing_runs r JOIN billing_progress g ON g.run_id=r.id JOIN users u ON u.id=r.author_id
 WHERE r.period_id=p.id ORDER BY r.id DESC LIMIT 1))
 FROM billing_periods p JOIN buildings b ON b.id=p.building_id
 LEFT JOIN billing_calculations c ON c.period_id=p.id AND c.current_version
 GROUP BY p.id,b.id ORDER BY p.month DESC,b.id,p.purpose`)
}

func (c *Calculator) BillingHistory(ctx context.Context, account int64, month time.Time) ([]json.RawMessage, error) {
	return queryJSONRows(ctx, c.pool, `SELECT jsonb_build_object('id',c.id,'version',c.version,'period_id',p.id,
 'closed',p.closed_at IS NOT NULL,'current',c.current_version,'author',u.username,'created_at',c.created_at,
 'reason',r.reason,'action',r.action,'status',c.status,'result',c.result,'info',c.snapshot->'info')
 FROM billing_calculations c JOIN billing_periods p ON p.id=c.period_id JOIN billing_runs r ON r.id=c.run_id
 JOIN users u ON u.id=r.author_id WHERE c.account_id=$1 AND p.month=$2
 ORDER BY c.current_version DESC,c.id DESC`, account, month)
}

type BillingRow struct {
	AccountID int64 `json:"account_id"`
	Info      struct {
		Number   string   `json:"number"`
		Premises string   `json:"premises"`
		Kind     string   `json:"kind"`
		Area     *float64 `json:"area"`
		Owners   string   `json:"owners"`
		Holders  string   `json:"holders"`
		Address  string   `json:"address"`
	} `json:"info"`
	Status  string      `json:"status"`
	Cents   int64       `json:"cents"`
	Version int         `json:"version"`
	Lines   []calc.Line `json:"lines"`
}
type BillingDetail struct {
	Rows    []BillingRow      `json:"rows"`
	Events  []json.RawMessage `json:"events"`
	Month   string            `json:"month"`
	Purpose string            `json:"purpose"`
	Closed  bool              `json:"closed"`
}

// В черновике актуальность сверяется по исходным данным, без записи при просмотре.
func (c *Calculator) BillingDetail(ctx context.Context, id int64) (BillingDetail, error) {
	out := BillingDetail{Rows: []BillingRow{}}
	tx, err := c.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return out, err
	}
	defer rollback(ctx, tx)
	j := billingJob{Period: id}
	err = tx.QueryRow(ctx, `SELECT building_id,month,purpose,closed_at IS NOT NULL FROM billing_periods WHERE id=$1`, id).Scan(&j.Building, &j.Month, &j.Purpose, &j.Closed)
	if err != nil {
		return out, mapErr(err)
	}
	out.Month = j.Month.Format("2006-01")
	out.Purpose = j.Purpose
	out.Closed = j.Closed
	out.Events, err = queryJSONRows(ctx, tx, `SELECT to_jsonb(r)||jsonb_build_object('author',u.username) FROM billing_runs r JOIN users u ON u.id=r.author_id WHERE period_id=$1 ORDER BY r.id DESC`, id)
	if err != nil {
		return out, err
	}
	rows, err := tx.Query(ctx, `SELECT account_id,snapshot->'info',status,cents,version,result->'lines',fingerprint
 FROM billing_calculations WHERE period_id=$1 AND current_version ORDER BY account_id`, id)
	if err != nil {
		return out, err
	}
	hashes := map[int64]string{}
	for rows.Next() {
		var r BillingRow
		var hash string
		if err = rows.Scan(&r.AccountID, &r.Info, &r.Status, &r.Cents, &r.Version, &r.Lines, &hash); err != nil {
			rows.Close()
			return out, err
		}
		hashes[r.AccountID] = hash
		out.Rows = append(out.Rows, r)
	}
	if err = rows.Err(); err != nil {
		return out, err
	}
	if !j.Closed {
		inputs, e := billingInputs(ctx, tx, j)
		if e != nil {
			return out, e
		}
		fresh := map[int64]bool{}
		for _, a := range inputs {
			if hashes[a.ID] == "" {
				r := BillingRow{AccountID: a.ID, Status: "new"}
				if err = json.Unmarshal(a.Info, &r.Info); err != nil {
					return out, err
				}
				out.Rows = append(out.Rows, r)
				continue
			}
			_, _, hash, e := billingSnapshot(ctx, tx, a, j.Month)
			if e != nil {
				return out, e
			}
			fresh[a.ID] = hashes[a.ID] == hash
		}
		for i, r := range out.Rows {
			if r.Version > 0 && !fresh[r.AccountID] {
				out.Rows[i].Status = "stale"
			}
		}
	}
	return out, tx.Commit(ctx)
}
