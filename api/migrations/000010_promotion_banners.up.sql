CREATE TABLE promotion_banners (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    promotion_id bigint NOT NULL UNIQUE REFERENCES promotions(id) ON DELETE CASCADE,
    title text NOT NULL CHECK (length(title) BETWEEN 1 AND 80),
    body text NOT NULL DEFAULT '' CHECK (length(body) <= 200),
    link text NOT NULL DEFAULT '' CHECK (link ~ '^(/([^/\s][^\s]*)?|https://[^\s]+)?$'),
    link_label text NOT NULL DEFAULT '' CHECK (length(link_label) <= 40),
    position integer NOT NULL DEFAULT 0 CHECK (position >= 0),
    status text NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'inactive')),
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

INSERT INTO promotion_banners (promotion_id, title, body, link, link_label)
SELECT p.id, title.value,
       COALESCE((SELECT value FROM settings WHERE key = 'storefront.banner_text'), ''),
       COALESCE((SELECT value FROM settings WHERE key = 'storefront.banner_link'), ''),
       COALESCE((SELECT value FROM settings WHERE key = 'storefront.banner_link_label'), '')
FROM settings title, (SELECT id FROM promotions WHERE status = 'active' ORDER BY id LIMIT 1) p
WHERE title.key = 'storefront.banner_title' AND title.value <> '';

DELETE FROM settings WHERE key IN ('storefront.banner_title', 'storefront.banner_text', 'storefront.banner_link', 'storefront.banner_link_label');
