package store

import (
	"context"
	"encoding/json"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
)

type Announcement struct {
	Category    string `json:"category"`
	Kind        string `json:"kind"`
	Title       string `json:"title"`
	Description string `json:"description"`
	Price       *int64 `json:"price"`
	Unit        string `json:"unit"`
	Name        string `json:"name"`
}
type AdContacts struct {
	Phone    string `json:"phone"`
	Telegram string `json:"telegram"`
}
type AdInput struct {
	Announcement
	AdContacts
	Building int64  `json:"building_id"`
	Reason   string `json:"reason"`
}
type AdQuery struct {
	Person, Admin, ID                      int64
	Action, Search, Kind, Category, Status string
	Mine, Reports                          bool
	Offset                                 int
}

var adPhone = regexp.MustCompile(`^\+?[0-9]{7,15}$`)
var adTelegram = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9_]{4,31}$`)

func (v *AdInput) validate() error {
	for s, n := range map[*string]int{&v.Title: 100, &v.Description: 3000, &v.Name: 60} {
		*s = strings.TrimSpace(*s)
		if *s == "" || utf8.RuneCountInString(*s) > n {
			return invalid("Проверьте заголовок, описание и имя")
		}
	}
	switch v.Category {
	case "flat", "parking", "storage", "things", "other":
	default:
		return invalid("Выберите категорию")
	}
	switch v.Kind {
	case "sell", "buy", "seek":
	case "give":
		v.Price = nil
	case "rent", "let":
		if v.Unit != "month" && v.Unit != "day" {
			return invalid("Выберите период аренды")
		}
	default:
		return invalid("Выберите тип объявления")
	}
	if v.Kind != "rent" && v.Kind != "let" {
		v.Unit = ""
	}
	if v.Price != nil && (*v.Price <= 0 || *v.Price > 999999999999) {
		return invalid("Проверьте цену")
	}
	v.Phone = strings.NewReplacer(" ", "", "-", "", "(", "", ")", "").Replace(v.Phone)
	v.Telegram = strings.TrimPrefix(strings.TrimSpace(v.Telegram), "@")
	if v.Phone == "" && v.Telegram == "" || v.Phone != "" && !adPhone.MatchString(v.Phone) || v.Telegram != "" && !adTelegram.MatchString(v.Telegram) {
		return invalid("Укажите телефон или имя пользователя Telegram")
	}
	return nil
}

const adAccess = ` ($2::boolean OR (a.deleted_at IS NULL AND EXISTS(SELECT FROM announcement_members m WHERE m.person_id=$1 AND m.building_id=a.building_id)
 AND (a.person_id=$1 OR a.status='active')))`

func (s *Residents) Ads(ctx context.Context, q AdQuery) ([]json.RawMessage, error) {
	return queryJSONRows(ctx, s.pool, `SELECT a.content || CASE WHEN $2::boolean THEN '{}'::jsonb ELSE a.contacts END || jsonb_build_object('id',a.id,'building_id',a.building_id,'address',b.address,'mine',a.person_id=$1,
 'published_at',a.published_at,'expires_at',a.expires_at,'status',a.status,'hidden_reason',a.hidden_reason,
 'views',CASE WHEN $2 OR a.person_id=$1 THEN (SELECT count(*) FROM announcement_views WHERE announcement_id=a.id) END)
 || CASE WHEN $2 THEN jsonb_build_object('author',concat_ws(' ',f.last_name,f.first_name,f.middle_name),
 'reports',(SELECT count(*) FROM announcement_reports WHERE announcement_id=a.id AND resolved_at IS NULL),
 'complaints',CASE WHEN $3::bigint>0 THEN (SELECT jsonb_agg(jsonb_build_object('reason',reason,'resolved_at',resolved_at)) FROM announcement_reports WHERE announcement_id=a.id) END) ELSE '{}'::jsonb END
 FROM announcement_board a JOIN buildings b ON b.id=a.building_id JOIN persons f ON f.id=a.person_id WHERE `+adAccess+`
 AND ($3=0 OR a.id=$3) AND ($3>0 OR $2 OR CASE WHEN $4::boolean THEN a.person_id=$1 ELSE a.status='active' END)
 AND ($5='' OR a.content->>'category'=$5) AND ($6='' OR a.content->>'kind'=$6)
 AND ($7='' OR a.status=$7) AND (NOT $8 OR EXISTS(SELECT FROM announcement_reports WHERE announcement_id=a.id AND resolved_at IS NULL))
 AND strpos(lower(concat_ws(' ',a.content->>'title',a.content->>'description',CASE WHEN $2 THEN concat_ws(' ',f.last_name,f.first_name) END)),lower($9))>0
 ORDER BY a.published_at DESC,a.id DESC LIMIT 20 OFFSET $10`, q.Person, q.Admin > 0, q.ID, q.Mine, q.Category, q.Kind, q.Status, q.Reports, q.Search, q.Offset)
}

func (s *Residents) ChangeAd(ctx context.Context, q AdQuery, v AdInput) (any, error) {
	tx, e := s.pool.Begin(ctx)
	if e != nil {
		return nil, e
	}
	defer rollback(ctx, tx)
	if q.Action == "create" || q.Action == "edit" {
		if e = v.validate(); e != nil {
			return nil, e
		}
	}
	v.Reason = strings.TrimSpace(v.Reason)
	if utf8.RuneCountInString(v.Reason) > 500 || (q.Action == "hide" || q.Action == "report") && v.Reason == "" {
		return nil, invalid("Укажите причину до 500 символов")
	}
	if q.Person > 0 {
		if _, e = tx.Exec(ctx, `SELECT id FROM persons WHERE id=$1 FOR NO KEY UPDATE`, q.Person); e != nil {
			return nil, e
		}
	}
	var owner int64
	var status string
	var contact json.RawMessage
	if q.Action == "create" {
		var owns bool
		if e = tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM announcement_members WHERE person_id=$1 AND building_id=$2)`, q.Person, v.Building).Scan(&owns); e != nil {
			return nil, e
		}
		if !owns {
			return nil, ErrNotFound
		}
	} else {
		// После ожидания блокировки заново читаем статус и проверяем доступ.
		if _, e = tx.Exec(ctx, `SELECT id FROM announcements WHERE id=$1 FOR NO KEY UPDATE`, q.ID); e != nil {
			return nil, e
		}
		e = tx.QueryRow(ctx, `SELECT a.person_id,a.status,a.contacts FROM announcement_board a WHERE a.id=$3 AND `+adAccess, q.Person, q.Admin > 0, q.ID).Scan(&owner, &status, &contact)
		if e != nil {
			return nil, mapErr(e)
		}
	}
	if q.Admin == 0 && q.Action != "create" && q.Action != "view" && q.Action != "contacts" && q.Action != "report" && owner != q.Person {
		return nil, ErrNotFound
	}
	if q.Action == "create" || q.Action == "publish" || q.Action == "renew" {
		var n int
		if e = tx.QueryRow(ctx, `SELECT count(*) FROM announcement_board WHERE person_id=$1 AND status='active' AND id<>$2`, q.Person, q.ID).Scan(&n); e != nil {
			return nil, e
		}
		if n >= 10 {
			return nil, invalid("Можно разместить до 10 активных объявлений")
		}
	}
	exec := func(sql string, args ...any) { _, e = tx.Exec(ctx, sql, args...) }
	switch q.Action {
	case "contacts":
		return contact, nil
	case "view":
		if owner != q.Person {
			exec(`INSERT INTO announcement_views VALUES($1,$2) ON CONFLICT DO NOTHING`, q.ID, q.Person)
		}
	case "report":
		if owner == q.Person {
			return nil, invalid("Нельзя пожаловаться на своё объявление")
		}
		tag, err := tx.Exec(ctx, `INSERT INTO announcement_reports(announcement_id,person_id,reason) VALUES($1,$2,$3) ON CONFLICT DO NOTHING`, q.ID, q.Person, v.Reason)
		if err != nil {
			return nil, err
		}
		if tag.RowsAffected() == 0 {
			return nil, invalid("Жалоба уже отправлена")
		}
	case "create":
		e = tx.QueryRow(ctx, `INSERT INTO announcements(person_id,building_id,content,contacts) VALUES($1,$2,$3,$4) RETURNING id`, q.Person, v.Building, v.Announcement, v.AdContacts).Scan(&q.ID)
		if e == nil {
			exec(`INSERT INTO max_notification_outbox(event_type,entity_id,payload)
 VALUES ('resident_announcement',$1::bigint,jsonb_build_object('announcement_id',$1::bigint,
 'title',$2::text,'resident_name',$3::text,'description',$4::text))`, q.ID, v.Title, v.Name, v.Description)
		}
	case "delete":
		exec(`UPDATE announcements SET deleted_at=now() WHERE id=$1`, q.ID)
	case "edit", "withdraw", "publish", "renew":
		if status == "hidden" {
			return nil, invalid("Объявление скрыто администратором")
		}
		switch q.Action {
		case "edit":
			exec(`UPDATE announcements SET content=$2,contacts=$3 WHERE id=$1`, q.ID, v.Announcement, v.AdContacts)
		case "withdraw":
			exec(`UPDATE announcements SET withdrawn=true WHERE id=$1`, q.ID)
		case "publish":
			if status != "expired" && status != "withdrawn" {
				return nil, ErrInvalid
			}
			exec(`UPDATE announcements SET withdrawn=false,published_at=now(),expires_at=now()+interval '30 days' WHERE id=$1`, q.ID)
		case "renew":
			if status != "active" {
				return nil, ErrInvalid
			}
			exec(`UPDATE announcements SET expires_at=expires_at+interval '30 days' WHERE id=$1`, q.ID)
		}
	case "hide", "restore", "resolve":
		if q.Admin == 0 {
			return nil, ErrNotFound
		}
		if q.Action != "resolve" {
			if status == "deleted" || (status == "hidden") != (q.Action == "restore") {
				return nil, invalid("Состояние объявления изменилось")
			}
			exec(`UPDATE announcements SET hidden_reason=CASE WHEN $2='hide' THEN $3::text END WHERE id=$1`, q.ID, q.Action, v.Reason)
		} else {
			exec(`UPDATE announcement_reports SET resolved_at=now() WHERE announcement_id=$1 AND resolved_at IS NULL`, q.ID)
		}
		if e == nil {
			exec(`INSERT INTO announcement_events(announcement_id,admin_id,action,reason) VALUES($1,$2,$3,$4)`, q.ID, q.Admin, q.Action, v.Reason)
		}
	default:
		return nil, ErrInvalid
	}
	if e != nil {
		return nil, mapErr(e)
	}
	return map[string]int64{"id": q.ID}, tx.Commit(ctx)
}

// Счётчик раздела не влияет на статистику просмотров отдельных карточек.
func (s *Residents) UnreadAds(ctx context.Context, person int64) (int, error) {
	var count int
	err := s.pool.QueryRow(ctx, `SELECT count(*) FROM announcement_board a
 JOIN announcement_members m ON m.building_id=a.building_id AND m.person_id=$1
 WHERE a.status='active' AND a.published_at > coalesce(
 (SELECT seen_through FROM announcement_reads WHERE person_id=$1), '-infinity'::timestamptz)`, person).Scan(&count)
	return count, err
}

// Граница из загруженного списка сохраняет новые публикации, появившиеся за время запроса.
func (s *Residents) MarkAdsSeen(ctx context.Context, person int64, through time.Time) error {
	_, err := s.pool.Exec(ctx, `INSERT INTO announcement_reads(person_id,seen_through)
 VALUES ($1,least($2::timestamptz,now()))
 ON CONFLICT(person_id) DO UPDATE SET seen_through=greatest(announcement_reads.seen_through,excluded.seen_through)`, person, through)
	return err
}
