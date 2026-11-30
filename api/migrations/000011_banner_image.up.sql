ALTER TABLE promotion_banners ADD COLUMN image_url text CHECK (image_url IS NULL OR image_url ~ '^https?://');
