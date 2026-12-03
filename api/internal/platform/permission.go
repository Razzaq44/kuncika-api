package platform

import (
	"slices"
	"sync"
)

type PermissionInfo struct {
	Key   string `json:"key"`
	Label string `json:"label"`
	Group string `json:"group"`
}

var StaffPermissions = []PermissionInfo{
	{"booking.read", "See bookings", "Bookings"},
	{"booking.pickup", "Record a pickup", "Bookings"},
	{"booking.return", "Record a return", "Bookings"},
	{"booking.complete", "Complete a booking", "Bookings"},
	{"booking.cancel", "Cancel a booking", "Bookings"},
	{"booking.reassign_driver", "Change the driver of a booking", "Bookings"},
	{"refund.override", "Set a refund amount by hand", "Bookings"},
	{"car.read", "See cars", "Fleet"},
	{"car.write", "Add and edit cars and photos", "Fleet"},
	{"maintenance.write", "Block a car for maintenance", "Fleet"},
	{"driver.read", "See drivers", "Fleet"},
	{"driver.write", "Add and edit drivers", "Fleet"},
	{"driver_block.write", "Block a driver", "Fleet"},
	{"promotion.manage", "Manage promotions and banners", "Marketing"},
	{"voucher.manage", "Manage vouchers", "Marketing"},
	{"report.revenue.read", "See the revenue report", "Reports"},
	{"report.fleet.read", "See the fleet report", "Reports"},
	{"member.read", "See member applications", "Members"},
	{"member.review", "Decide member applications", "Members"},
	{"commission.read", "See commission", "Money"},
	{"commission.bill", "Issue commission statements", "Money"},
	{"settings.manage", "Change the business settings", "Settings"},
	{"appearance.manage", "Change the colors of the site", "Settings"},
	{"permission.manage", "Change what each role may do", "Settings"},
}

const LockedPermission = "permission.manage"

var EditableRoles = []string{"admin", "management", "superadmin"}

var (
	permissionMu    sync.RWMutex
	rolePermissions = map[string][]string{
		"customer": {
			"booking.create",
			"booking.read_own",
			"booking.cancel_own",
			"payment.create_own",
			"member.apply",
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
			"member.read",
			"member.review",
		},
		"management": {
			"report.revenue.read",
			"report.fleet.read",
		},
		"superadmin": StaffPermissionKeys(),
	}
)

func StaffPermissionKeys() []string {
	keys := make([]string, len(StaffPermissions))
	for index, info := range StaffPermissions {
		keys[index] = info.Key
	}
	return keys
}

func SetRolePermissions(role string, permissions []string) {
	permissionMu.Lock()
	defer permissionMu.Unlock()
	rolePermissions[role] = withOwnerKey(role, slices.Clone(permissions))
}

func PermissionsFor(role string) []string {
	permissionMu.RLock()
	defer permissionMu.RUnlock()
	return withOwnerKey(role, slices.Clone(rolePermissions[role]))
}

func HasPermission(role, permission string) bool {
	permissionMu.RLock()
	defer permissionMu.RUnlock()
	return slices.Contains(withOwnerKey(role, rolePermissions[role]), permission)
}

func withOwnerKey(role string, permissions []string) []string {
	if role == "superadmin" && !slices.Contains(permissions, LockedPermission) {
		return append(permissions, LockedPermission)
	}
	return permissions
}
