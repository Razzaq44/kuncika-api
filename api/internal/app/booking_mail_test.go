package app_test

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

func confirmedSubject(code string) string { return "Your booking " + code + " is confirmed" }

func cancelledSubject(code string) string { return "Your booking " + code + " was cancelled" }

func emailOf(t *testing.T, userID int64) string {
	t.Helper()
	return scalar[string](t, "SELECT email FROM users WHERE id = $1", userID)
}

func mailDate(offset int) string {
	parsed, err := time.Parse(time.DateOnly, day(offset))
	if err != nil {
		panic(err)
	}
	return parsed.Format("2 Jan 2006")
}

func TestBookingConfirmedEmail(t *testing.T) {
	reset(t)
	p := newPayable(t, 5)
	to := emailOf(t, p.userID)
	expectNoMail(t, to, confirmedSubject(p.code))

	expectStatus(t, p.notify(t, "settlement", "accept"), 200)

	messages := waitForMail(t, to, confirmedSubject(p.code), 1)
	eq(t, len(messages), 1, "one confirmation email")
	body := messages[0].Text
	for _, want := range []string{
		"Hello Test " + to,
		"Booking: " + p.code,
		"Car: Toyota Avanza",
		"Pickup: " + mailDate(5),
		"Return: " + mailDate(8) + " (3 days)",
		"Total paid: IDR 1,050,000",
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("the email must contain %q, got:\n%s", want, body)
		}
	}
}

func TestBookingConfirmedEmailIsSentOnce(t *testing.T) {
	reset(t)
	p := newPayable(t, 5)
	to := emailOf(t, p.userID)

	for i := 0; i < 3; i++ {
		expectStatus(t, p.notify(t, "settlement", "accept"), 200)
	}
	waitForMail(t, to, confirmedSubject(p.code), 1)
	settleMail()
	eq(t, len(fakeMail.matching(to, confirmedSubject(p.code))), 1, "replayed webhooks send one email")

	t.Run("a second notification of another kind for the same order", func(t *testing.T) {
		expectStatus(t, p.notify(t, "capture", "accept"), 200)
		settleMail()
		eq(t, len(fakeMail.matching(to, confirmedSubject(p.code))), 1, "still one email")
	})
}

func TestNoConfirmationEmailWithoutAConfirmation(t *testing.T) {
	reset(t)

	t.Run("pending, failed and challenged payments", func(t *testing.T) {
		p := newPayable(t, 5)
		to := emailOf(t, p.userID)
		expectStatus(t, p.notify(t, "pending", ""), 200)
		expectStatus(t, p.notify(t, "capture", "challenge"), 200)
		expectStatus(t, p.notify(t, "deny", ""), 200)
		expectNoMail(t, to, confirmedSubject(p.code))
		eq(t, p.bookingStatus(t), "held", "booking")
	})

	t.Run("a rejected signature", func(t *testing.T) {
		p := newPayable(t, 10)
		to := emailOf(t, p.userID)
		payload := notificationFor(p.orderID, "200", fmt.Sprintf("%d.00", p.gross), "settlement", "accept", "gopay")
		payload["signature_key"] = "abc"
		expectError(t, notify(t, payload), 403, "forbidden")
		expectNoMail(t, to, confirmedSubject(p.code))
	})

	t.Run("a mismatched amount", func(t *testing.T) {
		p := newPayable(t, 15)
		to := emailOf(t, p.userID)
		wrong := notificationFor(p.orderID, "200", "1.00", "settlement", "accept", "gopay")
		expectStatus(t, notify(t, wrong), 200)
		expectNoMail(t, to, confirmedSubject(p.code))
	})

	t.Run("an expired booking whose schedule was taken", func(t *testing.T) {
		p := newPayable(t, 20)
		setStatus(t, p.bookingID, "expired")
		_, rival := newUser(t, "competitor@example.com", "customer")
		expectStatus(t, book(t, rival, p.carID, "self_drive", 20, 23), 201)
		expectStatus(t, p.notify(t, "settlement", "accept"), 200)
		eq(t, p.bookingStatus(t), "expired", "booking")
		expectNoMail(t, emailOf(t, p.userID), confirmedSubject(p.code))
	})

	t.Run("a booking cancelled before the payment arrived", func(t *testing.T) {
		p := newPayable(t, 40)
		expectStatus(t, call(t, "POST", cancelPath(p.bookingID), p.token, nil), 200)
		expectStatus(t, p.notify(t, "settlement", "accept"), 200)
		expectNoMail(t, emailOf(t, p.userID), confirmedSubject(p.code))
	})

	t.Run("a second payment for a booking that is already confirmed", func(t *testing.T) {
		p := newPayable(t, 60)
		to := emailOf(t, p.userID)
		expectStatus(t, p.notify(t, "settlement", "accept"), 200)
		mustExec(t, "INSERT INTO payments (booking_id, order_id, gross_amount) VALUES ($1, 'DOUBLE-MAIL', $2)", p.bookingID, p.gross)
		expectStatus(t, notify(t, notificationFor("DOUBLE-MAIL", "200", fmt.Sprintf("%d.00", p.gross), "settlement", "accept", "gopay")), 200)
		waitForMail(t, to, confirmedSubject(p.code), 1)
		settleMail()
		eq(t, len(fakeMail.matching(to, confirmedSubject(p.code))), 1, "one email")
	})
}

func TestLatePaymentThatIsReconfirmedSendsTheEmail(t *testing.T) {
	reset(t)
	p := newPayable(t, 5)
	setStatus(t, p.bookingID, "expired")

	expectStatus(t, p.notify(t, "settlement", "accept"), 200)
	eq(t, p.bookingStatus(t), "confirmed", "booking")
	waitForMail(t, emailOf(t, p.userID), confirmedSubject(p.code), 1)
}

func TestBookingCancelledEmail(t *testing.T) {
	resetDefaults(t)
	userID, customer := newUser(t, "budi@example.com", "customer")
	_, admin := newUser(t, "admin@example.com", "admin")
	to := "budi@example.com"

	t.Run("an unpaid booking has no refund line", func(t *testing.T) {
		created := book(t, customer, newCar(t, "held-car", 350000, 0), "self_drive", 5, 8)
		expectStatus(t, created, 201)
		code := created.str("data", "code")
		expectStatus(t, call(t, "POST", cancelPath(created.dbID("bookings")), customer, nil), 200)

		body := waitForMail(t, to, cancelledSubject(code), 1)[0].Text
		for _, want := range []string{"Your booking was cancelled.", "Booking: " + code, "Car: Toyota Avanza", "Pickup: " + mailDate(5)} {
			if !strings.Contains(body, want) {
				t.Fatalf("the email must contain %q, got:\n%s", want, body)
			}
		}
		if strings.Contains(body, "efund") {
			t.Fatalf("an unpaid booking must not mention a refund, got:\n%s", body)
		}
	})

	t.Run("a paid booking cancelled with a full refund", func(t *testing.T) {
		id := confirmedBooking(t, customer, newCar(t, "full-refund", 100000, 0), 7, 9, 1000000)
		code := scalar[string](t, "SELECT code FROM bookings WHERE id = $1", id)
		expectStatus(t, call(t, "POST", cancelPath(id), customer, nil), 200)

		body := waitForMail(t, to, cancelledSubject(code), 1)[0].Text
		if !strings.Contains(body, "Refund: IDR 1,000,000. Our team will process it.") {
			t.Fatalf("the email must state the refund, got:\n%s", body)
		}
	})

	t.Run("a paid booking cancelled with a partial refund", func(t *testing.T) {
		id := confirmedBooking(t, customer, newCar(t, "half-refund", 100000, 0), 2, 4, 1234567)
		code := scalar[string](t, "SELECT code FROM bookings WHERE id = $1", id)
		expectStatus(t, call(t, "POST", cancelPath(id), customer, nil), 200)

		body := waitForMail(t, to, cancelledSubject(code), 1)[0].Text
		if !strings.Contains(body, "Refund: IDR 617,283. Our team will process it.") {
			t.Fatalf("the email must state the rounded refund, got:\n%s", body)
		}
	})

	t.Run("an admin cancelling a paid booking writes to the customer with the admin's refund", func(t *testing.T) {
		id := insertBooking(t, userID, newCar(t, "admin-refund", 100000, 0), 10, 12, "confirmed")
		addPayment(t, id, 2000000, "paid")
		code := scalar[string](t, "SELECT code FROM bookings WHERE id = $1", id)
		expectStatus(t, call(t, "POST", adminBookingPath(id, "cancel"), admin, map[string]any{"refund_amount": 750000}), 200)

		body := waitForMail(t, to, cancelledSubject(code), 1)[0].Text
		if !strings.Contains(body, "Refund: IDR 750,000.") {
			t.Fatalf("the email must state the admin's refund, got:\n%s", body)
		}
		expectNoMail(t, "admin@example.com", cancelledSubject(code))
	})

	t.Run("a paid booking cancelled without any refund", func(t *testing.T) {
		id := insertBooking(t, userID, newCar(t, "no-refund", 100000, 0), 0, 2, "confirmed")
		addPayment(t, id, 500000, "paid")
		code := scalar[string](t, "SELECT code FROM bookings WHERE id = $1", id)
		expectStatus(t, call(t, "POST", adminBookingPath(id, "cancel"), admin, nil), 200)

		body := waitForMail(t, to, cancelledSubject(code), 1)[0].Text
		if !strings.Contains(body, "No refund applies under the cancellation policy.") {
			t.Fatalf("the email must say that no refund applies, got:\n%s", body)
		}
	})

	t.Run("a rejected cancellation sends nothing", func(t *testing.T) {
		id := insertBooking(t, userID, newCar(t, "completed-car", 100000, 0), -5, -2, "completed")
		code := scalar[string](t, "SELECT code FROM bookings WHERE id = $1", id)
		expectError(t, call(t, "POST", cancelPath(id), customer, nil), 409, "invalid_state")
		expectError(t, call(t, "POST", adminBookingPath(id, "cancel"), admin, nil), 409, "invalid_state")
		expectNoMail(t, to, cancelledSubject(code))
	})

	t.Run("cancelling twice sends one email", func(t *testing.T) {
		created := book(t, customer, newCar(t, "twice-car", 350000, 0), "self_drive", 30, 33)
		expectStatus(t, created, 201)
		code := created.str("data", "code")
		path := cancelPath(created.dbID("bookings"))
		expectStatus(t, call(t, "POST", path, customer, nil), 200)
		expectError(t, call(t, "POST", path, customer, nil), 409, "invalid_state")
		waitForMail(t, to, cancelledSubject(code), 1)
		settleMail()
		eq(t, len(fakeMail.matching(to, cancelledSubject(code))), 1, "one email")
	})
}

func TestMailFailureDoesNotBreakTheBookingFlow(t *testing.T) {
	resetDefaults(t)
	fakeMail.failSends(errMailDown)

	t.Run("payment confirmation", func(t *testing.T) {
		p := newPayable(t, 5)
		expectStatus(t, p.notify(t, "settlement", "accept"), 200)
		eq(t, p.paymentStatus(t), "paid", "payment")
		eq(t, p.bookingStatus(t), "confirmed", "booking")
	})

	t.Run("customer cancellation", func(t *testing.T) {
		_, customer := newUser(t, "budi@example.com", "customer")
		id := confirmedBooking(t, customer, newCar(t, "mail-down", 100000, 0), 7, 9, 1000000)
		r := call(t, "POST", cancelPath(id), customer, nil)
		expectStatus(t, r, 200)
		eq(t, r.num("data", "refund_amount"), 1000000, "refund")
	})
	settleMail()
}
