package app_test

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	"go-rent/api/internal/booking"
)

func newSweeper() *booking.Service {
	return booking.NewService(booking.NewRepository(testPool))
}

func TestExpireStaleHolds(t *testing.T) {
	reset(t)
	ctx := context.Background()
	service := newSweeper()
	userID, token := newUser(t, "budi@example.com", "customer")

	stale := make([]int64, 3)
	for index := range stale {
		stale[index] = insertBooking(t, userID, newCar(t, fmt.Sprintf("stale-%d", index), 100000, 0), 5, 7, "held")
		expireHold(t, stale[index])
	}
	live := insertBooking(t, userID, newCar(t, "live", 100000, 0), 5, 7, "held")
	confirmed := insertBooking(t, userID, newCar(t, "confirmed", 100000, 0), 5, 7, "confirmed")
	completed := insertBooking(t, userID, newCar(t, "completed", 100000, 0), 5, 7, "completed")
	almost := insertBooking(t, userID, newCar(t, "almost", 100000, 0), 5, 7, "held")
	mustExec(t, "UPDATE bookings SET hold_expires_at = now() + interval '1 minute' WHERE id = $1", almost)
	justLapsed := insertBooking(t, userID, newCar(t, "just-lapsed", 100000, 0), 5, 7, "held")
	mustExec(t, "UPDATE bookings SET hold_expires_at = now() - interval '1 millisecond' WHERE id = $1", justLapsed)

	expired, err := service.ExpireStaleHolds(ctx)
	if err != nil {
		t.Fatal(err)
	}
	eq(t, expired, 4, "the three stale holds and the one that lapsed a millisecond ago")

	for _, id := range append(stale, justLapsed) {
		eq(t, scalar[string](t, "SELECT status FROM bookings WHERE id = $1", id), "expired", "stale hold")
		eq(t, eventCount(t, id, "held", "expired"), 1, "one event per expiry")
		eq(t, scalar[string](t, "SELECT note FROM booking_events WHERE booking_id = $1 AND to_status = 'expired'", id), "hold expired", "event note")
	}
	for id, want := range map[int64]string{live: "held", almost: "held", confirmed: "confirmed", completed: "completed"} {
		eq(t, scalar[string](t, "SELECT status FROM bookings WHERE id = $1", id), want, "untouched booking")
		eq(t, eventCount(t, id, "held", "expired"), 0, "no event for an untouched booking")
	}

	t.Run("is idempotent", func(t *testing.T) {
		again, err := service.ExpireStaleHolds(ctx)
		if err != nil {
			t.Fatal(err)
		}
		eq(t, again, 0, "nothing left to expire")
		eq(t, eventCount(t, stale[0], "held", "expired"), 1, "no duplicate events")
	})
	t.Run("the customer sees the real status through the API", func(t *testing.T) {
		eq(t, call(t, "GET", detailPath(stale[0]), token, nil).str("data", "status"), "expired", "status in the customer detail")
		list := call(t, "GET", "/bookings?status=expired", token, nil)
		eq(t, list.num("meta", "total"), 4, "expired bookings in the list")
	})
	t.Run("the freed schedule can be booked again", func(t *testing.T) {
		carID := scalar[int64](t, "SELECT car_id FROM bookings WHERE id = $1", stale[0])
		expectStatus(t, book(t, token, carID, "self_drive", 5, 7), 201)
	})
	t.Run("an empty table is fine", func(t *testing.T) {
		reset(t)
		expired, err := service.ExpireStaleHolds(ctx)
		if err != nil {
			t.Fatal(err)
		}
		eq(t, expired, 0, "nothing to do")
	})
	t.Run("fails cleanly when the context is cancelled", func(t *testing.T) {
		cancelled, cancel := context.WithCancel(ctx)
		cancel()
		if _, err := service.ExpireStaleHolds(cancelled); err == nil {
			t.Fatal("a cancelled context must return an error")
		}
	})
}

func TestExpireStaleHoldsHandlesManyAndConcurrentSweeps(t *testing.T) {
	reset(t)
	ctx := context.Background()
	userID, _ := newUser(t, "budi@example.com", "customer")
	for index := 0; index < 60; index++ {
		id := insertBooking(t, userID, newCar(t, fmt.Sprintf("car-%d", index), 100000, 0), 5, 7, "held")
		expireHold(t, id)
	}

	var total int
	var counter sync.Mutex
	results := parallel(6, func(int) response {
		expired, err := newSweeper().ExpireStaleHolds(ctx)
		if err != nil {
			t.Errorf("concurrent sweep failed: %v", err)
		}
		counter.Lock()
		total += expired
		counter.Unlock()
		return response{}
	})
	_ = results
	eq(t, total, 60, "every hold is expired exactly once across all sweepers")
	eq(t, scalar[int](t, "SELECT count(*) FROM bookings WHERE status = 'expired'"), 60, "expired bookings")
	eq(t, scalar[int](t, "SELECT count(*) FROM booking_events WHERE from_status = 'held' AND to_status = 'expired'"), 60, "one event each")
}

func TestExpiredHoldThenLatePayment(t *testing.T) {
	reset(t)
	p := newPayable(t, 5)
	expireHold(t, p.bookingID)
	expired, err := newSweeper().ExpireStaleHolds(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	eq(t, expired, 1, "swept")
	eq(t, p.bookingStatus(t), "expired", "booking after the sweep")

	expectStatus(t, p.notify(t, "settlement", "accept"), 200)
	eq(t, p.bookingStatus(t), "confirmed", "a late payment re-confirms a free schedule")
	eq(t, eventCount(t, p.bookingID, "expired", "confirmed"), 1, "event")
}

func TestHoldSweeperRunsInTheBackground(t *testing.T) {
	reset(t)
	userID, _ := newUser(t, "budi@example.com", "customer")
	before := insertBooking(t, userID, newCar(t, "before-start", 100000, 0), 5, 7, "held")
	expireHold(t, before)

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		newSweeper().RunHoldSweeper(ctx, 20*time.Millisecond)
		close(done)
	}()

	waitForStatus := func(id int64, want string) {
		t.Helper()
		deadline := time.Now().Add(3 * time.Second)
		for time.Now().Before(deadline) {
			if scalar[string](t, "SELECT status FROM bookings WHERE id = $1", id) == want {
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatalf("booking %d never became %s", id, want)
	}
	waitForStatus(before, "expired")

	later := insertBooking(t, userID, newCar(t, "after-start", 100000, 0), 5, 7, "held")
	expireHold(t, later)
	waitForStatus(later, "expired")

	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("the sweeper must stop when its context is cancelled")
	}
}

func TestHoldSweeperStopsImmediatelyWhenAlreadyCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	done := make(chan struct{})
	go func() {
		newSweeper().RunHoldSweeper(ctx, time.Hour)
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("must return promptly")
	}
}
