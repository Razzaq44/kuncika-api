CREATE TABLE promotions (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    public_id uuid NOT NULL DEFAULT gen_random_uuid() UNIQUE,
    code text CHECK (code IS NULL OR code ~ '^[A-Za-z0-9_-]{3,40}$'),
    name text NOT NULL CHECK (length(name) BETWEEN 1 AND 100),
    discount_type text NOT NULL CHECK (discount_type IN ('percent', 'fixed')),
    discount_value bigint NOT NULL CHECK (discount_value > 0),
    starts_at timestamptz NOT NULL DEFAULT now(),
    ends_at timestamptz,
    max_redemptions integer CHECK (max_redemptions IS NULL OR max_redemptions > 0),
    min_days integer CHECK (min_days IS NULL OR min_days > 0),
    car_id bigint REFERENCES cars(id) ON DELETE CASCADE,
    category text CHECK (category IS NULL OR category IN ('city', 'sedan', 'suv', 'mpv', 'luxury')),
    status text NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'inactive')),
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT promotions_percent_range CHECK (discount_type <> 'percent' OR discount_value <= 100),
    CONSTRAINT promotions_window CHECK (ends_at IS NULL OR ends_at > starts_at),
    CONSTRAINT promotions_one_target CHECK (car_id IS NULL OR category IS NULL)
);

CREATE UNIQUE INDEX promotions_code_key ON promotions (lower(code)) WHERE code IS NOT NULL;
CREATE INDEX promotions_window_idx ON promotions (starts_at, ends_at) WHERE status = 'active';

ALTER TABLE bookings
    ADD COLUMN promotion_id bigint REFERENCES promotions(id),
    ADD COLUMN discount_amount bigint NOT NULL DEFAULT 0 CHECK (discount_amount >= 0);

CREATE INDEX bookings_promotion_idx ON bookings (promotion_id) WHERE promotion_id IS NOT NULL;

ALTER TABLE bookings DROP COLUMN total_amount;
ALTER TABLE bookings
    ADD COLUMN subtotal_amount bigint GENERATED ALWAYS AS ((upper(period) - lower(period)) * (daily_rate + driver_daily_fee)) STORED,
    ADD COLUMN total_amount bigint GENERATED ALWAYS AS ((upper(period) - lower(period)) * (daily_rate + driver_daily_fee) - discount_amount) STORED;
ALTER TABLE bookings
    ADD CONSTRAINT bookings_discount_within_subtotal CHECK (discount_amount <= (upper(period) - lower(period)) * (daily_rate + driver_daily_fee));
