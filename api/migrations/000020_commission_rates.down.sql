ALTER TABLE commission_entries
    DROP COLUMN mdr_amount,
    DROP COLUMN mdr_bps;

DROP TABLE commission_rates;
