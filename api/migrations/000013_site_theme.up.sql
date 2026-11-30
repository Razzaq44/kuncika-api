CREATE TABLE site_theme (
    id boolean PRIMARY KEY DEFAULT true CHECK (id),
    base jsonb NOT NULL,
    tokens jsonb NOT NULL,
    updated_by bigint REFERENCES users(id) ON DELETE SET NULL,
    updated_at timestamptz NOT NULL DEFAULT now()
);
