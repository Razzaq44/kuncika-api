package app_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"go-rent/api/internal/auth"
	"go-rent/api/internal/platform"
)

const (
	resetSubject  = "Reset your password"
	verifySubject = "Verify your email"
)

func forgot(t *testing.T, email string) response {
	t.Helper()
	return call(t, "POST", "/auth/forgot-password", "", map[string]any{"email": email})
}

func resetWith(t *testing.T, token, password string) response {
	t.Helper()
	return call(t, "POST", "/auth/reset-password", "", map[string]any{"token": token, "new_password": password})
}

func TestForgotPasswordAndReset(t *testing.T) {
	reset(t)
	userID, _ := newUnverifiedUser(t, "budi@example.com", "customer")
	otherID, _ := newUnverifiedUser(t, "ani@example.com", "customer")
	oldRefresh := call(t, "POST", "/auth/login", "", map[string]any{"email": "budi@example.com", "password": testPass}).str("data", "refresh_token")

	accepted := forgot(t, "budi@example.com")
	expectStatus(t, accepted, 202)
	mail := waitForMail(t, "budi@example.com", resetSubject, 1)[0]
	token := tokenIn(t, mail)
	if !strings.Contains(mail.Text, "/reset-password?token=") || !strings.Contains(mail.Text, "Test budi@example.com") {
		t.Fatalf("unexpected email body:\n%s", mail.Text)
	}
	eq(t, scalar[int](t, "SELECT count(*) FROM email_tokens WHERE user_id = $1 AND purpose = 'reset_password'", userID), 1, "token stored")
	eq(t, scalar[int](t, "SELECT count(*) FROM email_tokens WHERE token_hash = $1", token), 0, "the raw token is never stored")

	t.Run("a weak or missing new password is rejected and the token survives", func(t *testing.T) {
		expectStatus(t, resetWith(t, token, "short"), 400)
		expectStatus(t, resetWith(t, token, strings.Repeat("a", 73)), 400)
		expectStatus(t, call(t, "POST", "/auth/reset-password", "", map[string]any{"new_password": "newpassword1"}), 400)
		expectStatus(t, call(t, "POST", "/auth/reset-password", "", map[string]any{"token": token}), 400)
	})
	t.Run("the token resets the password once", func(t *testing.T) {
		expectStatus(t, resetWith(t, token, "brand-new-pass"), 204)
		expectStatus(t, call(t, "POST", "/auth/login", "", map[string]any{"email": "budi@example.com", "password": testPass}), 401)
		expectStatus(t, call(t, "POST", "/auth/login", "", map[string]any{"email": "budi@example.com", "password": "brand-new-pass"}), 200)

		again := resetWith(t, token, "another-pass-1")
		expectStatus(t, again, 400)
		eq(t, again.str("error", "code"), "invalid_token", "reuse")
		expectStatus(t, call(t, "POST", "/auth/login", "", map[string]any{"email": "budi@example.com", "password": "brand-new-pass"}), 200)
	})
	t.Run("every session is signed out", func(t *testing.T) {
		expectStatus(t, call(t, "POST", "/auth/refresh", "", map[string]any{"refresh_token": oldRefresh}), 401)
	})
	t.Run("the email counts as verified afterwards", func(t *testing.T) {
		eq(t, scalar[bool](t, "SELECT email_verified_at IS NOT NULL FROM users WHERE id = $1", userID), true, "verified")
	})
	t.Run("other accounts are untouched", func(t *testing.T) {
		expectStatus(t, call(t, "POST", "/auth/login", "", map[string]any{"email": "ani@example.com", "password": testPass}), 200)
		eq(t, scalar[bool](t, "SELECT email_verified_at IS NOT NULL FROM users WHERE id = $1", otherID), false, "other account stays unverified")
	})
}

func TestForgotPasswordDoesNotRevealAccounts(t *testing.T) {
	reset(t)
	newUser(t, "budi@example.com", "customer")

	known := forgot(t, "budi@example.com")
	unknown := forgot(t, "nobody@example.com")
	expectStatus(t, known, 202)
	expectStatus(t, unknown, 202)
	eq(t, unknown.str("data", "message"), known.str("data", "message"), "identical message")
	expectNoMail(t, "nobody@example.com", resetSubject)

	t.Run("matching ignores case and spaces", func(t *testing.T) {
		reset(t)
		newUser(t, "budi@example.com", "customer")
		expectStatus(t, forgot(t, "  BUDI@Example.com "), 400)
		expectStatus(t, forgot(t, "BUDI@Example.com"), 202)
		waitForMail(t, "budi@example.com", resetSubject, 1)
	})
	t.Run("an invalid email is a validation error", func(t *testing.T) {
		for _, email := range []string{"", "not-an-email", "a@"} {
			expectStatus(t, forgot(t, email), 400)
		}
		expectStatus(t, call(t, "POST", "/auth/forgot-password", "", `{}`), 400)
	})
}

func TestForgotPasswordCooldown(t *testing.T) {
	reset(t)
	userID, _ := newUser(t, "budi@example.com", "customer")

	for range 3 {
		expectStatus(t, forgot(t, "budi@example.com"), 202)
	}
	waitForMail(t, "budi@example.com", resetSubject, 1)
	settleMail()
	eq(t, len(fakeMail.matching("budi@example.com", resetSubject)), 1, "one email inside the cooldown")
	eq(t, scalar[int](t, "SELECT count(*) FROM email_tokens WHERE user_id = $1 AND purpose = 'reset_password'", userID), 1, "one token")

	mustExec(t, "UPDATE email_tokens SET created_at = now() - interval '2 minutes'")
	expectStatus(t, forgot(t, "budi@example.com"), 202)
	waitForMail(t, "budi@example.com", resetSubject, 2)
}

func TestResetTokenEdgeCases(t *testing.T) {
	reset(t)
	userID, _ := newUnverifiedUser(t, "budi@example.com", "customer")
	expectStatus(t, forgot(t, "budi@example.com"), 202)
	token := tokenIn(t, waitForMail(t, "budi@example.com", resetSubject, 1)[0])

	for name, bad := range map[string]string{
		"garbage": "not-a-token", "blank": " ", "prefix": token[:10], "extra": token + "x", "sql": "' OR 1=1 --",
	} {
		got := resetWith(t, bad, "brand-new-pass")
		expectStatus(t, got, 400)
		eq(t, got.str("error", "code"), "invalid_token", name)
	}

	t.Run("an expired token is rejected", func(t *testing.T) {
		mustExec(t, "UPDATE email_tokens SET expires_at = now() - interval '1 second'")
		got := resetWith(t, token, "brand-new-pass")
		expectStatus(t, got, 400)
		eq(t, got.str("error", "code"), "invalid_token", "expired")
		expectStatus(t, call(t, "POST", "/auth/login", "", map[string]any{"email": "budi@example.com", "password": testPass}), 200)
	})
	t.Run("a verification token cannot reset a password", func(t *testing.T) {
		verification := tokenIn(t, waitForMail(t, "budi@example.com", verifySubject, 1)[0])
		got := resetWith(t, verification, "brand-new-pass")
		expectStatus(t, got, 400)
		eq(t, got.str("error", "code"), "invalid_token", "wrong purpose")
		expectStatus(t, call(t, "POST", "/auth/login", "", map[string]any{"email": "budi@example.com", "password": testPass}), 200)
	})
	t.Run("a reset token cannot verify an email", func(t *testing.T) {
		mustExec(t, "UPDATE email_tokens SET expires_at = now() + interval '1 hour', used_at = NULL")
		expectStatus(t, call(t, "POST", "/auth/verify-email", "", map[string]any{"token": token}), 400)
		eq(t, scalar[bool](t, "SELECT email_verified_at IS NOT NULL FROM users WHERE id = $1", userID), false, "still unverified")
	})
}

func TestNewResetLinkInvalidatesTheOldOne(t *testing.T) {
	reset(t)
	newUser(t, "budi@example.com", "customer")
	expectStatus(t, forgot(t, "budi@example.com"), 202)
	first := tokenIn(t, waitForMail(t, "budi@example.com", resetSubject, 1)[0])
	mustExec(t, "UPDATE email_tokens SET created_at = now() - interval '2 minutes'")
	expectStatus(t, forgot(t, "budi@example.com"), 202)
	second := tokenIn(t, waitForMail(t, "budi@example.com", resetSubject, 2)[1])
	eq(t, first == second, false, "distinct tokens")

	expectStatus(t, resetWith(t, second, "brand-new-pass"), 204)
	got := resetWith(t, first, "other-new-pass1")
	expectStatus(t, got, 400)
	eq(t, got.str("error", "code"), "invalid_token", "the older link dies once a reset succeeded")
}

func TestConcurrentResetsUseTheTokenOnce(t *testing.T) {
	reset(t)
	newUser(t, "budi@example.com", "customer")
	expectStatus(t, forgot(t, "budi@example.com"), 202)
	token := tokenIn(t, waitForMail(t, "budi@example.com", resetSubject, 1)[0])

	results := parallel(6, func(index int) response {
		return resetWith(t, token, fmt.Sprintf("password-number-%d", index))
	})
	succeeded := 0
	for _, result := range results {
		if result.status == 204 {
			succeeded++
		} else {
			expectStatus(t, result, 400)
		}
	}
	eq(t, succeeded, 1, "exactly one reset wins")
}

func TestRegistrationSendsVerificationAndVerifyWorks(t *testing.T) {
	reset(t)
	id, access := newUnverifiedUser(t, "budi@example.com", "customer")
	mail := waitForMail(t, "budi@example.com", verifySubject, 1)[0]
	token := tokenIn(t, mail)
	if !strings.Contains(mail.Text, "/verify-email?token=") {
		t.Fatalf("unexpected body:\n%s", mail.Text)
	}

	eq(t, call(t, "GET", "/me", access, nil).get("data", "email_verified"), false, "unverified in /me")
	expectStatus(t, call(t, "POST", "/auth/verify-email", "", map[string]any{"token": "wrong"}), 400)
	expectStatus(t, call(t, "POST", "/auth/verify-email", "", map[string]any{}), 400)
	expectStatus(t, call(t, "POST", "/auth/verify-email", "", map[string]any{"token": token}), 204)
	eq(t, call(t, "GET", "/me", access, nil).get("data", "email_verified"), true, "verified in /me")
	eq(t, scalar[bool](t, "SELECT email_verified_at IS NOT NULL FROM users WHERE id = $1", id), true, "verified in the database")

	again := call(t, "POST", "/auth/verify-email", "", map[string]any{"token": token})
	expectStatus(t, again, 400)
	eq(t, again.str("error", "code"), "invalid_token", "a token works once")
}

func TestRegistrationStillWorksWhenEmailIsBroken(t *testing.T) {
	reset(t)
	fakeMail.failSends(errMailDown)
	_, access := newUser(t, "budi@example.com", "customer")
	expectStatus(t, call(t, "GET", "/me", access, nil), 200)
	expectStatus(t, forgot(t, "budi@example.com"), 202)
}

func TestResendVerification(t *testing.T) {
	reset(t)
	userID, access := newUnverifiedUser(t, "budi@example.com", "customer")
	waitForMail(t, "budi@example.com", verifySubject, 1)

	t.Run("requires a login", func(t *testing.T) {
		expectStatus(t, call(t, "POST", "/auth/resend-verification", "", nil), 401)
	})
	t.Run("the cooldown applies right after registration", func(t *testing.T) {
		expectStatus(t, call(t, "POST", "/auth/resend-verification", access, nil), 202)
		settleMail()
		eq(t, len(fakeMail.matching("budi@example.com", verifySubject)), 1, "no second email inside the cooldown")
	})
	t.Run("sends a fresh link after the cooldown", func(t *testing.T) {
		mustExec(t, "UPDATE email_tokens SET created_at = now() - interval '2 minutes'")
		expectStatus(t, call(t, "POST", "/auth/resend-verification", access, nil), 202)
		mails := waitForMail(t, "budi@example.com", verifySubject, 2)
		expectStatus(t, call(t, "POST", "/auth/verify-email", "", map[string]any{"token": tokenIn(t, mails[1])}), 204)
	})
	t.Run("answers 409 once verified", func(t *testing.T) {
		got := call(t, "POST", "/auth/resend-verification", access, nil)
		expectStatus(t, got, 409)
		eq(t, got.str("error", "code"), "already_verified", "code")
		eq(t, scalar[bool](t, "SELECT email_verified_at IS NOT NULL FROM users WHERE id = $1", userID), true, "still verified")
	})
}

func TestStaffCreatedFromTheCLIAreVerified(t *testing.T) {
	reset(t)
	staff, err := auth.NewService(auth.NewRepository(testPool), testSecret, time.Minute, time.Hour).
		CreateStaff(context.Background(), "admin@example.com", testPass, "Admin", "admin")
	if err != nil {
		t.Fatal(err)
	}
	eq(t, staff.EmailVerified, true, "returned user")
	eq(t, scalar[bool](t, "SELECT email_verified_at IS NOT NULL FROM users WHERE id = $1", staff.ID), true, "staff accounts start verified")
	customerID, _ := newUnverifiedUser(t, "budi@example.com", "customer")
	eq(t, scalar[bool](t, "SELECT email_verified_at IS NOT NULL FROM users WHERE id = $1", customerID), false, "customers start unverified")
}

func TestEmailEndpointsAreRateLimitedPerIP(t *testing.T) {
	reset(t)
	router := routerWith(func(config *platform.Config) { config.RateLimitAuthPerMinute = 3 })
	for index := range 5 {
		recorder, _ := send(router, "POST", "/auth/forgot-password", "", "198.51.100.7:1234", nil, map[string]any{"email": "nobody@example.com"})
		want := 202
		if index >= 3 {
			want = 429
		}
		if recorder.Code != want {
			t.Fatalf("request %d: status %d, want %d", index+1, recorder.Code, want)
		}
	}
}

func TestBookingRequiresAVerifiedEmail(t *testing.T) {
	reset(t)
	userID, access := newUnverifiedUser(t, "budi@example.com", "customer")
	carID := newCar(t, "avanza", 400000, 0)

	blocked := bookWithKey(t, access, "verify-first-1", carID, "self_drive", 5, 7)
	expectStatus(t, blocked, 403)
	eq(t, blocked.str("error", "code"), "email_not_verified", "code")
	eq(t, bookingRows(t), 0, "nothing is created")
	eq(t, scalar[int](t, "SELECT count(*) FROM idempotency_keys"), 0, "no key is stored for a blocked request")

	t.Run("the other customer routes keep working", func(t *testing.T) {
		expectStatus(t, call(t, "GET", "/bookings", access, nil), 200)
		expectStatus(t, call(t, "GET", "/me", access, nil), 200)
		expectStatus(t, call(t, "GET", "/cars", "", nil), 200)
	})
	t.Run("verifying through the emailed link unlocks booking", func(t *testing.T) {
		token := tokenIn(t, waitForMail(t, "budi@example.com", verifySubject, 1)[0])
		expectStatus(t, call(t, "POST", "/auth/verify-email", "", map[string]any{"token": token}), 204)
		expectStatus(t, bookWithKey(t, access, "verify-first-1", carID, "self_drive", 5, 7), 201)
		eq(t, scalar[int](t, "SELECT count(*) FROM bookings WHERE user_id = $1", userID), 1, "booked after verifying")
	})
}

func TestResettingThePasswordAlsoUnlocksBooking(t *testing.T) {
	reset(t)
	newUnverifiedUser(t, "budi@example.com", "customer")
	carID := newCar(t, "avanza", 400000, 0)
	expectStatus(t, forgot(t, "budi@example.com"), 202)
	token := tokenIn(t, waitForMail(t, "budi@example.com", resetSubject, 1)[0])
	expectStatus(t, resetWith(t, token, "brand-new-pass"), 204)
	login := call(t, "POST", "/auth/login", "", map[string]any{"email": "budi@example.com", "password": "brand-new-pass"})
	expectStatus(t, bookWithKey(t, login.str("data", "access_token"), "", carID, "self_drive", 5, 7), 201)
}

func TestUnverifiedCustomersCannotRaceAroundTheCheck(t *testing.T) {
	reset(t)
	_, access := newUnverifiedUser(t, "budi@example.com", "customer")
	carID := newCar(t, "avanza", 400000, 0)
	for _, result := range parallel(6, func(int) response { return book(t, access, carID, "self_drive", 5, 7) }) {
		expectStatus(t, result, 403)
	}
	eq(t, bookingRows(t), 0, "no booking got through")
}
