package app_test

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
)

func driverBody(overrides map[string]any) map[string]any {
	body := map[string]any{
		"full_name": "Andi Wijaya", "phone": "0811 2222", "license_number": "SIM-001",
		"ktp_number": "3174010101900001", "license_class": "B1", "license_expires_on": day(400),
		"email": "andi@example.com", "phone2": "0812 3333", "address": "Jl. Merdeka 1, Jakarta",
		"birth_date": "1990-01-01", "emergency_name": "Sari", "emergency_phone": "0813 4444", "notes": "Prefers weekdays",
	}
	for key, value := range overrides {
		body[key] = value
	}
	return body
}

func putDriverDocument(t *testing.T, token, driverPath, kind, partType string, data []byte) response {
	t.Helper()
	return multipartRequest(t, testRouter, driverPath+"/documents/"+kind, token, "file", kind+".jpg", partType, data, nil, "PUT")
}

func rawGet(t *testing.T, path, token string) *httptest.ResponseRecorder {
	t.Helper()
	request := httptest.NewRequest("GET", apiPrefix+path, nil)
	if token != "" {
		request.Header.Set("Authorization", "Bearer "+token)
	}
	recorder := httptest.NewRecorder()
	testRouter.ServeHTTP(recorder, request)
	contractCheck(t, request, recorder)
	return recorder
}

func TestDriverProfileFields(t *testing.T) {
	reset(t)
	_, admin := newUser(t, "admin@example.com", "admin")
	created := call(t, "POST", "/admin/drivers", admin, driverBody(nil))
	expectStatus(t, created, 201)
	path := "/admin/drivers/" + created.str("data", "id")
	for field, want := range map[string]string{
		"ktp_number": "3174010101900001", "email": "andi@example.com", "phone2": "0812 3333", "license_class": "B1",
		"birth_date": "1990-01-01", "emergency_name": "Sari", "emergency_phone": "0813 4444", "notes": "Prefers weekdays",
	} {
		eq(t, created.str("data", field), want, field)
	}
	eq(t, created.get("data", "complete"), any(false), "a driver without photos is not complete")
	eq(t, created.get("data", "has_license_photo"), any(false), "no license photo yet")

	t.Run("the details are checked", func(t *testing.T) {
		for name, body := range map[string]map[string]any{
			"a KTP number of 15 digits":  {"ktp_number": "317401010190000"},
			"a KTP number with letters":  {"ktp_number": "31740101019000AB"},
			"an email without a domain":  {"email": "andi@"},
			"an unknown license class":   {"license_class": "Z"},
			"a license that has expired": {"license_expires_on": day(-1)},
			"a birth date in the future": {"birth_date": day(30)},
			"a second number with text":  {"phone2": "call me"},
		} {
			expectError(t, call(t, "PATCH", path, admin, body), 400, "invalid_request")
			_ = name
		}
	})
	t.Run("a KTP number belongs to one driver", func(t *testing.T) {
		other := call(t, "POST", "/admin/drivers", admin, driverBody(map[string]any{"full_name": "Budi", "license_number": "SIM-002", "ktp_number": "3174010101900002"}))
		expectStatus(t, other, 201)
		expectError(t, call(t, "PATCH", "/admin/drivers/"+other.str("data", "id"), admin, map[string]any{"ktp_number": "3174010101900001"}), 409, "ktp_taken")
		expectError(t, call(t, "POST", "/admin/drivers", admin, driverBody(map[string]any{"license_number": "SIM-003"})), 409, "ktp_taken")
	})
	t.Run("an optional field can be cleared, a required one cannot", func(t *testing.T) {
		cleared := call(t, "PATCH", path, admin, map[string]any{"phone2": "", "notes": ""})
		expectStatus(t, cleared, 200)
		if cleared.get("data", "phone2") != nil || cleared.get("data", "notes") != nil {
			t.Fatalf("cleared fields are null: %v", cleared.get("data"))
		}
		eq(t, cleared.str("data", "email"), "andi@example.com", "other fields are kept")
		expectError(t, call(t, "PATCH", path, admin, map[string]any{"ktp_number": ""}), 400, "invalid_request")
		expectError(t, call(t, "PATCH", path, admin, map[string]any{"license_class": ""}), 400, "invalid_request")
	})
}

func TestDriverDocuments(t *testing.T) {
	reset(t)
	_, admin := newUser(t, "admin@example.com", "admin")
	_, customer := newUser(t, "budi@example.com", "customer")
	created := call(t, "POST", "/admin/drivers", admin, driverBody(nil))
	expectStatus(t, created, 201)
	id := created.str("data", "id")
	path := "/admin/drivers/" + id

	t.Run("nothing is there before an upload", func(t *testing.T) {
		recorder := rawGet(t, path+"/documents/license", admin)
		eq(t, recorder.Code, 404, "status")
		if !strings.Contains(recorder.Body.String(), "document_missing") {
			t.Fatalf("the answer says the file is missing: %s", recorder.Body.String())
		}
	})
	t.Run("a license photo is stored in the private bucket and read back with the login", func(t *testing.T) {
		before := fakeStore.uploadCount()
		r := putDriverDocument(t, admin, path, "license", "application/octet-stream", jpegBytes)
		expectStatus(t, r, 200)
		eq(t, r.get("data", "has_license_photo"), any(true), "license photo")
		eq(t, fakeStore.uploadCount()-before, 1, "one upload")
		upload := fakeStore.lastUpload()
		if !strings.HasPrefix(upload.path, "drivers/"+id+"/license-") || !strings.HasSuffix(upload.path, ".jpg") {
			t.Fatalf("unexpected object path %q", upload.path)
		}
		eq(t, upload.contentType, "image/jpeg", "content type is detected from the bytes")
		eq(t, upload.apiKey, testStorageKey, "service key")
		if r.body["data"] == nil || strings.Contains(strings.ToLower(toJSON(t, r.body)), "storage/v1") {
			t.Fatalf("the response must not carry a storage URL: %v", r.body)
		}
		recorder := rawGet(t, path+"/documents/license", admin)
		eq(t, recorder.Code, 200, "status")
		if !bytes.Equal(recorder.Body.Bytes(), jpegBytes) {
			t.Fatal("the photo comes back as it was uploaded")
		}
		eq(t, recorder.Header().Get("Cache-Control"), "private, no-store", "never cached")
		eq(t, recorder.Header().Get("Content-Type"), "image/jpeg", "content type")
	})
	t.Run("a new photo replaces the old one and deletes its file", func(t *testing.T) {
		before := fakeStore.lastUpload().path
		expectStatus(t, putDriverDocument(t, admin, path, "license", "image/png", pngBytes), 200)
		eq(t, rawGet(t, path+"/documents/license", admin).Header().Get("Content-Type"), "image/png", "the new type")
		deleted := fakeStore.deleted()
		if len(deleted) == 0 || deleted[len(deleted)-1] != before {
			t.Fatalf("the old object %q is deleted, deleted: %v", before, deleted)
		}
	})
	t.Run("only an image of at most 5 MB is accepted", func(t *testing.T) {
		before := fakeStore.uploadCount()
		expectError(t, putDriverDocument(t, admin, path, "ktp", "text/plain", []byte("not an image at all")), 400, "invalid_request")
		expectError(t, putDriverDocument(t, admin, path, "ktp", "image/jpeg", append(append([]byte{}, jpegBytes...), bytes.Repeat([]byte{1}, 5<<20)...)), 413, "file_too_large")
		expectError(t, putDriverDocument(t, admin, path, "passport", "image/jpeg", jpegBytes), 404, "not_found")
		eq(t, fakeStore.uploadCount()-before, 0, "rejected files never reach the storage")
	})
	t.Run("the driver is complete only with every detail and both photos", func(t *testing.T) {
		current := call(t, "GET", path, admin, nil)
		eq(t, current.get("data", "complete"), any(false), "the KTP photo is missing")
		done := putDriverDocument(t, admin, path, "ktp", "image/webp", webpBytes)
		expectStatus(t, done, 200)
		eq(t, done.get("data", "complete"), any(true), "complete")
		eq(t, done.get("data", "has_ktp_photo"), any(true), "KTP photo")
	})
	t.Run("a customer cannot read or upload", func(t *testing.T) {
		eq(t, rawGet(t, path+"/documents/license", customer).Code, 403, "read")
		expectError(t, putDriverDocument(t, customer, path, "license", "image/jpeg", jpegBytes), 403, "forbidden")
		eq(t, rawGet(t, path+"/documents/license", "").Code, 401, "no login")
	})
	t.Run("an unknown driver", func(t *testing.T) {
		expectError(t, putDriverDocument(t, admin, "/admin/drivers/"+missingID, "license", "image/jpeg", jpegBytes), 404, "not_found")
		eq(t, rawGet(t, "/admin/drivers/"+missingID+"/documents/license", admin).Code, 404, "read")
	})
	t.Run("a storage failure is reported and nothing is attached", func(t *testing.T) {
		other := call(t, "POST", "/admin/drivers", admin, driverBody(map[string]any{"full_name": "Citra", "license_number": "SIM-009", "ktp_number": "3174010101900009"}))
		fakeStore.failUploads(500)
		defer fakeStore.failUploads(0)
		expectError(t, putDriverDocument(t, admin, "/admin/drivers/"+other.str("data", "id"), "license", "image/jpeg", jpegBytes), 502, "storage_error")
		eq(t, call(t, "GET", "/admin/drivers/"+other.str("data", "id"), admin, nil).get("data", "has_license_photo"), any(false), "no photo")
	})
}

func TestOnlyCompleteDriversAreAssigned(t *testing.T) {
	reset(t)
	_, admin := newUser(t, "admin@example.com", "admin")
	_, customer := newUser(t, "budi@example.com", "customer")
	carID := newCar(t, "avanza", 350000, 150000)
	created := call(t, "POST", "/admin/drivers", admin, driverBody(nil))
	expectStatus(t, created, 201)
	path := "/admin/drivers/" + created.str("data", "id")

	expectError(t, book(t, customer, carID, "with_driver", 5, 7), 409, "driver_unavailable")
	expectStatus(t, putDriverDocument(t, admin, path, "license", "image/jpeg", jpegBytes), 200)
	expectError(t, book(t, customer, carID, "with_driver", 5, 7), 409, "driver_unavailable")
	expectStatus(t, putDriverDocument(t, admin, path, "ktp", "image/jpeg", jpegBytes), 200)
	expectStatus(t, book(t, customer, carID, "with_driver", 5, 7), 201)
}

func TestDeleteDrivers(t *testing.T) {
	reset(t)
	_, admin := newUser(t, "admin@example.com", "admin")
	_, customer := newUser(t, "budi@example.com", "customer")
	create := func(name, license, ktp string) string {
		r := call(t, "POST", "/admin/drivers", admin, driverBody(map[string]any{"full_name": name, "license_number": license, "ktp_number": ktp}))
		expectStatus(t, r, 201)
		return r.str("data", "id")
	}
	unused := create("Andi", "SIM-001", "3174010101900001")
	alsoUnused := create("Budi", "SIM-002", "3174010101900002")
	used := create("Citra", "SIM-003", "3174010101900003")
	expectStatus(t, putDriverDocument(t, admin, "/admin/drivers/"+unused, "license", "image/jpeg", jpegBytes), 200)
	expectStatus(t, putDriverDocument(t, admin, "/admin/drivers/"+unused, "ktp", "image/jpeg", jpegBytes), 200)
	expectStatus(t, call(t, "POST", "/admin/drivers/"+used+"/blocks", admin, map[string]any{"start_date": day(50), "end_date": day(51)}), 201)
	mustExec(t, `UPDATE drivers SET status = 'active' WHERE public_id = $1`, used)
	carID := newCar(t, "avanza", 350000, 150000)
	for _, other := range []string{unused, alsoUnused} {
		expectStatus(t, call(t, "PATCH", "/admin/drivers/"+other, admin, map[string]any{"status": "inactive"}), 200)
	}
	completeDriver(t, scalar[int64](t, "SELECT id FROM drivers WHERE public_id = $1", used))
	expectStatus(t, book(t, customer, carID, "with_driver", 5, 7), 201)

	t.Run("a driver a booking used is refused", func(t *testing.T) {
		expectError(t, call(t, "DELETE", "/admin/drivers/"+used, admin, nil), 409, "driver_used")
		eq(t, scalar[int](t, "SELECT count(*) FROM drivers WHERE public_id = $1", used), 1, "still there")
	})
	t.Run("a driver nobody used is deleted with the files and the leave days", func(t *testing.T) {
		before := len(fakeStore.deleted())
		expectStatus(t, call(t, "DELETE", "/admin/drivers/"+unused, admin, nil), 204)
		eq(t, scalar[int](t, "SELECT count(*) FROM drivers WHERE public_id = $1", unused), 0, "gone")
		eq(t, len(fakeStore.deleted())-before, 2, "both stored photos are deleted")
		expectError(t, call(t, "DELETE", "/admin/drivers/"+unused, admin, nil), 404, "not_found")
	})
	t.Run("several at once report what was deleted and what was kept", func(t *testing.T) {
		r := call(t, "POST", "/admin/drivers/delete", admin, map[string]any{"ids": []string{alsoUnused, used, missingID}})
		expectStatus(t, r, 200)
		eq(t, r.length("data", "deleted"), 1, "deleted")
		eq(t, r.str("data", "deleted", 0), alsoUnused, "the unused one")
		eq(t, r.length("data", "skipped"), 2, "kept or unknown")
		expectError(t, call(t, "POST", "/admin/drivers/delete", admin, map[string]any{"ids": []string{"nope"}}), 400, "invalid_request")
		expectError(t, call(t, "POST", "/admin/drivers/delete", customer, map[string]any{"ids": []string{used}}), 403, "forbidden")
	})
}

func toJSON(t *testing.T, value any) string {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}
