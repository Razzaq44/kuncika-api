package app_test

import (
	"bytes"
	"strings"
	"testing"
)

const myMembership = "/me/membership"

func putMemberDocument(t *testing.T, token, kind string, data []byte) response {
	t.Helper()
	return multipartRequest(t, testRouter, myMembership+"/documents/"+kind, token, "file", kind+".jpg", "image/jpeg", data, nil, "PUT")
}

func memberDetails(domicile string) map[string]any {
	return map[string]any{
		"nik": "3174010101900001", "kk_number": "3174010101900002",
		"ktp_address": "Jalan Melati 10, Jakarta Selatan", "domicile_address": domicile, "phone": "0812 3456 7890",
	}
}

func decideMembership(t *testing.T, token, id, action, note string) response {
	t.Helper()
	body := map[string]any{"action": action}
	if note != "" {
		body["note"] = note
	}
	return call(t, "POST", "/admin/members/"+id+"/status", token, body)
}

func TestMembershipFromApplicationToActive(t *testing.T) {
	reset(t)
	_, admin := newUser(t, "admin@example.com", "admin")
	userID, customer := newUser(t, "budi@example.com", "customer")
	var id string

	t.Run("someone who never applied sees an empty draft and the deposit", func(t *testing.T) {
		r := call(t, "GET", myMembership, customer, nil)
		expectStatus(t, r, 200)
		eq(t, r.str("data", "status"), "draft", "status")
		eq(t, r.num("data", "deposit_amount"), int64(1000000), "deposit")
		eq(t, call(t, "GET", "/business", "", nil).num("data", "member_deposit"), int64(1000000), "public deposit")
	})
	t.Run("wrong details are refused", func(t *testing.T) {
		body := memberDetails("short")
		body["nik"] = "123"
		expectError(t, call(t, "PUT", myMembership, customer, body), 400, "invalid_request")
		eq(t, scalar[int](t, "SELECT count(*) FROM memberships"), 0, "nothing saved")
	})
	t.Run("an application without its documents cannot be sent", func(t *testing.T) {
		expectStatus(t, call(t, "PUT", myMembership, customer, memberDetails("Jalan Kenanga 5, Kota Depok")), 200)
		r := call(t, "POST", myMembership+"/submit", customer, nil)
		expectError(t, r, 400, "invalid_request")
		if r.get("data") != nil || r.get("error", "details", "residence") == nil {
			t.Fatalf("a different domicile asks for the residence proof: %v", r.body)
		}
	})
	t.Run("documents are checked, stored privately and replaced", func(t *testing.T) {
		expectError(t, putMemberDocument(t, customer, "ktp", []byte("%PDF-1.4")), 400, "invalid_request")
		eq(t, putMemberDocument(t, customer, "passport", jpegBytes).status, 404, "unknown kind")
		expectStatus(t, putMemberDocument(t, customer, "ktp", jpegBytes), 200)
		first := fakeStore.lastUpload().path
		expectStatus(t, putMemberDocument(t, customer, "ktp", pngBytes), 200)
		deleted := fakeStore.deleted()
		eq(t, deleted[len(deleted)-1], first, "the old file is removed")
		for _, kind := range []string{"kk", "sim", "selfie", "job", "residence"} {
			expectStatus(t, putMemberDocument(t, customer, kind, jpegBytes), 200)
		}
		if !strings.HasPrefix(fakeStore.lastUpload().path, "members/") {
			t.Fatalf("unexpected path %q", fakeStore.lastUpload().path)
		}
		recorder := rawGet(t, myMembership+"/documents/sim", customer)
		eq(t, recorder.Code, 200, "own document")
		eq(t, recorder.Header().Get("Cache-Control"), "private, no-store", "never cached")
		if !bytes.Equal(recorder.Body.Bytes(), jpegBytes) {
			t.Fatal("the photo comes back as it was uploaded")
		}
	})
	t.Run("a draft is not shown to staff", func(t *testing.T) {
		eq(t, call(t, "GET", "/admin/members", admin, nil).length("data"), 0, "list")
		eq(t, call(t, "GET", "/admin/members/"+publicOf("memberships", 1), admin, nil).status, 404, "detail")
	})
	t.Run("once sent it can no longer be edited and staff see it", func(t *testing.T) {
		r := call(t, "POST", myMembership+"/submit", customer, nil)
		expectStatus(t, r, 200)
		eq(t, r.str("data", "status"), "submitted", "status")
		waitForMail(t, "admin@example.com", "New membership application from Test budi@example.com", 1)
		expectError(t, call(t, "PUT", myMembership, customer, memberDetails("Jalan Kenanga 5, Kota Depok")), 409, "invalid_state")
		expectError(t, putMemberDocument(t, customer, "ktp", jpegBytes), 409, "invalid_state")
		list := call(t, "GET", "/admin/members?status=submitted&q=budi", admin, nil)
		expectStatus(t, list, 200)
		eq(t, list.length("data"), 1, "listed")
		id = list.str("data", 0, "id")
		eq(t, rawGet(t, "/admin/members/"+id+"/documents/ktp", admin).Code, 200, "staff read the document")
		eq(t, rawGet(t, "/admin/members/"+id+"/documents/ktp", customer).Code, 403, "a customer cannot")
		eq(t, call(t, "GET", "/admin/members", customer, nil).status, 403, "nor list")
		eq(t, call(t, "GET", myMembership, admin, nil).status, 403, "staff do not apply")
	})
	t.Run("a rejection needs a reason, tells the applicant and allows another try", func(t *testing.T) {
		expectError(t, decideMembership(t, admin, id, "approve", ""), 409, "invalid_state")
		expectError(t, decideMembership(t, admin, id, "reject", "  "), 400, "invalid_request")
		expectStatus(t, decideMembership(t, admin, id, "reject", "The KTP photo is blurred"), 200)
		mail := waitForMail(t, "budi@example.com", "Your membership application was not approved", 1)[0]
		if !strings.Contains(mail.Text, "The KTP photo is blurred") {
			t.Fatalf("the reason is in the email:\n%s", mail.Text)
		}
		eq(t, call(t, "GET", myMembership, customer, nil).str("data", "reason"), "The KTP photo is blurred", "reason")
		again := call(t, "POST", myMembership+"/submit", customer, nil)
		expectStatus(t, again, 200)
		eq(t, again.get("data", "reason"), nil, "reason cleared")
	})
	t.Run("survey, verification and approval make a member", func(t *testing.T) {
		expectStatus(t, decideMembership(t, admin, id, "survey", ""), 200)
		waitForMail(t, "budi@example.com", "Your membership survey is today", 1)
		expectStatus(t, decideMembership(t, admin, id, "verification", ""), 200)
		r := decideMembership(t, admin, id, "approve", "")
		expectStatus(t, r, 200)
		eq(t, r.str("data", "status"), "active", "status")
		waitForMail(t, "budi@example.com", "You are now a member", 1)
		eq(t, scalar[int](t, "SELECT count(*) FROM membership_events"), 6, "history")
		eq(t, scalar[int64](t, "SELECT user_id FROM memberships"), userID, "owner")
	})
	t.Run("a membership can be revoked with a reason", func(t *testing.T) {
		expectError(t, decideMembership(t, admin, id, "revoke", ""), 400, "invalid_request")
		expectStatus(t, decideMembership(t, admin, id, "revoke", "Unpaid damage"), 200)
		eq(t, call(t, "GET", myMembership, customer, nil).str("data", "status"), "revoked", "status")
	})
}

func TestMembershipNeedsAVerifiedEmail(t *testing.T) {
	reset(t)
	_, customer := newUnverifiedUser(t, "ani@example.com", "customer")
	expectStatus(t, call(t, "PUT", myMembership, customer, memberDetails("Jalan Melati 10, Jakarta Selatan")), 200)
	expectError(t, call(t, "POST", myMembership+"/submit", customer, nil), 403, "email_not_verified")
}

func TestDepositIsRecordedAtPickupAndReturn(t *testing.T) {
	reset(t)
	_, admin := newUser(t, "admin@example.com", "admin")
	customerID, customer := newUser(t, "budi@example.com", "customer")
	carID := newCar(t, "avanza", 350000, 0)
	id := confirmedBooking(t, customer, carID, 5, 8, 1000000)

	detail := call(t, "GET", adminBookingPath(id, ""), admin, nil)
	eq(t, detail.get("data", "member"), any(false), "not a member")
	eq(t, detail.num("data", "deposit_due"), int64(1000000), "due")

	mustExec(t, "INSERT INTO memberships (user_id, status) VALUES ($1, 'active')", customerID)
	detail = call(t, "GET", adminBookingPath(id, ""), admin, nil)
	eq(t, detail.get("data", "member"), any(true), "member")
	eq(t, detail.num("data", "deposit_due"), int64(0), "nothing due")

	expectStatus(t, putPickupNote(t, admin, id, "image/jpeg", jpegBytes), 200)
	expectStatus(t, call(t, "POST", adminBookingPath(id, "pickup"), admin, handoverBody(1000, 80, map[string]any{"deposit_amount": 1000000})), 200)
	back := func(extra map[string]any) response {
		return call(t, "POST", adminBookingPath(id, "return"), admin, handoverBody(1200, 80, extra))
	}
	expectError(t, back(nil), 400, "invalid_request")
	expectError(t, back(map[string]any{"deposit_returned": 2000000}), 400, "invalid_request")
	expectError(t, back(map[string]any{"deposit_returned": 800000}), 400, "invalid_request")
	expectStatus(t, back(map[string]any{"deposit_returned": 800000, "deposit_note": "Scratched bumper"}), 200)

	handovers := call(t, "GET", adminBookingPath(id, ""), admin, nil)
	eq(t, handovers.num("data", "handovers", 0, "deposit_amount"), int64(1000000), "received")
	eq(t, handovers.num("data", "handovers", 1, "deposit_amount"), int64(800000), "returned")
	eq(t, handovers.str("data", "handovers", 1, "deposit_note"), "Scratched bumper", "why")
}

func TestPickupNeedsTheDepositOfANonMember(t *testing.T) {
	reset(t)
	_, admin := newUser(t, "admin@example.com", "admin")
	_, customer := newUser(t, "budi@example.com", "customer")
	carID := newCar(t, "avanza", 350000, 0)
	id := confirmedBooking(t, customer, carID, 5, 8, 1000000)
	expectStatus(t, putPickupNote(t, admin, id, "image/jpeg", jpegBytes), 200)
	for _, extra := range []map[string]any{nil, {"deposit_amount": 999999}} {
		expectError(t, call(t, "POST", adminBookingPath(id, "pickup"), admin, handoverBody(1000, 80, extra)), 400, "invalid_request")
	}
	expectStatus(t, call(t, "POST", adminBookingPath(id, "pickup"), admin, handoverBody(1000, 80, map[string]any{"deposit_amount": 1000000})), 200)
}
