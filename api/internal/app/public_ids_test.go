package app_test

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

var uuidShape = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)

func idViolations(path string, value any) []string {
	var found []string
	switch typed := value.(type) {
	case map[string]any:
		for key, child := range typed {
			childPath := path + "." + key
			if key == "id" || (strings.HasSuffix(key, "_id") && key != "order_id") || key == "handled_by" || key == "cancelled_by" {
				switch id := child.(type) {
				case nil:
				case string:
					if !uuidShape.MatchString(id) {
						found = append(found, fmt.Sprintf("%s is %q, not a random uuid", childPath, id))
					}
				default:
					found = append(found, fmt.Sprintf("%s is %v (%T), not a uuid string", childPath, id, id))
				}
			}
			found = append(found, idViolations(childPath, child)...)
		}
	case []any:
		for index, child := range typed {
			found = append(found, idViolations(path+"["+strconv.Itoa(index)+"]", child)...)
		}
	}
	return found
}

func expectOnlyPublicIDs(t *testing.T, name string, r response) {
	t.Helper()
	if r.status >= 300 {
		t.Fatalf("%s: unexpected status %d: %v", name, r.status, r.body)
	}
	for _, violation := range idViolations("$", r.body) {
		t.Errorf("%s: %s", name, violation)
	}
}

func TestNoSequentialIDsAreEverExposed(t *testing.T) {
	reset(t)
	_, admin := newUser(t, "admin@example.com", "admin")
	_, management := newUser(t, "mgmt@example.com", "management")
	userID, customer := newUser(t, "budi@example.com", "customer")

	car := call(t, "POST", "/admin/cars", admin, carBody(nil))
	expectOnlyPublicIDs(t, "create car", car)
	carPath := "/admin/cars/" + car.str("data", "id")
	driver := call(t, "POST", "/admin/drivers", admin, map[string]any{"full_name": "Andi", "phone": "0811", "license_number": "SIM-1"})
	expectOnlyPublicIDs(t, "create driver", driver)
	completeDriver(t, driver.dbID("drivers"))
	driverPath := "/admin/drivers/" + driver.str("data", "id")

	photo := call(t, "POST", carPath+"/photos", admin, map[string]any{"url": "https://img/a.jpg"})
	expectOnlyPublicIDs(t, "add photo", photo)
	maintenance := call(t, "POST", carPath+"/maintenance", admin, map[string]any{"start_date": day(60), "end_date": day(62)})
	expectOnlyPublicIDs(t, "create maintenance", maintenance)
	leave := call(t, "POST", driverPath+"/blocks", admin, map[string]any{"start_date": day(70), "end_date": day(72)})
	expectOnlyPublicIDs(t, "create driver leave", leave)

	booked := call(t, "POST", "/bookings", customer, map[string]any{
		"car_id": car.str("data", "id"), "rental_type": "with_driver", "start_date": day(5), "end_date": day(7),
	})
	expectStatus(t, booked, 201)
	bookingID := booked.dbID("bookings")
	setStatus(t, bookingID, "confirmed")
	addPayment(t, bookingID, 1000000, "paid")
	bookingPath := "/bookings/" + booked.str("data", "id")
	adminBooking := "/admin/bookings/" + booked.str("data", "id")

	attachPickupNote(t, booked.dbID("bookings"))

	responses := map[string]response{
		"booking created":     booked,
		"booking list":        call(t, "GET", "/bookings", customer, nil),
		"booking detail":      call(t, "GET", bookingPath, customer, nil),
		"me":                  call(t, "GET", "/me", customer, nil),
		"catalog list":        call(t, "GET", "/cars", "", nil),
		"catalog detail":      call(t, "GET", "/cars/"+car.str("data", "slug"), "", nil),
		"availability":        call(t, "GET", "/cars/"+car.str("data", "slug")+"/availability?from="+day(0)+"&to="+day(30), "", nil),
		"admin car list":      call(t, "GET", "/admin/cars", admin, nil),
		"admin car detail":    call(t, "GET", carPath, admin, nil),
		"admin car update":    call(t, "PATCH", carPath, admin, map[string]any{"seats": 6}),
		"maintenance list":    call(t, "GET", carPath+"/maintenance", admin, nil),
		"admin driver list":   call(t, "GET", "/admin/drivers", admin, nil),
		"admin driver edit":   call(t, "PATCH", driverPath, admin, map[string]any{"phone": "0899"}),
		"driver leave list":   call(t, "GET", driverPath+"/blocks", admin, nil),
		"admin booking list":  call(t, "GET", "/admin/bookings", admin, nil),
		"admin booking":       call(t, "GET", adminBooking, admin, nil),
		"admin pickup":        call(t, "POST", adminBooking+"/pickup", admin, handoverBody(1000, 80, map[string]any{"deposit_amount": 1000000})),
		"admin return":        call(t, "POST", adminBooking+"/return", admin, handoverBody(1200, 60, map[string]any{"deposit_returned": 1000000})),
		"admin booking again": call(t, "GET", adminBooking, admin, nil),
		"admin complete":      call(t, "POST", adminBooking+"/complete", admin, nil),
		"report cars":         call(t, "GET", "/reports/utilization"+rangeQuery(day(0), day(30)), management, nil),
		"report top cars":     call(t, "GET", "/reports/top-cars"+rangeQuery(day(0), day(30)), management, nil),
	}
	for name, r := range responses {
		expectOnlyPublicIDs(t, name, r)
	}

	t.Run("a refund answers with a public payment id", func(t *testing.T) {
		cancelled := call(t, "POST", adminBooking+"/cancel", admin, nil)
		if cancelled.status == 200 {
			expectOnlyPublicIDs(t, "cancel", cancelled)
		}
		other := call(t, "POST", "/bookings", customer, map[string]any{"car_id": car.str("data", "id"), "rental_type": "self_drive", "start_date": day(40), "end_date": day(41)})
		expectStatus(t, other, 201)
		adminCancelled := call(t, "POST", "/admin/bookings/"+other.str("data", "id")+"/cancel", admin, map[string]any{"reason": "test"})
		expectOnlyPublicIDs(t, "admin cancel", adminCancelled)
		expectOnlyPublicIDs(t, "cancelled booking detail", call(t, "GET", "/admin/bookings/"+other.str("data", "id"), admin, nil))
		refundBooking := confirmedBooking(t, customer, newCar(t, "second", 400000, 0), 20, 22, 800000)
		mustExec(t, "UPDATE bookings SET status = 'cancelled' WHERE id = $1", refundBooking)
		refund := call(t, "POST", adminBookingPath(refundBooking, "refund"), admin, map[string]any{"refund_amount": 1000})
		expectStatus(t, refund, 200)
		expectOnlyPublicIDs(t, "refund", refund)
	})
	_ = userID
}

func TestSequentialIDsDoNotWorkInPaths(t *testing.T) {
	reset(t)
	_, admin := newUser(t, "admin@example.com", "admin")
	userID, customer := newUser(t, "budi@example.com", "customer")
	carID := newCar(t, "avanza", 350000, 0)
	driverID := newDriver(t, "Andi")
	bookingID := insertBooking(t, userID, carID, 5, 7, "held")

	numeric := func(id int64) string { return strconv.FormatInt(id, 10) }
	cases := []struct {
		name, method, path, token string
	}{
		{"booking", "GET", "/bookings/" + numeric(bookingID), customer},
		{"booking cancel", "POST", "/bookings/" + numeric(bookingID) + "/cancel", customer},
		{"booking pay", "POST", "/bookings/" + numeric(bookingID) + "/pay", customer},
		{"admin booking", "GET", "/admin/bookings/" + numeric(bookingID), admin},
		{"admin pickup", "POST", "/admin/bookings/" + numeric(bookingID) + "/pickup", admin},
		{"admin car", "GET", "/admin/cars/" + numeric(carID), admin},
		{"admin driver", "PATCH", "/admin/drivers/" + numeric(driverID), admin},
		{"car maintenance", "GET", "/admin/cars/" + numeric(carID) + "/maintenance", admin},
		{"driver leave", "GET", "/admin/drivers/" + numeric(driverID) + "/blocks", admin},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			expectError(t, call(t, tc.method, tc.path, tc.token, handoverBody(1, 1, nil)), 404, "not_found")
		})
	}

	t.Run("the real public id works, in any letter case", func(t *testing.T) {
		public := publicOf("bookings", bookingID)
		expectStatus(t, call(t, "GET", "/bookings/"+public, customer, nil), 200)
		expectStatus(t, call(t, "GET", "/bookings/"+strings.ToUpper(public), customer, nil), 200)
	})
	t.Run("an id of one kind is not accepted for another", func(t *testing.T) {
		expectError(t, call(t, "GET", "/admin/cars/"+publicOf("bookings", bookingID), admin, nil), 404, "not_found")
		expectError(t, call(t, "GET", "/bookings/"+publicOf("cars", carID), customer, nil), 404, "not_found")
		expectError(t, call(t, "PATCH", "/admin/drivers/"+publicOf("cars", carID), admin, map[string]any{"phone": "1"}), 404, "not_found")
	})
	t.Run("another customer cannot use a booking id they happen to know", func(t *testing.T) {
		_, stranger := newUser(t, "stranger@example.com", "customer")
		expectError(t, call(t, "GET", "/bookings/"+publicOf("bookings", bookingID), stranger, nil), 404, "not_found")
	})
}

func TestPublicIDsAreRandomAndUnique(t *testing.T) {
	reset(t)
	seen := map[string]bool{}
	for i := 0; i < 30; i++ {
		id := publicOf("cars", newCar(t, fmt.Sprintf("car-%d", i), 100000, 0))
		if !uuidShape.MatchString(id) {
			t.Fatalf("%q is not a random uuid", id)
		}
		if seen[id] {
			t.Fatalf("duplicate public id %s", id)
		}
		seen[id] = true
	}
}

func TestPublicIDMigrationFillsExistingRows(t *testing.T) {
	reset(t)
	userID, _ := newUser(t, "budi@example.com", "customer")
	eq(t, scalar[int](t, "SELECT count(*) FROM users WHERE public_id IS NULL"), 0, "no user without a public id")
	eq(t, uuidShape.MatchString(publicOf("users", userID)), true, "a registered user gets a random uuid")
}
