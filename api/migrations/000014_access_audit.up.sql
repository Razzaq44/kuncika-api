CREATE TABLE access_audit (
    id bigserial PRIMARY KEY,
    kind text NOT NULL CHECK (kind IN ('permissions', 'theme')),
    target text NOT NULL,
    detail jsonb NOT NULL,
    changed_by bigint REFERENCES users (id) ON DELETE SET NULL,
    changed_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX access_audit_changed_at_idx ON access_audit (changed_at DESC);
