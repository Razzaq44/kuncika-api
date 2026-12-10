package app_test

import (
	"context"
	"testing"

	"go-rent/api/internal/audit"
)

func TestAuditLogsAndRetention(t *testing.T) {
	reset(t)
	_, superToken := newSuperadmin(t)
	_, adminToken := newUser(t, "staff-audit@example.com", "admin")
	_, customerToken := newUser(t, "cust-audit@example.com", "customer")

	t.Run("records failed requests and protects log endpoints", func(t *testing.T) {
		expectStatus(t, call(t, "GET", "/cars/no-such-car", "", nil), 404)

		expectStatus(t, call(t, "GET", "/admin/api-logs", customerToken, nil), 403)
		expectStatus(t, call(t, "GET", "/admin/api-logs", adminToken, nil), 403)
		expectStatus(t, call(t, "GET", "/admin/activity-logs", adminToken, nil), 403)

		logs := call(t, "GET", "/admin/api-logs", superToken, nil)
		expectStatus(t, logs, 200)
		if logs.length("data") != 4 {
			t.Fatalf("expected 4 api_logs, got %d", logs.length("data"))
		}
		eq(t, logs.num("data", 0, "status"), int64(403), "latest logged status")
		eq(t, logs.num("data", 3, "status"), int64(404), "earlier logged status")
		eq(t, logs.str("data", 3, "error_code"), "not_found", "logged error code")
	})

	t.Run("records car price before and after plus UI clicks", func(t *testing.T) {
		createdCar := call(t, "POST", "/admin/cars", adminToken, map[string]any{
			"plate_number": "B 9001 AUD",
			"brand":        "Toyota",
			"model":        "Avanza",
			"year":         2023,
			"category":     "mpv",
			"transmission": "automatic",
			"seats":        7,
			"fuel_type":    "petrol",
			"daily_rate":   300000,
		})
		expectStatus(t, createdCar, 201)
		carID := createdCar.str("data", "id")
		expectStatus(t, call(t, "PATCH", "/admin/cars/"+carID, adminToken, map[string]any{
			"daily_rate": 350000,
		}), 200)

		expectStatus(t, call(t, "POST", "/admin/activity", adminToken, map[string]any{
			"action":      "navigate",
			"target_type": "page",
			"target_id":   "/cars",
			"path":        "/cars",
		}), 204)

		acts := call(t, "GET", "/admin/activity-logs", superToken, nil)
		expectStatus(t, acts, 200)
		if acts.length("data") < 2 {
			t.Fatalf("expected at least 2 activity logs, got %d", acts.length("data"))
		}
		eq(t, acts.str("data", 0, "action"), "ui.navigate", "ui action")
		eq(t, acts.str("data", 1, "action"), "cars.update", "mutation action")
		eq(t, acts.num("data", 1, "before_data", "daily_rate"), int64(300000), "before daily_rate")
		eq(t, acts.num("data", 1, "after_data", "daily_rate"), int64(350000), "after daily_rate")
	})

	t.Run("purges api_logs older than 3 days", func(t *testing.T) {
		mustExec(t, `INSERT INTO api_logs (request_id, method, path, status, created_at)
			VALUES ('old-req-1', 'GET', '/old', 500, now() - interval '4 days')`)
		deletedAPI, _, err := audit.NewService(testPool).PurgeExpired(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		if deletedAPI < 1 {
			t.Fatalf("expected old api_log to be purged, deleted=%d", deletedAPI)
		}
	})
}
