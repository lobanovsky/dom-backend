CREATE TABLE payment_transfers (
 id bigserial PRIMARY KEY,
 payment_id bigint NOT NULL REFERENCES incoming_payments(id),
 source_id bigint NOT NULL REFERENCES personal_accounts(id),
 target_id bigint NOT NULL REFERENCES personal_accounts(id),
 source_number text NOT NULL,
 target_number text NOT NULL,
 original_amount numeric NOT NULL,
 amount numeric NOT NULL CHECK (amount > 0 AND amount <= original_amount AND amount = round(amount,2)),
 original_assignment text,
 reason text NOT NULL CHECK (btrim(reason) <> ''),
 comment text NOT NULL DEFAULT '',
 author_id bigint NOT NULL REFERENCES users(id),
 created_at timestamptz NOT NULL DEFAULT now(),
 cancelled_at timestamptz,
 cancelled_by bigint REFERENCES users(id),
 CHECK (source_id <> target_id)
);
CREATE UNIQUE INDEX payment_transfer_active ON payment_transfers(payment_id) WHERE cancelled_at IS NULL;
ALTER TABLE incoming_payments ADD COLUMN transfer_id bigint REFERENCES payment_transfers(id);

-- При полном переносе привязка изменена в самом платеже. Частичный делим только при зачислении.
CREATE VIEW credited_payments AS
 SELECT p.id,p.payment_date,p.payment_time,p.payer_name,p.purpose,p.deleted_at,p.personal_account_id,
 p.amount - coalesce(t.amount,0) AS amount
 FROM incoming_payments p LEFT JOIN payment_transfers t ON t.id=p.transfer_id AND t.amount<t.original_amount
 UNION ALL
 SELECT p.id,p.payment_date,p.payment_time,p.payer_name,p.purpose,p.deleted_at,t.target_id,t.amount
 FROM incoming_payments p JOIN payment_transfers t ON t.id=p.transfer_id AND t.amount<t.original_amount;
