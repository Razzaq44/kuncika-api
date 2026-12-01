DELETE FROM role_permissions WHERE permission = 'voucher.manage';
ALTER TABLE promotions DROP COLUMN flash_sale;
