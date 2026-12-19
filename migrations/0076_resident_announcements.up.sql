CREATE TABLE announcements (
 id bigserial PRIMARY KEY, person_id bigint NOT NULL REFERENCES persons, building_id bigint NOT NULL REFERENCES buildings,
 content jsonb NOT NULL, contacts jsonb NOT NULL,
 published_at timestamptz NOT NULL DEFAULT now(), expires_at timestamptz NOT NULL DEFAULT now()+interval '30 days',
 withdrawn boolean NOT NULL DEFAULT false, hidden_reason text, deleted_at timestamptz
);
CREATE INDEX announcements_feed ON announcements(building_id,published_at DESC);
CREATE INDEX announcements_author ON announcements(person_id);
CREATE TABLE announcement_views (
 announcement_id bigint REFERENCES announcements ON DELETE CASCADE, person_id bigint REFERENCES persons,
 PRIMARY KEY(announcement_id,person_id)
);
CREATE TABLE announcement_reports (
 announcement_id bigint REFERENCES announcements ON DELETE CASCADE, person_id bigint REFERENCES persons,
 reason text NOT NULL, created_at timestamptz NOT NULL DEFAULT now(), resolved_at timestamptz,
 PRIMARY KEY(announcement_id,person_id)
);
CREATE TABLE announcement_events (
 id bigserial PRIMARY KEY, announcement_id bigint NOT NULL REFERENCES announcements ON DELETE CASCADE,
 admin_id bigint NOT NULL REFERENCES users, action text NOT NULL, reason text NOT NULL, created_at timestamptz NOT NULL DEFAULT now()
);
CREATE VIEW announcement_members AS
 SELECT DISTINCT o.person_id,p.building_id FROM ownerships o JOIN premises p ON p.id=o.premises_id
 JOIN buildings b ON b.id=p.building_id JOIN organizations g ON g.id=b.organization_id JOIN persons f ON f.id=o.person_id
 WHERE o.deleted_at IS NULL AND p.deleted_at IS NULL AND b.deleted_at IS NULL AND g.deleted_at IS NULL AND f.deleted_at IS NULL
 AND (now() AT TIME ZONE 'Europe/Moscow')::date BETWEEN o.valid_from AND coalesce(o.valid_to,'infinity'::date);
CREATE VIEW announcement_board AS
 SELECT a.*, CASE WHEN deleted_at IS NOT NULL THEN 'deleted' WHEN hidden_reason IS NOT NULL THEN 'hidden'
 WHEN withdrawn THEN 'withdrawn' WHEN expires_at<=now() THEN 'expired'
 WHEN NOT EXISTS(SELECT FROM announcement_members m WHERE m.person_id=a.person_id AND m.building_id=a.building_id) THEN 'inactive'
 ELSE 'active' END AS status FROM announcements a;
