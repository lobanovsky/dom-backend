CREATE TABLE billing_periods (
 id bigserial PRIMARY KEY, building_id bigint NOT NULL REFERENCES buildings(id),
 month date NOT NULL CHECK(extract(day from month)=1),
 purpose text NOT NULL CHECK(purpose IN ('utilities','capital_repair')),
 closed_at timestamptz, UNIQUE(building_id,month,purpose)
);
CREATE TABLE billing_runs (
 id bigserial PRIMARY KEY, period_id bigint NOT NULL REFERENCES billing_periods(id),
 action text NOT NULL CHECK(action IN ('all','errors','single','close','reopen')),
 account_id bigint REFERENCES personal_accounts(id), author_id bigint NOT NULL REFERENCES users(id),
 reason text NOT NULL, created_at timestamptz NOT NULL DEFAULT now(),
 finished_at timestamptz, failure text
);
CREATE UNIQUE INDEX billing_one_pending ON billing_runs(period_id) WHERE finished_at IS NULL;
CREATE TABLE billing_progress(run_id bigint PRIMARY KEY REFERENCES billing_runs(id) ON DELETE CASCADE,
 processed int NOT NULL DEFAULT 0, total int NOT NULL DEFAULT 0);
CREATE TABLE billing_calculations (
 id bigserial PRIMARY KEY, period_id bigint NOT NULL REFERENCES billing_periods(id),
 account_id bigint NOT NULL REFERENCES personal_accounts(id), run_id bigint NOT NULL REFERENCES billing_runs(id),
 version int NOT NULL, current_version boolean NOT NULL DEFAULT true, created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 status text NOT NULL CHECK(status IN ('ready','error','empty')), cents bigint NOT NULL,
 fingerprint text NOT NULL, snapshot jsonb NOT NULL, result jsonb NOT NULL,
 UNIQUE(period_id,account_id,version)
);
CREATE UNIQUE INDEX billing_current ON billing_calculations(period_id,account_id) WHERE current_version;
CREATE INDEX billing_account_history ON billing_calculations(account_id,period_id);
CREATE TABLE billing_lines (
 calculation_id bigint NOT NULL REFERENCES billing_calculations(id) ON DELETE CASCADE,
 service_id bigint NOT NULL, cents bigint, detail jsonb NOT NULL, PRIMARY KEY(calculation_id,service_id)
);
CREATE TABLE billing_events (
 id bigserial PRIMARY KEY, run_id bigint NOT NULL UNIQUE REFERENCES billing_runs(id),
 created_at timestamptz NOT NULL DEFAULT clock_timestamp(), versions jsonb NOT NULL
);
