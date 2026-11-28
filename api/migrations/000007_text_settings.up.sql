ALTER TABLE settings ALTER COLUMN value TYPE text USING value::text;
ALTER TABLE settings_audit ALTER COLUMN old_value TYPE text USING old_value::text;
ALTER TABLE settings_audit ALTER COLUMN new_value TYPE text USING new_value::text;
