package app_test

import (
	"slices"
	"testing"
)

var adminDefaults = []string{"car.read", "car.write", "driver.read", "driver.write", "booking.read", "booking.pickup", "booking.return", "booking.complete", "booking.cancel", "refund.override", "booking.reassign_driver", "maintenance.write", "driver_block.write"}

const permissionsPath = "/admin/permissions"

func restoreRoles(t *testing.T, token string) {
	t.Helper()
	t.Cleanup(func() {
		call(t, "PUT", permissionsPath+"/admin", token, map[string]any{"permissions": adminDefaults})
		call(t, "PUT", permissionsPath+"/management", token, map[string]any{"permissions": []string{"report.revenue.read", "report.fleet.read"}})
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
	eq(t, len(r.get("data", "permissions").([]any)), 21, "every staff permission is listed")
	eq(t, r.str("data", "roles", 0, "role"), "admin", "admin first")
	eq(t, len(stringsAt(t, r, "data", "roles", 0, "permissions")), len(adminDefaults), "admin defaults")
	eq(t, r.str("data", "roles", 1, "role"), "management", "management second")
	eq(t, r.str("data", "roles", 2, "role"), "superadmin", "superadmin last")
	if r.get("data", "roles", 2, "locked") != true {
		t.Fatal("the superadmin row is locked")
	}
	eq(t, len(stringsAt(t, r, "data", "roles", 2, "permissions")), 21, "the superadmin has every permission")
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
	t.Run("only admin and management can be edited", func(t *testing.T) {
		expectError(t, call(t, "PUT", permissionsPath+"/superadmin", token, map[string]any{"permissions": []string{}}), 404, "not_found")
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
