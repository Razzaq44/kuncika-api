package app_test

import (
	"fmt"
	"regexp"
	"testing"
	"time"
)

func eventCount(t *testing.T, bookingID int64, from, to string) int {
	t.Helper()
	return scalar[int](t,
		`SELECT count(*) FROM booking_events
		 WHERE booking_id = $1 AND from_status IS NOT DISTINCT FROM NULLIF($2, '') AND to_status = $3`,
		bookingID, from, to)
}

func TestCreateBookingSuccess(t *testing.T) {
	resetDefaults(t)
	userID, token := newUser(t, "budi@example.com", "customer")
	carID := newCar(t, "avanza", 350000, 150000)

	t.Run("self-drive", func(t *testing.T) {
		before := time.Now()
		r := book(t, token, carID, "self_drive", 5, 8)
		expectStatus(t, r, 201)
		eq(t, r.str("data", "status"), "held", "status")
		eq(t, r.num("data", "days"), 3, "days")
		eq(t, r.num("data", "daily_rate"), 350000, "daily_rate")
		eq(t, r.num("data", "driver_daily_fee"), 0, "driver_daily_fee")
		eq(t, r.num("data", "total_amount"), 1050000, "total_amount")
		eq(t, r.str("data", "start_date"), day(5), "start_date")
		eq(t, r.str("data", "end_date"), day(8), "end_date")
		eq(t, r.str("data", "car_id"), publicOf("cars", carID), "car_id")
		if r.get("data", "driver_id") != nil {
			t.Fatal("driver_id must be null")
		}
		if !regexp.MustCompile(`^RC-\d{8}-[A-Z2-9]{6}$`).MatchString(r.str("data", "code")) {
			t.Fatalf("wrong code format: %s", r.str("data", "code"))
		}
		expiry, err := time.Parse(time.RFC3339Nano, r.str("data", "hold_expires_at"))
		if err != nil {
			t.Fatal(err)
		}
		if wait := expiry.Sub(before); wait < 14*time.Minute+30*time.Second || wait > 15*time.Minute+30*time.Second {
			t.Fatalf("the hold must be ~15 minutes, got %s", wait)
		}
		id := r.dbID("bookings")
		eq(t, eventCount(t, id, "", "held"), 1, "event null->held")
		eq(t, scalar[int64](t, "SELECT actor_id FROM booking_events WHERE booking_id = $1", id), userID, "actor_id")
		eq(t, scalar[int64](t, "SELECT user_id FROM bookings WHERE id = $1", id), userID, "owner")
	})

	t.Run("with a driver adds the driver fee per day", func(t *testing.T) {
		driverID := newDriver(t, "Andi")
		r := book(t, token, carID, "with_driver", 20, 22)
		expectStatus(t, r, 201)
		eq(t, r.str("data", "driver_id"), publicOf("drivers", driverID), "driver_id")
		eq(t, r.num("data", "driver_daily_fee"), 150000, "driver_daily_fee")
		eq(t, r.num("data", "total_amount"), 1000000, "2 days x (350000 + 150000)")
	})

	t.Run("starting today is allowed", func(t *testing.T) {
		other := newCar(t, "today", 100000, 0)
		expectStatus(t, book(t, token, other, "self_drive", 0, 1), 201)
	})
}

func TestCreateBookingValidation(t *testing.T) {
	resetDefaults(t)
	_, token := newUser(t, "budi@example.com", "customer")
	carID := newCar(t, "avanza", 350000, 150000)

	t.Run("rental length is limited to 30 days", func(t *testing.T) {
		expectStatus(t, book(t, token, carID, "self_drive", 100, 130), 201)
		expectError(t, book(t, token, carID, "self_drive", 200, 231), 400, "invalid_request")
	})

	cases := []struct {
		name  string
		body  any
		field string
	}{
		{"start date in the past", map[string]any{"car_id": publicOf("cars", carID), "rental_type": "self_drive", "start_date": day(-1), "end_date": day(2)}, "start_date"},
		{"end equals start", map[string]any{"car_id": publicOf("cars", carID), "rental_type": "self_drive", "start_date": day(5), "end_date": day(5)}, "end_date"},
		{"end before start", map[string]any{"car_id": publicOf("cars", carID), "rental_type": "self_drive", "start_date": day(6), "end_date": day(5)}, "end_date"},
		{"wrong rental_type", map[string]any{"car_id": publicOf("cars", carID), "rental_type": "rent", "start_date": day(5), "end_date": day(6)}, "rental_type"},
		{"blank rental_type", map[string]any{"car_id": publicOf("cars", carID), "start_date": day(5), "end_date": day(6)}, "rental_type"},
		{"blank car_id", map[string]any{"rental_type": "self_drive", "start_date": day(5), "end_date": day(6)}, "car_id"},
		{"zero car_id", map[string]any{"car_id": 0, "rental_type": "self_drive", "start_date": day(5), "end_date": day(6)}, "body"},
		{"negative car_id", map[string]any{"car_id": -3, "rental_type": "self_drive", "start_date": day(5), "end_date": day(6)}, "body"},
		{"a sequential number as a string", map[string]any{"car_id": "1", "rental_type": "self_drive", "start_date": day(5), "end_date": day(6)}, "car_id"},
		{"a uuid with braces", map[string]any{"car_id": "{" + publicOf("cars", carID) + "}", "rental_type": "self_drive", "start_date": day(5), "end_date": day(6)}, "car_id"},
		{"blank start_date", map[string]any{"car_id": publicOf("cars", carID), "rental_type": "self_drive", "end_date": day(6)}, "start_date"},
		{"wrong date format", map[string]any{"car_id": publicOf("cars", carID), "rental_type": "self_drive", "start_date": "05-12-2027", "end_date": day(6)}, "start_date"},
		{"a date that does not exist on the calendar", map[string]any{"car_id": publicOf("cars", carID), "rental_type": "self_drive", "start_date": "2027-02-30", "end_date": "2027-03-02"}, "start_date"},
		{"car_id is not an id", map[string]any{"car_id": "abc", "rental_type": "self_drive", "start_date": day(5), "end_date": day(6)}, "car_id"},
		{"broken json", "{", "body"},
		{"empty body", map[string]any{}, "car_id"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := call(t, "POST", "/bookings", token, tc.body)
			expectError(t, r, 400, "invalid_request")
			if r.get("error", "details", tc.field) == nil {
				t.Fatalf("details must contain %q, got %v", tc.field, r.get("error", "details"))
			}
		})
	}

	t.Run("a failed validation leaves no trace", func(t *testing.T) {
		before := scalar[int](t, "SELECT count(*) FROM bookings")
		book(t, token, carID, "self_drive", -1, 2)
		eq(t, scalar[int](t, "SELECT count(*) FROM bookings"), before, "number of bookings")
	})

	t.Run("car does not exist or is inactive", func(t *testing.T) {
		expectError(t, book(t, token, 99999, "self_drive", 5, 6), 404, "not_found")
		mustExec(t, "UPDATE cars SET status = 'inactive' WHERE id = $1", carID)
		expectError(t, book(t, token, carID, "self_drive", 300, 301), 404, "not_found")
	})
}

func TestCreateBookingCarConflicts(t *testing.T) {
	resetDefaults(t)
	otherID, _ := newUser(t, "other@example.com", "customer")
	_, token := newUser(t, "budi@example.com", "customer")
	carID := newCar(t, "avanza", 350000, 0)
	insertBooking(t, otherID, carID, 10, 15, "confirmed")

	rejected := map[string][2]int{
		"same period":          {10, 15},
		"overlap at the start": {8, 11},
		"overlap at the end":   {14, 18},
		"inside":               {11, 12},
		"enclosing":            {5, 20},
		"one day inside":       {14, 15},
	}
	for name, w := range rejected {
		t.Run("rejected: "+name, func(t *testing.T) {
			r := book(t, token, carID, "self_drive", w[0], w[1])
			expectError(t, r, 409, "car_unavailable")
		})
	}
	t.Run("a conflict leaves no row or event", func(t *testing.T) {
		eq(t, scalar[int](t, "SELECT count(*) FROM bookings WHERE user_id = (SELECT id FROM users WHERE email = 'budi@example.com')"), 0, "Budi's bookings")
		eq(t, scalar[int](t, "SELECT count(*) FROM booking_events"), 0, "event")
	})
	t.Run("allowed: adjacent before and after", func(t *testing.T) {
		expectStatus(t, book(t, token, carID, "self_drive", 5, 10), 201)
		expectStatus(t, book(t, token, carID, "self_drive", 15, 17), 201)
	})
	t.Run("allowed: another car on the same dates", func(t *testing.T) {
		other := newCar(t, "brio", 250000, 0)
		expectStatus(t, book(t, token, other, "self_drive", 10, 15), 201)
	})
}

func TestCreateBookingBlockingStatuses(t *testing.T) {
	reset(t)
	otherID, _ := newUser(t, "other@example.com", "customer")
	_, token := newUser(t, "budi@example.com", "customer")

	cases := map[string]bool{
		"held": true, "confirmed": true, "picked_up": true,
		"returned": false, "completed": false, "cancelled": false, "expired": false,
	}
	for status, blocks := range cases {
		t.Run(status, func(t *testing.T) {
			carID := newCar(t, "car-"+status, 100000, 0)
			insertBooking(t, otherID, carID, 5, 8, status)
			r := book(t, token, carID, "self_drive", 5, 8)
			if blocks {
				expectError(t, r, 409, "car_unavailable")
				return
			}
			expectStatus(t, r, 201)
			mustExec(t, "UPDATE bookings SET status = 'cancelled' WHERE id = $1", r.dbID("bookings"))
		})
	}
}

func TestCreateBookingExpiredHoldIsReplaced(t *testing.T) {
	reset(t)
	otherID, _ := newUser(t, "other@example.com", "customer")
	_, token := newUser(t, "budi@example.com", "customer")
	carID := newCar(t, "avanza", 350000, 0)

	staleID := insertBooking(t, otherID, carID, 5, 8, "held")
	r := book(t, token, carID, "self_drive", 5, 8)
	expectError(t, r, 409, "car_unavailable")

	expireHold(t, staleID)
	r = book(t, token, carID, "self_drive", 6, 9)
	expectStatus(t, r, 201)
	eq(t, scalar[string](t, "SELECT status FROM bookings WHERE id = $1", staleID), "expired", "old hold")
	eq(t, eventCount(t, staleID, "held", "expired"), 1, "event held->expired")

	t.Run("another car's lapsed hold is not touched", func(t *testing.T) {
		elsewhere := newCar(t, "brio", 100000, 0)
		untouched := insertBooking(t, otherID, elsewhere, 5, 8, "held")
		expireHold(t, untouched)
		expectStatus(t, book(t, token, carID, "self_drive", 30, 31), 201)
		eq(t, scalar[string](t, "SELECT status FROM bookings WHERE id = $1", untouched), "held", "status")
	})
}

func TestCreateBookingMaintenance(t *testing.T) {
	reset(t)
	_, token := newUser(t, "budi@example.com", "customer")
	carID := newCar(t, "avanza", 350000, 0)
	mustExec(t, "INSERT INTO maintenance_blocks (car_id, period) VALUES ($1, daterange($2::date, $3::date, '[)'))", carID, day(10), day(12))

	expectError(t, book(t, token, carID, "self_drive", 10, 12), 409, "car_unavailable")
	expectError(t, book(t, token, carID, "self_drive", 11, 14), 409, "car_unavailable")
	expectError(t, book(t, token, carID, "self_drive", 8, 11), 409, "car_unavailable")
	expectStatus(t, book(t, token, carID, "self_drive", 12, 14), 201)
	expectStatus(t, book(t, token, carID, "self_drive", 8, 10), 201)
}

func TestCreateBookingPriceIsSnapshot(t *testing.T) {
	reset(t)
	_, token := newUser(t, "budi@example.com", "customer")
	carID := newCar(t, "avanza", 350000, 0)
	r := book(t, token, carID, "self_drive", 5, 7)
	expectStatus(t, r, 201)
	id := r.dbID("bookings")

	mustExec(t, "UPDATE cars SET daily_rate = 999999 WHERE id = $1", carID)
	detail := call(t, "GET", detailPath(id), token, nil)
	eq(t, detail.num("data", "daily_rate"), 350000, "the booking rate does not change along")
	eq(t, detail.num("data", "total_amount"), 700000, "total")
}

func TestCreateBookingDrivers(t *testing.T) {
	reset(t)
	_, token := newUser(t, "budi@example.com", "customer")
	carA := newCar(t, "car-a", 100000, 50000)
	carB := newCar(t, "car-b", 100000, 50000)

	t.Run("no drivers at all", func(t *testing.T) {
		expectError(t, bookConfirmed(t, token, carA, "with_driver", 5, 7), 409, "driver_unavailable")
	})
	t.Run("self_drive needs no driver", func(t *testing.T) {
		expectStatus(t, bookConfirmed(t, token, carA, "self_drive", 5, 7), 201)
	})

	inactive := newDriver(t, "Inactive")
	mustExec(t, "UPDATE drivers SET status = 'inactive' WHERE id = $1", inactive)
	t.Run("an inactive driver is skipped", func(t *testing.T) {
		expectError(t, bookConfirmed(t, token, carB, "with_driver", 5, 7), 409, "driver_unavailable")
	})

	andi := newDriver(t, "Andi")
	t.Run("an active driver is chosen", func(t *testing.T) {
		r := bookConfirmed(t, token, carB, "with_driver", 10, 12)
		expectStatus(t, r, 201)
		eq(t, r.str("data", "driver_id"), publicOf("drivers", andi), "driver_id")
	})
	t.Run("a driver busy on another car is not used again", func(t *testing.T) {
		expectError(t, bookConfirmed(t, token, carA, "with_driver", 11, 13), 409, "driver_unavailable")
	})
	t.Run("the second driver is used when the first is busy", func(t *testing.T) {
		budi := newDriver(t, "Budi")
		r := bookConfirmed(t, token, carA, "with_driver", 11, 13)
		expectStatus(t, r, 201)
		eq(t, r.str("data", "driver_id"), publicOf("drivers", budi), "driver_id")
	})
	t.Run("adjacent periods use the same driver", func(t *testing.T) {
		r := bookConfirmed(t, token, carB, "with_driver", 12, 14)
		expectStatus(t, r, 201)
		eq(t, r.str("data", "driver_id"), publicOf("drivers", andi), "driver_id")
	})
	t.Run("driver leave blocks the selection", func(t *testing.T) {
		solo := newDriver(t, "Solo")
		mustExec(t, "UPDATE drivers SET status = 'inactive' WHERE id <> $1", solo)
		mustExec(t, "INSERT INTO driver_blocks (driver_id, period) VALUES ($1, daterange($2::date, $3::date, '[)'))", solo, day(50), day(53))
		expectError(t, bookConfirmed(t, token, carA, "with_driver", 51, 52), 409, "driver_unavailable")
		expectError(t, bookConfirmed(t, token, carA, "with_driver", 49, 51), 409, "driver_unavailable")
		expectStatus(t, bookConfirmed(t, token, carA, "with_driver", 53, 55), 201)
		expectStatus(t, bookConfirmed(t, token, carB, "with_driver", 48, 50), 201)
	})
	t.Run("a lapsed driver hold is reused and marked expired", func(t *testing.T) {
		reset(t)
		_, tok := newUser(t, "x@example.com", "customer")
		c1 := newCar(t, "c1", 100000, 50000)
		c2 := newCar(t, "c2", 100000, 50000)
		driver := newDriver(t, "The only one")
		first := book(t, tok, c1, "with_driver", 5, 7)
		expectStatus(t, first, 201)
		expectError(t, bookConfirmed(t, tok, c2, "with_driver", 5, 7), 409, "driver_unavailable")

		expireHold(t, first.dbID("bookings"))
		second := bookConfirmed(t, tok, c2, "with_driver", 5, 7)
		expectStatus(t, second, 201)
		eq(t, second.str("data", "driver_id"), publicOf("drivers", driver), "driver_id")
		eq(t, scalar[string](t, "SELECT status FROM bookings WHERE id = $1", first.dbID("bookings")), "expired", "old hold")
	})
}

func TestCreateBookingActiveHoldLimit(t *testing.T) {
	reset(t)
	_, token := newUser(t, "budi@example.com", "customer")
	_, otherToken := newUser(t, "other@example.com", "customer")
	cars := make([]int64, 6)
	for i := range cars {
		cars[i] = newCar(t, fmt.Sprintf("car-%d", i), 100000, 0)
	}

	ids := make([]int64, 3)
	for i := 0; i < 3; i++ {
		r := book(t, token, cars[i], "self_drive", 5, 7)
		expectStatus(t, r, 201)
		ids[i] = r.dbID("bookings")
	}
	expectError(t, book(t, token, cars[3], "self_drive", 5, 7), 409, "hold_limit_reached")

	t.Run("another user is not affected", func(t *testing.T) {
		expectStatus(t, book(t, otherToken, cars[3], "self_drive", 5, 7), 201)
	})
	t.Run("a lapsed hold is not counted", func(t *testing.T) {
		expireHold(t, ids[0])
		expectStatus(t, book(t, token, cars[4], "self_drive", 5, 7), 201)
	})
	t.Run("a cancelled booking is not counted", func(t *testing.T) {
		expectError(t, book(t, token, cars[5], "self_drive", 5, 7), 409, "hold_limit_reached")
		expectStatus(t, call(t, "POST", cancelPath(ids[1]), token, nil), 200)
		expectStatus(t, book(t, token, cars[5], "self_drive", 5, 7), 201)
	})
	t.Run("a confirmed booking is not counted", func(t *testing.T) {
		reset(t)
		_, tok := newUser(t, "confirmed@example.com", "customer")
		for i := 0; i < 3; i++ {
			c := newCar(t, fmt.Sprintf("k-%d", i), 100000, 0)
			r := book(t, tok, c, "self_drive", 5, 7)
			expectStatus(t, r, 201)
			setStatus(t, r.dbID("bookings"), "confirmed")
		}
		expectStatus(t, book(t, tok, newCar(t, "k-4", 100000, 0), "self_drive", 5, 7), 201)
	})
}

func TestBookingRoutesRequireCustomerPermission(t *testing.T) {
	reset(t)
	userID, customer := newUser(t, "budi@example.com", "customer")
	_, admin := newUser(t, "admin@example.com", "admin")
	_, management := newUser(t, "mgmt@example.com", "management")
	carID := newCar(t, "avanza", 350000, 0)
	bookingID := insertBooking(t, userID, carID, 5, 7, "held")
	detailPath := "/bookings/" + publicOf("bookings", bookingID)

	routes := []struct {
		method, path string
		body         any
	}{
		{"POST", "/bookings", map[string]any{"car_id": publicOf("cars", carID), "rental_type": "self_drive", "start_date": day(20), "end_date": day(21)}},
		{"GET", "/bookings", nil},
		{"GET", detailPath, nil},
		{"POST", detailPath + "/cancel", nil},
	}
	for _, route := range routes {
		name := route.method + " " + route.path
		t.Run(name+" without a token", func(t *testing.T) {
			expectError(t, call(t, route.method, route.path, "", route.body), 401, "unauthorized")
		})
		t.Run(name+" admin", func(t *testing.T) {
			expectError(t, call(t, route.method, route.path, admin, route.body), 403, "forbidden")
		})
		t.Run(name+" management", func(t *testing.T) {
			expectError(t, call(t, route.method, route.path, management, route.body), 403, "forbidden")
		})
	}
	t.Run("the rejection does not change data", func(t *testing.T) {
		eq(t, scalar[string](t, "SELECT status FROM bookings WHERE id = $1", bookingID), "held", "status")
		eq(t, scalar[int](t, "SELECT count(*) FROM bookings"), 1, "number of bookings")
	})
	t.Run("the customer is still allowed", func(t *testing.T) {
		expectStatus(t, call(t, "GET", detailPath, customer, nil), 200)
	})
}

func TestBookingWithDriverLowerDailyRate(t *testing.T) {
	reset(t)
	_, admin := newUser(t, "admin@example.com", "admin")
	_, customer := newUser(t, "sari@example.com", "customer")
	_ = newDriver(t, "Andi")

	created := call(t, "POST", "/admin/cars", admin, map[string]any{
		"plate_number":           "B 2026 TRV",
		"brand":                  "Toyota",
		"model":                  "Avanza",
		"year":                   2024,
		"category":               "mpv",
		"transmission":           "automatic",
		"seats":                  7,
		"fuel_type":              "petrol",
		"daily_rate":             300000,
		"with_driver_daily_rate": 250000,
		"status":                 "active",
	})
	expectStatus(t, created, 201)
	carPublicID := created.str("data", "id")
	slug := created.str("data", "slug")

	detail := call(t, "GET", "/cars/"+slug, "", nil)
	expectStatus(t, detail, 200)
	eq(t, detail.num("data", "daily_rate"), 300000, "public daily_rate")
	eq(t, detail.num("data", "with_driver_daily_rate"), 250000, "public with_driver_daily_rate")

	quote := call(t, "GET", quotePath(slug, 10, 12, "&rental_type=with_driver"), "", nil)
	expectStatus(t, quote, 200)
	eq(t, quote.num("data", "daily_rate"), 250000, "quote daily_rate")
	eq(t, quote.num("data", "driver_daily_fee"), 0, "quote driver_daily_fee")
	eq(t, quote.num("data", "subtotal_amount"), 500000, "quote subtotal")
	eq(t, quote.num("data", "total_amount"), 500000, "quote total")

	booked := call(t, "POST", "/bookings", customer, map[string]any{
		"car_id":      carPublicID,
		"rental_type": "with_driver",
		"start_date":  day(10),
		"end_date":    day(12),
	})
	expectStatus(t, booked, 201)
	eq(t, booked.num("data", "daily_rate"), 250000, "booking daily_rate")
	eq(t, booked.num("data", "driver_daily_fee"), 0, "booking driver_daily_fee")
	eq(t, booked.num("data", "total_amount"), 500000, "booking total_amount")
}
