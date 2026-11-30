package platform

import "slices"

var rolePermissions = map[string][]string{
	"customer": {
		"booking.create",
		"booking.read_own",
		"booking.cancel_own",
		"payment.create_own",
	},
	"admin": {
		"car.read",
		"car.write",
		"driver.read",
		"driver.write",
		"booking.read",
		"booking.pickup",
		"booking.return",
		"booking.complete",
		"booking.cancel",
		"refund.override",
		"booking.reassign_driver",
		"maintenance.write",
		"driver_block.write",
	},
	"management": {
		"report.revenue.read",
		"report.fleet.read",
	},
	"superadmin": {
		"settings.manage",
		"promotion.manage",
		"commission.read",
		"commission.bill",
	},
}

func PermissionsFor(role string) []string {
	return slices.Clone(rolePermissions[role])
}

func HasPermission(role, permission string) bool {
	return slices.Contains(rolePermissions[role], permission)
}
