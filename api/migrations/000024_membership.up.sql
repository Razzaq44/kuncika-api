CREATE TABLE memberships (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    public_id uuid NOT NULL DEFAULT gen_random_uuid() UNIQUE,
    user_id bigint NOT NULL UNIQUE REFERENCES users (id) ON DELETE CASCADE,
    status text NOT NULL DEFAULT 'draft' CHECK (status IN ('draft', 'submitted', 'survey', 'verification', 'active', 'rejected', 'revoked')),
    nik text,
    kk_number text,
    ktp_address text,
    domicile_address text,
    phone text,
    ktp_path text,
    kk_path text,
    sim_path text,
    selfie_path text,
    residence_path text,
    job_path text,
    reason text,
    submitted_at timestamptz,
    decided_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX memberships_status_idx ON memberships (status, submitted_at);

CREATE TABLE membership_events (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    membership_id bigint NOT NULL REFERENCES memberships (id) ON DELETE CASCADE,
    status text NOT NULL,
    note text,
    actor_id bigint REFERENCES users (id) ON DELETE SET NULL,
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX membership_events_membership_idx ON membership_events (membership_id, id);

ALTER TABLE handovers
    ADD COLUMN deposit_amount bigint CHECK (deposit_amount >= 0),
    ADD COLUMN deposit_note text;

INSERT INTO role_permissions (role, permission) VALUES
    ('admin', 'member.read'), ('admin', 'member.review'),
    ('superadmin', 'member.read'), ('superadmin', 'member.review')
ON CONFLICT DO NOTHING;
