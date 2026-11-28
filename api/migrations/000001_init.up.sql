CREATE EXTENSION IF NOT EXISTS btree_gist;

CREATE TABLE users (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    email text NOT NULL,
    password_hash text NOT NULL,
    full_name text NOT NULL,
    phone text,
    role text NOT NULL DEFAULT 'customer' CHECK (role IN ('customer', 'admin', 'management')),
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE UNIQUE INDEX users_email_key ON users (lower(email));

CREATE TABLE refresh_tokens (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    user_id bigint NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    token_hash text NOT NULL UNIQUE,
    expires_at timestamptz NOT NULL,
    revoked_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX refresh_tokens_user_id_idx ON refresh_tokens (user_id);

CREATE TABLE cars (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    slug text NOT NULL UNIQUE,
    plate_number text NOT NULL UNIQUE,
    brand text NOT NULL,
    model text NOT NULL,
    year smallint NOT NULL CHECK (year BETWEEN 1990 AND 2100),
    category text NOT NULL CHECK (category IN ('city', 'sedan', 'suv', 'mpv', 'luxury')),
    transmission text NOT NULL CHECK (transmission IN ('manual', 'automatic')),
    seats smallint NOT NULL CHECK (seats > 0),
    fuel_type text NOT NULL CHECK (fuel_type IN ('petrol', 'diesel', 'electric', 'hybrid')),
    daily_rate bigint NOT NULL CHECK (daily_rate >= 0),
    driver_daily_fee bigint NOT NULL DEFAULT 0 CHECK (driver_daily_fee >= 0),
    description text,
    status text NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'inactive')),
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX cars_status_category_idx ON cars (status, category);

CREATE TABLE car_photos (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    car_id bigint NOT NULL REFERENCES cars (id) ON DELETE CASCADE,
    url text NOT NULL,
    position smallint NOT NULL DEFAULT 0
);

CREATE INDEX car_photos_car_id_idx ON car_photos (car_id);

CREATE TABLE drivers (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    full_name text NOT NULL,
    phone text NOT NULL,
    license_number text NOT NULL UNIQUE,
    status text NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'inactive')),
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE maintenance_blocks (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    car_id bigint NOT NULL REFERENCES cars (id) ON DELETE CASCADE,
    period daterange NOT NULL,
    reason text,
    created_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT maintenance_blocks_period_valid
        CHECK (NOT isempty(period) AND NOT lower_inf(period) AND NOT upper_inf(period)),
    CONSTRAINT maintenance_blocks_no_overlap
        EXCLUDE USING gist (car_id WITH =, period WITH &&)
);

CREATE TABLE driver_blocks (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    driver_id bigint NOT NULL REFERENCES drivers (id) ON DELETE CASCADE,
    period daterange NOT NULL,
    reason text,
    created_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT driver_blocks_period_valid
        CHECK (NOT isempty(period) AND NOT lower_inf(period) AND NOT upper_inf(period)),
    CONSTRAINT driver_blocks_no_overlap
        EXCLUDE USING gist (driver_id WITH =, period WITH &&)
);

CREATE TABLE bookings (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    code text NOT NULL UNIQUE,
    user_id bigint NOT NULL REFERENCES users (id),
    car_id bigint NOT NULL REFERENCES cars (id),
    driver_id bigint REFERENCES drivers (id),
    rental_type text NOT NULL CHECK (rental_type IN ('self_drive', 'with_driver')),
    period daterange NOT NULL,
    status text NOT NULL DEFAULT 'held'
        CHECK (status IN ('held', 'confirmed', 'picked_up', 'returned', 'completed', 'cancelled', 'expired')),
    daily_rate bigint NOT NULL CHECK (daily_rate >= 0),
    driver_daily_fee bigint NOT NULL DEFAULT 0 CHECK (driver_daily_fee >= 0),
    days integer GENERATED ALWAYS AS (upper(period) - lower(period)) STORED,
    total_amount bigint GENERATED ALWAYS AS ((upper(period) - lower(period)) * (daily_rate + driver_daily_fee)) STORED,
    hold_expires_at timestamptz,
    late_fee bigint NOT NULL DEFAULT 0 CHECK (late_fee >= 0),
    cancelled_at timestamptz,
    cancelled_by bigint REFERENCES users (id) ON DELETE SET NULL,
    cancel_reason text,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT bookings_period_valid
        CHECK (NOT isempty(period) AND NOT lower_inf(period) AND NOT upper_inf(period)),
    CONSTRAINT bookings_driver_consistent
        CHECK (
            (rental_type = 'self_drive' AND driver_id IS NULL AND driver_daily_fee = 0)
            OR (rental_type = 'with_driver' AND driver_id IS NOT NULL)
        ),
    CONSTRAINT bookings_hold_has_expiry
        CHECK (status <> 'held' OR hold_expires_at IS NOT NULL),
    CONSTRAINT bookings_car_no_overlap
        EXCLUDE USING gist (car_id WITH =, period WITH &&)
        WHERE (status IN ('held', 'confirmed', 'picked_up')),
    CONSTRAINT bookings_driver_no_overlap
        EXCLUDE USING gist (driver_id WITH =, period WITH &&)
        WHERE (driver_id IS NOT NULL AND status IN ('held', 'confirmed', 'picked_up'))
);

CREATE INDEX bookings_user_id_created_at_idx ON bookings (user_id, created_at DESC);
CREATE INDEX bookings_created_at_idx ON bookings (created_at);
CREATE INDEX bookings_held_expiry_idx ON bookings (hold_expires_at) WHERE status = 'held';

CREATE TABLE booking_events (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    booking_id bigint NOT NULL REFERENCES bookings (id) ON DELETE CASCADE,
    from_status text,
    to_status text NOT NULL,
    actor_id bigint REFERENCES users (id) ON DELETE SET NULL,
    note text,
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX booking_events_booking_id_idx ON booking_events (booking_id);

CREATE TABLE handovers (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    booking_id bigint NOT NULL REFERENCES bookings (id) ON DELETE CASCADE,
    kind text NOT NULL CHECK (kind IN ('pickup', 'return')),
    odometer_km integer NOT NULL CHECK (odometer_km >= 0),
    fuel_level smallint NOT NULL CHECK (fuel_level BETWEEN 0 AND 100),
    notes text,
    handled_by bigint REFERENCES users (id) ON DELETE SET NULL,
    handled_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (booking_id, kind)
);

CREATE TABLE payments (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    booking_id bigint NOT NULL REFERENCES bookings (id),
    order_id text NOT NULL UNIQUE,
    snap_token text,
    redirect_url text,
    gross_amount bigint NOT NULL CHECK (gross_amount > 0),
    status text NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'paid', 'failed', 'expired', 'refunded')),
    payment_type text,
    refund_amount bigint NOT NULL DEFAULT 0,
    expires_at timestamptz,
    paid_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT payments_refund_within_amount CHECK (refund_amount BETWEEN 0 AND gross_amount)
);

CREATE INDEX payments_booking_id_idx ON payments (booking_id);

CREATE TABLE payment_notifications (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    order_id text NOT NULL,
    transaction_status text NOT NULL,
    status_code text NOT NULL,
    payload jsonb NOT NULL,
    received_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (order_id, transaction_status, status_code)
);

CREATE FUNCTION set_updated_at() RETURNS trigger AS $$
BEGIN
    NEW.updated_at = now();
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

CREATE TRIGGER users_set_updated_at BEFORE UPDATE ON users
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();
CREATE TRIGGER cars_set_updated_at BEFORE UPDATE ON cars
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();
CREATE TRIGGER drivers_set_updated_at BEFORE UPDATE ON drivers
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();
CREATE TRIGGER bookings_set_updated_at BEFORE UPDATE ON bookings
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();
CREATE TRIGGER payments_set_updated_at BEFORE UPDATE ON payments
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();
