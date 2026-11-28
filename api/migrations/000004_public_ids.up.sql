ALTER TABLE users ADD COLUMN public_id uuid NOT NULL DEFAULT gen_random_uuid();
ALTER TABLE cars ADD COLUMN public_id uuid NOT NULL DEFAULT gen_random_uuid();
ALTER TABLE car_photos ADD COLUMN public_id uuid NOT NULL DEFAULT gen_random_uuid();
ALTER TABLE drivers ADD COLUMN public_id uuid NOT NULL DEFAULT gen_random_uuid();
ALTER TABLE maintenance_blocks ADD COLUMN public_id uuid NOT NULL DEFAULT gen_random_uuid();
ALTER TABLE driver_blocks ADD COLUMN public_id uuid NOT NULL DEFAULT gen_random_uuid();
ALTER TABLE bookings ADD COLUMN public_id uuid NOT NULL DEFAULT gen_random_uuid();
ALTER TABLE payments ADD COLUMN public_id uuid NOT NULL DEFAULT gen_random_uuid();

CREATE UNIQUE INDEX users_public_id_key ON users (public_id);
CREATE UNIQUE INDEX cars_public_id_key ON cars (public_id);
CREATE UNIQUE INDEX car_photos_public_id_key ON car_photos (public_id);
CREATE UNIQUE INDEX drivers_public_id_key ON drivers (public_id);
CREATE UNIQUE INDEX maintenance_blocks_public_id_key ON maintenance_blocks (public_id);
CREATE UNIQUE INDEX driver_blocks_public_id_key ON driver_blocks (public_id);
CREATE UNIQUE INDEX bookings_public_id_key ON bookings (public_id);
CREATE UNIQUE INDEX payments_public_id_key ON payments (public_id);
