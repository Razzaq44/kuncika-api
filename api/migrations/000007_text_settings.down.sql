DELETE FROM settings WHERE value !~ '^-?[0-9]+$';
DELETE FROM settings_audit WHERE old_value !~ '^-?[0-9]+$' OR new_value !~ '^-?[0-9]+$';
ALTER TABLE settings ALTER COLUMN value TYPE integer USING value::integer;
ALTER TABLE settings_audit ALTER COLUMN old_value TYPE integer USING old_value::integer;
ALTER TABLE settings_audit ALTER COLUMN new_value TYPE integer USING new_value::integer;
