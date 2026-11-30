package app_test

import "testing"

func TestTodayQueuesAndFleet(t *testing.T) {
	reset(t)
	_, admin := newUser(t, "admin@example.com", "admin")
	customerID, _ := newUser(t, "budi@example.com", "customer")
	pickupToday := newCar(t, "pickup-today", 350000, 0)
	pickupLate := newCar(t, "pickup-late", 350000, 0)
	returnToday := newCar(t, "return-today", 350000, 0)
	returnLate := newCar(t, "return-late", 350000, 0)
	later := newCar(t, "later", 350000, 0)
	repair := newCar(t, "repair", 350000, 0)
	newCar(t, "idle", 350000, 0)

	insertBooking(t, customerID, pickupToday, 0, 2, "confirmed")
	insertBooking(t, customerID, pickupLate, -1, 1, "confirmed")
	insertBooking(t, customerID, returnToday, -3, 0, "picked_up")
	insertBooking(t, customerID, returnLate, -5, -2, "picked_up")
	insertBooking(t, customerID, later, 3, 5, "confirmed")
	mustExec(t, `INSERT INTO maintenance_blocks (car_id, period) VALUES ($1, daterange($2::date, $3::date, '[)'))`, repair, day(-1), day(2))

	queues := call(t, "GET", "/admin/today/queues", admin, nil)
	expectStatus(t, queues, 200)
	eq(t, queues.str("data", "date"), day(0), "the day in Jakarta")
	eq(t, queues.num("data", "pickups_total"), 2, "pickups due, one of them late")
	eq(t, queues.num("data", "pickups", 0, "days_late"), 1, "late pickups come first")
	eq(t, queues.num("data", "pickups", 1, "days_late"), 0, "due today")
	eq(t, queues.num("data", "returns_total"), 2, "returns due")
	eq(t, queues.num("data", "returns_late"), 1, "only the overdue one counts as late")
	eq(t, queues.num("data", "returns", 0, "days_late"), 2, "overdue by two days")
	eq(t, queues.str("data", "returns", 0, "customer"), "Test budi@example.com", "who has the car")

	fleet := call(t, "GET", "/admin/today/fleet", admin, nil)
	expectStatus(t, fleet, 200)
	eq(t, fleet.num("data", "active"), 7, "active cars")
	eq(t, fleet.num("data", "out"), 2, "cars on the road")
	eq(t, fleet.num("data", "maintenance"), 1, "cars in the workshop")
	eq(t, fleet.num("data", "available"), 4, "the rest")
}

func TestTodayFollowsPermissions(t *testing.T) {
	reset(t)
	_, admin := newUser(t, "admin@example.com", "admin")
	_, management := newUser(t, "management@example.com", "management")
	_, customer := newUser(t, "budi@example.com", "customer")
	expectError(t, call(t, "GET", "/admin/today/queues", management, nil), 403, "forbidden")
	expectError(t, call(t, "GET", "/admin/today/fleet", management, nil), 403, "forbidden")
	expectError(t, call(t, "GET", "/admin/today/queues", customer, nil), 403, "forbidden")
	expectError(t, call(t, "GET", "/admin/today/fleet", "", nil), 401, "unauthorized")
	expectStatus(t, call(t, "GET", "/admin/today/queues", admin, nil), 200)
}
