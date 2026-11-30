CREATE TABLE role_permissions (
    role text NOT NULL CHECK (role IN ('admin', 'management')),
    permission text NOT NULL,
    PRIMARY KEY (role, permission)
);

INSERT INTO role_permissions (role, permission) VALUES
    ('admin', 'car.read'), ('admin', 'car.write'), ('admin', 'driver.read'), ('admin', 'driver.write'),
    ('admin', 'booking.read'), ('admin', 'booking.pickup'), ('admin', 'booking.return'), ('admin', 'booking.complete'),
    ('admin', 'booking.cancel'), ('admin', 'refund.override'), ('admin', 'booking.reassign_driver'),
    ('admin', 'maintenance.write'), ('admin', 'driver_block.write'),
    ('management', 'report.revenue.read'), ('management', 'report.fleet.read');
