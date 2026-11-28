package app_test

import (
	"encoding/base64"
	"fmt"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

type payable struct {
	token     string
	userID    int64
	carID     int64
	bookingID int64
	code      string
	orderID   string
	gross     int64
}

var payableSequence atomic.Int64

func payPath(bookingID int64) string {
	return "/bookings/" + publicOf("bookings", bookingID) + "/pay"
}

func newPayable(t *testing.T, startOffset int) payable {
	t.Helper()
	n := payableSequence.Add(1)
	userID, token := newUser(t, fmt.Sprintf("payer%d@example.com", n), "customer")
	carID := newCar(t, fmt.Sprintf("payable-car-%d", n), 350000, 0)
	created := book(t, token, carID, "self_drive", startOffset, startOffset+3)
	expectStatus(t, created, 201)
	bookingID := created.dbID("bookings")
	paid := call(t, "POST", payPath(bookingID), token, nil)
	expectStatus(t, paid, 200)
	return payable{
		token: token, userID: userID, carID: carID, bookingID: bookingID,
		code: created.str("data", "code"), orderID: paid.str("data", "order_id"),
		gross: created.num("data", "total_amount"),
	}
}

func (p payable) notify(t *testing.T, transactionStatus, fraudStatus string) response {
	t.Helper()
	statusCode := "200"
	if transactionStatus == "pending" {
		statusCode = "201"
	}
	return notify(t, notificationFor(p.orderID, statusCode, fmt.Sprintf("%d.00", p.gross), transactionStatus, fraudStatus, "bank_transfer"))
}

func (p payable) paymentStatus(t *testing.T) string {
	t.Helper()
	return scalar[string](t, "SELECT status FROM payments WHERE order_id = $1", p.orderID)
}

func (p payable) bookingStatus(t *testing.T) string {
	t.Helper()
	return scalar[string](t, "SELECT status FROM bookings WHERE id = $1", p.bookingID)
}

func TestPaySuccess(t *testing.T) {
	resetDefaults(t)
	_, token := newUser(t, "budi@example.com", "customer")
	carID := newCar(t, "avanza", 350000, 0)
	created := book(t, token, carID, "self_drive", 5, 8)
	expectStatus(t, created, 201)
	id, code := created.dbID("bookings"), created.str("data", "code")

	r := call(t, "POST", payPath(id), token, map[string]any{"gross_amount": 1, "order_id": "EVIL"})
	expectStatus(t, r, 200)
	eq(t, r.str("data", "order_id"), code+"-1", "order_id")
	eq(t, r.str("data", "snap_token"), "snap-token-1", "snap_token")
	if !strings.HasPrefix(r.str("data", "redirect_url"), "https://") {
		t.Fatalf("wrong redirect_url: %s", r.str("data", "redirect_url"))
	}
	holdExpiry, _ := time.Parse(time.RFC3339Nano, created.str("data", "hold_expires_at"))
	paymentExpiry, _ := time.Parse(time.RFC3339Nano, r.str("data", "expires_at"))
	if !holdExpiry.Equal(paymentExpiry) {
		t.Fatalf("the payment expires_at %s must equal the hold %s", paymentExpiry, holdExpiry)
	}

	t.Run("the request to Midtrans uses server data", func(t *testing.T) {
		eq(t, fakeSnap.callCount(), 1, "number of Snap calls")
		sent := fakeSnap.lastCall()
		eq(t, sent.authorization, "Basic "+base64.StdEncoding.EncodeToString([]byte(testServerKey+":")), "Authorization")
		eq(t, nested(sent.body, "transaction_details", "order_id").(string), code+"-1", "order_id")
		eq(t, nested(sent.body, "transaction_details", "gross_amount").(float64), 1050000.0, "gross_amount comes from the booking total, not from the request body")
		eq(t, nested(sent.body, "customer_details", "email").(string), "budi@example.com", "email")
		eq(t, nested(sent.body, "expiry", "unit").(string), "minute", "unit expiry")
		duration := nested(sent.body, "expiry", "duration").(float64)
		if duration < 13 || duration > 15 {
			t.Fatalf("the expiry duration must follow the remaining hold (~14 minutes), got %v", duration)
		}
		if !regexp.MustCompile(`^\d{4}-\d\d-\d\d \d\d:\d\d:\d\d \+0700$`).MatchString(nested(sent.body, "expiry", "start_time").(string)) {
			t.Fatalf("wrong start_time format: %v", nested(sent.body, "expiry", "start_time"))
		}
	})
	t.Run("the payment is stored as pending", func(t *testing.T) {
		eq(t, scalar[string](t, "SELECT status FROM payments WHERE booking_id = $1", id), "pending", "status")
		eq(t, scalar[int64](t, "SELECT gross_amount FROM payments WHERE booking_id = $1", id), 1050000, "gross_amount")
		eq(t, scalar[string](t, "SELECT snap_token FROM payments WHERE booking_id = $1", id), "snap-token-1", "snap_token")
		eq(t, scalar[string](t, "SELECT status FROM bookings WHERE id = $1", id), "held", "the booking stays held")
	})
	t.Run("calling again reuses the same transaction", func(t *testing.T) {
		again := call(t, "POST", payPath(id), token, nil)
		expectStatus(t, again, 200)
		eq(t, again.str("data", "snap_token"), "snap-token-1", "snap_token")
		eq(t, again.str("data", "order_id"), code+"-1", "order_id")
		eq(t, fakeSnap.callCount(), 1, "Snap is not called again")
		eq(t, scalar[int](t, "SELECT count(*) FROM payments"), 1, "number of payments")
	})
}

func TestPayRetryCreatesNewOrder(t *testing.T) {
	reset(t)
	_, token := newUser(t, "budi@example.com", "customer")
	created := book(t, token, newCar(t, "avanza", 350000, 0), "self_drive", 5, 8)
	id, code := created.dbID("bookings"), created.str("data", "code")
	expectStatus(t, call(t, "POST", payPath(id), token, nil), 200)

	for attempt, status := range []string{"failed", "expired"} {
		mustExec(t, "UPDATE payments SET status = $1 WHERE booking_id = $2 AND status = 'pending'", status, id)
		r := call(t, "POST", payPath(id), token, nil)
		expectStatus(t, r, 200)
		eq(t, r.str("data", "order_id"), fmt.Sprintf("%s-%d", code, attempt+2), "new order_id")
		eq(t, r.str("data", "snap_token"), fmt.Sprintf("snap-token-%d", attempt+2), "new token")
	}
	eq(t, fakeSnap.callCount(), 3, "number of Snap calls")

	t.Run("a pending transaction past expires_at is not reused", func(t *testing.T) {
		mustExec(t, "UPDATE payments SET expires_at = now() - interval '1 minute' WHERE status = 'pending'")
		r := call(t, "POST", payPath(id), token, nil)
		expectStatus(t, r, 200)
		eq(t, r.str("data", "order_id"), code+"-4", "order_id")
	})
}

func TestPayRejections(t *testing.T) {
	reset(t)
	ownerID, owner := newUser(t, "budi@example.com", "customer")
	_, stranger := newUser(t, "sari@example.com", "customer")
	_, admin := newUser(t, "admin@example.com", "admin")
	_, management := newUser(t, "mgmt@example.com", "management")

	for _, status := range []string{"confirmed", "picked_up", "returned", "completed", "cancelled", "expired"} {
		t.Run("status "+status, func(t *testing.T) {
			id := insertBooking(t, ownerID, newCar(t, "car-"+status, 100000, 0), 10, 12, status)
			expectError(t, call(t, "POST", payPath(id), owner, nil), 409, "invalid_state")
		})
	}
	t.Run("hold has already lapsed", func(t *testing.T) {
		id := insertBooking(t, ownerID, newCar(t, "car-lapsed", 100000, 0), 10, 12, "held")
		expireHold(t, id)
		expectError(t, call(t, "POST", payPath(id), owner, nil), 410, "hold_expired")
	})
	t.Run("less than one minute of hold left", func(t *testing.T) {
		id := insertBooking(t, ownerID, newCar(t, "car-30s", 100000, 0), 10, 12, "held")
		mustExec(t, "UPDATE bookings SET hold_expires_at = now() + interval '30 seconds' WHERE id = $1", id)
		expectError(t, call(t, "POST", payPath(id), owner, nil), 410, "hold_expired")
	})
	t.Run("90 seconds of hold left uses a 1-minute expiry", func(t *testing.T) {
		id := insertBooking(t, ownerID, newCar(t, "car-90s", 100000, 0), 10, 12, "held")
		mustExec(t, "UPDATE bookings SET hold_expires_at = now() + interval '90 seconds' WHERE id = $1", id)
		expectStatus(t, call(t, "POST", payPath(id), owner, nil), 200)
		eq(t, nested(fakeSnap.lastCall().body, "expiry", "duration").(float64), 1.0, "duration")
	})
	t.Run("a zero bill cannot be paid", func(t *testing.T) {
		free := newCar(t, "gratis", 0, 0)
		created := book(t, owner, free, "self_drive", 20, 22)
		expectStatus(t, created, 201)
		expectError(t, call(t, "POST", payPath(created.dbID("bookings")), owner, nil), 409, "invalid_state")
	})
	t.Run("rejections neither call Midtrans nor create a payment", func(t *testing.T) {
		eq(t, fakeSnap.callCount(), 1, "only the 90-second scenario calls Snap")
		eq(t, scalar[int](t, "SELECT count(*) FROM payments"), 1, "number of payments")
	})

	held := insertBooking(t, ownerID, newCar(t, "car-access", 100000, 0), 30, 32, "held")
	t.Run("access", func(t *testing.T) {
		expectError(t, call(t, "POST", payPath(held), stranger, nil), 404, "not_found")
		expectError(t, call(t, "POST", payPath(99999), owner, nil), 404, "not_found")
		expectError(t, call(t, "POST", "/bookings/abc/pay", owner, nil), 404, "not_found")
		expectError(t, call(t, "POST", payPath(held), "", nil), 401, "unauthorized")
		expectError(t, call(t, "POST", payPath(held), admin, nil), 403, "forbidden")
		expectError(t, call(t, "POST", payPath(held), management, nil), 403, "forbidden")
	})
}

func TestPayProviderFailures(t *testing.T) {
	reset(t)
	_, token := newUser(t, "budi@example.com", "customer")
	created := book(t, token, newCar(t, "avanza", 350000, 0), "self_drive", 5, 8)
	id, code := created.dbID("bookings"), created.str("data", "code")

	failures := map[string]func(){
		"HTTP 500":             func() { fakeSnap.failNext(500) },
		"HTTP 401":             func() { fakeSnap.failNext(401) },
		"HTTP 400":             func() { fakeSnap.failNext(400) },
		"body is not JSON":     func() { fakeSnap.respondWith("not json") },
		"empty token":          func() { fakeSnap.respondWith(`{"token":"","redirect_url":"https://x"}`) },
		"missing redirect_url": func() { fakeSnap.respondWith(`{"token":"abc"}`) },
	}
	for name, setup := range failures {
		t.Run(name, func(t *testing.T) {
			setup()
			defer fakeSnap.recover()
			r := call(t, "POST", payPath(id), token, nil)
			expectError(t, r, 502, "payment_provider_error")
			eq(t, scalar[int](t, "SELECT count(*) FROM payments"), 0, "no payment is left behind")
			eq(t, scalar[string](t, "SELECT status FROM bookings WHERE id = $1", id), "held", "the booking stays held")
		})
	}
	t.Run("recovers after the provider returns to normal", func(t *testing.T) {
		r := call(t, "POST", payPath(id), token, nil)
		expectStatus(t, r, 200)
		eq(t, r.str("data", "order_id"), code+"-1", "the attempt number is not burned by a failure")
	})
}

func TestPayAfterCancelOrConfirm(t *testing.T) {
	reset(t)
	_, token := newUser(t, "budi@example.com", "customer")
	created := book(t, token, newCar(t, "avanza", 350000, 0), "self_drive", 5, 8)
	id := created.dbID("bookings")
	expectStatus(t, call(t, "POST", cancelPath(id), token, nil), 200)
	expectError(t, call(t, "POST", payPath(id), token, nil), 409, "invalid_state")
}

func TestConcurrentPayCreatesOneTransaction(t *testing.T) {
	reset(t)
	_, token := newUser(t, "budi@example.com", "customer")
	created := book(t, token, newCar(t, "avanza", 350000, 0), "self_drive", 5, 8)
	id := created.dbID("bookings")

	results := parallel(6, func(int) response {
		return call(t, "POST", payPath(id), token, nil)
	})
	for _, r := range results {
		expectStatus(t, r, 200)
		eq(t, r.str("data", "snap_token"), "snap-token-1", "all responses use the same token")
	}
	eq(t, fakeSnap.callCount(), 1, "Midtrans is called only once")
	eq(t, scalar[int](t, "SELECT count(*) FROM payments"), 1, "number of payments")
}
