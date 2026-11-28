package app_test

import (
	"fmt"
	"testing"
)

func cancelPath(id int64) string {
	return "/bookings/" + publicOf("bookings", id) + "/cancel"
}

func paymentState(t *testing.T, bookingID int64) (string, int64) {
	t.Helper()
	status := scalar[string](t, "SELECT status FROM payments WHERE booking_id = $1 ORDER BY id DESC LIMIT 1", bookingID)
	refund := scalar[int64](t, "SELECT refund_amount FROM payments WHERE booking_id = $1 ORDER BY id DESC LIMIT 1", bookingID)
	return status, refund
}

func TestCancelHeldBooking(t *testing.T) {
	reset(t)
	userID, token := newUser(t, "budi@example.com", "customer")
	carID := newCar(t, "avanza", 350000, 0)
	created := book(t, token, carID, "self_drive", 5, 8)
	expectStatus(t, created, 201)
	id := created.dbID("bookings")

	r := call(t, "POST", cancelPath(id), token, nil)
	expectStatus(t, r, 200)
	eq(t, r.str("data", "status"), "cancelled", "status")
	eq(t, r.num("data", "refund_amount"), 0, "refund_amount")
	eq(t, eventCount(t, id, "held", "cancelled"), 1, "event held->cancelled")
	eq(t, scalar[int64](t, "SELECT cancelled_by FROM bookings WHERE id = $1", id), userID, "cancelled_by")
	eq(t, scalar[bool](t, "SELECT cancelled_at IS NOT NULL FROM bookings WHERE id = $1", id), true, "cancelled_at is filled in")
	eq(t, scalar[int64](t, "SELECT actor_id FROM booking_events WHERE booking_id = $1 AND to_status = 'cancelled'", id), userID, "actor event")

	t.Run("cancelling twice is rejected", func(t *testing.T) {
		expectError(t, call(t, "POST", cancelPath(id), token, nil), 409, "invalid_state")
		eq(t, eventCount(t, id, "held", "cancelled"), 1, "no event was added")
	})
	t.Run("the schedule is free again", func(t *testing.T) {
		expectStatus(t, book(t, token, carID, "self_drive", 5, 8), 201)
	})
	t.Run("a hold that has lapsed can still be cancelled", func(t *testing.T) {
		other := newCar(t, "brio", 100000, 0)
		stale := book(t, token, other, "self_drive", 5, 8)
		expectStatus(t, stale, 201)
		expireHold(t, stale.dbID("bookings"))
		expectStatus(t, call(t, "POST", cancelPath(stale.dbID("bookings")), token, nil), 200)
	})
}

func TestCancelConfirmedRefundTiers(t *testing.T) {
	resetDefaults(t)
	_, token := newUser(t, "budi@example.com", "customer")

	cases := []struct {
		daysBefore int
		wantRefund int64
	}{
		{30, 1000000}, {7, 1000000}, {4, 1000000}, {3, 1000000},
		{2, 500000}, {1, 500000},
	}
	for _, tc := range cases {
		t.Run(fmt.Sprintf("%d days before the start", tc.daysBefore), func(t *testing.T) {
			carID := newCar(t, fmt.Sprintf("car-%d", tc.daysBefore), 100000, 0)
			id := confirmedBooking(t, token, carID, tc.daysBefore, tc.daysBefore+2, 1000000)

			r := call(t, "POST", cancelPath(id), token, nil)
			expectStatus(t, r, 200)
			eq(t, r.str("data", "status"), "cancelled", "status")
			eq(t, r.num("data", "refund_amount"), tc.wantRefund, "refund in the response")

			status, refund := paymentState(t, id)
			eq(t, status, "refunded", "payment status")
			eq(t, refund, tc.wantRefund, "refund_amount is stored")
			eq(t, eventCount(t, id, "confirmed", "cancelled"), 1, "event confirmed->cancelled")
		})
	}
}

func TestCancelRefundRounding(t *testing.T) {
	resetDefaults(t)
	_, token := newUser(t, "budi@example.com", "customer")
	cases := []struct {
		name       string
		daysBefore int
		gross      int64
		want       int64
	}{
		{"50% rounded down", 1, 1000001, 500000},
		{"50% of 1 rupiah becomes 0", 1, 1, 0},
		{"100% full without rounding", 5, 999, 999},
		{"a large value does not overflow", 1, 9000000000000, 4500000000000},
	}
	for index, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			carID := newCar(t, fmt.Sprintf("round-%d", index), 100000, 0)
			id := confirmedBooking(t, token, carID, tc.daysBefore, tc.daysBefore+2, tc.gross)
			r := call(t, "POST", cancelPath(id), token, nil)
			expectStatus(t, r, 200)
			eq(t, r.num("data", "refund_amount"), tc.want, "refund")
			_, stored := paymentState(t, id)
			eq(t, stored, tc.want, "refund is stored")
		})
	}
}

func TestCancelConfirmedWithoutPaidPayment(t *testing.T) {
	reset(t)
	userID, token := newUser(t, "budi@example.com", "customer")

	t.Run("no payment at all", func(t *testing.T) {
		id := insertBooking(t, userID, newCar(t, "no-payment", 100000, 0), 5, 7, "confirmed")
		r := call(t, "POST", cancelPath(id), token, nil)
		expectStatus(t, r, 200)
		eq(t, r.num("data", "refund_amount"), 0, "refund")
	})
	for _, status := range []string{"pending", "failed", "expired"} {
		t.Run("payment "+status+" is not refunded", func(t *testing.T) {
			id := insertBooking(t, userID, newCar(t, "payment-"+status, 100000, 0), 5, 7, "confirmed")
			addPayment(t, id, 700000, status)
			r := call(t, "POST", cancelPath(id), token, nil)
			expectStatus(t, r, 200)
			eq(t, r.num("data", "refund_amount"), 0, "refund")
			stored, refund := paymentState(t, id)
			eq(t, stored, status, "the payment status is unchanged")
			eq(t, refund, 0, "refund_amount is unchanged")
		})
	}
}

func TestCancelAfterRentalStarted(t *testing.T) {
	reset(t)
	userID, token := newUser(t, "budi@example.com", "customer")

	cases := map[string][2]int{
		"starts today":               {0, 2},
		"started yesterday":          {-1, 2},
		"already running for 5 days": {-5, 3},
	}
	for name, w := range cases {
		t.Run(name, func(t *testing.T) {
			id := insertBooking(t, userID, newCar(t, "car-"+name, 100000, 0), w[0], w[1], "confirmed")
			addPayment(t, id, 500000, "paid")
			expectError(t, call(t, "POST", cancelPath(id), token, nil), 409, "invalid_state")
			eq(t, scalar[string](t, "SELECT status FROM bookings WHERE id = $1", id), "confirmed", "status stays")
			stored, refund := paymentState(t, id)
			eq(t, stored, "paid", "the payment is unchanged")
			eq(t, refund, 0, "no refund")
			eq(t, eventCount(t, id, "confirmed", "cancelled"), 0, "no event")
		})
	}
}

func TestCancelNonCancellableStatuses(t *testing.T) {
	reset(t)
	userID, token := newUser(t, "budi@example.com", "customer")
	for _, status := range []string{"picked_up", "returned", "completed", "cancelled", "expired"} {
		t.Run(status, func(t *testing.T) {
			id := insertBooking(t, userID, newCar(t, "car-"+status, 100000, 0), 10, 12, status)
			expectError(t, call(t, "POST", cancelPath(id), token, nil), 409, "invalid_state")
			eq(t, scalar[string](t, "SELECT status FROM bookings WHERE id = $1", id), status, "status stays")
		})
	}
}

func TestCancelOwnershipAndIDs(t *testing.T) {
	reset(t)
	ownerID, owner := newUser(t, "budi@example.com", "customer")
	_, stranger := newUser(t, "sari@example.com", "customer")
	_, admin := newUser(t, "admin@example.com", "admin")
	id := insertBooking(t, ownerID, newCar(t, "avanza", 100000, 0), 10, 12, "held")

	t.Run("someone else's booking answers 404 and is unchanged", func(t *testing.T) {
		expectError(t, call(t, "POST", cancelPath(id), stranger, nil), 404, "not_found")
		eq(t, scalar[string](t, "SELECT status FROM bookings WHERE id = $1", id), "held", "status")
	})
	t.Run("id does not exist or is invalid", func(t *testing.T) {
		for _, raw := range []string{"99999", "0", "-1", "abc", "1.5", "99999999999999999999"} {
			expectError(t, call(t, "POST", "/bookings/"+raw+"/cancel", owner, nil), 404, "not_found")
		}
	})
	t.Run("an admin must not pass through a customer route", func(t *testing.T) {
		expectError(t, call(t, "POST", cancelPath(id), admin, nil), 403, "forbidden")
	})
	t.Run("the owner succeeds", func(t *testing.T) {
		expectStatus(t, call(t, "POST", cancelPath(id), owner, nil), 200)
	})
}
