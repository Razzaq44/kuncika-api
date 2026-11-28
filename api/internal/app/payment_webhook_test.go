package app_test

import (
	"fmt"
	"strings"
	"testing"
)

func notificationCount(t *testing.T) int {
	t.Helper()
	return scalar[int](t, "SELECT count(*) FROM payment_notifications")
}

func TestWebhookRejectsBadRequests(t *testing.T) {
	reset(t)
	p := newPayable(t, 5)
	gross := fmt.Sprintf("%d.00", p.gross)
	good := func() map[string]any {
		return notificationFor(p.orderID, "200", gross, "settlement", "accept", "bank_transfer")
	}

	forbidden := map[string]map[string]any{
		"wrong signature":                    func() map[string]any { m := good(); m["signature_key"] = "abc"; return m }(),
		"blank signature":                    func() map[string]any { m := good(); m["signature_key"] = ""; return m }(),
		"without a signature":                func() map[string]any { m := good(); delete(m, "signature_key"); return m }(),
		"signed with the server key":         notificationSignedWith(testServerKey, p.orderID, "200", gross, "settlement", "accept", "bank_transfer"),
		"signed with another key":            notificationSignedWith("other-key", p.orderID, "200", gross, "settlement", "accept", "bank_transfer"),
		"gross_amount changed after signing": func() map[string]any { m := good(); m["gross_amount"] = "1.00"; return m }(),
		"order_id changed after signing":     func() map[string]any { m := good(); m["order_id"] = p.orderID + "x"; return m }(),
		"status_code changed":                func() map[string]any { m := good(); m["status_code"] = "201"; return m }(),
	}
	for name, payload := range forbidden {
		t.Run("403 "+name, func(t *testing.T) {
			expectError(t, notify(t, payload), 403, "forbidden")
		})
	}

	malformed := map[string]any{
		"broken json":          "{",
		"empty body":           "",
		"array":                "[]",
		"blank order_id":       map[string]any{"order_id": ""},
		"without order_id":     map[string]any{"foo": "bar"},
		"numeric gross_amount": map[string]any{"order_id": p.orderID, "gross_amount": 1050000, "status_code": "200"},
	}
	for name, payload := range malformed {
		t.Run("400 "+name, func(t *testing.T) {
			var body any = payload
			if text, ok := payload.(string); ok && text == "" {
				body = nil
			}
			expectError(t, call(t, "POST", "/webhooks/midtrans", "", body), 400, "invalid_request")
		})
	}

	t.Run("the rejection changes nothing", func(t *testing.T) {
		eq(t, p.paymentStatus(t), "pending", "payment")
		eq(t, p.bookingStatus(t), "held", "booking")
		eq(t, notificationCount(t), 0, "the notification is not recorded")
	})
	t.Run("an upper-case signature is still accepted", func(t *testing.T) {
		payload := good()
		payload["signature_key"] = strings.ToUpper(payload["signature_key"].(string))
		expectStatus(t, notify(t, payload), 200)
		eq(t, p.paymentStatus(t), "paid", "payment")
	})
}

func TestWebhookStatusMapping(t *testing.T) {
	reset(t)
	cases := []struct {
		name, transactionStatus, fraud string
		wantPayment, wantBooking       string
	}{
		{"settlement", "settlement", "", "paid", "confirmed"},
		{"settlement accept", "settlement", "accept", "paid", "confirmed"},
		{"settlement in capital letters", "SETTLEMENT", "ACCEPT", "paid", "confirmed"},
		{"settlement fraud deny", "settlement", "deny", "failed", "held"},
		{"capture accept", "capture", "accept", "paid", "confirmed"},
		{"capture challenge", "capture", "challenge", "pending", "held"},
		{"capture without fraud_status", "capture", "", "pending", "held"},
		{"capture deny", "capture", "deny", "failed", "held"},
		{"pending", "pending", "", "pending", "held"},
		{"authorize", "authorize", "", "pending", "held"},
		{"deny", "deny", "", "failed", "held"},
		{"cancel", "cancel", "", "failed", "held"},
		{"failure", "failure", "", "failed", "held"},
		{"expire", "expire", "", "expired", "held"},
		{"refund is ignored", "refund", "", "pending", "held"},
		{"partial_refund is ignored", "partial_refund", "", "pending", "held"},
		{"chargeback is ignored", "chargeback", "", "pending", "held"},
		{"an unknown status is ignored", "weird", "", "pending", "held"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := newPayable(t, 5)
			expectStatus(t, p.notify(t, tc.transactionStatus, tc.fraud), 200)
			eq(t, p.paymentStatus(t), tc.wantPayment, "payment status")
			eq(t, p.bookingStatus(t), tc.wantBooking, "booking status")
		})
	}
}

func TestWebhookPaidConfirmsBooking(t *testing.T) {
	reset(t)
	p := newPayable(t, 5)
	r := notify(t, notificationFor(p.orderID, "200", fmt.Sprintf("%d.00", p.gross), "settlement", "accept", "gopay"))
	expectStatus(t, r, 200)
	eq(t, r.str("status"), "ok", "body")

	eq(t, p.paymentStatus(t), "paid", "payment")
	eq(t, p.bookingStatus(t), "confirmed", "booking")
	eq(t, scalar[string](t, "SELECT payment_type FROM payments WHERE order_id = $1", p.orderID), "gopay", "payment_type")
	eq(t, scalar[bool](t, "SELECT paid_at IS NOT NULL FROM payments WHERE order_id = $1", p.orderID), true, "paid_at")
	eq(t, scalar[bool](t, "SELECT hold_expires_at IS NULL FROM bookings WHERE id = $1", p.bookingID), true, "hold_expires_at is cleared")
	eq(t, eventCount(t, p.bookingID, "held", "confirmed"), 1, "event held->confirmed")
	eq(t, scalar[string](t, "SELECT note FROM booking_events WHERE to_status = 'confirmed'"), "payment received", "event note")

	detail := call(t, "GET", detailPath(p.bookingID), p.token, nil)
	eq(t, detail.str("data", "status"), "confirmed", "status in the detail")
	eq(t, detail.str("data", "payment", "status"), "paid", "payment in the detail")

	t.Run("a confirmed booking no longer counts toward the hold limit", func(t *testing.T) {
		for i := 0; i < 3; i++ {
			expectStatus(t, book(t, p.token, newCar(t, fmt.Sprintf("extra-%d", i), 100000, 0), "self_drive", 30, 32), 201)
		}
	})
}

func TestWebhookPaidWhileHoldHasLapsedButStillHeld(t *testing.T) {
	reset(t)
	p := newPayable(t, 5)
	expireHold(t, p.bookingID)
	expectStatus(t, p.notify(t, "settlement", "accept"), 200)
	eq(t, p.bookingStatus(t), "confirmed", "booking")
}

func TestWebhookNonPaidDoesNotTouchBooking(t *testing.T) {
	reset(t)
	for _, status := range []string{"deny", "cancel", "failure", "expire"} {
		t.Run(status, func(t *testing.T) {
			p := newPayable(t, 5)
			expectStatus(t, p.notify(t, status, ""), 200)
			eq(t, p.bookingStatus(t), "held", "booking")
			eq(t, scalar[int](t, "SELECT count(*) FROM booking_events WHERE booking_id = $1", p.bookingID), 1, "no new event")
			eq(t, scalar[bool](t, "SELECT paid_at IS NULL FROM payments WHERE order_id = $1", p.orderID), true, "paid_at is empty")
		})
	}
	t.Run("a payment can be retried after failing", func(t *testing.T) {
		p := newPayable(t, 5)
		expectStatus(t, p.notify(t, "expire", ""), 200)
		r := call(t, "POST", payPath(p.bookingID), p.token, nil)
		expectStatus(t, r, 200)
		eq(t, r.str("data", "order_id"), p.code+"-2", "order_id of the second attempt")
	})
}

func TestWebhookIsIdempotent(t *testing.T) {
	reset(t)
	p := newPayable(t, 5)
	first := p.notify(t, "settlement", "accept")
	second := p.notify(t, "settlement", "accept")
	third := p.notify(t, "settlement", "accept")
	for _, r := range []response{first, second, third} {
		expectStatus(t, r, 200)
	}
	eq(t, notificationCount(t), 1, "the notification is recorded once")
	eq(t, eventCount(t, p.bookingID, "held", "confirmed"), 1, "the booking is confirmed once")
	eq(t, p.paymentStatus(t), "paid", "payment")

	t.Run("different statuses for the same order are recorded separately", func(t *testing.T) {
		other := newPayable(t, 20)
		expectStatus(t, other.notify(t, "pending", ""), 200)
		expectStatus(t, other.notify(t, "settlement", ""), 200)
		eq(t, scalar[int](t, "SELECT count(*) FROM payment_notifications WHERE order_id = $1", other.orderID), 2, "number of notifications")
		eq(t, other.paymentStatus(t), "paid", "payment")
	})
}

func TestWebhookOutOfOrderDoesNotRegress(t *testing.T) {
	reset(t)
	t.Run("late pending and expire after a settlement", func(t *testing.T) {
		p := newPayable(t, 5)
		expectStatus(t, p.notify(t, "settlement", "accept"), 200)
		expectStatus(t, p.notify(t, "pending", ""), 200)
		expectStatus(t, p.notify(t, "expire", ""), 200)
		expectStatus(t, p.notify(t, "cancel", ""), 200)
		eq(t, p.paymentStatus(t), "paid", "payment")
		eq(t, p.bookingStatus(t), "confirmed", "booking")
	})
	t.Run("a settlement after an expire is ignored", func(t *testing.T) {
		p := newPayable(t, 20)
		expectStatus(t, p.notify(t, "expire", ""), 200)
		expectStatus(t, p.notify(t, "settlement", ""), 200)
		eq(t, p.paymentStatus(t), "expired", "payment")
		eq(t, p.bookingStatus(t), "held", "booking")
	})
	t.Run("a refunded payment is not changed by an old notification", func(t *testing.T) {
		p := newPayable(t, 40)
		expectStatus(t, p.notify(t, "settlement", ""), 200)
		mustExec(t, "UPDATE payments SET status = 'refunded', refund_amount = gross_amount WHERE order_id = $1", p.orderID)
		expectStatus(t, p.notify(t, "expire", ""), 200)
		eq(t, p.paymentStatus(t), "refunded", "payment")
	})
}

func TestWebhookAmountVerification(t *testing.T) {
	reset(t)
	cases := []struct {
		name  string
		gross func(p payable) string
		paid  bool
	}{
		{"equal with decimal .00", func(p payable) string { return fmt.Sprintf("%d.00", p.gross) }, true},
		{"equal without decimals", func(p payable) string { return fmt.Sprintf("%d", p.gross) }, true},
		{"equal with .0000", func(p payable) string { return fmt.Sprintf("%d.0000", p.gross) }, true},
		{"differs by 1 rupiah", func(p payable) string { return fmt.Sprintf("%d.00", p.gross+1) }, false},
		{"lower", func(p payable) string { return fmt.Sprintf("%d.00", p.gross-1) }, false},
		{"fraction .50", func(p payable) string { return fmt.Sprintf("%d.50", p.gross) }, false},
		{"negative", func(p payable) string { return fmt.Sprintf("-%d.00", p.gross) }, false},
		{"not a number", func(p payable) string { return "abc" }, false},
		{"empty", func(p payable) string { return "" }, false},
		{"scientific notation", func(p payable) string { return "1.05e6" }, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := newPayable(t, 5)
			r := notify(t, notificationFor(p.orderID, "200", tc.gross(p), "settlement", "accept", "bank_transfer"))
			expectStatus(t, r, 200)
			want, wantBooking := "pending", "held"
			if tc.paid {
				want, wantBooking = "paid", "confirmed"
			}
			eq(t, p.paymentStatus(t), want, "payment")
			eq(t, p.bookingStatus(t), wantBooking, "booking")
		})
	}
}

func TestWebhookUnknownOrderIsAcknowledged(t *testing.T) {
	reset(t)
	p := newPayable(t, 5)
	r := notify(t, notificationFor("UNKNOWN-ORDER-1", "200", "1000.00", "settlement", "accept", "gopay"))
	expectStatus(t, r, 200)
	eq(t, notificationCount(t), 1, "the notification is still recorded for audit")
	eq(t, p.paymentStatus(t), "pending", "the other payment is untouched")
}

func TestWebhookLatePayments(t *testing.T) {
	reset(t)

	t.Run("hold already expired and the schedule is still free: re-confirmed", func(t *testing.T) {
		p := newPayable(t, 5)
		setStatus(t, p.bookingID, "expired")
		expectStatus(t, p.notify(t, "settlement", "accept"), 200)
		eq(t, p.paymentStatus(t), "paid", "payment")
		eq(t, p.bookingStatus(t), "confirmed", "booking")
		eq(t, eventCount(t, p.bookingID, "expired", "confirmed"), 1, "event")
		if !strings.Contains(scalar[string](t, "SELECT note FROM booking_events WHERE to_status = 'confirmed' AND from_status = 'expired' AND booking_id = $1", p.bookingID), "schedule was still free") {
			t.Fatal("the event note must explain the reason")
		}
	})

	t.Run("hold already expired and the schedule was taken by someone else: flagged for a refund", func(t *testing.T) {
		p := newPayable(t, 20)
		setStatus(t, p.bookingID, "expired")
		_, rival := newUser(t, "competitor@example.com", "customer")
		expectStatus(t, book(t, rival, p.carID, "self_drive", 20, 23), 201)

		expectStatus(t, p.notify(t, "settlement", "accept"), 200)
		eq(t, p.paymentStatus(t), "paid", "the money that came in is still recorded")
		eq(t, p.bookingStatus(t), "expired", "the booking does not overwrite someone else's schedule")
		note := scalar[string](t, "SELECT note FROM booking_events WHERE booking_id = $1 AND from_status = 'expired' AND to_status = 'expired'", p.bookingID)
		if !strings.Contains(note, "manual refund needed") {
			t.Fatalf("the note must flag a manual refund, got %q", note)
		}
		assertNoOverlappingActiveBookings(t)
	})

	t.Run("booking cancelled by the customer and then a payment arrives", func(t *testing.T) {
		p := newPayable(t, 40)
		expectStatus(t, call(t, "POST", cancelPath(p.bookingID), p.token, nil), 200)
		expectStatus(t, p.notify(t, "settlement", "accept"), 200)
		eq(t, p.paymentStatus(t), "paid", "payment")
		eq(t, p.bookingStatus(t), "cancelled", "the booking stays cancelled")
		if !strings.Contains(scalar[string](t, "SELECT note FROM booking_events WHERE booking_id = $1 AND from_status = 'cancelled' AND to_status = 'cancelled'", p.bookingID), "needs review") {
			t.Fatal("there must be an event flagging it for review")
		}
	})

	t.Run("a second payment for an already confirmed booking", func(t *testing.T) {
		p := newPayable(t, 60)
		expectStatus(t, p.notify(t, "settlement", "accept"), 200)
		mustExec(t, "INSERT INTO payments (booking_id, order_id, gross_amount) VALUES ($1, 'DOUBLE-1', $2)", p.bookingID, p.gross)
		expectStatus(t, notify(t, notificationFor("DOUBLE-1", "200", fmt.Sprintf("%d.00", p.gross), "settlement", "accept", "gopay")), 200)
		eq(t, scalar[string](t, "SELECT status FROM payments WHERE order_id = 'DOUBLE-1'"), "paid", "second payment")
		eq(t, p.bookingStatus(t), "confirmed", "booking")
		eq(t, scalar[int](t, "SELECT count(*) FROM booking_events WHERE booking_id = $1 AND from_status = 'confirmed' AND to_status = 'confirmed'", p.bookingID), 1, "flag event")
	})
}

func TestPaymentThenCancelRefunds(t *testing.T) {
	resetDefaults(t)
	cases := []struct {
		daysBefore int
		percent    int64
	}{{7, 100}, {3, 100}, {2, 50}, {1, 50}}
	for _, tc := range cases {
		t.Run(fmt.Sprintf("%d days before the start", tc.daysBefore), func(t *testing.T) {
			p := newPayable(t, tc.daysBefore)
			expectStatus(t, p.notify(t, "settlement", "accept"), 200)

			r := call(t, "POST", cancelPath(p.bookingID), p.token, nil)
			expectStatus(t, r, 200)
			want := p.gross * tc.percent / 100
			eq(t, r.num("data", "refund_amount"), want, "refund")
			eq(t, p.paymentStatus(t), "refunded", "payment")
			eq(t, scalar[int64](t, "SELECT refund_amount FROM payments WHERE order_id = $1", p.orderID), want, "refund is stored")
			eq(t, p.bookingStatus(t), "cancelled", "booking")
		})
	}
}

func TestPaymentWithDriverEndToEnd(t *testing.T) {
	reset(t)
	newDriver(t, "Andi")
	_, token := newUser(t, "budi@example.com", "customer")
	carID := newCar(t, "avanza", 350000, 150000)
	created := book(t, token, carID, "with_driver", 10, 12)
	expectStatus(t, created, 201)
	id := created.dbID("bookings")
	eq(t, created.num("data", "total_amount"), 1000000, "total")

	detail := call(t, "GET", detailPath(id), token, nil)
	if detail.get("data", "driver") != nil {
		t.Fatal("the driver must not be visible before payment")
	}

	paid := call(t, "POST", payPath(id), token, nil)
	expectStatus(t, paid, 200)
	eq(t, nested(fakeSnap.lastCall().body, "transaction_details", "gross_amount").(float64), 1000000.0, "gross_amount")
	expectStatus(t, notify(t, notificationFor(paid.str("data", "order_id"), "200", "1000000.00", "settlement", "accept", "bank_transfer")), 200)

	detail = call(t, "GET", detailPath(id), token, nil)
	eq(t, detail.str("data", "status"), "confirmed", "status")
	eq(t, detail.str("data", "driver", "full_name"), "Andi", "the driver is visible after payment")
	eq(t, detail.str("data", "payment", "status"), "paid", "payment")
	eq(t, detail.length("data", "events"), 2, "history: held then confirmed")
}

func TestConcurrentDuplicateWebhooks(t *testing.T) {
	reset(t)
	p := newPayable(t, 5)
	results := parallel(8, func(int) response {
		return p.notify(t, "settlement", "accept")
	})
	for _, r := range results {
		expectStatus(t, r, 200)
	}
	eq(t, notificationCount(t), 1, "notification")
	eq(t, eventCount(t, p.bookingID, "held", "confirmed"), 1, "confirmed only once")
	eq(t, p.paymentStatus(t), "paid", "payment")
}

func TestConcurrentConflictingWebhooksStayConsistent(t *testing.T) {
	reset(t)
	for round := 0; round < 6; round++ {
		p := newPayable(t, 5)
		parallel(2, func(i int) response {
			if i == 0 {
				return p.notify(t, "settlement", "accept")
			}
			return p.notify(t, "expire", "")
		})
		switch p.paymentStatus(t) {
		case "paid":
			eq(t, p.bookingStatus(t), "confirmed", "paid must mean confirmed")
		case "expired":
			eq(t, p.bookingStatus(t), "held", "expired must mean the booking is unchanged")
		default:
			t.Fatalf("unexpected payment status: %s", p.paymentStatus(t))
		}
	}
}

func TestConcurrentWebhookAndCancelDoNotDeadlock(t *testing.T) {
	reset(t)
	for round := 0; round < 8; round++ {
		p := newPayable(t, 5)
		results := parallel(2, func(i int) response {
			if i == 0 {
				return p.notify(t, "settlement", "accept")
			}
			return call(t, "POST", cancelPath(p.bookingID), p.token, nil)
		})
		for _, r := range results {
			expectStatus(t, r, 200)
		}
		eq(t, p.bookingStatus(t), "cancelled", "booking")
		switch p.paymentStatus(t) {
		case "refunded":
			eq(t, scalar[int64](t, "SELECT refund_amount FROM payments WHERE order_id = $1", p.orderID), p.gross, "full refund")
		case "paid":
			eq(t, scalar[int](t, "SELECT count(*) FROM booking_events WHERE booking_id = $1 AND from_status = 'cancelled' AND to_status = 'cancelled'", p.bookingID), 1, "must be flagged for a refund")
		default:
			t.Fatalf("unexpected payment status: %s", p.paymentStatus(t))
		}
	}
}
