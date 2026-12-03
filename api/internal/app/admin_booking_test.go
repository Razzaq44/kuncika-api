package app_test

import (
	"fmt"
	"net/url"
	"strings"
	"testing"
)

func adminBookingPath(id int64, action string) string {
	if action == "" {
		return "/admin/bookings/" + publicOf("bookings", id)
	}
	return "/admin/bookings/" + publicOf("bookings", id) + "/" + action
}

func handoverBody(odometer, fuel int, extra map[string]any) map[string]any {
	body := map[string]any{"odometer_km": odometer, "fuel_level": fuel}
	for key, value := range extra {
		body[key] = value
	}
	return body
}

func TestAdminBookingList(t *testing.T) {
	reset(t)
	_, admin := newUser(t, "admin@example.com", "admin")
	budiID, _ := newUser(t, "budi@example.com", "customer")
	sariID, _ := newUser(t, "sari@example.com", "customer")
	avanza := newCar(t, "avanza", 350000, 0)
	brio := newCar(t, "brio", 250000, 0)

	t.Run("empty produces an array", func(t *testing.T) {
		r := call(t, "GET", "/admin/bookings", admin, nil)
		expectStatus(t, r, 200)
		if _, ok := r.get("data").([]any); !ok {
			t.Fatalf("data must be [], got %v", r.get("data"))
		}
	})

	b1 := insertBooking(t, budiID, avanza, 5, 8, "confirmed")
	b2 := insertBooking(t, sariID, brio, 5, 8, "held")
	b3 := insertBooking(t, budiID, brio, 20, 22, "completed")
	b4 := insertBooking(t, sariID, avanza, 30, 32, "cancelled")
	addPayment(t, b1, 1050000, "paid")
	addPayment(t, b4, 700000, "paid")
	code := func(id int64) string { return scalar[string](t, "SELECT code FROM bookings WHERE id = $1", id) }

	t.Run("all bookings of all customers, newest first, with a summary", func(t *testing.T) {
		r := call(t, "GET", "/admin/bookings", admin, nil)
		expectStatus(t, r, 200)
		eq(t, r.num("meta", "total"), 4, "total")
		eq(t, r.str("data", 0, "code"), code(b4), "order")
		eq(t, r.str("data", 0, "customer", "email"), "sari@example.com", "customer")
		eq(t, r.str("data", 0, "car", "slug"), "avanza", "car")
		eq(t, r.str("data", 3, "payment_status"), "paid", "latest payment status")
		if r.get("data", 1, "payment_status") != nil {
			t.Fatal("without a payment must be null")
		}
	})
	t.Run("needs_review only for cancelled or expired bookings that were paid", func(t *testing.T) {
		r := call(t, "GET", "/admin/bookings", admin, nil)
		eq(t, r.get("data", 0, "needs_review"), true, "cancelled + paid")
		eq(t, r.get("data", 3, "needs_review"), false, "confirmed + paid")
		review := call(t, "GET", "/admin/bookings?review=true", admin, nil)
		eq(t, review.num("meta", "total"), 1, "total in review")
		eq(t, review.str("data", 0, "code"), code(b4), "code")
		eq(t, call(t, "GET", "/admin/bookings?review=false", admin, nil).num("meta", "total"), 4, "review=false does not filter")
		eq(t, call(t, "GET", "/admin/bookings?review=true&status=confirmed", admin, nil).num("meta", "total"), 0, "combined with status")
	})
	filters := []struct {
		name, query string
		want        int64
	}{
		{"status", "?status=held", 1},
		{"status without results", "?status=expired", 0},
		{"car", "?car_id=" + publicOf("cars", brio), 2},
		{"code", "?q=" + url.QueryEscape(strings.ToLower(code(b1))), 1},
		{"part of the code in capital letters", "?q=T-", 4},
		{"customer name", "?q=SARI", 2},
		{"customer email", "?q=budi@example", 2},
		{"literal wildcard", "?q=%25", 0},
		{"unknown", "?q=zzz", 0},
		{"intersecting range", fmt.Sprintf("?from=%s&to=%s", day(6), day(7)), 2},
		{"an adjacent range is not included", fmt.Sprintf("?from=%s&to=%s", day(8), day(10)), 0},
		{"wide range", fmt.Sprintf("?from=%s&to=%s", day(0), day(40)), 4},
		{"combined", fmt.Sprintf("?status=held&car_id=%s&from=%s&to=%s", publicOf("cars", brio), day(0), day(10)), 1},
	}
	for _, tc := range filters {
		t.Run("filter "+tc.name, func(t *testing.T) {
			eq(t, call(t, "GET", "/admin/bookings"+tc.query, admin, nil).num("meta", "total"), tc.want, "total")
		})
	}
	t.Run("pagination including out of range", func(t *testing.T) {
		r := call(t, "GET", "/admin/bookings?per_page=3&page=2", admin, nil)
		eq(t, r.length("data"), 1, "contents of page 2")
		r = call(t, "GET", "/admin/bookings?per_page=3&page=9", admin, nil)
		eq(t, r.length("data"), 0, "isi")
		eq(t, r.num("meta", "total"), 4, "the total stays correct")
		_ = b2
		_ = b3
	})
	t.Run("wrong parameter", func(t *testing.T) {
		for _, query := range []string{
			"?status=x", "?car_id=0", "?car_id=abc", "?from=" + day(1), "?to=" + day(2),
			fmt.Sprintf("?from=%s&to=%s", day(5), day(5)), "?from=x&to=y", "?page=0", "?per_page=101",
			"?q=" + strings.Repeat("a", 101),
		} {
			expectError(t, call(t, "GET", "/admin/bookings"+query, admin, nil), 400, "invalid_request")
		}
	})
}

func TestAdminBookingDetail(t *testing.T) {
	reset(t)
	adminID, admin := newUser(t, "admin@example.com", "admin")
	_, customer := newUser(t, "budi@example.com", "customer")
	driverID := newDriver(t, "Andi")
	carID := newCar(t, "avanza", 350000, 150000)
	created := book(t, customer, carID, "with_driver", 10, 12)
	expectStatus(t, created, 201)
	id := created.dbID("bookings")

	t.Run("the driver is visible to the admin even before payment", func(t *testing.T) {
		r := call(t, "GET", adminBookingPath(id, ""), admin, nil)
		expectStatus(t, r, 200)
		eq(t, r.str("data", "driver", "id"), publicOf("drivers", driverID), "driver.id")
		eq(t, r.str("data", "driver", "full_name"), "Andi", "driver.full_name")
		eq(t, r.str("data", "customer", "email"), "budi@example.com", "customer.email")
		eq(t, r.str("data", "car", "slug"), "avanza", "car.slug")
		eq(t, r.num("data", "total_amount"), 1000000, "total")
		eq(t, r.num("data", "late_fee"), 0, "late_fee")
		eq(t, r.get("data", "needs_review"), false, "needs_review")
		eq(t, r.length("data", "payments"), 0, "payments")
		eq(t, r.length("data", "handovers"), 0, "handovers")
		eq(t, r.length("data", "events"), 1, "events")
	})
	t.Run("complete after the flow has run", func(t *testing.T) {
		paid := call(t, "POST", payPath(id), customer, nil)
		expectStatus(t, paid, 200)
		expectStatus(t, notify(t, notificationFor(paid.str("data", "order_id"), "200", "1000000.00", "settlement", "accept", "gopay")), 200)
		attachPickupNote(t, id)
		expectStatus(t, call(t, "POST", adminBookingPath(id, "pickup"), admin, handoverBody(1000, 80, map[string]any{"notes": "Small scratch", "deposit_amount": 1000000})), 200)

		r := call(t, "GET", adminBookingPath(id, ""), admin, nil)
		eq(t, r.str("data", "status"), "picked_up", "status")
		eq(t, r.str("data", "payments", 0, "status"), "paid", "payment")
		eq(t, r.str("data", "payments", 0, "payment_type"), "gopay", "payment_type")
		eq(t, r.str("data", "handovers", 0, "kind"), "pickup", "handover")
		eq(t, r.num("data", "handovers", 0, "odometer_km"), 1000, "odometer")
		eq(t, r.str("data", "handovers", 0, "notes"), "Small scratch", "notes")
		eq(t, r.str("data", "handovers", 0, "handled_by"), publicOf("users", adminID), "handled_by")
		eq(t, r.length("data", "events"), 3, "held, confirmed, picked_up")
		eq(t, r.str("data", "events", 2, "actor_id"), publicOf("users", adminID), "actor event")
	})
	t.Run("id does not exist or is invalid", func(t *testing.T) {
		expectError(t, call(t, "GET", adminBookingPath(99999, ""), admin, nil), 404, "not_found")
		expectError(t, call(t, "GET", "/admin/bookings/abc", admin, nil), 404, "not_found")
	})
}

func TestAdminPickupReturnComplete(t *testing.T) {
	reset(t)
	adminID, admin := newUser(t, "admin@example.com", "admin")
	userID, customer := newUser(t, "budi@example.com", "customer")
	newDriver(t, "Andi")
	carID := newCar(t, "avanza", 350000, 150000)
	created := book(t, customer, carID, "with_driver", 10, 12)
	expectStatus(t, created, 201)
	id := created.dbID("bookings")

	t.Run("pickup only from confirmed", func(t *testing.T) {
		for _, status := range []string{"held", "picked_up", "returned", "completed", "cancelled", "expired"} {
			setStatus(t, id, status)
			expectError(t, call(t, "POST", adminBookingPath(id, "pickup"), admin, handoverBody(1000, 50, nil)), 409, "invalid_state")
		}
		eq(t, scalar[int](t, "SELECT count(*) FROM handovers"), 0, "no handover")
		setStatus(t, id, "confirmed")
	})
	t.Run("pickup validation", func(t *testing.T) {
		bodies := []any{
			map[string]any{}, map[string]any{"odometer_km": 1000}, map[string]any{"fuel_level": 50},
			handoverBody(-1, 50, nil), handoverBody(2000001, 50, nil), handoverBody(1000, -1, nil), handoverBody(1000, 101, nil),
			handoverBody(1000, 50, map[string]any{"notes": strings.Repeat("a", 1001)}), "{",
			map[string]any{"odometer_km": "thousand", "fuel_level": 50},
		}
		for _, body := range bodies {
			expectError(t, call(t, "POST", adminBookingPath(id, "pickup"), admin, body), 400, "invalid_request")
		}
		eq(t, scalar[string](t, "SELECT status FROM bookings WHERE id = $1", id), "confirmed", "the status is unchanged")
	})
	t.Run("a successful pickup records a handover and an event", func(t *testing.T) {
		attachPickupNote(t, id)
		r := call(t, "POST", adminBookingPath(id, "pickup"), admin, handoverBody(1000, 80, map[string]any{"notes": "  Scratch  "}))
		expectStatus(t, r, 200)
		eq(t, r.str("data", "status"), "picked_up", "status")
		eq(t, scalar[int](t, "SELECT odometer_km FROM handovers WHERE kind = 'pickup'"), 1000, "odometer")
		eq(t, scalar[string](t, "SELECT notes FROM handovers WHERE kind = 'pickup'"), "Scratch", "notes are trimmed")
		eq(t, scalar[int64](t, "SELECT handled_by FROM handovers WHERE kind = 'pickup'"), adminID, "handled_by")
		eq(t, eventCount(t, id, "confirmed", "picked_up"), 1, "event")
		expectError(t, call(t, "POST", adminBookingPath(id, "pickup"), admin, handoverBody(1000, 80, nil)), 409, "invalid_state")
	})
	t.Run("return: odometer and late_days validation", func(t *testing.T) {
		expectError(t, call(t, "POST", adminBookingPath(id, "complete"), admin, nil), 409, "invalid_state")
		lower := call(t, "POST", adminBookingPath(id, "return"), admin, handoverBody(999, 50, nil))
		expectError(t, lower, 400, "invalid_request")
		if lower.get("error", "details", "odometer_km") == nil {
			t.Fatal("details must mention odometer_km")
		}
		for _, body := range []any{
			handoverBody(1100, 50, map[string]any{"late_days": -1}), handoverBody(1100, 50, map[string]any{"late_days": 366}),
			handoverBody(1100, 101, nil), map[string]any{"fuel_level": 50}, "{",
		} {
			expectError(t, call(t, "POST", adminBookingPath(id, "return"), admin, body), 400, "invalid_request")
		}
		eq(t, scalar[string](t, "SELECT status FROM bookings WHERE id = $1", id), "picked_up", "the status is unchanged")
		eq(t, scalar[int](t, "SELECT count(*) FROM handovers WHERE kind = 'return'"), 0, "no return handover")
	})
	t.Run("return with a late fee of 1.5 times the daily rate + driver", func(t *testing.T) {
		r := call(t, "POST", adminBookingPath(id, "return"), admin, handoverBody(1000, 60, map[string]any{"late_days": 2}))
		expectStatus(t, r, 200)
		eq(t, r.str("data", "status"), "returned", "status")
		eq(t, r.num("data", "late_fee"), 1500000, "2 days x (350000 + 150000) x 1.5")
		eq(t, scalar[int64](t, "SELECT late_fee FROM bookings WHERE id = $1", id), 1500000, "late_fee is stored")
		eq(t, scalar[int](t, "SELECT fuel_level FROM handovers WHERE kind = 'return'"), 60, "fuel_level")
		eq(t, eventCount(t, id, "picked_up", "returned"), 1, "event")
		expectError(t, call(t, "POST", adminBookingPath(id, "return"), admin, handoverBody(1100, 50, nil)), 409, "invalid_state")
	})
	t.Run("after returned the schedule is free again", func(t *testing.T) {
		expectStatus(t, book(t, customer, carID, "self_drive", 10, 12), 201)
	})
	t.Run("complete only from returned", func(t *testing.T) {
		for _, status := range []string{"held", "confirmed", "picked_up", "completed", "cancelled", "expired"} {
			probe := insertBooking(t, userID, newCar(t, "probe-"+status, 100000, 0), 50, 52, status)
			expectError(t, call(t, "POST", adminBookingPath(probe, "complete"), admin, nil), 409, "invalid_state")
		}
		r := call(t, "POST", adminBookingPath(id, "complete"), admin, nil)
		expectStatus(t, r, 200)
		eq(t, r.str("data", "status"), "completed", "status")
		eq(t, eventCount(t, id, "returned", "completed"), 1, "event")
		expectError(t, call(t, "POST", adminBookingPath(id, "complete"), admin, nil), 409, "invalid_state")
	})
	t.Run("id does not exist", func(t *testing.T) {
		for _, action := range []string{"pickup", "return", "complete", "cancel"} {
			expectError(t, call(t, "POST", adminBookingPath(99999, action), admin, handoverBody(1, 1, nil)), 404, "not_found")
			expectError(t, call(t, "POST", "/admin/bookings/abc/"+action, admin, handoverBody(1, 1, nil)), 404, "not_found")
		}
	})
}

func TestAdminReturnLateFeeArithmetic(t *testing.T) {
	reset(t)
	userID, admin := newUser(t, "admin@example.com", "admin")
	setup := func(slug string, rate int64) int64 {
		carID := newCar(t, slug, rate, 0)
		id := insertBooking(t, userID, carID, 10, 12, "picked_up")
		mustExec(t, "UPDATE bookings SET daily_rate = $2 WHERE id = $1", id, rate)
		mustExec(t, "INSERT INTO handovers (booking_id, kind, odometer_km, fuel_level) VALUES ($1, 'pickup', 0, 50)", id)
		return id
	}
	cases := []struct {
		name     string
		rate     int64
		lateDays any
		want     int64
	}{
		{"without late_days", 350000, nil, 0},
		{"zero days", 350000, 0, 0},
		{"one day", 350000, 1, 525000},
		{"rounding down", 1001, 1, 1501},
		{"odd rate, two days", 1001, 2, 3003},
		{"maximum limit", 1000000, 365, 547500000},
	}
	for index, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			id := setup(fmt.Sprintf("late-%d", index), tc.rate)
			body := handoverBody(100, 50, nil)
			if tc.lateDays != nil {
				body["late_days"] = tc.lateDays
			}
			r := call(t, "POST", adminBookingPath(id, "return"), admin, body)
			expectStatus(t, r, 200)
			eq(t, r.num("data", "late_fee"), tc.want, "late_fee")
		})
	}
	t.Run("an odometer equal to the pickup is accepted", func(t *testing.T) {
		id := setup("same", 100000)
		expectStatus(t, call(t, "POST", adminBookingPath(id, "return"), admin, handoverBody(0, 50, nil)), 200)
	})
}

func TestAdminCancelBooking(t *testing.T) {
	resetDefaults(t)
	adminID, admin := newUser(t, "admin@example.com", "admin")
	userID, customer := newUser(t, "budi@example.com", "customer")
	cancelWith := func(id int64, body any) response { return call(t, "POST", adminBookingPath(id, "cancel"), admin, body) }
	confirmedAt := func(slug string, startOffset, endOffset int, gross int64) int64 {
		id := insertBooking(t, userID, newCar(t, slug, 100000, 0), startOffset, endOffset, "confirmed")
		addPayment(t, id, gross, "paid")
		return id
	}

	t.Run("held booking without a body", func(t *testing.T) {
		created := book(t, customer, newCar(t, "avanza", 350000, 0), "self_drive", 5, 8)
		id := created.dbID("bookings")
		r := cancelWith(id, nil)
		expectStatus(t, r, 200)
		eq(t, r.str("data", "status"), "cancelled", "status")
		eq(t, r.num("data", "refund_amount"), 0, "refund")
		eq(t, scalar[int64](t, "SELECT cancelled_by FROM bookings WHERE id = $1", id), adminID, "cancelled_by")
		eq(t, scalar[int64](t, "SELECT actor_id FROM booking_events WHERE booking_id = $1 AND to_status = 'cancelled'", id), adminID, "actor event")
		expectError(t, call(t, "POST", cancelPath(id), customer, nil), 409, "invalid_state")
		expectError(t, call(t, "POST", payPath(id), customer, nil), 409, "invalid_state")
		expectError(t, cancelWith(id, nil), 409, "invalid_state")
	})
	t.Run("the reason is stored trimmed, a blank reason becomes null", func(t *testing.T) {
		withReason := insertBooking(t, userID, newCar(t, "reason", 100000, 0), 40, 42, "held")
		expectStatus(t, cancelWith(withReason, map[string]any{"reason": "  Car broke down  "}), 200)
		eq(t, scalar[string](t, "SELECT cancel_reason FROM bookings WHERE id = $1", withReason), "Car broke down", "cancel_reason")
		eq(t, scalar[string](t, "SELECT note FROM booking_events WHERE booking_id = $1 AND to_status = 'cancelled'", withReason), "Car broke down", "event note")
		blank := insertBooking(t, userID, newCar(t, "empty", 100000, 0), 40, 42, "held")
		expectStatus(t, cancelWith(blank, map[string]any{"reason": "   "}), 200)
		eq(t, scalar[bool](t, "SELECT cancel_reason IS NULL FROM bookings WHERE id = $1", blank), true, "cancel_reason is null")
		expectError(t, cancelWith(insertBooking(t, userID, newCar(t, "panjang", 100000, 0), 40, 42, "held"), map[string]any{"reason": strings.Repeat("a", 501)}), 400, "invalid_request")
	})

	tiers := []struct {
		name        string
		start, end  int
		wantPercent int64
	}{
		{"7 days before", 7, 9, 100}, {"3 days before", 3, 5, 100}, {"2 days before", 2, 4, 50},
		{"tomorrow", 1, 3, 50}, {"starts today", 0, 2, 0}, {"started yesterday", -1, 2, 0}, {"already running for a long time", -10, 5, 0},
	}
	for index, tc := range tiers {
		t.Run("default refund "+tc.name, func(t *testing.T) {
			id := confirmedAt(fmt.Sprintf("tier-%d", index), tc.start, tc.end, 1000000)
			r := cancelWith(id, nil)
			expectStatus(t, r, 200)
			want := int64(1000000) * tc.wantPercent / 100
			eq(t, r.num("data", "refund_amount"), want, "refund")
			status, refund := paymentState(t, id)
			if want > 0 {
				eq(t, status, "refunded", "payment status")
			} else {
				eq(t, status, "paid", "without a refund the payment stays paid")
			}
			eq(t, refund, want, "refund is stored")
			eq(t, scalar[string](t, "SELECT status FROM bookings WHERE id = $1", id), "cancelled", "booking")
		})
	}

	t.Run("refund_amount overrides the rule", func(t *testing.T) {
		id := confirmedAt("override", 7, 9, 1000000)
		r := cancelWith(id, map[string]any{"refund_amount": 300000, "reason": "Agreement"})
		expectStatus(t, r, 200)
		eq(t, r.num("data", "refund_amount"), 300000, "refund")
		status, refund := paymentState(t, id)
		eq(t, status, "refunded", "payment")
		eq(t, refund, 300000, "refund is stored")
	})
	t.Run("a refund_amount of zero means no refund even when the start is far away", func(t *testing.T) {
		id := confirmedAt("override-zero", 7, 9, 1000000)
		r := cancelWith(id, map[string]any{"refund_amount": 0})
		expectStatus(t, r, 200)
		eq(t, r.num("data", "refund_amount"), 0, "refund")
		status, _ := paymentState(t, id)
		eq(t, status, "paid", "the payment stays paid")
	})
	t.Run("refund_amount equal to the amount paid is accepted, exceeding it is rejected", func(t *testing.T) {
		id := confirmedAt("override-full", 0, 2, 1000000)
		bad := cancelWith(id, map[string]any{"refund_amount": 1000001})
		expectError(t, bad, 400, "invalid_request")
		eq(t, scalar[string](t, "SELECT status FROM bookings WHERE id = $1", id), "confirmed", "the booking is unchanged after the rejection")
		status, refund := paymentState(t, id)
		eq(t, status, "paid", "the payment is unchanged")
		eq(t, refund, 0, "the refund is unchanged")
		ok := cancelWith(id, map[string]any{"refund_amount": 1000000})
		expectStatus(t, ok, 200)
		eq(t, ok.num("data", "refund_amount"), 1000000, "a full refund even after the start")
	})
	t.Run("negative refund_amount or no payment", func(t *testing.T) {
		expectError(t, cancelWith(insertBooking(t, userID, newCar(t, "neg", 100000, 0), 60, 62, "confirmed"), map[string]any{"refund_amount": -1}), 400, "invalid_request")
		noPayment := insertBooking(t, userID, newCar(t, "unpaid", 100000, 0), 60, 62, "confirmed")
		expectError(t, cancelWith(noPayment, map[string]any{"refund_amount": 1}), 400, "invalid_request")
		expectStatus(t, cancelWith(noPayment, map[string]any{"refund_amount": 0}), 200)
		heldOne := insertBooking(t, userID, newCar(t, "held-refund", 100000, 0), 60, 62, "held")
		expectError(t, cancelWith(heldOne, map[string]any{"refund_amount": 1}), 400, "invalid_request")
	})
	t.Run("other statuses are rejected", func(t *testing.T) {
		for _, status := range []string{"picked_up", "returned", "completed", "cancelled", "expired"} {
			id := insertBooking(t, userID, newCar(t, "x-"+status, 100000, 0), 70, 72, status)
			expectError(t, cancelWith(id, nil), 409, "invalid_state")
			eq(t, scalar[string](t, "SELECT status FROM bookings WHERE id = $1", id), status, "status stays")
		}
	})
	t.Run("the schedule is free again after cancelling", func(t *testing.T) {
		carID := newCar(t, "free", 100000, 0)
		held := book(t, customer, carID, "self_drive", 80, 82)
		expectStatus(t, held, 201)
		expectStatus(t, cancelWith(held.dbID("bookings"), nil), 200)
		expectStatus(t, book(t, customer, carID, "self_drive", 80, 82), 201)
	})
}

func TestAdminReassignDriver(t *testing.T) {
	reset(t)
	adminID, admin := newUser(t, "admin@example.com", "admin")
	userID, customer := newUser(t, "budi@example.com", "customer")
	andi := newDriver(t, "Andi")
	carA := newCar(t, "car-a", 350000, 150000)
	carB := newCar(t, "car-b", 350000, 150000)
	reassign := func(id int64, driver any) response {
		if driverID, ok := driver.(int64); ok {
			driver = publicOf("drivers", driverID)
		}
		return call(t, "PATCH", adminBookingPath(id, "driver"), admin, map[string]any{"driver_id": driver})
	}
	created := bookConfirmed(t, customer, carA, "with_driver", 10, 13)
	expectStatus(t, created, 201)
	id := created.dbID("bookings")
	eq(t, created.str("data", "driver_id"), publicOf("drivers", andi), "initial driver")
	budi := newDriver(t, "Budi")

	t.Run("reassigning the driver records an event", func(t *testing.T) {
		r := reassign(id, budi)
		expectStatus(t, r, 200)
		eq(t, r.str("data", "driver_id"), publicOf("drivers", budi), "driver_id")
		note := scalar[string](t, "SELECT note FROM booking_events WHERE booking_id = $1 AND note LIKE 'driver changed%'", id)
		eq(t, note, fmt.Sprintf("driver changed from %s to %s", publicOf("drivers", andi), publicOf("drivers", budi)), "note")
		eq(t, scalar[int64](t, "SELECT actor_id FROM booking_events WHERE booking_id = $1 AND note LIKE 'driver changed%'", id), adminID, "actor")
		eq(t, call(t, "GET", adminBookingPath(id, ""), admin, nil).str("data", "driver", "full_name"), "Budi", "detail")
	})
	t.Run("the same driver adds no event", func(t *testing.T) {
		before := scalar[int](t, "SELECT count(*) FROM booking_events WHERE booking_id = $1", id)
		expectStatus(t, reassign(id, budi), 200)
		eq(t, scalar[int](t, "SELECT count(*) FROM booking_events WHERE booking_id = $1", id), before, "number of events")
	})
	t.Run("a driver busy on another overlapping booking is rejected", func(t *testing.T) {
		busy := bookConfirmed(t, customer, carB, "with_driver", 11, 14)
		expectStatus(t, busy, 201)
		eq(t, busy.str("data", "driver_id"), publicOf("drivers", andi), "Andi is used by another booking")
		expectError(t, reassign(id, andi), 409, "driver_unavailable")
		eq(t, scalar[int64](t, "SELECT driver_id FROM bookings WHERE id = $1", id), budi, "the driver is unchanged")
	})
	t.Run("a driver on leave in that range is rejected", func(t *testing.T) {
		cuti := newDriver(t, "Leave")
		mustExec(t, "INSERT INTO driver_blocks (driver_id, period) VALUES ($1, daterange($2::date, $3::date, '[)'))", cuti, day(12), day(14))
		expectError(t, reassign(id, cuti), 409, "driver_unavailable")
	})
	t.Run("inactive driver, missing driver and invalid id", func(t *testing.T) {
		inactive := newDriver(t, "Inactive")
		mustExec(t, "UPDATE drivers SET status = 'inactive' WHERE id = $1", inactive)
		expectError(t, reassign(id, inactive), 409, "driver_unavailable")
		expectError(t, reassign(id, int64(99999)), 404, "not_found")
		for _, bad := range []any{0, -1, nil, "abc"} {
			expectError(t, reassign(id, bad), 400, "invalid_request")
		}
		expectError(t, call(t, "PATCH", adminBookingPath(id, "driver"), admin, map[string]any{}), 400, "invalid_request")
	})
	t.Run("a lapsed hold on the target driver is reused", func(t *testing.T) {
		target := newDriver(t, "Target")
		other := newCar(t, "car-c", 350000, 150000)
		mustExec(t, "UPDATE drivers SET status = 'inactive' WHERE id <> $1", target)
		_, rival := newUser(t, "rival@example.com", "customer")
		stale := book(t, rival, other, "with_driver", 40, 43)
		expectStatus(t, stale, 201)
		eq(t, stale.str("data", "driver_id"), publicOf("drivers", target), "the rival holds the target")
		mustExec(t, "UPDATE drivers SET status = 'active' WHERE id = $1", budi)
		mid := bookConfirmed(t, customer, carA, "with_driver", 40, 43)
		expectStatus(t, mid, 201)
		eq(t, mid.str("data", "driver_id"), publicOf("drivers", budi), "Budi is assigned because the target is on hold")
		expectError(t, reassign(mid.dbID("bookings"), target), 409, "driver_unavailable")
		expireHold(t, stale.dbID("bookings"))
		expectStatus(t, reassign(mid.dbID("bookings"), target), 200)
		eq(t, scalar[string](t, "SELECT status FROM bookings WHERE id = $1", stale.dbID("bookings")), "expired", "the old hold is marked expired")
	})
	t.Run("only for with_driver and an active status", func(t *testing.T) {
		target := scalar[int64](t, "SELECT id FROM drivers WHERE full_name = 'Target'")
		self := insertBooking(t, userID, newCar(t, "self", 100000, 0), 60, 62, "confirmed")
		expectError(t, reassign(self, andi), 409, "invalid_state")
		for _, status := range []string{"returned", "completed", "cancelled", "expired"} {
			probe := bookConfirmed(t, customer, newCar(t, "p-"+status, 100000, 50000), "with_driver", 70, 72)
			expectStatus(t, probe, 201)
			setStatus(t, probe.dbID("bookings"), status)
			expectError(t, reassign(probe.dbID("bookings"), target), 409, "invalid_state")
		}
		picked := bookConfirmed(t, customer, newCar(t, "p-picked", 100000, 50000), "with_driver", 90, 92)
		expectStatus(t, picked, 201)
		setStatus(t, picked.dbID("bookings"), "picked_up")
		expectStatus(t, reassign(picked.dbID("bookings"), target), 200)
	})
	t.Run("booking does not exist", func(t *testing.T) {
		expectError(t, reassign(99999, andi), 404, "not_found")
		expectError(t, call(t, "PATCH", "/admin/bookings/abc/driver", admin, map[string]any{"driver_id": publicOf("drivers", andi)}), 404, "not_found")
	})
}

func TestAdminRecordRefundResolvesFlaggedBooking(t *testing.T) {
	reset(t)
	_, admin := newUser(t, "admin@example.com", "admin")
	refund := func(id int64, amount any, note any) response {
		body := map[string]any{"refund_amount": amount}
		if note != nil {
			body["note"] = note
		}
		return call(t, "POST", adminBookingPath(id, "refund"), admin, body)
	}
	flagged := func() payable {
		p := newPayable(t, 5)
		expectStatus(t, call(t, "POST", cancelPath(p.bookingID), p.token, nil), 200)
		expectStatus(t, p.notify(t, "settlement", "accept"), 200)
		return p
	}

	p := flagged()
	t.Run("a late payment case shows up in the review queue", func(t *testing.T) {
		list := call(t, "GET", "/admin/bookings?review=true", admin, nil)
		eq(t, list.num("meta", "total"), 1, "total")
		eq(t, list.str("data", 0, "code"), p.code, "code")
		eq(t, call(t, "GET", adminBookingPath(p.bookingID, ""), admin, nil).get("data", "needs_review"), true, "needs_review")
	})
	t.Run("amount validation", func(t *testing.T) {
		for _, amount := range []any{0, -5, nil, "many"} {
			expectError(t, refund(p.bookingID, amount, nil), 400, "invalid_request")
		}
		expectError(t, refund(p.bookingID, p.gross+1, nil), 400, "invalid_request")
		eq(t, p.paymentStatus(t), "paid", "the payment is unchanged")
	})
	t.Run("only for cancelled or expired bookings that have a paid payment", func(t *testing.T) {
		live := newPayable(t, 30)
		expectStatus(t, live.notify(t, "settlement", "accept"), 200)
		expectError(t, refund(live.bookingID, live.gross, nil), 409, "invalid_state")

		unpaid := newPayable(t, 50)
		expectStatus(t, call(t, "POST", cancelPath(unpaid.bookingID), unpaid.token, nil), 200)
		expectError(t, refund(unpaid.bookingID, 1000, nil), 409, "invalid_state")
		expectError(t, refund(99999, 1000, nil), 404, "not_found")
		expectError(t, call(t, "POST", "/admin/bookings/abc/refund", admin, map[string]any{"refund_amount": 1}), 404, "not_found")
	})
	t.Run("the refund is recorded and leaves the review queue", func(t *testing.T) {
		r := refund(p.bookingID, p.gross, "Transfer to the customer's account")
		expectStatus(t, r, 200)
		eq(t, r.str("data", "status"), "refunded", "status")
		eq(t, r.num("data", "refund_amount"), p.gross, "refund_amount")
		eq(t, r.num("data", "gross_amount"), p.gross, "gross_amount")
		eq(t, p.paymentStatus(t), "refunded", "payment")
		note := scalar[string](t, "SELECT note FROM booking_events WHERE booking_id = $1 AND note LIKE 'manual refund%'", p.bookingID)
		if !strings.Contains(note, "Transfer to the customer's account") || !strings.Contains(note, fmt.Sprint(p.gross)) {
			t.Fatalf("the event note is incomplete: %q", note)
		}
		eq(t, call(t, "GET", "/admin/bookings?review=true", admin, nil).num("meta", "total"), 0, "the review queue is empty")
		expectError(t, refund(p.bookingID, p.gross, nil), 409, "invalid_state")
	})
	t.Run("a partial refund is accepted", func(t *testing.T) {
		partial := flagged()
		r := refund(partial.bookingID, partial.gross/2, nil)
		expectStatus(t, r, 200)
		eq(t, scalar[int64](t, "SELECT refund_amount FROM payments WHERE order_id = $1", partial.orderID), partial.gross/2, "refund is stored")
	})
}

func TestConcurrentAdminOperations(t *testing.T) {
	resetDefaults(t)
	_, admin := newUser(t, "admin@example.com", "admin")
	_, customer := newUser(t, "budi@example.com", "customer")
	cars := make([]int64, 8)
	for i := range cars {
		cars[i] = newCar(t, fmt.Sprintf("car-%d", i), 350000, 0)
	}

	t.Run("parallel pickups succeed only once", func(t *testing.T) {
		id := confirmedBooking(t, customer, cars[0], 5, 8, 1000000)
		attachPickupNote(t, id)
		results := parallel(6, func(int) response {
			return call(t, "POST", adminBookingPath(id, "pickup"), admin, handoverBody(100, 50, map[string]any{"deposit_amount": 1000000}))
		})
		eq(t, countOutcome(results, 409, "invalid_state"), 5, "rejected")
		eq(t, scalar[int](t, "SELECT count(*) FROM handovers WHERE booking_id = $1", id), 1, "handover")
		eq(t, eventCount(t, id, "confirmed", "picked_up"), 1, "event")
	})
	t.Run("parallel returns succeed only once", func(t *testing.T) {
		id := confirmedBooking(t, customer, cars[1], 5, 8, 1000000)
		attachPickupNote(t, id)
		expectStatus(t, call(t, "POST", adminBookingPath(id, "pickup"), admin, handoverBody(100, 50, map[string]any{"deposit_amount": 1000000})), 200)
		results := parallel(6, func(int) response {
			return call(t, "POST", adminBookingPath(id, "return"), admin, handoverBody(200, 50, map[string]any{"late_days": 1, "deposit_returned": 1000000}))
		})
		eq(t, countOutcome(results, 409, "invalid_state"), 5, "rejected")
		eq(t, scalar[int](t, "SELECT count(*) FROM handovers WHERE booking_id = $1 AND kind = 'return'", id), 1, "handover")
		eq(t, scalar[int64](t, "SELECT late_fee FROM bookings WHERE id = $1", id), 525000, "late_fee")
	})
	t.Run("admin and customer cancel together, refund once", func(t *testing.T) {
		for round := 0; round < 4; round++ {
			id := confirmedBooking(t, customer, cars[2+round], 7, 9, 1000000)
			results := parallel(2, func(i int) response {
				if i == 0 {
					return call(t, "POST", adminBookingPath(id, "cancel"), admin, nil)
				}
				return call(t, "POST", cancelPath(id), customer, nil)
			})
			succeeded := 0
			for _, r := range results {
				if r.status == 200 {
					succeeded++
					eq(t, r.num("data", "refund_amount"), 1000000, "refund in the successful response")
				}
			}
			eq(t, succeeded, 1, "exactly one cancellation succeeds")
			eq(t, countOutcome(results, 409, "invalid_state"), 1, "the others are rejected")
			status, refund := paymentState(t, id)
			eq(t, status, "refunded", "payment")
			eq(t, refund, 1000000, "refund only once")
		}
	})
	t.Run("two bookings compete for one driver through a reassignment", func(t *testing.T) {
		resetDefaults(t)
		_, admin := newUser(t, "admin@example.com", "admin")
		_, customer := newUser(t, "budi@example.com", "customer")
		first, second := newDriver(t, "One"), newDriver(t, "Dua")
		target := newDriver(t, "Target")
		carA, carB := newCar(t, "ca", 100000, 50000), newCar(t, "cb", 100000, 50000)
		a := bookConfirmed(t, customer, carA, "with_driver", 5, 8)
		b := bookConfirmed(t, customer, carB, "with_driver", 6, 9)
		expectStatus(t, a, 201)
		expectStatus(t, b, 201)
		mustExec(t, "UPDATE drivers SET status = 'active'")
		_, _ = first, second
		ids := []int64{a.dbID("bookings"), b.dbID("bookings")}
		results := parallel(2, func(i int) response {
			return call(t, "PATCH", adminBookingPath(ids[i], "driver"), admin, map[string]any{"driver_id": publicOf("drivers", target)})
		})
		succeeded := 0
		for _, r := range results {
			if r.status == 200 {
				succeeded++
			}
		}
		eq(t, succeeded, 1, "only one may get the target driver")
		eq(t, countOutcome(results, 409, "driver_unavailable"), 1, "the others are rejected")
		assertNoOverlappingActiveBookings(t)
	})
}

func attachPickupNote(t *testing.T, id int64) {
	t.Helper()
	mustExec(t, "UPDATE bookings SET pickup_note_path = 'pickup-notes/test.jpg' WHERE id = $1", id)
}
