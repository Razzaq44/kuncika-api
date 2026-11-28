ALTER TABLE users DROP CONSTRAINT users_role_check;
ALTER TABLE users ADD CONSTRAINT users_role_check
    CHECK (role IN ('customer', 'admin', 'management', 'superadmin'));

CREATE TABLE settings (
    key text PRIMARY KEY,
    value integer NOT NULL,
    updated_by bigint REFERENCES users (id),
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE settings_audit (
    id bigserial PRIMARY KEY,
    key text NOT NULL,
    old_value integer NOT NULL,
    new_value integer NOT NULL,
    changed_by bigint NOT NULL REFERENCES users (id),
    changed_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX settings_audit_changed_at_idx ON settings_audit (changed_at DESC);
