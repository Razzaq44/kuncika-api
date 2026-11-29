ALTER TABLE bookings DROP CONSTRAINT bookings_discount_within_subtotal;
ALTER TABLE bookings DROP COLUMN total_amount, DROP COLUMN subtotal_amount;
ALTER TABLE bookings
    ADD COLUMN total_amount bigint GENERATED ALWAYS AS ((upper(period) - lower(period)) * (daily_rate + driver_daily_fee)) STORED;
DROP INDEX bookings_promotion_idx;
ALTER TABLE bookings DROP COLUMN discount_amount, DROP COLUMN promotion_id;
DROP TABLE promotions;
