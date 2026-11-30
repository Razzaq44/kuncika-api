DELETE FROM role_permissions WHERE role = 'superadmin';
ALTER TABLE role_permissions DROP CONSTRAINT role_permissions_role_check;
ALTER TABLE role_permissions ADD CONSTRAINT role_permissions_role_check
    CHECK (role IN ('admin', 'management'));
