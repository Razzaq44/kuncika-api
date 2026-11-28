package app_test

import (
	"fmt"
	"sync"
	"testing"
)

func parallel(count int, fn func(index int) response) []response {
	results := make([]response, count)
	start := make(chan struct{})
	var group sync.WaitGroup
	for index := range count {
		group.Add(1)
		go func() {
			defer group.Done()
			<-start
			results[index] = fn(index)
		}()
	}
	close(start)
	group.Wait()
	return results
}

func countOutcome(results []response, status int, code string) int {
	total := 0
	for _, r := range results {
		if r.status == status && r.str("error", "code") == code {
			total++
		}
	}
	return total
}

func tokens(t *testing.T, count int) []string {
	t.Helper()
	out := make([]string, count)
	for index := range out {
		_, out[index] = newUser(t, fmt.Sprintf("user%d@example.com", index), "customer")
	}
	return out
}

func assertNoOverlappingActiveBookings(t *testing.T) {
	t.Helper()
	carOverlaps := scalar[int](t,
		`SELECT count(*) FROM bookings a JOIN bookings b ON a.id < b.id AND a.car_id = b.car_id AND a.period && b.period
		 WHERE a.status IN ('held', 'confirmed', 'picked_up') AND b.status IN ('held', 'confirmed', 'picked_up')`)
	eq(t, carOverlaps, 0, "overlapping booking pairs for a car")
	driverOverlaps := scalar[int](t,
		`SELECT count(*) FROM bookings a JOIN bookings b ON a.id < b.id AND a.driver_id = b.driver_id AND a.period && b.period
		 WHERE a.status IN ('held', 'confirmed', 'picked_up') AND b.status IN ('held', 'confirmed', 'picked_up')`)
	eq(t, driverOverlaps, 0, "overlapping booking pairs for a driver")
}

func TestConcurrentBookingSameCar(t *testing.T) {
	reset(t)
	carID := newCar(t, "avanza", 350000, 0)
	users := tokens(t, 12)

	results := parallel(len(users), func(i int) response {
		return book(t, users[i], carID, "self_drive", 5, 8)
	})
	eq(t, countOutcome(results, 201, ""), 1, "number of successes")
	eq(t, countOutcome(results, 409, "car_unavailable"), len(users)-1, "number of car_unavailable")
	eq(t, scalar[int](t, "SELECT count(*) FROM bookings WHERE status = 'held'"), 1, "bookings in the database")
	eq(t, scalar[int](t, "SELECT count(*) FROM booking_events"), 1, "events in the database")
}

func TestConcurrentBookingOverlappingWindows(t *testing.T) {
	reset(t)
	carID := newCar(t, "avanza", 350000, 0)
	users := tokens(t, 16)

	results := parallel(len(users), func(i int) response {
		return book(t, users[i], carID, "self_drive", 5+i%6, 8+i%6)
	})
	for _, r := range results {
		if r.status != 201 && r.str("error", "code") != "car_unavailable" {
			t.Fatalf("unexpected result: %d %v", r.status, r.body)
		}
	}
	if countOutcome(results, 201, "") < 1 {
		t.Fatal("at least one booking must succeed")
	}
	assertNoOverlappingActiveBookings(t)
}

func TestConcurrentDriverAllocation(t *testing.T) {
	reset(t)
	newDriver(t, "Andi")
	newDriver(t, "Budi")
	users := tokens(t, 6)
	cars := make([]int64, len(users))
	for i := range cars {
		cars[i] = newCar(t, fmt.Sprintf("car-%d", i), 100000, 50000)
	}

	results := parallel(len(users), func(i int) response {
		return book(t, users[i], cars[i], "with_driver", 5, 8)
	})
	eq(t, countOutcome(results, 201, ""), 2, "as many successes as there are drivers")
	eq(t, countOutcome(results, 409, "driver_unavailable"), 4, "driver_unavailable")
	eq(t, scalar[int](t, "SELECT count(DISTINCT driver_id) FROM bookings WHERE status = 'held'"), 2, "different drivers")
	assertNoOverlappingActiveBookings(t)
}

func TestConcurrentHoldLimitPerUser(t *testing.T) {
	reset(t)
	_, token := newUser(t, "budi@example.com", "customer")
	cars := make([]int64, 8)
	for i := range cars {
		cars[i] = newCar(t, fmt.Sprintf("car-%d", i), 100000, 0)
	}

	results := parallel(len(cars), func(i int) response {
		return book(t, token, cars[i], "self_drive", 5, 7)
	})
	eq(t, countOutcome(results, 201, ""), 3, "successes must not exceed the hold limit")
	eq(t, countOutcome(results, 409, "hold_limit_reached"), 5, "hold_limit_reached")
	eq(t, scalar[int](t, "SELECT count(*) FROM bookings WHERE status = 'held'"), 3, "active holds in the database")
}

func TestConcurrentCancelRefundsOnce(t *testing.T) {
	resetDefaults(t)
	_, token := newUser(t, "budi@example.com", "customer")
	carID := newCar(t, "avanza", 350000, 0)
	id := confirmedBooking(t, token, carID, 10, 12, 1000000)

	results := parallel(8, func(int) response {
		return call(t, "POST", cancelPath(id), token, nil)
	})
	eq(t, countOutcome(results, 409, "invalid_state"), 7, "rejected")
	succeeded := 0
	for _, r := range results {
		if r.status == 200 {
			succeeded++
			eq(t, r.num("data", "refund_amount"), 1000000, "refund in the successful response")
		}
	}
	eq(t, succeeded, 1, "number of successes")
	status, refund := paymentState(t, id)
	eq(t, status, "refunded", "payment status")
	eq(t, refund, 1000000, "refund only once")
	eq(t, eventCount(t, id, "confirmed", "cancelled"), 1, "event")
}

func TestConcurrentCancelAndRebook(t *testing.T) {
	reset(t)
	_, owner := newUser(t, "budi@example.com", "customer")
	users := tokens(t, 5)
	carID := newCar(t, "avanza", 350000, 0)
	created := book(t, owner, carID, "self_drive", 5, 8)
	expectStatus(t, created, 201)
	id := created.dbID("bookings")

	parallel(1+len(users), func(i int) response {
		if i == 0 {
			return call(t, "POST", cancelPath(id), owner, nil)
		}
		return book(t, users[i-1], carID, "self_drive", 5, 8)
	})
	assertNoOverlappingActiveBookings(t)
	if scalar[int](t, "SELECT count(*) FROM bookings WHERE status = 'held'") > 1 {
		t.Fatal("there must not be more than one active hold on the same schedule")
	}
}

func TestConcurrentRegisterSameEmail(t *testing.T) {
	reset(t)
	results := parallel(8, func(int) response {
		return call(t, "POST", "/auth/register", "", map[string]any{
			"email": "same@example.com", "password": testPass, "full_name": "Same",
		})
	})
	eq(t, countOutcome(results, 201, ""), 1, "success")
	eq(t, countOutcome(results, 409, "email_taken"), 7, "email_taken")
	eq(t, scalar[int](t, "SELECT count(*) FROM users"), 1, "number of users")
}

func TestConcurrentRefreshTokenIsSingleUse(t *testing.T) {
	reset(t)
	newUser(t, "budi@example.com", "customer")
	_, refresh := loginPair(t, "budi@example.com")

	results := parallel(8, func(int) response {
		return call(t, "POST", "/auth/refresh", "", map[string]any{"refresh_token": refresh})
	})
	eq(t, countOutcome(results, 401, "unauthorized"), 7, "rejected")
	succeeded := 0
	for _, r := range results {
		if r.status == 200 {
			succeeded++
		}
	}
	eq(t, succeeded, 1, "a refresh token may only be used once")
}
