ALTER TABLE promotions ADD COLUMN scope text NOT NULL DEFAULT 'all' CHECK (scope IN ('all', 'types', 'cars'));
ALTER TABLE promotions ADD COLUMN categories text[] NOT NULL DEFAULT '{}'
    CHECK (categories <@ ARRAY['city', 'sedan', 'suv', 'mpv', 'luxury']::text[]);

CREATE TABLE promotion_cars (
    promotion_id bigint NOT NULL REFERENCES promotions (id) ON DELETE CASCADE,
    car_id bigint NOT NULL REFERENCES cars (id) ON DELETE CASCADE,
    PRIMARY KEY (promotion_id, car_id)
);

CREATE INDEX promotion_cars_car_id_idx ON promotion_cars (car_id);

UPDATE promotions SET scope = 'types', categories = ARRAY[category] WHERE category IS NOT NULL;
UPDATE promotions SET scope = 'cars' WHERE car_id IS NOT NULL;
INSERT INTO promotion_cars (promotion_id, car_id) SELECT id, car_id FROM promotions WHERE car_id IS NOT NULL;

ALTER TABLE promotions DROP CONSTRAINT promotions_one_target;
ALTER TABLE promotions DROP COLUMN car_id;
ALTER TABLE promotions DROP COLUMN category;
