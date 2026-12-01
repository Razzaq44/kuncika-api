DROP INDEX bookings_voucher_idx;
ALTER TABLE bookings DROP COLUMN voucher_discount;
ALTER TABLE bookings DROP COLUMN voucher_id;

ALTER TABLE promotions DROP CONSTRAINT promotions_scope_check;
UPDATE promotions SET scope = 'cars' WHERE scope = 'selected' AND EXISTS (SELECT 1 FROM promotion_cars pc WHERE pc.promotion_id = promotions.id);
UPDATE promotions SET scope = 'types' WHERE scope = 'selected';
ALTER TABLE promotions ADD CONSTRAINT promotions_scope_check CHECK (scope IN ('all', 'types', 'cars'));

ALTER TABLE promotions DROP COLUMN combinable;
