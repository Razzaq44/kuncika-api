package app_test

import (
	"context"
	"crypto/sha512"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"
)

type snapCall struct {
	authorization string
	body          map[string]any
}

type statusReply struct {
	statusCode        string
	transactionStatus string
	fraudStatus       string
	grossAmount       string
}

type fakeMidtrans struct {
	mutex          sync.Mutex
	calls          []snapCall
	counter        int
	failWith       int
	rawBody        string
	statusCalls    []string
	statusAuth     []string
	statusFailWith int
	statusReplies  map[string]statusReply
	cancelCalls    []string
	cancelAuth     []string
	cancelFailWith int
	snapDelay      time.Duration
}

var fakeSnap = &fakeMidtrans{}

func (f *fakeMidtrans) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Path
	switch {
	case path == "/snap/v1/transactions" && r.Method == http.MethodPost:
		f.serveSnap(w, r)
	case strings.HasPrefix(path, "/v2/") && strings.HasSuffix(path, "/status") && r.Method == http.MethodGet:
		f.serveStatus(w, r, strings.TrimSuffix(strings.TrimPrefix(path, "/v2/"), "/status"))
	case strings.HasPrefix(path, "/v2/") && strings.HasSuffix(path, "/cancel") && r.Method == http.MethodPost:
		f.serveCancel(w, r, strings.TrimSuffix(strings.TrimPrefix(path, "/v2/"), "/cancel"))
	default:
		http.NotFound(w, r)
	}
}

func (f *fakeMidtrans) serveSnap(w http.ResponseWriter, r *http.Request) {
	var body map[string]any
	_ = json.NewDecoder(r.Body).Decode(&body)

	f.mutex.Lock()
	delay := f.snapDelay
	f.mutex.Unlock()
	time.Sleep(delay)

	f.mutex.Lock()
	defer f.mutex.Unlock()
	f.calls = append(f.calls, snapCall{authorization: r.Header.Get("Authorization"), body: body})

	w.Header().Set("Content-Type", "application/json")
	switch {
	case f.failWith != 0:
		w.WriteHeader(f.failWith)
		fmt.Fprint(w, `{"error_messages":["failed"]}`)
	case f.rawBody != "":
		w.WriteHeader(http.StatusCreated)
		fmt.Fprint(w, f.rawBody)
	default:
		f.counter++
		w.WriteHeader(http.StatusCreated)
		fmt.Fprintf(w, `{"token":"snap-token-%d","redirect_url":"https://app.sandbox.midtrans.com/snap/v4/redirection/snap-token-%d"}`, f.counter, f.counter)
	}
}

func (f *fakeMidtrans) serveStatus(w http.ResponseWriter, r *http.Request, orderID string) {
	f.mutex.Lock()
	f.statusCalls = append(f.statusCalls, orderID)
	f.statusAuth = append(f.statusAuth, r.Header.Get("Authorization"))
	failWith := f.statusFailWith
	reply, overridden := f.statusReplies[orderID]
	f.mutex.Unlock()

	w.Header().Set("Content-Type", "application/json")
	if failWith != 0 {
		w.WriteHeader(failWith)
		fmt.Fprint(w, `{"status_message":"failed"}`)
		return
	}
	if !overridden {
		var gross int64
		err := testPool.QueryRow(context.Background(), "SELECT gross_amount FROM payments WHERE order_id = $1", orderID).Scan(&gross)
		if err != nil {
			fmt.Fprint(w, `{"status_code":"404","status_message":"Transaction doesn't exist."}`)
			return
		}
		reply = statusReply{statusCode: "200", transactionStatus: "settlement", fraudStatus: "accept", grossAmount: fmt.Sprintf("%d.00", gross)}
	}
	fmt.Fprintf(w, `{"order_id":%q,"status_code":%q,"gross_amount":%q,"transaction_status":%q,"fraud_status":%q}`,
		orderID, reply.statusCode, reply.grossAmount, reply.transactionStatus, reply.fraudStatus)
}

func (f *fakeMidtrans) serveCancel(w http.ResponseWriter, r *http.Request, orderID string) {
	f.mutex.Lock()
	f.cancelCalls = append(f.cancelCalls, orderID)
	f.cancelAuth = append(f.cancelAuth, r.Header.Get("Authorization"))
	failWith := f.cancelFailWith
	f.mutex.Unlock()

	w.Header().Set("Content-Type", "application/json")
	if failWith != 0 {
		w.WriteHeader(failWith)
		fmt.Fprint(w, `{"status_message":"cannot cancel"}`)
		return
	}
	fmt.Fprintf(w, `{"order_id":%q,"status_code":"200","transaction_status":"cancel"}`, orderID)
}

func (f *fakeMidtrans) reset() {
	f.mutex.Lock()
	defer f.mutex.Unlock()
	f.calls, f.counter, f.failWith, f.rawBody = nil, 0, 0, ""
	f.statusCalls, f.statusAuth, f.statusFailWith, f.statusReplies = nil, nil, 0, nil
	f.cancelCalls, f.cancelAuth, f.cancelFailWith, f.snapDelay = nil, nil, 0, 0
}

func (f *fakeMidtrans) callCount() int {
	f.mutex.Lock()
	defer f.mutex.Unlock()
	return len(f.calls)
}

func (f *fakeMidtrans) lastCall() snapCall {
	f.mutex.Lock()
	defer f.mutex.Unlock()
	return f.calls[len(f.calls)-1]
}

func (f *fakeMidtrans) failNext(status int) {
	f.mutex.Lock()
	defer f.mutex.Unlock()
	f.failWith = status
}

func (f *fakeMidtrans) respondWith(raw string) {
	f.mutex.Lock()
	defer f.mutex.Unlock()
	f.rawBody = raw
}

func (f *fakeMidtrans) recover() {
	f.mutex.Lock()
	defer f.mutex.Unlock()
	f.failWith, f.rawBody = 0, ""
}

func (f *fakeMidtrans) replyStatus(orderID string, reply statusReply) {
	f.mutex.Lock()
	defer f.mutex.Unlock()
	if f.statusReplies == nil {
		f.statusReplies = map[string]statusReply{}
	}
	f.statusReplies[orderID] = reply
}

func (f *fakeMidtrans) failStatus(status int) {
	f.mutex.Lock()
	defer f.mutex.Unlock()
	f.statusFailWith = status
}

func (f *fakeMidtrans) failCancel(status int) {
	f.mutex.Lock()
	defer f.mutex.Unlock()
	f.cancelFailWith = status
}

func (f *fakeMidtrans) statusChecks() []string {
	f.mutex.Lock()
	defer f.mutex.Unlock()
	return append([]string(nil), f.statusCalls...)
}

func (f *fakeMidtrans) cancellations() []string {
	f.mutex.Lock()
	defer f.mutex.Unlock()
	return append([]string(nil), f.cancelCalls...)
}

func nested(object map[string]any, path ...string) any {
	var current any = object
	for _, key := range path {
		next, ok := current.(map[string]any)
		if !ok {
			return nil
		}
		current = next[key]
	}
	return current
}

func notificationFor(orderID, statusCode, gross, transactionStatus, fraudStatus, paymentType string) map[string]any {
	return notificationSignedWith(testSignatureKey, orderID, statusCode, gross, transactionStatus, fraudStatus, paymentType)
}

func notificationSignedWith(key, orderID, statusCode, gross, transactionStatus, fraudStatus, paymentType string) map[string]any {
	sum := sha512.Sum512([]byte(orderID + statusCode + gross + key))
	payload := map[string]any{
		"order_id":           orderID,
		"status_code":        statusCode,
		"gross_amount":       gross,
		"transaction_status": transactionStatus,
		"payment_type":       paymentType,
		"signature_key":      hex.EncodeToString(sum[:]),
	}
	if fraudStatus != "" {
		payload["fraud_status"] = fraudStatus
	}
	return payload
}

func notify(t *testing.T, payload any) response {
	t.Helper()
	return call(t, "POST", "/webhooks/midtrans", "", payload)
}

func (f *fakeMidtrans) delaySnap(delay time.Duration) {
	f.mutex.Lock()
	defer f.mutex.Unlock()
	f.snapDelay = delay
}
