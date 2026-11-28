CREATE TABLE commission_statements (
    id bigserial PRIMARY KEY,
    public_id uuid NOT NULL DEFAULT gen_random_uuid() UNIQUE,
    number text NOT NULL UNIQUE,
    status text NOT NULL CHECK (status IN ('issued', 'paid', 'void')),
    period_start date NOT NULL,
    period_end date NOT NULL,
    base_amount bigint NOT NULL,
    commission_amount bigint NOT NULL,
    accrued_commission bigint NOT NULL,
    reversed_commission bigint NOT NULL,
    entries integer NOT NULL CHECK (entries > 0),
    issued_by bigint NOT NULL REFERENCES users (id),
    issued_at timestamptz NOT NULL DEFAULT now(),
    due_date date NOT NULL,
    paid_by bigint REFERENCES users (id),
    paid_at timestamptz,
    payment_reference text,
    voided_by bigint REFERENCES users (id),
    voided_at timestamptz,
    void_reason text,
    CONSTRAINT commission_statements_period_valid CHECK (period_end > period_start),
    CONSTRAINT commission_statements_paid_has_timestamp CHECK ((status = 'paid') = (paid_at IS NOT NULL)),
    CONSTRAINT commission_statements_void_has_timestamp CHECK ((status = 'void') = (voided_at IS NOT NULL))
);

ALTER TABLE commission_entries ADD COLUMN statement_id bigint REFERENCES commission_statements (id);

CREATE INDEX commission_entries_statement_idx ON commission_entries (statement_id);
CREATE INDEX commission_entries_unbilled_idx ON commission_entries (created_at) WHERE statement_id IS NULL;
CREATE INDEX commission_statements_issued_at_idx ON commission_statements (issued_at DESC);
