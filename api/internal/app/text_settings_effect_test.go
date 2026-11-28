package app_test

import (
	"regexp"
	"strings"
	"testing"
)

func TestBookingCodePrefix(t *testing.T) {
	resetDefaults(t)
	_, superadmin := newSuperadmin(t)
	_, customer := newUser(t, "budi@example.com", "customer")
	carID := newCar(t, "avanza", 350000, 0)
	codePattern := func(prefix string) *regexp.Regexp {
		return regexp.MustCompile(`^` + prefix + `-\d{8}-[A-HJ-NP-Z2-9]{6}$`)
	}

	first := book(t, customer, carID, "self_drive", 5, 8)
	expectStatus(t, first, 201)
	if !codePattern("RC").MatchString(first.str("data", "code")) {
		t.Fatalf("the default prefix is RC, got %s", first.str("data", "code"))
	}

	expectStatus(t, setSetting(t, superadmin, map[string]any{"booking.code_prefix": "ACME"}), 200)
	second := book(t, customer, carID, "self_drive", 20, 23)
	expectStatus(t, second, 201)
	code := second.str("data", "code")
	if !codePattern("ACME").MatchString(code) {
		t.Fatalf("the new prefix applies to the next booking, got %s", code)
	}

	t.Run("an earlier booking keeps its code", func(t *testing.T) {
		detail := call(t, "GET", detailPath(first.dbID("bookings")), customer, nil)
		eq(t, detail.str("data", "code"), first.str("data", "code"), "code")
	})
	t.Run("the payment order id follows the code", func(t *testing.T) {
		paid := call(t, "POST", payPath(second.dbID("bookings")), customer, nil)
		expectStatus(t, paid, 200)
		eq(t, paid.str("data", "order_id"), code+"-1", "order id")
		if len(paid.str("data", "order_id")) > 50 {
			t.Fatal("Midtrans accepts order ids of at most 50 characters")
		}
	})
	t.Run("the longest prefix keeps the order id within Midtrans' limit", func(t *testing.T) {
		_, longPrefixCustomer := newUser(t, "lena@example.com", "customer")
		expectStatus(t, setSetting(t, superadmin, map[string]any{"booking.code_prefix": "ABC123"}), 200)
		third := book(t, longPrefixCustomer, carID, "self_drive", 40, 43)
		expectStatus(t, third, 201)
		if !codePattern("ABC123").MatchString(third.str("data", "code")) {
			t.Fatalf("got %s", third.str("data", "code"))
		}
		paid := call(t, "POST", payPath(third.dbID("bookings")), longPrefixCustomer, nil)
		expectStatus(t, paid, 200)
		if length := len(paid.str("data", "order_id")); length > 50 {
			t.Fatalf("order id is %d characters", length)
		}
	})
	t.Run("a replayed request returns the original code", func(t *testing.T) {
		_, replayer := newUser(t, "sari@example.com", "customer")
		expectStatus(t, setSetting(t, superadmin, map[string]any{"booking.code_prefix": "RC"}), 200)
		headers := map[string]string{"Idempotency-Key": "prefix-change-1"}
		body := map[string]any{"car_id": publicOf("cars", carID), "rental_type": "self_drive", "start_date": day(60), "end_date": day(63)}
		created := callWith(t, "POST", "/bookings", replayer, headers, body)
		expectStatus(t, created, 201)
		expectStatus(t, setSetting(t, superadmin, map[string]any{"booking.code_prefix": "NEW"}), 200)
		replay := callWith(t, "POST", "/bookings", replayer, headers, body)
		expectStatus(t, replay, 201)
		eq(t, replay.str("data", "code"), created.str("data", "code"), "the replay keeps the original code")
	})
	t.Run("going back to the default", func(t *testing.T) {
		_, another := newUser(t, "dewi@example.com", "customer")
		expectStatus(t, setSetting(t, superadmin, map[string]any{"booking.code_prefix": "RC"}), 200)
		again := book(t, another, carID, "self_drive", 80, 83)
		expectStatus(t, again, 201)
		if !codePattern("RC").MatchString(again.str("data", "code")) {
			t.Fatalf("got %s", again.str("data", "code"))
		}
	})
}

func TestEmailFooter(t *testing.T) {
	resetDefaults(t)
	_, superadmin := newSuperadmin(t)
	for _, email := range []string{"budi@example.com", "carla@example.com", "dina@example.com", "eko@example.com"} {
		newUnverifiedUser(t, email, "customer")
	}
	const footer = "Acme Rentals — Jl. Merdeka 1, Jakarta"
	endsWith := func(text, want string) bool { return strings.HasSuffix(text, "\n-- \n"+want+"\n") }

	t.Run("no footer by default", func(t *testing.T) {
		expectStatus(t, forgot(t, "budi@example.com"), 202)
		mail := waitForMail(t, "budi@example.com", resetSubject, 1)[0]
		lacks(t, mail.Text, "-- \n", "an email without a footer")
	})

	expectStatus(t, setSetting(t, superadmin, map[string]any{"email.footer": footer}), 200)
	t.Run("a footer ends every kind of email", func(t *testing.T) {
		fakeMail.reset()
		expectStatus(t, forgot(t, "carla@example.com"), 202)
		reset := waitForMail(t, "carla@example.com", resetSubject, 1)[0]
		if !endsWith(reset.Text, footer) {
			t.Fatalf("the reset email must end with the footer:\n%s", reset.Text)
		}
		eq(t, strings.Count(reset.Text, "-- \n"), 1, "the footer appears once")
		eq(t, strings.Contains(tokenIn(t, reset), footer), false, "the footer does not leak into the link")

		_, token := newUnverifiedUser(t, "ani@example.com", "customer")
		expectStatus(t, call(t, "POST", "/auth/resend-verification", token, nil), 202)
		verify := waitForMail(t, "ani@example.com", verifySubject, 1)[0]
		if !endsWith(verify.Text, footer) {
			t.Fatalf("the verification email must end with the footer:\n%s", verify.Text)
		}
	})
	t.Run("booking emails carry it too", func(t *testing.T) {
		p := newPayable(t, 5)
		to := emailOf(t, p.userID)
		expectStatus(t, p.notify(t, "settlement", "accept"), 200)
		confirmed := waitForMail(t, to, confirmedSubject(p.code), 1)[0]
		if !endsWith(confirmed.Text, footer) {
			t.Fatalf("the confirmation must end with the footer:\n%s", confirmed.Text)
		}
		expectStatus(t, call(t, "POST", cancelPath(p.bookingID), p.token, nil), 200)
		cancelled := waitForMail(t, to, cancelledSubject(p.code), 1)[0]
		if !endsWith(cancelled.Text, footer) {
			t.Fatalf("the cancellation must end with the footer:\n%s", cancelled.Text)
		}
		eq(t, strings.Count(cancelled.Text, footer), 1, "the footer appears once")
	})
	t.Run("clearing the footer stops it at once", func(t *testing.T) {
		expectStatus(t, setSetting(t, superadmin, map[string]any{"email.footer": ""}), 200)
		fakeMail.reset()
		expectStatus(t, forgot(t, "dina@example.com"), 202)
		mail := waitForMail(t, "dina@example.com", resetSubject, 1)[0]
		lacks(t, mail.Text, "-- \n", "an email after the footer was cleared")
	})
	t.Run("a new footer applies to the next email", func(t *testing.T) {
		expectStatus(t, setSetting(t, superadmin, map[string]any{"email.footer": "Beta Cars"}), 200)
		fakeMail.reset()
		expectStatus(t, forgot(t, "eko@example.com"), 202)
		mail := waitForMail(t, "eko@example.com", resetSubject, 1)[0]
		if !endsWith(mail.Text, "Beta Cars") {
			t.Fatalf("got:\n%s", mail.Text)
		}
		lacks(t, mail.Text, footer, "the previous footer")
	})
}
