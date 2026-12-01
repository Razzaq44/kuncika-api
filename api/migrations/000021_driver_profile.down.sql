DROP INDEX drivers_ktp_number_key;

ALTER TABLE drivers
    DROP COLUMN complete,
    DROP COLUMN ktp_photo_path,
    DROP COLUMN license_photo_path,
    DROP COLUMN notes,
    DROP COLUMN emergency_phone,
    DROP COLUMN emergency_name,
    DROP COLUMN license_expires_on,
    DROP COLUMN license_class,
    DROP COLUMN birth_date,
    DROP COLUMN address,
    DROP COLUMN phone2,
    DROP COLUMN email,
    DROP COLUMN ktp_number;
