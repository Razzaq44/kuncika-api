ALTER TABLE drivers
    ADD COLUMN daily_wage bigint CHECK (daily_wage >= 0);
