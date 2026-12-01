CREATE TABLE commission_rates (
    payment_type text PRIMARY KEY,
    mdr_bps integer NOT NULL DEFAULT 0 CHECK (mdr_bps BETWEEN 0 AND 10000),
    commission_bps integer CHECK (commission_bps BETWEEN 0 AND 10000),
    updated_at timestamptz NOT NULL DEFAULT now()
);

ALTER TABLE commission_entries
    ADD COLUMN mdr_bps integer NOT NULL DEFAULT 0,
    ADD COLUMN mdr_amount bigint NOT NULL DEFAULT 0;
