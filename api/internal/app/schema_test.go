package app_test

import (
	"context"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
)

func execErr(query string, args ...any) error {
	_, err := testPool.Exec(context.Background(), query, args...)
	return err
}

func expectViolation(t *testing.T, err error, code, constraint string) {
	t.Helper()
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) {
		t.Fatalf("want pg error %s/%s, got %v", code, constraint, err)
	}
	if pgErr.Code != code || (constraint != "" && pgErr.ConstraintName != constraint) {
		t.Fatalf("want %s/%s, got %s/%s (%s)", code, constraint, pgErr.Code, pgErr.ConstraintName, pgErr.Message)
	}
}

func rawBooking(userID, carID int64, driverID any, rental, period, status string, driverFee int64, holdExpiry bool) error {
	return execErr(
		`INSERT INTO bookings (code, user_id, car_id, driver_id, rental_type, period, status, daily_rate, driver_daily_fee, hold_expires_at)
		 VALUES ('S-' || clock_timestamp()::text || random()::text, $1, $2, $3, $4, $5::daterange, $6, 100000, $7,
		         CASE WHEN $8::boolean THEN now() + interval '10 minutes' END)`,
		userID, carID, driverID, rental, period, status, driverFee, holdExpiry)
}

func schemaFixture(t *testing.T) (userID, carID int64) {
	t.Helper()
	reset(t)
	userID, _ = newUser(t, "schema@example.com", "customer")
	carID = newCar(t, "schema-car", 100000, 50000)
	return userID, carID
}

func TestSchemaCarOverlap(t *testing.T) {
	userID, carID := schemaFixture(t)
	if err := rawBooking(userID, carID, nil, "self_drive", "[2027-01-10,2027-01-15)", "confirmed", 0, false); err != nil {
		t.Fatal(err)
	}

	blocked := map[string]string{
		"same period":     "[2027-01-10,2027-01-15)",
		"partial overlap": "[2027-01-14,2027-01-20)",
		"inside":          "[2027-01-11,2027-01-12)",
		"enclosing":       "[2027-01-01,2027-01-30)",
	}
	for name, period := range blocked {
		t.Run("rejected "+name, func(t *testing.T) {
			err := rawBooking(userID, carID, nil, "self_drive", period, "held", 0, true)
			expectViolation(t, err, "23P01", "bookings_car_no_overlap")
		})
	}
	for _, status := range []string{"picked_up", "confirmed"} {
		t.Run("status "+status+" also blocks", func(t *testing.T) {
			err := rawBooking(userID, carID, nil, "self_drive", "[2027-01-12,2027-01-13)", status, 0, false)
			expectViolation(t, err, "23P01", "bookings_car_no_overlap")
		})
	}
	for _, status := range []string{"cancelled", "expired", "returned", "completed"} {
		t.Run("status "+status+" does not block", func(t *testing.T) {
			if err := rawBooking(userID, carID, nil, "self_drive", "[2027-01-10,2027-01-15)", status, 0, false); err != nil {
				t.Fatal(err)
			}
		})
	}
	t.Run("adjacent periods are allowed (half-open)", func(t *testing.T) {
		if err := rawBooking(userID, carID, nil, "self_drive", "[2027-01-15,2027-01-20)", "confirmed", 0, false); err != nil {
			t.Fatal(err)
		}
		if err := rawBooking(userID, carID, nil, "self_drive", "[2027-01-05,2027-01-10)", "confirmed", 0, false); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("another car is not affected", func(t *testing.T) {
		other := newCar(t, "schema-other", 100000, 0)
		if err := rawBooking(userID, other, nil, "self_drive", "[2027-01-10,2027-01-15)", "confirmed", 0, false); err != nil {
			t.Fatal(err)
		}
	})
}

func TestSchemaDriverOverlap(t *testing.T) {
	userID, carID := schemaFixture(t)
	otherCar := newCar(t, "schema-car-2", 100000, 50000)
	driverA := newDriver(t, "A")
	driverB := newDriver(t, "B")
	if err := rawBooking(userID, carID, driverA, "with_driver", "[2027-02-10,2027-02-15)", "confirmed", 50000, false); err != nil {
		t.Fatal(err)
	}

	t.Run("the same driver on another car on conflicting dates is rejected", func(t *testing.T) {
		err := rawBooking(userID, otherCar, driverA, "with_driver", "[2027-02-12,2027-02-14)", "held", 50000, true)
		expectViolation(t, err, "23P01", "bookings_driver_no_overlap")
	})
	t.Run("the same driver in an adjacent period is allowed", func(t *testing.T) {
		if err := rawBooking(userID, otherCar, driverA, "with_driver", "[2027-02-15,2027-02-17)", "confirmed", 50000, false); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("a different driver on the same dates is allowed", func(t *testing.T) {
		if err := rawBooking(userID, otherCar, driverB, "with_driver", "[2027-02-10,2027-02-12)", "confirmed", 50000, false); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("a cancelled booking does not block the driver", func(t *testing.T) {
		if err := rawBooking(userID, otherCar, driverA, "with_driver", "[2027-02-10,2027-02-15)", "cancelled", 50000, false); err != nil {
			t.Fatal(err)
		}
	})
}

func TestSchemaBookingChecks(t *testing.T) {
	userID, carID := schemaFixture(t)
	driverID := newDriver(t, "A")

	cases := []struct {
		name       string
		driverID   any
		rental     string
		period     string
		status     string
		fee        int64
		holdExpiry bool
		constraint string
	}{
		{"self_drive with a driver", driverID, "self_drive", "[2027-03-01,2027-03-02)", "confirmed", 0, false, "bookings_driver_consistent"},
		{"self_drive with a driver fee", nil, "self_drive", "[2027-03-01,2027-03-02)", "confirmed", 50000, false, "bookings_driver_consistent"},
		{"with_driver without a driver", nil, "with_driver", "[2027-03-01,2027-03-02)", "confirmed", 50000, false, "bookings_driver_consistent"},
		{"empty period", nil, "self_drive", "empty", "confirmed", 0, false, "bookings_period_valid"},
		{"period unbounded at the end", nil, "self_drive", "[2027-03-01,)", "confirmed", 0, false, "bookings_period_valid"},
		{"period unbounded at the start", nil, "self_drive", "(,2027-03-01)", "confirmed", 0, false, "bookings_period_valid"},
		{"held without hold_expires_at", nil, "self_drive", "[2027-03-01,2027-03-02)", "held", 0, false, "bookings_hold_has_expiry"},
		{"unknown status", nil, "self_drive", "[2027-03-01,2027-03-02)", "weird", 0, false, "bookings_status_check"},
		{"unknown rental_type", nil, "borrow", "[2027-03-01,2027-03-02)", "confirmed", 0, false, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := rawBooking(userID, carID, tc.driverID, tc.rental, tc.period, tc.status, tc.fee, tc.holdExpiry)
			expectViolation(t, err, "23514", tc.constraint)
		})
	}

	t.Run("a negative late_fee is rejected", func(t *testing.T) {
		if err := rawBooking(userID, carID, nil, "self_drive", "[2027-03-01,2027-03-02)", "confirmed", 0, false); err != nil {
			t.Fatal(err)
		}
		expectViolation(t, execErr("UPDATE bookings SET late_fee = -1"), "23514", "bookings_late_fee_check")
	})
	t.Run("a negative rate is rejected", func(t *testing.T) {
		expectViolation(t, execErr("UPDATE bookings SET daily_rate = -1"), "23514", "bookings_daily_rate_check")
	})
}

func TestSchemaGeneratedColumns(t *testing.T) {
	userID, carID := schemaFixture(t)
	driverID := newDriver(t, "A")
	if err := rawBooking(userID, carID, driverID, "with_driver", "[2027-04-01,2027-04-04)", "confirmed", 50000, false); err != nil {
		t.Fatal(err)
	}
	eq(t, scalar[int](t, "SELECT days FROM bookings"), 3, "days")
	eq(t, scalar[int64](t, "SELECT total_amount FROM bookings"), 450000, "total_amount = 3 * (100000 + 50000)")

	expectViolation(t, execErr("UPDATE bookings SET total_amount = 1"), "428C9", "")
	expectViolation(t, execErr("UPDATE bookings SET days = 1"), "428C9", "")

	mustExec(t, "UPDATE bookings SET daily_rate = 200000")
	eq(t, scalar[int64](t, "SELECT total_amount FROM bookings"), 750000, "the total follows the rate change")
	mustExec(t, "UPDATE bookings SET period = '[2027-04-01,2027-04-02)'")
	eq(t, scalar[int](t, "SELECT days FROM bookings"), 1, "days follows the period change")
}

func TestSchemaPayments(t *testing.T) {
	userID, carID := schemaFixture(t)
	bookingID := insertBooking(t, userID, carID, 10, 12, "confirmed")

	insert := func(orderID string, gross, refund int64, status string) error {
		return execErr(`INSERT INTO payments (booking_id, order_id, gross_amount, refund_amount, status) VALUES ($1, $2, $3, $4, $5)`,
			bookingID, orderID, gross, refund, status)
	}
	expectViolation(t, insert("P1", 1000, 1001, "paid"), "23514", "payments_refund_within_amount")
	expectViolation(t, insert("P2", 1000, -1, "paid"), "23514", "payments_refund_within_amount")
	expectViolation(t, insert("P3", 0, 0, "paid"), "23514", "payments_gross_amount_check")
	expectViolation(t, insert("P4", 1000, 0, "weird"), "23514", "payments_status_check")
	if err := insert("P5", 1000, 1000, "refunded"); err != nil {
		t.Fatalf("a refund equal to gross must be allowed: %v", err)
	}
	expectViolation(t, insert("P5", 1000, 0, "paid"), "23505", "payments_order_id_key")

	err := execErr(`INSERT INTO payments (booking_id, order_id, gross_amount) VALUES (999999, 'PX', 1000)`)
	expectViolation(t, err, "23503", "")

	expectViolation(t, execErr("DELETE FROM bookings WHERE id = $1", bookingID), "23503", "")
}

func TestSchemaPaymentNotificationsAreIdempotent(t *testing.T) {
	reset(t)
	insert := func(orderID, status, code string) error {
		return execErr(`INSERT INTO payment_notifications (order_id, transaction_status, status_code, payload) VALUES ($1, $2, $3, '{}')`,
			orderID, status, code)
	}
	if err := insert("O1", "pending", "201"); err != nil {
		t.Fatal(err)
	}
	expectViolation(t, insert("O1", "pending", "201"), "23505", "")
	if err := insert("O1", "settlement", "200"); err != nil {
		t.Fatalf("different statuses for the same order must be allowed: %v", err)
	}
	if err := insert("O2", "pending", "201"); err != nil {
		t.Fatalf("a different order must be allowed: %v", err)
	}
}

func TestSchemaBlocks(t *testing.T) {
	_, carID := schemaFixture(t)
	driverID := newDriver(t, "A")

	insertMaintenance := func(period string) error {
		return execErr("INSERT INTO maintenance_blocks (car_id, period) VALUES ($1, $2::daterange)", carID, period)
	}
	insertLeave := func(period string) error {
		return execErr("INSERT INTO driver_blocks (driver_id, period) VALUES ($1, $2::daterange)", driverID, period)
	}

	if err := insertMaintenance("[2027-05-10,2027-05-12)"); err != nil {
		t.Fatal(err)
	}
	expectViolation(t, insertMaintenance("[2027-05-11,2027-05-13)"), "23P01", "maintenance_blocks_no_overlap")
	expectViolation(t, insertMaintenance("empty"), "23514", "maintenance_blocks_period_valid")
	if err := insertMaintenance("[2027-05-12,2027-05-14)"); err != nil {
		t.Fatalf("adjacent maintenance must be allowed: %v", err)
	}

	if err := insertLeave("[2027-05-10,2027-05-12)"); err != nil {
		t.Fatal(err)
	}
	expectViolation(t, insertLeave("[2027-05-11,2027-05-13)"), "23P01", "driver_blocks_no_overlap")
	expectViolation(t, insertLeave("[2027-05-01,)"), "23514", "driver_blocks_period_valid")
}

func TestSchemaUsersAndCars(t *testing.T) {
	reset(t)
	insertUser := func(email, role string) error {
		return execErr("INSERT INTO users (email, password_hash, full_name, role) VALUES ($1, 'x', 'N', $2)", email, role)
	}
	if err := insertUser("Two@Example.com", "customer"); err != nil {
		t.Fatal(err)
	}
	expectViolation(t, insertUser("two@example.com", "customer"), "23505", "users_email_key")
	expectViolation(t, insertUser("three@example.com", "root"), "23514", "users_role_check")
	mustExec(t, "INSERT INTO users (email, password_hash, full_name) VALUES ('empat@example.com', 'x', 'N')")
	eq(t, scalar[string](t, "SELECT role FROM users WHERE email = 'empat@example.com'"), "customer", "default role")

	insertCar := func(slug, plate, category string, seats, year int, rate int64) error {
		return execErr(
			`INSERT INTO cars (slug, plate_number, brand, model, year, category, transmission, seats, fuel_type, daily_rate)
			 VALUES ($1, $2, 'B', 'M', $5, $3, 'manual', $4, 'petrol', $6)`, slug, plate, category, seats, year, rate)
	}
	if err := insertCar("c1", "P1", "mpv", 7, 2022, 1000); err != nil {
		t.Fatal(err)
	}
	expectViolation(t, insertCar("c1", "P2", "mpv", 7, 2022, 1000), "23505", "cars_slug_key")
	expectViolation(t, insertCar("c2", "P1", "mpv", 7, 2022, 1000), "23505", "cars_plate_number_key")
	expectViolation(t, insertCar("c3", "P3", "tank", 7, 2022, 1000), "23514", "cars_category_check")
	expectViolation(t, insertCar("c4", "P4", "mpv", 0, 2022, 1000), "23514", "cars_seats_check")
	expectViolation(t, insertCar("c5", "P5", "mpv", 7, 1800, 1000), "23514", "cars_year_check")
	expectViolation(t, insertCar("c6", "P6", "mpv", 7, 2022, -1), "23514", "cars_daily_rate_check")
}

func TestSchemaHandoversAndCascades(t *testing.T) {
	userID, carID := schemaFixture(t)
	bookingID := insertBooking(t, userID, carID, 10, 12, "confirmed")

	insertHandover := func(kind string, odometer, fuel int) error {
		return execErr("INSERT INTO handovers (booking_id, kind, odometer_km, fuel_level) VALUES ($1, $2, $3, $4)",
			bookingID, kind, odometer, fuel)
	}
	if err := insertHandover("pickup", 1000, 80); err != nil {
		t.Fatal(err)
	}
	expectViolation(t, insertHandover("pickup", 1000, 80), "23505", "")
	expectViolation(t, insertHandover("weird", 1000, 80), "23514", "handovers_kind_check")
	expectViolation(t, insertHandover("return", -1, 80), "23514", "handovers_odometer_km_check")
	expectViolation(t, insertHandover("return", 1000, 101), "23514", "handovers_fuel_level_check")
	if err := insertHandover("return", 1100, 50); err != nil {
		t.Fatal(err)
	}

	mustExec(t, "INSERT INTO booking_events (booking_id, to_status) VALUES ($1, 'held')", bookingID)
	mustExec(t, "DELETE FROM bookings WHERE id = $1", bookingID)
	eq(t, scalar[int](t, "SELECT count(*) FROM handovers"), 0, "the handover is deleted too")
	eq(t, scalar[int](t, "SELECT count(*) FROM booking_events"), 0, "the events are deleted too")

	expectViolation(t, insertBookingDelete(t, userID), "23503", "")
}

func insertBookingDelete(t *testing.T, userID int64) error {
	t.Helper()
	carID := newCar(t, "cascade-car", 1000, 0)
	insertBooking(t, userID, carID, 20, 22, "confirmed")
	return execErr("DELETE FROM users WHERE id = $1", userID)
}

func TestSchemaRefreshTokensCascadeWithUser(t *testing.T) {
	reset(t)
	userID, _ := newUser(t, "token@example.com", "customer")
	mustExec(t, "INSERT INTO refresh_tokens (user_id, token_hash, expires_at) VALUES ($1, 'h1', now() + interval '1 day')", userID)
	expectViolation(t, execErr("INSERT INTO refresh_tokens (user_id, token_hash, expires_at) VALUES ($1, 'h1', now())", userID), "23505", "refresh_tokens_token_hash_key")
	mustExec(t, "DELETE FROM users WHERE id = $1", userID)
	eq(t, scalar[int](t, "SELECT count(*) FROM refresh_tokens"), 0, "the token is deleted too")
}

func TestSchemaUpdatedAtTrigger(t *testing.T) {
	reset(t)
	userID, _ := newUser(t, "trigger@example.com", "customer")
	mustExec(t, "SELECT pg_sleep(0.05)")
	mustExec(t, "UPDATE users SET full_name = 'Baru' WHERE id = $1", userID)
	if !scalar[bool](t, "SELECT updated_at > created_at FROM users WHERE id = $1", userID) {
		t.Fatal("updated_at must advance after an update")
	}
}
