ALTER TABLE drivers
    ADD COLUMN ktp_number text,
    ADD COLUMN email text,
    ADD COLUMN phone2 text,
    ADD COLUMN address text,
    ADD COLUMN birth_date date,
    ADD COLUMN license_class text,
    ADD COLUMN license_expires_on date,
    ADD COLUMN emergency_name text,
    ADD COLUMN emergency_phone text,
    ADD COLUMN notes text,
    ADD COLUMN license_photo_path text,
    ADD COLUMN ktp_photo_path text;

ALTER TABLE drivers
    ADD COLUMN complete boolean GENERATED ALWAYS AS (
        ktp_number IS NOT NULL AND license_class IS NOT NULL AND license_expires_on IS NOT NULL
        AND license_photo_path IS NOT NULL AND ktp_photo_path IS NOT NULL
    ) STORED;

CREATE UNIQUE INDEX drivers_ktp_number_key ON drivers (ktp_number) WHERE ktp_number IS NOT NULL;
