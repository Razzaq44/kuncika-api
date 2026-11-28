package app_test

import (
	"context"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"go-rent/api/internal/app"
)

type runningServer struct {
	url    string
	cancel context.CancelFunc
	done   chan error
}

func startServer(t *testing.T) *runningServer {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- app.Serve(ctx, listener, testPool, baseConfig()) }()
	server := &runningServer{url: "http://" + listener.Addr().String(), cancel: cancel, done: done}
	t.Cleanup(cancel)
	return server
}

func (s *runningServer) waitStopped(t *testing.T) error {
	t.Helper()
	select {
	case err := <-s.done:
		return err
	case <-time.After(10 * time.Second):
		t.Fatal("the server did not stop in time")
		return nil
	}
}

func TestServeAnswersRequestsAndStopsCleanly(t *testing.T) {
	reset(t)
	server := startServer(t)

	var response *http.Response
	var err error
	for range 50 {
		if response, err = http.Get(server.url + "/healthz"); err == nil {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(response.Body)
	response.Body.Close()
	eq(t, response.StatusCode, 200, "healthz status")
	if !strings.Contains(string(body), `"ok"`) {
		t.Fatalf("unexpected body %s", body)
	}

	server.cancel()
	if err := server.waitStopped(t); err != nil {
		t.Fatalf("a graceful shutdown returns nil, got %v", err)
	}
	if _, err := http.Get(server.url + "/healthz"); err == nil {
		t.Fatal("the listener must be closed after shutdown")
	}
}

func TestServeFinishesInFlightRequestsBeforeStopping(t *testing.T) {
	reset(t)
	_, token := newUser(t, "budi@example.com", "customer")
	created := book(t, token, newCar(t, "avanza", 350000, 0), "self_drive", 5, 8)
	expectStatus(t, created, 201)
	server := startServer(t)
	fakeSnap.delaySnap(700 * time.Millisecond)

	type result struct {
		status int
		err    error
	}
	finished := make(chan result, 1)
	go func() {
		request, _ := http.NewRequest("POST", server.url+apiPrefix+"/bookings/"+strconv.FormatInt(created.num("data", "id"), 10)+"/pay", nil)
		request.Header.Set("Authorization", "Bearer "+token)
		response, err := http.DefaultClient.Do(request)
		if err != nil {
			finished <- result{err: err}
			return
		}
		response.Body.Close()
		finished <- result{status: response.StatusCode}
	}()

	deadline := time.Now().Add(5 * time.Second)
	for fakeSnap.callCount() == 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	server.cancel()
	if err := server.waitStopped(t); err != nil {
		t.Fatalf("graceful shutdown must wait for the request, got %v", err)
	}
	outcome := <-finished
	if outcome.err != nil {
		t.Fatalf("the in-flight request failed: %v", outcome.err)
	}
	eq(t, outcome.status, 200, "the payment request that was running during shutdown still completes")
	eq(t, scalar[int](t, "SELECT count(*) FROM payments"), 1, "and its payment is stored")
}

func TestServeStartsTheHoldSweeper(t *testing.T) {
	reset(t)
	userID, _ := newUser(t, "budi@example.com", "customer")
	id := insertBooking(t, userID, newCar(t, "avanza", 350000, 0), 5, 7, "held")
	expireHold(t, id)

	server := startServer(t)
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if scalar[string](t, "SELECT status FROM bookings WHERE id = $1", id) == "expired" {
			server.cancel()
			if err := server.waitStopped(t); err != nil {
				t.Fatal(err)
			}
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("the sweeper that Serve starts must expire the stale hold on startup")
}

func TestServeReturnsTheListenerError(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	listener.Close()
	err = app.Serve(context.Background(), listener, testPool, baseConfig())
	if err == nil {
		t.Fatal("serving on a closed listener must fail instead of hanging")
	}
}

func TestServeCutsOffClientsThatStallTheRequestBody(t *testing.T) {
	reset(t)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	config := baseConfig()
	config.ReadTimeout = 400 * time.Millisecond
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- app.Serve(ctx, listener, testPool, config) }()
	defer func() {
		cancel()
		<-done
	}()

	connection, err := net.Dial("tcp", listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close()
	request := "POST /api/v1/auth/login HTTP/1.1\r\nHost: x\r\nContent-Type: application/json\r\nContent-Length: 1000\r\n\r\n{\"email\":"
	if _, err := connection.Write([]byte(request)); err != nil {
		t.Fatal(err)
	}

	started := time.Now()
	connection.SetReadDeadline(started.Add(4 * time.Second))
	_, readErr := io.ReadAll(connection)
	elapsed := time.Since(started)
	if ne, ok := readErr.(net.Error); ok && ne.Timeout() {
		t.Fatal("the server held a stalled request open for 4 seconds, the read timeout did not apply")
	}
	if elapsed > 3*time.Second {
		t.Fatalf("the stalled connection was only closed after %s", elapsed)
	}

	healthy, err := http.Get("http://" + listener.Addr().String() + "/healthz")
	if err != nil {
		t.Fatal(err)
	}
	healthy.Body.Close()
	eq(t, healthy.StatusCode, 200, "the server keeps serving other clients")
}
