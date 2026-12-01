package app_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/golang-migrate/migrate/v4"
	_ "github.com/golang-migrate/migrate/v4/database/pgx/v5"
	_ "github.com/golang-migrate/migrate/v4/source/file"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/crypto/bcrypt"

	"go-rent/api/internal/app"
	"go-rent/api/internal/platform"
)

const (
	testSecret       = "test-secret"
	testPass         = "secret123"
	apiPrefix        = "/api/v1"
	testServerKey    = "SB-Mid-server-test"
	testSignatureKey = "signature-secret-test"
)

var (
	testPool        *pgxpool.Pool
	testRouter      http.Handler
	testDatabaseURL string
	fakeServerURL   string
	fakeStorageURL  string
	wib             = time.FixedZone("WIB", 7*60*60)
)

type response struct {
	status int
	header http.Header
	body   map[string]any
}

func TestMain(m *testing.M) {
	os.Exit(runTests(m))
}

func runTests(m *testing.M) int {
	gin.SetMode(gin.TestMode)
	gin.DefaultWriter = io.Discard

	ctx := context.Background()
	adminURL := os.Getenv("TEST_ADMIN_DATABASE_URL")
	if adminURL == "" {
		adminURL = "postgres://postgres@localhost:54330/postgres?sslmode=disable"
	}
	admin, err := pgx.Connect(ctx, adminURL)
	if err != nil {
		fmt.Fprintf(os.Stderr, "cannot connect to Postgres for tests (%v)\nstart the dev Postgres or set TEST_ADMIN_DATABASE_URL\n", err)
		return 1
	}
	defer admin.Close(ctx)

	name := fmt.Sprintf("rentcar_test_%d", time.Now().UnixNano())
	if _, err := admin.Exec(ctx, "CREATE DATABASE "+name); err != nil {
		fmt.Fprintf(os.Stderr, "create database: %v\n", err)
		return 1
	}
	defer admin.Exec(context.Background(), "DROP DATABASE "+name+" WITH (FORCE)")

	testURL, err := url.Parse(adminURL)
	if err != nil {
		fmt.Fprintf(os.Stderr, "parse url: %v\n", err)
		return 1
	}
	testURL.Path = "/" + name
	if err := migrateUp(*testURL); err != nil {
		fmt.Fprintf(os.Stderr, "migrate: %v\n", err)
		return 1
	}

	testPool, err = pgxpool.New(ctx, testURL.String())
	if err != nil {
		fmt.Fprintf(os.Stderr, "pool: %v\n", err)
		return 1
	}
	defer testPool.Close()

	testDatabaseURL = testURL.String()
	midtransServer := httptest.NewServer(fakeSnap)
	defer midtransServer.Close()
	fakeServerURL = midtransServer.URL
	storageServer := httptest.NewServer(fakeStore)
	defer storageServer.Close()
	fakeStorageURL = storageServer.URL

	if name := os.Getenv("TEST_PROFILE"); name != "" && name != activeProfileName {
		loaded, err := loadProfile(name)
		if err != nil {
			fmt.Fprintf(os.Stderr, "profile: %v\n", err)
			return 1
		}
		activeProfile, activeProfileName = loaded, name
	}

	testRouter = app.NewRouterWithMailer(testPool, baseConfig(), fakeMail)
	return m.Run()
}

func migrateUp(databaseURL url.URL) error {
	databaseURL.Scheme = "pgx5"
	runner, err := migrate.New("file://../../migrations", databaseURL.String())
	if err != nil {
		return err
	}
	defer runner.Close()
	return runner.Up()
}

func call(t *testing.T, method, path, token string, payload any) response {
	t.Helper()
	return callWith(t, method, path, token, nil, payload)
}

func callWith(t *testing.T, method, path, token string, headers map[string]string, payload any) response {
	t.Helper()
	var reader io.Reader
	switch body := payload.(type) {
	case nil:
	case string:
		reader = bytes.NewReader([]byte(body))
	default:
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		reader = bytes.NewReader(raw)
	}
	request := httptest.NewRequest(method, apiPrefix+path, reader)
	if payload != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		request.Header.Set("Authorization", "Bearer "+token)
	}
	for key, value := range headers {
		request.Header.Set(key, value)
	}
	recorder := httptest.NewRecorder()
	testRouter.ServeHTTP(recorder, request)
	contractCheck(t, request, recorder)

	result := response{status: recorder.Code, header: recorder.Header()}
	if recorder.Body.Len() > 0 {
		_ = json.Unmarshal(recorder.Body.Bytes(), &result.body)
	}
	return result
}

func (r response) get(path ...any) any {
	var current any = r.body
	for _, step := range path {
		switch key := step.(type) {
		case string:
			object, ok := current.(map[string]any)
			if !ok {
				return nil
			}
			current = object[key]
		case int:
			list, ok := current.([]any)
			if !ok || key >= len(list) {
				return nil
			}
			current = list[key]
		}
	}
	return current
}

func (r response) str(path ...any) string {
	value, _ := r.get(path...).(string)
	return value
}

func (r response) num(path ...any) int64 {
	value, _ := r.get(path...).(float64)
	return int64(value)
}

func (r response) length(path ...any) int {
	list, _ := r.get(path...).([]any)
	return len(list)
}

func eq[T comparable](t *testing.T, got, want T, what string) {
	t.Helper()
	if got != want {
		t.Fatalf("%s: got %v, want %v", what, got, want)
	}
}

func expectStatus(t *testing.T, r response, status int) {
	t.Helper()
	if r.status != status {
		t.Fatalf("status: got %d, want %d, body=%v", r.status, status, r.body)
	}
}

func expectError(t *testing.T, r response, status int, code string) {
	t.Helper()
	if r.status != status || r.str("error", "code") != code {
		t.Fatalf("want %d/%s, got %d/%s, body=%v", status, code, r.status, r.str("error", "code"), r.body)
	}
}

func resetDefaults(t *testing.T) {
	t.Helper()
	mustExec(t, "TRUNCATE users, cars, drivers, payment_notifications, promotions, commission_rates RESTART IDENTITY CASCADE")
	fakeSnap.reset()
	fakeStore.reset()
	fakeMail.reset()
}

func mustExec(t *testing.T, query string, args ...any) {
	t.Helper()
	if _, err := testPool.Exec(context.Background(), query, args...); err != nil {
		t.Fatalf("exec %q: %v", query, err)
	}
}

func scalar[T any](t *testing.T, query string, args ...any) T {
	t.Helper()
	var value T
	if err := testPool.QueryRow(context.Background(), query, args...).Scan(&value); err != nil {
		t.Fatalf("query %q: %v", query, err)
	}
	return value
}

func day(offset int) string {
	return time.Now().In(wib).AddDate(0, 0, offset).Format(time.DateOnly)
}

func newUser(t *testing.T, email, role string) (int64, string) {
	t.Helper()
	id, token := newUnverifiedUser(t, email, role)
	mustExec(t, "UPDATE users SET email_verified_at = now() WHERE id = $1", id)
	return id, token
}

func newUnverifiedUser(t *testing.T, email, role string) (int64, string) {
	t.Helper()
	r := call(t, "POST", "/auth/register", "", map[string]any{
		"email": email, "password": testPass, "full_name": "Test " + email,
	})
	expectStatus(t, r, 201)
	id := r.dbID("users")
	if role != "customer" {
		mustExec(t, "UPDATE users SET role = $1 WHERE id = $2", role, id)
	}
	return id, login(t, email)
}

func login(t *testing.T, email string) string {
	t.Helper()
	r := call(t, "POST", "/auth/login", "", map[string]any{"email": email, "password": testPass})
	expectStatus(t, r, 200)
	return r.str("data", "access_token")
}

func newCar(t *testing.T, slug string, rate, driverFee int64) int64 {
	t.Helper()
	return scalar[int64](t,
		`INSERT INTO cars (slug, plate_number, brand, model, year, category, transmission, seats, fuel_type, daily_rate, driver_daily_fee)
		 VALUES ($1, $1, 'Toyota', 'Avanza', 2022, 'mpv', 'manual', 7, 'petrol', $2, $3) RETURNING id`,
		slug, rate, driverFee)
}

func newDriver(t *testing.T, name string) int64 {
	t.Helper()
	ktp := fmt.Sprintf("%016d", 3000000000000000+payableSequence.Add(1))
	return scalar[int64](t,
		`INSERT INTO drivers (full_name, phone, license_number, ktp_number, license_class, license_expires_on, license_photo_path, ktp_photo_path)
		 VALUES ($1, '0811', $1, $2, 'A', current_date + 365, 'drivers/test/license.jpg', 'drivers/test/ktp.jpg') RETURNING id`, name, ktp)
}

func book(t *testing.T, token string, carID int64, rentalType string, startOffset, endOffset int) response {
	t.Helper()
	return call(t, "POST", "/bookings", token, map[string]any{
		"car_id": publicOf("cars", carID), "rental_type": rentalType,
		"start_date": day(startOffset), "end_date": day(endOffset),
	})
}

func insertBooking(t *testing.T, userID, carID int64, startOffset, endOffset int, status string) int64 {
	t.Helper()
	return scalar[int64](t,
		`INSERT INTO bookings (code, user_id, car_id, rental_type, period, status, daily_rate, hold_expires_at)
		 VALUES ('T-' || clock_timestamp()::text || random()::text, $1, $2, 'self_drive',
		         daterange($3::date, $4::date, '[)'), $5, 350000,
		         CASE WHEN $5::text = 'held' THEN now() + interval '10 minutes' END)
		 RETURNING id`,
		userID, carID, day(startOffset), day(endOffset), status)
}

func setStatus(t *testing.T, bookingID int64, status string) {
	t.Helper()
	mustExec(t,
		`UPDATE bookings SET status = $1,
		 hold_expires_at = CASE WHEN $1::text = 'held' THEN now() + interval '10 minutes' END
		 WHERE id = $2`, status, bookingID)
}

func expireHold(t *testing.T, bookingID int64) {
	t.Helper()
	mustExec(t, "UPDATE bookings SET hold_expires_at = now() - interval '1 minute' WHERE id = $1", bookingID)
}

func addPayment(t *testing.T, bookingID, gross int64, status string) {
	t.Helper()
	mustExec(t,
		`INSERT INTO payments (booking_id, order_id, gross_amount, status) VALUES ($1, $2, $3, $4)`,
		bookingID, fmt.Sprintf("ORD-%d-%d", bookingID, time.Now().UnixNano()), gross, status)
}

func confirmedBooking(t *testing.T, token string, carID int64, startOffset, endOffset int, gross int64) int64 {
	t.Helper()
	r := book(t, token, carID, "self_drive", startOffset, endOffset)
	expectStatus(t, r, 201)
	id := r.dbID("bookings")
	setStatus(t, id, "confirmed")
	addPayment(t, id, gross, "paid")
	return id
}

func callWithRawAuth(t *testing.T, authorization string) response {
	t.Helper()
	request := httptest.NewRequest("GET", apiPrefix+"/me", nil)
	request.Header.Set("Authorization", authorization)
	recorder := httptest.NewRecorder()
	testRouter.ServeHTTP(recorder, request)
	contractCheck(t, request, recorder)

	result := response{status: recorder.Code, header: recorder.Header()}
	_ = json.Unmarshal(recorder.Body.Bytes(), &result.body)
	return result
}

func bookConfirmed(t *testing.T, token string, carID int64, rentalType string, startOffset, endOffset int) response {
	t.Helper()
	r := book(t, token, carID, rentalType, startOffset, endOffset)
	if r.status == 201 {
		setStatus(t, r.dbID("bookings"), "confirmed")
	}
	return r
}

func baseConfig() platform.Config {
	return platform.Config{
		JWTSecret:             testSecret,
		BcryptCost:            bcrypt.MinCost,
		AccessTTL:             15 * time.Minute,
		RefreshTTL:            7 * 24 * time.Hour,
		MidtransServerKey:     testServerKey,
		MidtransSignatureKey:  testSignatureKey,
		MidtransBaseURL:       fakeServerURL,
		MidtransAPIURL:        fakeServerURL,
		SupabaseURL:           fakeStorageURL,
		SupabaseServiceKey:    testStorageKey,
		SupabaseBucket:        testStorageBucket,
		SupabasePrivateBucket: testPrivateBucket,
	}
}

func routerWith(mutate func(*platform.Config)) http.Handler {
	config := baseConfig()
	mutate(&config)
	return app.NewRouter(testPool, config)
}

func send(router http.Handler, method, path, token, remoteAddr string, headers map[string]string, payload any) (*httptest.ResponseRecorder, map[string]any) {
	var reader io.Reader
	if payload != nil {
		raw, _ := json.Marshal(payload)
		reader = bytes.NewReader(raw)
	}
	request := httptest.NewRequest(method, apiPrefix+path, reader)
	if payload != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		request.Header.Set("Authorization", "Bearer "+token)
	}
	if remoteAddr != "" {
		request.RemoteAddr = remoteAddr
	}
	for key, value := range headers {
		request.Header.Set(key, value)
	}
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, request)
	var body map[string]any
	_ = json.Unmarshal(recorder.Body.Bytes(), &body)
	return recorder, body
}

const missingID = "00000000-0000-4000-8000-000000000000"

func publicOf(table string, id int64) string {
	var publicID string
	err := testPool.QueryRow(context.Background(), "SELECT public_id::text FROM "+table+" WHERE id = $1", id).Scan(&publicID)
	if errors.Is(err, pgx.ErrNoRows) {
		return missingID
	}
	if err != nil {
		panic(fmt.Sprintf("public id of %s %d: %v", table, id, err))
	}
	return publicID
}

func (r response) dbID(table string) int64 {
	var id int64
	err := testPool.QueryRow(context.Background(), "SELECT id FROM "+table+" WHERE public_id = $1", r.str("data", "id")).Scan(&id)
	if err != nil {
		panic(fmt.Sprintf("%s %q is not in the database: %v (body %v)", table, r.str("data", "id"), err, r.body))
	}
	return id
}

func completeDriver(t *testing.T, driverID int64) {
	t.Helper()
	ktp := fmt.Sprintf("%016d", 3000000000000000+payableSequence.Add(1))
	mustExec(t,
		`UPDATE drivers SET ktp_number = $2, license_class = 'A', license_expires_on = current_date + 365,
		        license_photo_path = 'drivers/test/license.jpg', ktp_photo_path = 'drivers/test/ktp.jpg' WHERE id = $1`, driverID, ktp)
}
