CREATE TABLE commission_entries (
    id bigserial PRIMARY KEY,
    public_id uuid NOT NULL DEFAULT gen_random_uuid() UNIQUE,
    booking_id bigint NOT NULL REFERENCES bookings (id),
    payment_id bigint NOT NULL REFERENCES payments (id),
    kind text NOT NULL CHECK (kind IN ('accrual', 'reversal')),
    base_amount bigint NOT NULL,
    commission_amount bigint NOT NULL,
    rate_bps integer NOT NULL,
    flat_fee bigint NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT commission_entries_one_per_kind UNIQUE (payment_id, kind),
    CONSTRAINT commission_entries_signs CHECK (
        (kind = 'accrual' AND base_amount >= 0 AND commission_amount >= 0 AND commission_amount <= base_amount)
        OR (kind = 'reversal' AND base_amount <= 0 AND commission_amount <= 0 AND commission_amount >= base_amount)
    )
);

CREATE INDEX commission_entries_created_at_idx ON commission_entries (created_at);
CREATE INDEX commission_entries_booking_idx ON commission_entries (booking_id);
