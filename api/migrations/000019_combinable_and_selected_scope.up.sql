ALTER TABLE promotions ADD COLUMN combinable boolean NOT NULL DEFAULT false;

ALTER TABLE promotions DROP CONSTRAINT promotions_scope_check;
UPDATE promotions SET scope = 'selected' WHERE scope IN ('types', 'cars');
ALTER TABLE promotions ADD CONSTRAINT promotions_scope_check CHECK (scope IN ('all', 'selected'));

ALTER TABLE bookings ADD COLUMN voucher_id bigint REFERENCES promotions (id);
ALTER TABLE bookings ADD COLUMN voucher_discount bigint NOT NULL DEFAULT 0
    CHECK (voucher_discount >= 0 AND voucher_discount <= discount_amount);
CREATE INDEX bookings_voucher_idx ON bookings (voucher_id) WHERE voucher_id IS NOT NULL;
