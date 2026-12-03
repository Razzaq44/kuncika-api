package app_test

import (
	"bytes"
	"strings"
	"testing"
)

func putPickupNote(t *testing.T, token string, id int64, partType string, data []byte) response {
	t.Helper()
	return multipartRequest(t, testRouter, adminBookingPath(id, "pickup-note"), token, "file", "note.jpg", partType, data, nil, "PUT")
}

func TestPickupNeedsTheSignedNote(t *testing.T) {
	reset(t)
	_, admin := newUser(t, "admin@example.com", "admin")
	_, customer := newUser(t, "budi@example.com", "customer")
	carID := newCar(t, "avanza", 350000, 0)
	id := confirmedBooking(t, customer, carID, 5, 8, 1000000)
	path := adminBookingPath(id, "pickup-note")

	t.Run("nothing is there before an upload, and the booking says so", func(t *testing.T) {
		recorder := rawGet(t, path, admin)
		eq(t, recorder.Code, 404, "status")
		if !strings.Contains(recorder.Body.String(), "document_missing") {
			t.Fatalf("the answer says the file is missing: %s", recorder.Body.String())
		}
		eq(t, call(t, "GET", adminBookingPath(id, ""), admin, nil).get("data", "pickup_note"), any(false), "pickup_note")
	})
	t.Run("a pickup without the note is refused and the booking stays confirmed", func(t *testing.T) {
		expectError(t, call(t, "POST", adminBookingPath(id, "pickup"), admin, handoverBody(1000, 80, map[string]any{"deposit_amount": 1000000})), 400, "invalid_request")
		eq(t, scalar[string](t, "SELECT status FROM bookings WHERE id = $1", id), "confirmed", "status")
		eq(t, scalar[int](t, "SELECT count(*) FROM handovers WHERE booking_id = $1", id), 0, "handovers")
	})
	t.Run("only staff who may record a pickup can upload, and only images are taken", func(t *testing.T) {
		eq(t, putPickupNote(t, customer, id, "image/jpeg", jpegBytes).status, 403, "customer")
		expectError(t, putPickupNote(t, admin, id, "image/jpeg", []byte("%PDF-1.4 not an image")), 400, "invalid_request")
		expectError(t, putPickupNote(t, admin, id, "image/jpeg", append(append([]byte{}, jpegBytes...), bytes.Repeat([]byte{1}, 5<<20)...)), 413, "file_too_large")
		eq(t, fakeStore.uploadCount(), 0, "nothing reached the storage")
	})
	t.Run("the note is stored privately and read back with the login", func(t *testing.T) {
		r := putPickupNote(t, admin, id, "application/octet-stream", jpegBytes)
		expectStatus(t, r, 200)
		eq(t, r.get("data", "pickup_note"), any(true), "pickup_note")
		upload := fakeStore.lastUpload()
		if !strings.HasPrefix(upload.path, "pickup-notes/"+publicOf("bookings", id)+"/") || !strings.HasSuffix(upload.path, ".jpg") {
			t.Fatalf("unexpected object path %q", upload.path)
		}
		if strings.Contains(strings.ToLower(toJSON(t, r.body)), "storage/v1") {
			t.Fatalf("the response must not carry a storage URL: %v", r.body)
		}
		recorder := rawGet(t, path, admin)
		eq(t, recorder.Code, 200, "status")
		if !bytes.Equal(recorder.Body.Bytes(), jpegBytes) {
			t.Fatal("the photo comes back as it was uploaded")
		}
		eq(t, recorder.Header().Get("Cache-Control"), "private, no-store", "never cached")
		eq(t, rawGet(t, path, customer).Code, 403, "a customer cannot read it")
	})
	t.Run("a new photo replaces the old one and removes it from the storage", func(t *testing.T) {
		first := fakeStore.lastUpload().path
		expectStatus(t, putPickupNote(t, admin, id, "image/png", pngBytes), 200)
		eq(t, scalar[string](t, "SELECT pickup_note_path FROM bookings WHERE id = $1", id) != first, true, "the path changed")
		deleted := fakeStore.deleted()
		eq(t, deleted[len(deleted)-1], first, "the old object is removed")
	})
	t.Run("with the note the pickup goes through, and after it the note can no longer be replaced", func(t *testing.T) {
		expectStatus(t, call(t, "POST", adminBookingPath(id, "pickup"), admin, handoverBody(1000, 80, map[string]any{"deposit_amount": 1000000})), 200)
		expectError(t, putPickupNote(t, admin, id, "image/jpeg", jpegBytes), 409, "invalid_state")
		eq(t, rawGet(t, path, admin).Code, 200, "the note stays readable")
	})
	t.Run("a booking that does not exist has no note", func(t *testing.T) {
		eq(t, putPickupNote(t, admin, 99999, "image/jpeg", jpegBytes).status, 404, "upload")
		eq(t, rawGet(t, adminBookingPath(99999, "pickup-note"), admin).Code, 404, "read")
	})
}
