package fleet

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestSupabaseStorageUploadBuildsTheRequestAndPublicURL(t *testing.T) {
	var method, path, apiKey, authorization, contentType, upsert string
	var body []byte
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		method, path = r.Method, r.URL.EscapedPath()
		apiKey, authorization, contentType, upsert = r.Header.Get("apikey"), r.Header.Get("Authorization"), r.Header.Get("Content-Type"), r.Header.Get("x-upsert")
		body, _ = io.ReadAll(r.Body)
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	storage := NewSupabaseStorage(server.URL+"/", "secret-key", "my bucket")
	publicURL, err := storage.Upload(context.Background(), "cars/7/a b.jpg", "image/jpeg", []byte("bytes"))
	if err != nil {
		t.Fatal(err)
	}
	if method != http.MethodPost || path != "/storage/v1/object/my%20bucket/cars/7/a%20b.jpg" {
		t.Errorf("request = %s %s", method, path)
	}
	if apiKey != "secret-key" || authorization != "Bearer secret-key" || contentType != "image/jpeg" || upsert != "false" {
		t.Errorf("headers: apikey=%q auth=%q type=%q upsert=%q", apiKey, authorization, contentType, upsert)
	}
	if string(body) != "bytes" {
		t.Errorf("body = %q", body)
	}
	if want := server.URL + "/storage/v1/object/public/my%20bucket/cars/7/a b.jpg"; publicURL != want {
		t.Errorf("public URL = %q, want %q", publicURL, want)
	}
}

func TestSupabaseStorageErrorsAreReported(t *testing.T) {
	for _, status := range []int{400, 401, 403, 404, 413, 500, 503} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(status)
			_, _ = w.Write([]byte(`{"error":"nope"}`))
		}))
		storage := NewSupabaseStorage(server.URL, "k", "b")
		if _, err := storage.Upload(context.Background(), "x.jpg", "image/jpeg", []byte("x")); err == nil {
			t.Errorf("upload must fail on %d", status)
		}
		if err := storage.Delete(context.Background(), "x.jpg"); err == nil {
			t.Errorf("delete must fail on %d", status)
		}
		server.Close()
	}

	unreachable := httptest.NewServer(http.NotFoundHandler())
	address := unreachable.URL
	unreachable.Close()
	storage := NewSupabaseStorage(address, "k", "b")
	if _, err := storage.Upload(context.Background(), "x.jpg", "image/jpeg", nil); err == nil {
		t.Error("an unreachable server must fail the upload")
	}
	if err := storage.Delete(context.Background(), "x.jpg"); err == nil {
		t.Error("an unreachable server must fail the delete")
	}
}

func TestSupabaseStorageDelete(t *testing.T) {
	var method, path string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		method, path = r.Method, r.URL.Path
	}))
	defer server.Close()

	if err := NewSupabaseStorage(server.URL, "k", "bucket").Delete(context.Background(), "cars/1/x.png"); err != nil {
		t.Fatal(err)
	}
	if method != http.MethodDelete || path != "/storage/v1/object/bucket/cars/1/x.png" {
		t.Errorf("request = %s %s", method, path)
	}
}

func TestSupabaseStorageObjectPath(t *testing.T) {
	storage := NewSupabaseStorage("https://project.supabase.co", "k", "car-photos")
	cases := []struct {
		url  string
		path string
		ok   bool
	}{
		{"https://project.supabase.co/storage/v1/object/public/car-photos/cars/1/a.jpg", "cars/1/a.jpg", true},
		{"https://project.supabase.co/storage/v1/object/public/other-bucket/cars/1/a.jpg", "", false},
		{"https://evil.example.com/storage/v1/object/public/car-photos/cars/1/a.jpg", "", false},
		{"https://cdn.example.com/a.jpg", "", false},
		{"", "", false},
	}
	for _, tc := range cases {
		path, ok := storage.ObjectPath(tc.url)
		if ok != tc.ok || (ok && path != tc.path) {
			t.Errorf("ObjectPath(%q) = %q, %v; want %q, %v", tc.url, path, ok, tc.path, tc.ok)
		}
	}
}

func TestSlugify(t *testing.T) {
	cases := []struct {
		brand, model string
		year         int
		want         string
	}{
		{"Toyota", "Avanza", 2022, "toyota-avanza-2022"},
		{"Mercedes-Benz", " C 200 AMG! ", 2022, "mercedes-benz-c-200-amg-2022"},
		{"  Honda  ", "CR-V", 2020, "honda-cr-v-2020"},
		{"日本", "車", 2021, "2021"},
		{"A", "B", 1990, "a-b-1990"},
	}
	for _, tc := range cases {
		if got := slugify(tc.brand, tc.model, tc.year); got != tc.want {
			t.Errorf("slugify(%q, %q, %d) = %q, want %q", tc.brand, tc.model, tc.year, got, tc.want)
		}
	}
}

func TestNormalizers(t *testing.T) {
	if got := normalizePlate("  b   1234  abc "); got != "B 1234 ABC" {
		t.Errorf("normalizePlate = %q", got)
	}
	if got := normalizePlate("   "); got != "" {
		t.Errorf("a blank plate must normalize to empty, got %q", got)
	}
	if got := normalizeLicense("  sim-001 "); got != "SIM-001" {
		t.Errorf("normalizeLicense = %q", got)
	}
}
