package app_test

import (
	"context"
	"strings"
	"testing"

	"go-rent/api/internal/booking"
)

func bookWithKey(t *testing.T, token, key string, carID int64, rentalType string, startOffset, endOffset int) response {
	t.Helper()
	headers := map[string]string{}
	if key != "" {
		headers["Idempotency-Key"] = key
	}
	return callWith(t, "POST", "/bookings", token, headers, map[string]any{
		"car_id": publicOf("cars", carID), "rental_type": rentalType,
		"start_date": day(startOffset), "end_date": day(endOffset),
	})
}

func bookingRows(t *testing.T) int {
	t.Helper()
	return scalar[int](t, "SELECT count(*) FROM bookings")
}

func TestIdempotentBookingReplay(t *testing.T) {
	reset(t)
	_, token := newUser(t, "budi@example.com", "customer")
	carID := newCar(t, "avanza", 400000, 0)

	first := bookWithKey(t, token, "key-00000001", carID, "self_drive", 5, 7)
	expectStatus(t, first, 201)
	eq(t, first.header.Get("Idempotent-Replayed"), "", "the first request is not a replay")

	replay := bookWithKey(t, token, "key-00000001", carID, "self_drive", 5, 7)
	expectStatus(t, replay, 201)
	eq(t, replay.header.Get("Idempotent-Replayed"), "true", "replay header")
	eq(t, replay.str("data", "code"), first.str("data", "code"), "same booking code")
	eq(t, replay.dbID("bookings"), first.dbID("bookings"), "same booking id")
	eq(t, bookingRows(t), 1, "only one booking exists")

	again := bookWithKey(t, token, "key-00000001", carID, "self_drive", 5, 7)
	eq(t, again.str("data", "code"), first.str("data", "code"), "any number of replays")
	eq(t, bookingRows(t), 1, "still one booking")

	t.Run("a different payload with the same key is rejected", func(t *testing.T) {
		for name, other := range map[string]response{
			"dates":       bookWithKey(t, token, "key-00000001", carID, "self_drive", 5, 8),
			"start":       bookWithKey(t, token, "key-00000001", carID, "self_drive", 6, 7),
			"rental type": bookWithKey(t, token, "key-00000001", carID, "with_driver", 5, 7),
			"car":         bookWithKey(t, token, "key-00000001", newCar(t, "brio", 300000, 0), "self_drive", 5, 7),
		} {
			expectStatus(t, other, 422)
			eq(t, other.str("error", "code"), "idempotency_key_reuse", name)
		}
		eq(t, bookingRows(t), 1, "nothing was created")
	})
	t.Run("the replay reflects the current state of the booking", func(t *testing.T) {
		expectStatus(t, call(t, "POST", detailPath(first.dbID("bookings"))+"/cancel", token, nil), 200)
		after := bookWithKey(t, token, "key-00000001", carID, "self_drive", 5, 7)
		expectStatus(t, after, 201)
		eq(t, after.str("data", "status"), "cancelled", "status after cancelling")
		eq(t, bookingRows(t), 1, "no new booking after a cancel")
	})
}

func TestIdempotencyKeyFormat(t *testing.T) {
	reset(t)
	_, token := newUser(t, "budi@example.com", "customer")
	carID := newCar(t, "avanza", 400000, 0)

	for name, key := range map[string]string{
		"too short":     "short12",
		"too long":      strings.Repeat("a", 65),
		"space":         "has space 1234",
		"slash":         "abc/def/ghi/jkl",
		"unicode":       "kunci-é-12345",
		"quote":         "key'--123456",
		"only 7 digits": "1234567",
	} {
		resp := bookWithKey(t, token, key, carID, "self_drive", 5, 7)
		expectStatus(t, resp, 400)
		eq(t, resp.str("error", "code"), "invalid_request", name)
	}
	eq(t, bookingRows(t), 0, "no booking for a bad key")

	for _, key := range map[string]string{
		"minimum length": "12345678",
		"maximum length": strings.Repeat("a", 64),
		"mixed":          "Ab_-12345",
	} {
		reset(t)
		_, token := newUser(t, "budi@example.com", "customer")
		expectStatus(t, bookWithKey(t, token, key, newCar(t, "avanza", 400000, 0), "self_drive", 5, 7), 201)
	}
}

func TestIdempotencyWithoutKeyKeepsOldBehaviour(t *testing.T) {
	reset(t)
	_, token := newUser(t, "budi@example.com", "customer")
	carID := newCar(t, "avanza", 400000, 0)
	expectStatus(t, book(t, token, carID, "self_drive", 5, 7), 201)
	second := book(t, token, carID, "self_drive", 5, 7)
	expectStatus(t, second, 409)
	eq(t, second.str("error", "code"), "car_unavailable", "an identical request without a key conflicts")
	eq(t, scalar[int](t, "SELECT count(*) FROM idempotency_keys"), 0, "no key stored")
}

func TestIdempotencyFailedAttemptsAreNotStored(t *testing.T) {
	reset(t)
	userID, token := newUser(t, "budi@example.com", "customer")
	other, _ := newUser(t, "ani@example.com", "customer")
	carID := newCar(t, "avanza", 400000, 0)
	blocker := insertBooking(t, other, carID, 5, 7, "confirmed")

	failed := bookWithKey(t, token, "retry-key-001", carID, "self_drive", 5, 7)
	expectStatus(t, failed, 409)
	eq(t, scalar[int](t, "SELECT count(*) FROM idempotency_keys"), 0, "a failed attempt is not remembered")

	mustExec(t, "UPDATE bookings SET status = 'cancelled' WHERE id = $1", blocker)
	retried := bookWithKey(t, token, "retry-key-001", carID, "self_drive", 5, 7)
	expectStatus(t, retried, 201)
	eq(t, retried.header.Get("Idempotent-Replayed"), "", "the retry is a fresh booking")
	eq(t, scalar[int](t, "SELECT count(*) FROM bookings WHERE user_id = $1", userID), 1, "one booking")
}

func TestIdempotencyKeysAreScopedPerUser(t *testing.T) {
	reset(t)
	_, budi := newUser(t, "budi@example.com", "customer")
	_, ani := newUser(t, "ani@example.com", "customer")
	carA := newCar(t, "avanza", 400000, 0)
	carB := newCar(t, "brio", 300000, 0)

	first := bookWithKey(t, budi, "shared-key-01", carA, "self_drive", 5, 7)
	second := bookWithKey(t, ani, "shared-key-01", carB, "self_drive", 5, 7)
	expectStatus(t, first, 201)
	expectStatus(t, second, 201)
	eq(t, second.header.Get("Idempotent-Replayed"), "", "another user's key is independent")
	eq(t, first.dbID("bookings") == second.dbID("bookings"), false, "different bookings")
}

func TestIdempotencyParallelRequestsCreateOneBooking(t *testing.T) {
	reset(t)
	_, token := newUser(t, "budi@example.com", "customer")
	carID := newCar(t, "avanza", 400000, 0)

	results := parallel(8, func(int) response {
		return bookWithKey(t, token, "parallel-key-1", carID, "self_drive", 5, 7)
	})
	replays := 0
	for _, result := range results {
		expectStatus(t, result, 201)
		if result.header.Get("Idempotent-Replayed") == "true" {
			replays++
		}
	}
	eq(t, replays, 7, "exactly one request created the booking")
	eq(t, bookingRows(t), 1, "one booking row")
	eq(t, scalar[int](t, "SELECT count(*) FROM idempotency_keys"), 1, "one key row")
}

func TestPurgeIdempotencyKeys(t *testing.T) {
	reset(t)
	_, token := newUser(t, "budi@example.com", "customer")
	oldBooking := bookWithKey(t, token, "old-key-0001", newCar(t, "avanza", 400000, 0), "self_drive", 5, 7)
	bookWithKey(t, token, "new-key-0001", newCar(t, "brio", 300000, 0), "self_drive", 5, 7)
	mustExec(t, "UPDATE idempotency_keys SET created_at = now() - interval '25 hours' WHERE key = 'old-key-0001'")

	purged, err := booking.NewService(booking.NewRepository(testPool)).PurgeIdempotencyKeys(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	eq(t, purged, 1, "only the old key is purged")
	eq(t, scalar[int](t, "SELECT count(*) FROM idempotency_keys"), 1, "recent key stays")
	eq(t, bookingRows(t), 2, "purging keys never deletes bookings")
	eq(t, oldBooking.dbID("bookings") > 0, true, "booking existed")

}
