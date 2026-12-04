ALTER TABLE cars
    ADD COLUMN with_driver_daily_rate bigint CHECK (with_driver_daily_rate >= 0);

UPDATE cars
SET with_driver_daily_rate = daily_rate + driver_daily_fee;
