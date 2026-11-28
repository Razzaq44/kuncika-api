package app_test

import (
	"encoding/base64"
	"fmt"
	"testing"
)

func basicAuthFor(key string) string {
	return "Basic " + base64.StdEncoding.EncodeToString([]byte(key+":"))
}

func TestWebhookPaidIsConfirmedWithMidtrans(t *testing.T) {
	reset(t)

	t.Run("a confirming status API lets the payment through, authenticated with the server key", func(t *testing.T) {
		p := newPayable(t, 5)
		expectStatus(t, p.notify(t, "settlement", "accept"), 200)
		eq(t, p.paymentStatus(t), "paid", "payment")
		eq(t, p.bookingStatus(t), "confirmed", "booking")
		checks := fakeSnap.statusChecks()
		eq(t, len(checks), 1, "one status check")
		eq(t, checks[0], p.orderID, "order id")
		eq(t, fakeSnap.statusAuth[0], basicAuthFor(testServerKey), "Basic auth uses the server key, not the signature key")
	})

	gross := func(p payable, delta int64) string { return fmt.Sprintf("%d.00", p.gross+delta) }
	rejected := []struct {
		name  string
		reply func(p payable) statusReply
	}{
		{"still pending", func(p payable) statusReply { return statusReply{"200", "pending", "", gross(p, 0)} }},
		{"expired", func(p payable) statusReply { return statusReply{"407", "expire", "", gross(p, 0)} }},
		{"cancelled", func(p payable) statusReply { return statusReply{"200", "cancel", "", gross(p, 0)} }},
		{"denied", func(p payable) statusReply { return statusReply{"202", "deny", "", gross(p, 0)} }},
		{"failed", func(p payable) statusReply { return statusReply{"200", "failure", "", gross(p, 0)} }},
		{"capture under review", func(p payable) statusReply { return statusReply{"201", "capture", "challenge", gross(p, 0)} }},
		{"settlement flagged as fraud", func(p payable) statusReply { return statusReply{"200", "settlement", "deny", gross(p, 0)} }},
		{"unknown to Midtrans", func(p payable) statusReply { return statusReply{"404", "", "", ""} }},
		{"settled for a different amount", func(p payable) statusReply { return statusReply{"200", "settlement", "accept", gross(p, 1000)} }},
		{"settled for a lower amount", func(p payable) statusReply { return statusReply{"200", "settlement", "accept", gross(p, -1)} }},
		{"settled with a fractional amount", func(p payable) statusReply {
			return statusReply{"200", "settlement", "accept", fmt.Sprintf("%d.50", p.gross)}
		}},
		{"settled with an unreadable amount", func(p payable) statusReply { return statusReply{"200", "settlement", "accept", "lots"} }},
		{"settled without an amount", func(p payable) statusReply { return statusReply{"200", "settlement", "accept", ""} }},
	}
	for _, tc := range rejected {
		t.Run("a notification contradicted by Midtrans is recorded but ignored: "+tc.name, func(t *testing.T) {
			p := newPayable(t, 5)
			fakeSnap.replyStatus(p.orderID, tc.reply(p))
			expectStatus(t, p.notify(t, "settlement", "accept"), 200)
			eq(t, p.paymentStatus(t), "pending", "payment is not marked paid")
			eq(t, p.bookingStatus(t), "held", "booking is not confirmed")
			eq(t, scalar[int](t, "SELECT count(*) FROM payment_notifications WHERE order_id = $1", p.orderID), 1, "the notification is kept for audit")
		})
	}

	t.Run("capture with accept is confirmed when Midtrans agrees", func(t *testing.T) {
		p := newPayable(t, 5)
		fakeSnap.replyStatus(p.orderID, statusReply{"200", "capture", "accept", gross(p, 0)})
		expectStatus(t, p.notify(t, "capture", "accept"), 200)
		eq(t, p.paymentStatus(t), "paid", "payment")
	})

	t.Run("when Midtrans cannot be reached the webhook answers 503 and records nothing, so Midtrans retries", func(t *testing.T) {
		for _, failure := range []int{500, 503, 401, 429} {
			p := newPayable(t, 5)
			fakeSnap.failStatus(failure)
			expectError(t, p.notify(t, "settlement", "accept"), 503, "verification_unavailable")
			eq(t, p.paymentStatus(t), "pending", "payment")
			eq(t, scalar[int](t, "SELECT count(*) FROM payment_notifications WHERE order_id = $1", p.orderID), 0, "nothing is recorded, so the retry is processed")

			fakeSnap.failStatus(0)
			expectStatus(t, p.notify(t, "settlement", "accept"), 200)
			eq(t, p.paymentStatus(t), "paid", fmt.Sprintf("payment after Midtrans recovers from %d", failure))
		}
	})

	t.Run("duplicate notifications do not call the status API again", func(t *testing.T) {
		p := newPayable(t, 5)
		before := len(fakeSnap.statusChecks())
		for range 3 {
			expectStatus(t, p.notify(t, "settlement", "accept"), 200)
		}
		eq(t, len(fakeSnap.statusChecks())-before, 1, "status checks")
	})

	t.Run("only transitions to paid are verified", func(t *testing.T) {
		before := len(fakeSnap.statusChecks())
		for _, status := range []string{"pending", "expire", "cancel", "deny", "failure", "authorize", "refund"} {
			p := newPayable(t, 5)
			expectStatus(t, p.notify(t, status, ""), 200)
		}
		eq(t, len(fakeSnap.statusChecks())-before, 0, "no status checks for non-paid notifications")
	})

	t.Run("unknown orders and bad signatures never reach the status API", func(t *testing.T) {
		before := len(fakeSnap.statusChecks())
		expectStatus(t, notify(t, notificationFor("NO-SUCH-ORDER-1", "200", "1000.00", "settlement", "accept", "gopay")), 200)
		expectError(t, notify(t, notificationSignedWith("wrong-key", "NO-SUCH-ORDER-1", "200", "1000.00", "settlement", "accept", "gopay")), 403, "forbidden")
		eq(t, len(fakeSnap.statusChecks())-before, 0, "no status checks")
	})

	t.Run("a legitimate retry after an ignored forgery still succeeds once Midtrans confirms", func(t *testing.T) {
		p := newPayable(t, 5)
		fakeSnap.replyStatus(p.orderID, statusReply{"200", "pending", "", gross(p, 0)})
		expectStatus(t, p.notify(t, "settlement", "accept"), 200)
		eq(t, p.paymentStatus(t), "pending", "ignored while Midtrans disagrees")

		eq(t, scalar[int](t, "SELECT count(*) FROM payment_notifications WHERE order_id = $1", p.orderID), 1, "the first attempt is recorded")
		mustExec(t, "DELETE FROM payment_notifications WHERE order_id = $1", p.orderID)
		fakeSnap.replyStatus(p.orderID, statusReply{"200", "settlement", "accept", gross(p, 0)})
		expectStatus(t, p.notify(t, "settlement", "accept"), 200)
		eq(t, p.paymentStatus(t), "paid", "paid after Midtrans confirms")
	})
}

func TestCancellingABookingReleasesItsPendingMidtransTransactions(t *testing.T) {
	reset(t)
	_, admin := newUser(t, "admin@example.com", "admin")

	t.Run("a customer cancellation cancels the pending transaction at Midtrans and leaves the payment to the notification", func(t *testing.T) {
		p := newPayable(t, 5)
		expectStatus(t, call(t, "POST", cancelPath(p.bookingID), p.token, nil), 200)

		cancellations := fakeSnap.cancellations()
		eq(t, len(cancellations), 1, "cancel calls")
		eq(t, cancellations[0], p.orderID, "order id")
		eq(t, fakeSnap.cancelAuth[0], basicAuthFor(testServerKey), "Basic auth uses the server key")
		eq(t, p.paymentStatus(t), "pending", "the payment only changes when Midtrans notifies")

		expectStatus(t, p.notify(t, "cancel", ""), 200)
		eq(t, p.paymentStatus(t), "failed", "payment after the cancel notification")
		eq(t, p.bookingStatus(t), "cancelled", "booking")
	})
	t.Run("an admin cancellation does the same", func(t *testing.T) {
		p := newPayable(t, 20)
		expectStatus(t, call(t, "POST", adminBookingPath(p.bookingID, "cancel"), admin, nil), 200)
		cancellations := fakeSnap.cancellations()
		eq(t, cancellations[len(cancellations)-1], p.orderID, "order id")
	})
	t.Run("every pending payment of the booking is cancelled, other statuses are left alone", func(t *testing.T) {
		before := len(fakeSnap.cancellations())
		p := newPayable(t, 40)
		mustExec(t, "INSERT INTO payments (booking_id, order_id, gross_amount, status) VALUES ($1, 'SECOND-PENDING', $2, 'pending'), ($1, 'OLD-FAILED', $2, 'failed'), ($1, 'OLD-EXPIRED', $2, 'expired')", p.bookingID, p.gross)
		expectStatus(t, call(t, "POST", cancelPath(p.bookingID), p.token, nil), 200)
		cancelled := fakeSnap.cancellations()[before:]
		eq(t, len(cancelled), 2, "only the two pending payments")
		eq(t, cancelled[0], p.orderID, "first")
		eq(t, cancelled[1], "SECOND-PENDING", "second")
	})
	t.Run("a Midtrans failure never blocks the cancellation", func(t *testing.T) {
		p := newPayable(t, 60)
		fakeSnap.failCancel(500)
		r := call(t, "POST", cancelPath(p.bookingID), p.token, nil)
		fakeSnap.failCancel(0)
		expectStatus(t, r, 200)
		eq(t, p.bookingStatus(t), "cancelled", "booking")
	})
	t.Run("nothing is cancelled when there is no pending payment or the cancellation fails", func(t *testing.T) {
		before := len(fakeSnap.cancellations())
		_, token := newUser(t, "nopay@example.com", "customer")
		unpaid := book(t, token, newCar(t, "unpaid-car", 100000, 0), "self_drive", 80, 82)
		expectStatus(t, call(t, "POST", cancelPath(unpaid.num("data", "id")), token, nil), 200)

		confirmed := newPayable(t, 90)
		expectStatus(t, confirmed.notify(t, "settlement", "accept"), 200)
		expectStatus(t, call(t, "POST", cancelPath(confirmed.bookingID), confirmed.token, nil), 200)

		stranger := newPayable(t, 100)
		expectError(t, call(t, "POST", cancelPath(stranger.bookingID), token, nil), 404, "not_found")
		expectError(t, call(t, "POST", cancelPath(confirmed.bookingID), confirmed.token, nil), 409, "invalid_state")
		eq(t, len(fakeSnap.cancellations())-before, 0, "no cancel calls")
	})
}
