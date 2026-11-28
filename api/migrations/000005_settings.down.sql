DROP TABLE IF EXISTS settings_audit;
DROP TABLE IF EXISTS settings;
ALTER TABLE users DROP CONSTRAINT users_role_check;
ALTER TABLE users ADD CONSTRAINT users_role_check
    CHECK (role IN ('customer', 'admin', 'management'));
