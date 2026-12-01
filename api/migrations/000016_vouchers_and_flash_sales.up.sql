ALTER TABLE promotions ADD COLUMN flash_sale boolean NOT NULL DEFAULT false;

INSERT INTO role_permissions (role, permission)
SELECT role, 'voucher.manage' FROM role_permissions WHERE permission = 'promotion.manage'
ON CONFLICT DO NOTHING;
