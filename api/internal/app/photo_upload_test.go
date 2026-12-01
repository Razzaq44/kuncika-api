package app_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/textproto"
	"regexp"
	"strings"
	"testing"

	"go-rent/api/internal/platform"
)

var (
	jpegBytes = append([]byte{0xFF, 0xD8, 0xFF, 0xE0, 0x00, 0x10, 'J', 'F', 'I', 'F', 0x00}, bytes.Repeat([]byte{0x01}, 64)...)
	pngBytes  = append([]byte{0x89, 'P', 'N', 'G', 0x0D, 0x0A, 0x1A, 0x0A}, bytes.Repeat([]byte{0x02}, 64)...)
	webpBytes = append([]byte("RIFF\x00\x00\x00\x00WEBPVP8 "), bytes.Repeat([]byte{0x03}, 64)...)
)

func multipartRequest(t *testing.T, router http.Handler, path, token, field, filename, partType string, data []byte, fields map[string]string, method ...string) response {
	t.Helper()
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	if field != "" {
		header := textproto.MIMEHeader{}
		header.Set("Content-Disposition", fmt.Sprintf(`form-data; name=%q; filename=%q`, field, filename))
		header.Set("Content-Type", partType)
		part, err := writer.CreatePart(header)
		if err != nil {
			t.Fatal(err)
		}
		part.Write(data)
	}
	for key, value := range fields {
		writer.WriteField(key, value)
	}
	writer.Close()

	verb := "POST"
	if len(method) > 0 {
		verb = method[0]
	}
	request := httptest.NewRequest(verb, apiPrefix+path, &body)
	request.Header.Set("Content-Type", writer.FormDataContentType())
	if token != "" {
		request.Header.Set("Authorization", "Bearer "+token)
	}
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, request)
	contractCheck(t, request, recorder)
	result := response{status: recorder.Code, header: recorder.Header()}
	_ = json.Unmarshal(recorder.Body.Bytes(), &result.body)
	return result
}

func uploadPhoto(t *testing.T, token string, carID int64, filename string, data []byte, fields map[string]string) response {
	t.Helper()
	return multipartRequest(t, testRouter, adminCarPath(carID)+"/photos", token, "file", filename, "application/octet-stream", data, fields)
}

func TestAdminPhotoUpload(t *testing.T) {
	reset(t)
	_, admin := newUser(t, "admin@example.com", "admin")
	carID := newCar(t, "avanza", 350000, 0)

	t.Run("stores JPEG, PNG and WebP in the bucket and records the public URL", func(t *testing.T) {
		for _, sample := range []struct {
			name        string
			data        []byte
			contentType string
			extension   string
		}{
			{"photo.jpg", jpegBytes, "image/jpeg", "jpg"},
			{"photo.png", pngBytes, "image/png", "png"},
			{"photo.webp", webpBytes, "image/webp", "webp"},
		} {
			before := fakeStore.uploadCount()
			r := uploadPhoto(t, admin, carID, sample.name, sample.data, nil)
			expectStatus(t, r, 201)

			eq(t, fakeStore.uploadCount()-before, 1, "uploads")
			upload := fakeStore.lastUpload()
			pattern := regexp.MustCompile(fmt.Sprintf(`^cars/%s/[0-9a-f]{24}.%s$`, publicOf("cars", carID), sample.extension))
			if !pattern.MatchString(upload.path) {
				t.Fatalf("object path %q does not match %s", upload.path, pattern)
			}
			eq(t, upload.contentType, sample.contentType, "Content-Type comes from the detected image type")
			eq(t, upload.apiKey, testStorageKey, "apikey header")
			eq(t, upload.authorize, "Bearer "+testStorageKey, "Authorization header")
			eq(t, upload.upsert, "false", "never overwrite an existing object")
			if !bytes.Equal(upload.data, sample.data) {
				t.Fatal("the stored bytes must equal the uploaded bytes")
			}
			wantURL := fmt.Sprintf("%s/storage/v1/object/public/%s/%s", fakeStorageURL, testStorageBucket, upload.path)
			eq(t, r.str("data", "url"), wantURL, "public URL")
		}
	})
	t.Run("the uploaded photos appear in the public car detail", func(t *testing.T) {
		detail := call(t, "GET", "/cars/avanza", "", nil)
		eq(t, detail.length("data", "photos"), 3, "photos")
		for index := 0; index < 3; index++ {
			if !strings.HasPrefix(detail.str("data", "photos", index, "url"), fakeStorageURL+"/storage/v1/object/public/") {
				t.Fatalf("unexpected URL %s", detail.str("data", "photos", index, "url"))
			}
		}
	})
	t.Run("the type is detected from the content, not the file name or the client's Content-Type", func(t *testing.T) {
		disguised := multipartRequest(t, testRouter, adminCarPath(carID)+"/photos", admin, "file", "shell.php", "text/html", jpegBytes, nil)
		expectStatus(t, disguised, 201)
		eq(t, strings.HasSuffix(disguised.str("data", "url"), ".jpg"), true, "stored with the real extension")

		before := fakeStore.uploadCount()
		for name, data := range map[string][]byte{
			"gif":            []byte("GIF89a" + strings.Repeat("x", 40)),
			"pdf":            []byte("%PDF-1.7 " + strings.Repeat("x", 40)),
			"html":           []byte("<html><body>hello</body></html>"),
			"svg":            []byte(`<?xml version="1.0"?><svg xmlns="http://www.w3.org/2000/svg"></svg>`),
			"plain text":     []byte(strings.Repeat("just text ", 10)),
			"executable":     []byte("MZ" + strings.Repeat("\x00", 60)),
			"truncated jpeg": {0xFF, 0xD8},
		} {
			r := uploadPhoto(t, admin, carID, "image.jpg", data, nil)
			expectError(t, r, 400, "invalid_request")
			if r.get("error", "details", "file") == nil {
				t.Fatalf("%s: details must name the file field, got %v", name, r.get("error", "details"))
			}
		}
		eq(t, fakeStore.uploadCount()-before, 0, "rejected files never reach the storage")
	})
	t.Run("rejects an empty file, a missing file, and a wrong field name", func(t *testing.T) {
		before := fakeStore.uploadCount()
		expectError(t, uploadPhoto(t, admin, carID, "empty.jpg", nil, nil), 400, "invalid_request")
		expectError(t, multipartRequest(t, testRouter, adminCarPath(carID)+"/photos", admin, "", "", "", nil, map[string]string{"position": "1"}), 400, "invalid_request")
		expectError(t, multipartRequest(t, testRouter, adminCarPath(carID)+"/photos", admin, "image", "a.jpg", "image/jpeg", jpegBytes, nil), 400, "invalid_request")
		eq(t, fakeStore.uploadCount()-before, 0, "nothing uploaded")
	})
	t.Run("enforces the 5 MB limit", func(t *testing.T) {
		exact := append([]byte(nil), jpegBytes...)
		exact = append(exact, bytes.Repeat([]byte{0x04}, 5<<20-len(exact))...)
		expectStatus(t, uploadPhoto(t, admin, carID, "exact.jpg", exact, nil), 201)

		before := fakeStore.uploadCount()
		over := append(exact, 0x05)
		expectError(t, uploadPhoto(t, admin, carID, "over.jpg", over, nil), 413, "file_too_large")
		huge := append([]byte(nil), jpegBytes...)
		huge = append(huge, bytes.Repeat([]byte{0x06}, 8<<20)...)
		expectError(t, uploadPhoto(t, admin, carID, "huge.jpg", huge, nil), 413, "file_too_large")
		eq(t, fakeStore.uploadCount()-before, 0, "oversized files never reach the storage")
	})
	t.Run("position handling", func(t *testing.T) {
		explicit := uploadPhoto(t, admin, carID, "p.jpg", jpegBytes, map[string]string{"position": "7"})
		expectStatus(t, explicit, 201)
		eq(t, explicit.num("data", "position"), 7, "explicit position")

		before := fakeStore.uploadCount()
		for _, bad := range []string{"abc", "-1", "1001", "1.5"} {
			expectError(t, uploadPhoto(t, admin, carID, "p.jpg", jpegBytes, map[string]string{"position": bad}), 400, "invalid_request")
		}
		eq(t, fakeStore.uploadCount()-before, 0, "invalid positions are rejected before uploading")
	})
	t.Run("an unknown car is a 404 and nothing is uploaded", func(t *testing.T) {
		before := fakeStore.uploadCount()
		expectError(t, uploadPhoto(t, admin, 99999, "a.jpg", jpegBytes, nil), 404, "not_found")
		expectError(t, multipartRequest(t, testRouter, "/admin/cars/abc/photos", admin, "file", "a.jpg", "image/jpeg", jpegBytes, nil), 404, "not_found")
		eq(t, fakeStore.uploadCount()-before, 0, "uploads")
	})
	t.Run("a storage failure is a 502 and leaves no photo row", func(t *testing.T) {
		rows := scalar[int](t, "SELECT count(*) FROM car_photos")
		for _, failure := range []int{500, 403, 400} {
			fakeStore.failUploads(failure)
			expectError(t, uploadPhoto(t, admin, carID, "a.jpg", jpegBytes, nil), 502, "storage_error")
		}
		fakeStore.failUploads(0)
		eq(t, scalar[int](t, "SELECT count(*) FROM car_photos"), rows, "no rows were added")
		expectStatus(t, uploadPhoto(t, admin, carID, "a.jpg", jpegBytes, nil), 201)
	})
	t.Run("requires an admin", func(t *testing.T) {
		_, customer := newUser(t, "budi@example.com", "customer")
		expectError(t, uploadPhoto(t, customer, carID, "a.jpg", jpegBytes, nil), 403, "forbidden")
		expectError(t, uploadPhoto(t, "", carID, "a.jpg", jpegBytes, nil), 401, "unauthorized")
	})
	t.Run("registering an external URL as JSON still works on the same path", func(t *testing.T) {
		r := call(t, "POST", adminCarPath(carID)+"/photos", admin, map[string]any{"url": "https://cdn.example.com/a.jpg"})
		expectStatus(t, r, 201)
		eq(t, r.str("data", "url"), "https://cdn.example.com/a.jpg", "url")
	})
}

func TestAdminPhotoUploadWithoutConfiguredStorage(t *testing.T) {
	reset(t)
	_, admin := newUser(t, "admin@example.com", "admin")
	carID := newCar(t, "avanza", 350000, 0)
	router := routerWith(func(config *platform.Config) {
		config.SupabaseURL, config.SupabaseServiceKey = "", ""
	})

	r := multipartRequest(t, router, adminCarPath(carID)+"/photos", admin, "file", "a.jpg", "image/jpeg", jpegBytes, nil)
	expectError(t, r, 503, "storage_unavailable")
	eq(t, fakeStore.uploadCount(), 0, "uploads")
	eq(t, scalar[int](t, "SELECT count(*) FROM car_photos"), 0, "photos")

	login := call(t, "POST", "/auth/login", "", map[string]any{"email": "admin@example.com", "password": testPass})
	registered, _ := send(router, "POST", adminCarPath(carID)+"/photos", login.str("data", "access_token"), "", nil, map[string]any{"url": "https://cdn.example.com/a.jpg"})
	eq(t, registered.Code, 201, "registering an external URL needs no storage")
}

func TestDeletingAPhotoRemovesItsStoredObject(t *testing.T) {
	reset(t)
	_, admin := newUser(t, "admin@example.com", "admin")
	carID := newCar(t, "avanza", 350000, 0)
	photoPath := func(id string) string { return adminCarPath(carID) + "/photos/" + id }

	uploaded := uploadPhoto(t, admin, carID, "a.jpg", jpegBytes, nil)
	expectStatus(t, uploaded, 201)
	objectPath := fakeStore.lastUpload().path
	eq(t, fakeStore.objectCount(), 1, "stored objects")

	t.Run("deletes the row and the object", func(t *testing.T) {
		eq(t, call(t, "DELETE", photoPath(uploaded.str("data", "id")), admin, nil).status, 204, "status")
		eq(t, scalar[int](t, "SELECT count(*) FROM car_photos"), 0, "rows")
		deleted := fakeStore.deleted()
		eq(t, len(deleted), 1, "delete calls")
		eq(t, deleted[0], objectPath, "object path")
		eq(t, fakeStore.objectCount(), 0, "stored objects")
	})
	t.Run("a storage failure does not fail the deletion", func(t *testing.T) {
		again := uploadPhoto(t, admin, carID, "b.jpg", jpegBytes, nil)
		fakeStore.failDeletes(500)
		eq(t, call(t, "DELETE", photoPath(again.str("data", "id")), admin, nil).status, 204, "status")
		fakeStore.failDeletes(0)
		eq(t, scalar[int](t, "SELECT count(*) FROM car_photos"), 0, "the row is gone")
	})
	t.Run("photos registered by URL never touch the storage", func(t *testing.T) {
		before := len(fakeStore.deleted())
		external := call(t, "POST", adminCarPath(carID)+"/photos", admin, map[string]any{"url": "https://cdn.example.com/a.jpg"})
		lookalike := call(t, "POST", adminCarPath(carID)+"/photos", admin, map[string]any{"url": "https://evil.example.com/storage/v1/object/public/" + testStorageBucket + "/cars/1/x.jpg"})
		eq(t, call(t, "DELETE", photoPath(external.str("data", "id")), admin, nil).status, 204, "status")
		eq(t, call(t, "DELETE", photoPath(lookalike.str("data", "id")), admin, nil).status, 204, "status")
		eq(t, len(fakeStore.deleted())-before, 0, "no storage deletes for foreign URLs")
	})
	t.Run("deleting a missing photo does not touch the storage", func(t *testing.T) {
		before := len(fakeStore.deleted())
		expectError(t, call(t, "DELETE", photoPath(missingID), admin, nil), 404, "not_found")
		eq(t, len(fakeStore.deleted())-before, 0, "no storage deletes")
	})
}
