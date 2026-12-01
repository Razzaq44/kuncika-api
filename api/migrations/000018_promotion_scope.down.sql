ALTER TABLE promotions ADD COLUMN car_id bigint REFERENCES cars (id) ON DELETE CASCADE;
ALTER TABLE promotions ADD COLUMN category text CHECK (category IS NULL OR category IN ('city', 'sedan', 'suv', 'mpv', 'luxury'));

UPDATE promotions SET category = categories[1] WHERE scope = 'types' AND cardinality(categories) >= 1;
UPDATE promotions p SET car_id = (SELECT pc.car_id FROM promotion_cars pc WHERE pc.promotion_id = p.id ORDER BY pc.car_id LIMIT 1) WHERE p.scope = 'cars';

ALTER TABLE promotions ADD CONSTRAINT promotions_one_target CHECK (car_id IS NULL OR category IS NULL);
DROP TABLE promotion_cars;
ALTER TABLE promotions DROP COLUMN categories;
ALTER TABLE promotions DROP COLUMN scope;
