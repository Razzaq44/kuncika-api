package app_test

import (
	"slices"
	"testing"
)

var adminDefaults = []string{"car.read", "car.write", "driver.read", "driver.write", "booking.read", "booking.pickup", "booking.return", "booking.complete", "booking.cancel", "refund.override", "booking.reassign_driver", "maintenance.write", "driver_block.write", "member.read", "member.review"}

const permissionsPath = "/admin/permissions"

var allStaff = []string{"booking.read", "booking.pickup", "booking.return", "booking.complete", "booking.cancel", "booking.reassign_driver", "refund.override", "car.read", "car.write", "maintenance.write", "driver.read", "driver.write", "driver_block.write", "member.read", "member.review", "promotion.manage", "voucher.manage", "report.revenue.read", "report.fleet.read", "commission.read", "commission.bill", "settings.manage", "appearance.manage"}

func restoreRoles(t *testing.T, token string) {
	t.Helper()
	t.Cleanup(func() {
		call(t, "PUT", permissionsPath+"/admin", token, map[string]any{"permissions": adminDefaults})
		call(t, "PUT", permissionsPath+"/management", token, map[string]any{"permissions": []string{"report.revenue.read", "report.fleet.read"}})
		call(t, "PUT", permissionsPath+"/superadmin", token, map[string]any{"permissions": allStaff})
	})
}

func stringsAt(t *testing.T, r response, path ...any) []string {
	t.Helper()
	raw, _ := r.get(path...).([]any)
	out := make([]string, len(raw))
	for index, value := range raw {
		out[index], _ = value.(string)
	}
	return out
}

func TestSuperadminMayUseEveryStaffArea(t *testing.T) {
	resetDefaults(t)
	_, token := newSuperadmin(t)
	for _, path := range []string{"/admin/bookings", "/admin/promotions", "/settings", "/admin/cars", "/admin/drivers", permissionsPath} {
		expectStatus(t, call(t, "GET", path, token, nil), 200)
	}
	me := call(t, "GET", "/me", token, nil)
	if !slices.Contains(stringsAt(t, me, "data", "permissions"), "booking.read") || !slices.Contains(stringsAt(t, me, "data", "permissions"), "permission.manage") {
		t.Fatal("the superadmin's permissions include the booking and permission ones")
	}
}

func TestOnlyTheSuperadminSeesAndChangesPermissions(t *testing.T) {
	resetDefaults(t)
	_, admin := newUser(t, "admin@example.com", "admin")
	_, management := newUser(t, "management@example.com", "management")
	_, customer := newUser(t, "budi@example.com", "customer")
	for name, token := range map[string]string{"admin": admin, "management": management, "customer": customer} {
		t.Run(name, func(t *testing.T) {
			expectError(t, call(t, "GET", permissionsPath, token, nil), 403, "forbidden")
			expectError(t, call(t, "PUT", permissionsPath+"/admin", token, map[string]any{"permissions": []string{}}), 403, "forbidden")
		})
	}
	expectError(t, call(t, "GET", permissionsPath, "", nil), 401, "unauthorized")
}

func TestPermissionMatrix(t *testing.T) {
	resetDefaults(t)
	_, token := newSuperadmin(t)
	r := call(t, "GET", permissionsPath, token, nil)
	expectStatus(t, r, 200)
	eq(t, len(r.get("data", "permissions").([]any)), 24, "every staff permission is listed")
	eq(t, r.str("data", "roles", 0, "role"), "admin", "admin first")
	eq(t, len(stringsAt(t, r, "data", "roles", 0, "permissions")), len(adminDefaults), "admin defaults")
	eq(t, r.str("data", "roles", 1, "role"), "management", "management second")
	eq(t, r.str("data", "roles", 2, "role"), "superadmin", "superadmin last")
	eq(t, len(stringsAt(t, r, "data", "roles", 2, "permissions")), 24, "the superadmin starts with every permission")
}

func TestChangingWhatARoleMayDo(t *testing.T) {
	resetDefaults(t)
	_, token := newSuperadmin(t)
	_, admin := newUser(t, "admin@example.com", "admin")
	restoreRoles(t, token)

	expectStatus(t, call(t, "GET", "/admin/bookings", admin, nil), 200)
	expectError(t, call(t, "GET", "/admin/promotions", admin, nil), 403, "forbidden")

	changed := append(slices.DeleteFunc(slices.Clone(adminDefaults), func(key string) bool { return key == "booking.read" }), "promotion.manage")
	r := call(t, "PUT", permissionsPath+"/admin", token, map[string]any{"permissions": changed})
	expectStatus(t, r, 200)
	eq(t, r.str("data", "role"), "admin", "role")

	expectError(t, call(t, "GET", "/admin/bookings", admin, nil), 403, "forbidden")
	expectStatus(t, call(t, "GET", "/admin/promotions", admin, nil), 200)
	me := call(t, "GET", "/me", admin, nil)
	if !slices.Contains(stringsAt(t, me, "data", "permissions"), "promotion.manage") || slices.Contains(stringsAt(t, me, "data", "permissions"), "booking.read") {
		t.Fatal("the admin's own permissions follow the change at once")
	}
	eq(t, scalar[int](t, "SELECT count(*) FROM role_permissions WHERE role = 'admin'"), len(changed), "stored")
}

func TestPermissionChangesAreChecked(t *testing.T) {
	resetDefaults(t)
	_, token := newSuperadmin(t)
	restoreRoles(t, token)
	t.Run("an unknown permission", func(t *testing.T) {
		expectError(t, call(t, "PUT", permissionsPath+"/admin", token, map[string]any{"permissions": []string{"car.fly"}}), 400, "invalid_request")
	})
	t.Run("the permission to change permissions is never handed out", func(t *testing.T) {
		expectError(t, call(t, "PUT", permissionsPath+"/admin", token, map[string]any{"permissions": []string{"permission.manage"}}), 400, "invalid_request")
	})
	t.Run("only staff roles can be edited", func(t *testing.T) {
		expectError(t, call(t, "PUT", permissionsPath+"/customer", token, map[string]any{"permissions": []string{}}), 404, "not_found")
	})
	t.Run("the list is required and a role may end up with none", func(t *testing.T) {
		expectError(t, call(t, "PUT", permissionsPath+"/management", token, map[string]any{}), 400, "invalid_request")
		expectStatus(t, call(t, "PUT", permissionsPath+"/management", token, map[string]any{"permissions": []string{}}), 200)
	})
	t.Run("duplicates are stored once", func(t *testing.T) {
		expectStatus(t, call(t, "PUT", permissionsPath+"/management", token, map[string]any{"permissions": []string{"report.fleet.read", "report.fleet.read"}}), 200)
		eq(t, scalar[int](t, "SELECT count(*) FROM role_permissions WHERE role = 'management'"), 1, "once")
	})
}

func TestChangesToPermissionsAndColorsAreLogged(t *testing.T) {
	resetDefaults(t)
	_, token := newSuperadmin(t)
	restoreRoles(t, token)
	expectStatus(t, call(t, "PUT", permissionsPath+"/admin", token, map[string]any{"permissions": []string{"car.read", "promotion.manage"}}), 200)
	expectStatus(t, call(t, "PUT", themePath, token, themeBody()), 200)
	expectStatus(t, call(t, "DELETE", themePath, token, nil), 204)

	r := call(t, "GET", "/admin/access-log", token, nil)
	expectStatus(t, r, 200)
	eq(t, r.str("data", 0, "kind"), "theme", "newest first")
	eq(t, r.str("data", 0, "detail", "action"), "reset", "the reset")
	eq(t, r.str("data", 1, "detail", "action"), "saved", "the save")
	eq(t, r.str("data", 2, "kind"), "permissions", "the permission change")
	eq(t, r.str("data", 2, "target"), "admin", "the role")
	if !slices.Contains(stringsAt(t, r, "data", 2, "detail", "added"), "promotion.manage") || !slices.Contains(stringsAt(t, r, "data", 2, "detail", "removed"), "car.write") {
		t.Fatal("the entry lists what was added and what was removed")
	}
	eq(t, r.str("data", 2, "changed_by"), "Test owner@example.com", "who")

	_, admin := newUser(t, "admin2@example.com", "admin")
	expectError(t, call(t, "GET", "/admin/access-log", admin, nil), 403, "forbidden")
}

func TestTheSuperadminCanSwitchFeaturesOffButNeverLoseThePermissionPage(t *testing.T) {
	resetDefaults(t)
	_, token := newSuperadmin(t)
	restoreRoles(t, token)
	expectStatus(t, call(t, "PUT", permissionsPath+"/superadmin", token, map[string]any{"permissions": []string{"booking.read"}}), 200)

	expectStatus(t, call(t, "GET", "/admin/bookings", token, nil), 200)
	expectError(t, call(t, "GET", "/admin/promotions", token, nil), 403, "forbidden")
	me := call(t, "GET", "/me", token, nil)
	got := stringsAt(t, me, "data", "permissions")
	if !slices.Contains(got, "permission.manage") || slices.Contains(got, "promotion.manage") {
		t.Fatalf("the superadmin keeps the permission page and loses the switched-off feature: %v", got)
	}

	expectStatus(t, call(t, "PUT", permissionsPath+"/superadmin", token, map[string]any{"permissions": allStaff}), 200)
	expectStatus(t, call(t, "GET", "/admin/promotions", token, nil), 200)
	eq(t, len(stringsAt(t, call(t, "GET", permissionsPath, token, nil), "data", "roles", 2, "permissions")), 24, "all back, with the permission page")
	expectError(t, call(t, "PUT", permissionsPath+"/superadmin", token, map[string]any{"permissions": []string{"permission.manage", "car.fly"}}), 400, "invalid_request")
}
