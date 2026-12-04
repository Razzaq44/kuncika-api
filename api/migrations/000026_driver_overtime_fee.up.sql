ALTER TABLE bookings
    ADD COLUMN driver_overtime_fee bigint NOT NULL DEFAULT 0 CHECK (driver_overtime_fee >= 0);
