package payment

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestTargetStatus(t *testing.T) {
	cases := []struct {
		transaction, fraud, want string
	}{
		{"settlement", "", "paid"},
		{"settlement", "accept", "paid"},
		{"settlement", "ACCEPT", "paid"},
		{"settlement", "deny", "failed"},
		{"capture", "accept", "paid"},
		{"capture", "challenge", ""},
		{"capture", "", ""},
		{"capture", "deny", "failed"},
		{"deny", "", "failed"},
		{"cancel", "", "failed"},
		{"failure", "", "failed"},
		{"expire", "", "expired"},
		{"EXPIRE", "", "expired"},
		{"pending", "", ""},
		{"authorize", "", ""},
		{"refund", "", ""},
		{"partial_refund", "", ""},
		{"chargeback", "", ""},
		{"", "", ""},
		{"nonsense", "accept", ""},
	}
	for _, tc := range cases {
		if got := targetStatus(tc.transaction, tc.fraud); got != tc.want {
			t.Errorf("targetStatus(%q, %q) = %q, want %q", tc.transaction, tc.fraud, got, tc.want)
		}
	}
}

func TestParseRupiah(t *testing.T) {
	cases := []struct {
		input string
		want  int64
		ok    bool
	}{
		{"10000.00", 10000, true},
		{"10000", 10000, true},
		{"10000.0", 10000, true},
		{"0.00", 0, true},
		{"1050000.0000", 1050000, true},
		{"10000.01", 0, false},
		{"10000.50", 0, false},
		{"-10000.00", 0, false},
		{"+10000.00", 0, false},
		{"", 0, false},
		{".00", 0, false},
		{"abc", 0, false},
		{"1e6", 0, false},
		{"1,000.00", 0, false},
		{" 100.00", 0, false},
		{"99999999999999999999.00", 0, false},
	}
	for _, tc := range cases {
		got, ok := parseRupiah(tc.input)
		if ok != tc.ok || got != tc.want {
			t.Errorf("parseRupiah(%q) = %d, %v; want %d, %v", tc.input, got, ok, tc.want, tc.ok)
		}
	}
}

func TestValidSignature(t *testing.T) {
	notification := Notification{OrderID: "RC-1", StatusCode: "200", GrossAmount: "1050000.00"}
	notification.SignatureKey = "d5cbcdf0d4ce6f43b0fa9f2d1b1f9b5ee07a1b4c93a7d1d0ee5d8f4b3d3c2a10"
	if validSignature(notification, "secret") {
		t.Fatal("a random signature must be rejected")
	}

	signed := notification
	signed.SignatureKey = computeSignature(notification, "secret")
	if !validSignature(signed, "secret") {
		t.Fatal("a correct signature must be accepted")
	}
	if validSignature(signed, "other-secret") {
		t.Fatal("a different key must be rejected")
	}
	signed.GrossAmount = "1.00"
	if validSignature(signed, "secret") {
		t.Fatal("changing gross_amount must invalidate the signature")
	}
	signed.GrossAmount = "1050000.00"
	signed.SignatureKey = strings.ToUpper(signed.SignatureKey)
	if !validSignature(signed, "secret") {
		t.Fatal("the case of the hex must not matter")
	}
	signed.SignatureKey = ""
	if validSignature(signed, "secret") {
		t.Fatal("an empty signature must be rejected")
	}
}

func TestOrderID(t *testing.T) {
	if got := orderID("RC-20261127-ABCDEF", 3); got != "RC-20261127-ABCDEF-3" {
		t.Fatalf("got %s", got)
	}
}

func TestServiceWithoutKeysIsUnavailable(t *testing.T) {
	service := NewService(nil, nil, nil, "", "")
	if _, err := service.Pay(context.Background(), "", 1); !errors.Is(err, errUnavailable) {
		t.Fatalf("Pay without a server key must return errUnavailable, got %v", err)
	}
	if err := service.HandleNotification(context.Background(), []byte(`{"order_id":"x"}`)); !errors.Is(err, errUnavailable) {
		t.Fatalf("a webhook without a signature key must accept nothing, got %v", err)
	}
}

func TestSignatureKeyFallsBackToServerKey(t *testing.T) {
	service := NewService(nil, nil, nil, "server-key", "")
	if service.signatureKey != "server-key" {
		t.Fatalf("got %q", service.signatureKey)
	}
	service = NewService(nil, nil, nil, "server-key", "signature-key")
	if service.signatureKey != "signature-key" {
		t.Fatalf("got %q", service.signatureKey)
	}
}

func TestMidtransClientCreateTransaction(t *testing.T) {
	order := Order{
		OrderID: "RC-1-1", GrossAmount: 1050000, ExpiryMinutes: 14,
		StartTime:    time.Date(2026, 11, 27, 3, 0, 0, 0, time.UTC),
		CustomerName: "Budi", CustomerEmail: "budi@example.com",
	}

	t.Run("successful request and response", func(t *testing.T) {
		var gotPath, gotAuth, gotContentType string
		var gotBody map[string]any
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			gotPath, gotAuth, gotContentType = r.URL.Path, r.Header.Get("Authorization"), r.Header.Get("Content-Type")
			_ = json.NewDecoder(r.Body).Decode(&gotBody)
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"token":"tok","redirect_url":"https://pay/tok"}`))
		}))
		defer server.Close()

		result, err := NewMidtransClient(server.URL+"/", server.URL, "server-key").CreateTransaction(context.Background(), order)
		if err != nil {
			t.Fatal(err)
		}
		if result.Token != "tok" || result.RedirectURL != "https://pay/tok" {
			t.Fatalf("wrong result: %+v", result)
		}
		if gotPath != "/snap/v1/transactions" {
			t.Errorf("path: %s", gotPath)
		}
		if gotAuth != "Basic "+base64.StdEncoding.EncodeToString([]byte("server-key:")) {
			t.Errorf("Authorization: %s", gotAuth)
		}
		if gotContentType != "application/json" {
			t.Errorf("Content-Type: %s", gotContentType)
		}
		expiry, _ := gotBody["expiry"].(map[string]any)
		if expiry["start_time"] != "2026-11-27 10:00:00 +0700" || expiry["unit"] != "minute" || expiry["duration"] != 14.0 {
			t.Errorf("wrong expiry: %v", expiry)
		}
		details, _ := gotBody["transaction_details"].(map[string]any)
		if details["order_id"] != "RC-1-1" || details["gross_amount"] != 1050000.0 {
			t.Errorf("wrong transaction_details: %v", details)
		}
		customer, _ := gotBody["customer_details"].(map[string]any)
		if _, hasPhone := customer["phone"]; hasPhone {
			t.Error("an empty phone must not be sent")
		}
	})

	failures := map[string]func(w http.ResponseWriter){
		"HTTP 401":   func(w http.ResponseWriter) { w.WriteHeader(401) },
		"HTTP 500":   func(w http.ResponseWriter) { w.WriteHeader(500) },
		"JSON rusak": func(w http.ResponseWriter) { w.WriteHeader(201); _, _ = w.Write([]byte("not json")) },
		"empty token": func(w http.ResponseWriter) {
			w.WriteHeader(201)
			_, _ = w.Write([]byte(`{"token":"","redirect_url":"x"}`))
		},
		"without redirect":        func(w http.ResponseWriter) { w.WriteHeader(201); _, _ = w.Write([]byte(`{"token":"x"}`)) },
		"body is an empty object": func(w http.ResponseWriter) { w.WriteHeader(201); _, _ = w.Write([]byte(`{}`)) },
	}
	for name, respond := range failures {
		t.Run(name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { respond(w) }))
			defer server.Close()
			if _, err := NewMidtransClient(server.URL, server.URL, "k").CreateTransaction(context.Background(), order); err == nil {
				t.Fatal("must fail")
			}
		})
	}

	t.Run("server unreachable", func(t *testing.T) {
		server := httptest.NewServer(http.NotFoundHandler())
		url := server.URL
		server.Close()
		if _, err := NewMidtransClient(url, url, "k").CreateTransaction(context.Background(), order); err == nil {
			t.Fatal("must fail")
		}
	})
	t.Run("context cancelled", func(t *testing.T) {
		release := make(chan struct{})
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			<-release
		}))
		defer server.Close()
		defer close(release)
		ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
		defer cancel()
		if _, err := NewMidtransClient(server.URL, server.URL, "k").CreateTransaction(ctx, order); err == nil {
			t.Fatal("must fail when the context runs out")
		}
	})
}
