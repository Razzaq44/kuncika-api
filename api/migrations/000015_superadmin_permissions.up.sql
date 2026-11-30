ALTER TABLE role_permissions DROP CONSTRAINT role_permissions_role_check;
ALTER TABLE role_permissions ADD CONSTRAINT role_permissions_role_check
    CHECK (role IN ('admin', 'management', 'superadmin'));

INSERT INTO role_permissions (role, permission) VALUES
    ('superadmin', 'booking.read'), ('superadmin', 'booking.pickup'), ('superadmin', 'booking.return'),
    ('superadmin', 'booking.complete'), ('superadmin', 'booking.cancel'), ('superadmin', 'booking.reassign_driver'),
    ('superadmin', 'refund.override'), ('superadmin', 'car.read'), ('superadmin', 'car.write'),
    ('superadmin', 'maintenance.write'), ('superadmin', 'driver.read'), ('superadmin', 'driver.write'),
    ('superadmin', 'driver_block.write'), ('superadmin', 'promotion.manage'), ('superadmin', 'report.revenue.read'),
    ('superadmin', 'report.fleet.read'), ('superadmin', 'commission.read'), ('superadmin', 'commission.bill'),
    ('superadmin', 'settings.manage'), ('superadmin', 'appearance.manage'), ('superadmin', 'permission.manage');
