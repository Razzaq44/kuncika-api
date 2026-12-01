package app_test

import (
	"fmt"
	"strings"
	"testing"
)

func carBody(overrides map[string]any) map[string]any {
	body := map[string]any{
		"plate_number": "B 1234 ABC", "brand": "Toyota", "model": "Avanza", "year": 2022,
		"category": "mpv", "transmission": "manual", "seats": 7, "fuel_type": "petrol",
		"daily_rate": 350000, "driver_daily_fee": 150000,
	}
	for key, value := range overrides {
		if value == nil {
			delete(body, key)
			continue
		}
		body[key] = value
	}
	return body
}

func adminCarPath(id int64) string {
	return "/admin/cars/" + publicOf("cars", id)
}

func TestAdminRoutesRequireAdminPermissions(t *testing.T) {
	reset(t)
	userID, customer := newUser(t, "budi@example.com", "customer")
	_, management := newUser(t, "mgmt@example.com", "management")
	_, admin := newUser(t, "admin@example.com", "admin")
	carID := newCar(t, "avanza", 350000, 150000)
	driverID := newDriver(t, "Andi")
	bookingID := insertBooking(t, userID, carID, 10, 12, "confirmed")

	routes := []struct {
		method, path string
		body         any
	}{
		{"GET", "/admin/cars", nil},
		{"POST", "/admin/cars", carBody(map[string]any{"plate_number": "D 1 X"})},
		{"GET", adminCarPath(carID), nil},
		{"PATCH", adminCarPath(carID), map[string]any{"seats": 5}},
		{"POST", adminCarPath(carID) + "/photos", map[string]any{"url": "https://img/a.jpg"}},
		{"DELETE", adminCarPath(carID) + "/photos/" + missingID, nil},
		{"GET", adminCarPath(carID) + "/maintenance", nil},
		{"POST", adminCarPath(carID) + "/maintenance", map[string]any{"start_date": day(50), "end_date": day(51)}},
		{"DELETE", adminCarPath(carID) + "/maintenance/" + missingID, nil},
		{"GET", "/admin/drivers", nil},
		{"POST", "/admin/drivers", map[string]any{"full_name": "X", "phone": "1", "license_number": "L1"}},
		{"GET", "/admin/drivers/" + publicOf("drivers", driverID), nil},
		{"PATCH", "/admin/drivers/" + publicOf("drivers", driverID), map[string]any{"phone": "2"}},
		{"GET", "/admin/drivers/" + publicOf("drivers", driverID) + "/blocks", nil},
		{"POST", "/admin/drivers/" + publicOf("drivers", driverID) + "/blocks", map[string]any{"start_date": day(50), "end_date": day(51)}},
		{"DELETE", "/admin/drivers/" + publicOf("drivers", driverID) + "/blocks/" + missingID, nil},
		{"GET", "/admin/bookings", nil},
		{"GET", "/admin/bookings/" + publicOf("bookings", bookingID) + "", nil},
		{"POST", "/admin/bookings/" + publicOf("bookings", bookingID) + "/pickup", map[string]any{"odometer_km": 1, "fuel_level": 50}},
		{"POST", "/admin/bookings/" + publicOf("bookings", bookingID) + "/return", map[string]any{"odometer_km": 1, "fuel_level": 50}},
		{"POST", "/admin/bookings/" + publicOf("bookings", bookingID) + "/complete", nil},
		{"POST", "/admin/bookings/" + publicOf("bookings", bookingID) + "/cancel", nil},
		{"POST", "/admin/bookings/" + publicOf("bookings", bookingID) + "/refund", map[string]any{"refund_amount": 1}},
		{"PATCH", "/admin/bookings/" + publicOf("bookings", bookingID) + "/driver", map[string]any{"driver_id": publicOf("drivers", driverID)}},
	}
	for _, route := range routes {
		name := route.method + " " + route.path
		t.Run(name, func(t *testing.T) {
			expectError(t, call(t, route.method, route.path, "", route.body), 401, "unauthorized")
			expectError(t, call(t, route.method, route.path, customer, route.body), 403, "forbidden")
			expectError(t, call(t, route.method, route.path, management, route.body), 403, "forbidden")
		})
	}
	t.Run("the admin is not rejected by the permission check", func(t *testing.T) {
		for _, route := range routes {
			r := call(t, route.method, route.path, admin, route.body)
			if r.status == 401 || r.status == 403 {
				t.Fatalf("%s %s was rejected for the admin: %d %v", route.method, route.path, r.status, r.body)
			}
		}
	})
}

func TestAdminCreateCar(t *testing.T) {
	reset(t)
	_, admin := newUser(t, "admin@example.com", "admin")

	t.Run("succeeds, normalizing the plate and generating the slug", func(t *testing.T) {
		r := call(t, "POST", "/admin/cars", admin, carBody(map[string]any{"plate_number": " b  1234  abc ", "driver_daily_fee": nil}))
		expectStatus(t, r, 201)
		eq(t, r.str("data", "slug"), "toyota-avanza-2022", "slug")
		eq(t, r.str("data", "plate_number"), "B 1234 ABC", "plate is normalized")
		eq(t, r.str("data", "status"), "active", "default status")
		eq(t, r.num("data", "driver_daily_fee"), 0, "default driver fee")
		eq(t, r.num("data", "daily_rate"), 350000, "rate")
		if r.get("data", "description") != nil {
			t.Fatal("description must be null")
		}
		eq(t, call(t, "GET", "/cars/toyota-avanza-2022", "", nil).status, 200, "shows up in the public catalog right away")
	})
	t.Run("twin cars get a slug suffix", func(t *testing.T) {
		second := call(t, "POST", "/admin/cars", admin, carBody(map[string]any{"plate_number": "B 2 ABC"}))
		third := call(t, "POST", "/admin/cars", admin, carBody(map[string]any{"plate_number": "B 3 ABC"}))
		expectStatus(t, second, 201)
		expectStatus(t, third, 201)
		eq(t, second.str("data", "slug"), "toyota-avanza-2022-2", "second slug")
		eq(t, third.str("data", "slug"), "toyota-avanza-2022-3", "third slug")
	})
	t.Run("special characters in the slug", func(t *testing.T) {
		r := call(t, "POST", "/admin/cars", admin, carBody(map[string]any{"plate_number": "B 4 ABC", "brand": "Mercedes-Benz", "model": " C 200 AMG! "}))
		expectStatus(t, r, 201)
		eq(t, r.str("data", "slug"), "mercedes-benz-c-200-amg-2022", "slug")
		eq(t, r.str("data", "model"), "C 200 AMG!", "model is trimmed")
	})
	t.Run("a duplicate plate is rejected regardless of case and spacing", func(t *testing.T) {
		before := scalar[int](t, "SELECT count(*) FROM cars")
		for _, plate := range []string{"B 1234 ABC", "b 1234 abc", " B  1234   ABC "} {
			expectError(t, call(t, "POST", "/admin/cars", admin, carBody(map[string]any{"plate_number": plate})), 409, "plate_taken")
		}
		eq(t, scalar[int](t, "SELECT count(*) FROM cars"), before, "no new car")
	})
	t.Run("a zero rate and an inactive status are allowed", func(t *testing.T) {
		r := call(t, "POST", "/admin/cars", admin, carBody(map[string]any{
			"plate_number": "B 5 ABC", "model": "Free", "daily_rate": 0, "status": "inactive",
		}))
		expectStatus(t, r, 201)
		eq(t, r.str("data", "status"), "inactive", "status")
		expectError(t, call(t, "GET", "/cars/toyota-free-2022", "", nil), 404, "not_found")
	})

	invalid := []struct {
		name  string
		body  any
		field string
	}{
		{"without a plate", carBody(map[string]any{"plate_number": nil}), "plate_number"},
		{"plate is only spaces", carBody(map[string]any{"plate_number": "   "}), "plate_number"},
		{"plate of 16 characters", carBody(map[string]any{"plate_number": strings.Repeat("A", 16)}), "plate_number"},
		{"without a brand", carBody(map[string]any{"brand": nil}), "brand"},
		{"brand is only spaces", carBody(map[string]any{"brand": "   "}), "brand"},
		{"brand of 61 characters", carBody(map[string]any{"brand": strings.Repeat("a", 61)}), "brand"},
		{"without a model", carBody(map[string]any{"model": nil}), "model"},
		{"year 1989", carBody(map[string]any{"year": 1989}), "year"},
		{"year 2101", carBody(map[string]any{"year": 2101}), "year"},
		{"without a year", carBody(map[string]any{"year": nil}), "year"},
		{"wrong category", carBody(map[string]any{"category": "tank"}), "category"},
		{"wrong transmission", carBody(map[string]any{"transmission": "cvt"}), "transmission"},
		{"zero seats", carBody(map[string]any{"seats": 0}), "seats"},
		{"21 seats", carBody(map[string]any{"seats": 21}), "seats"},
		{"wrong fuel type", carBody(map[string]any{"fuel_type": "air"}), "fuel_type"},
		{"without a rate", carBody(map[string]any{"daily_rate": nil}), "daily_rate"},
		{"negative rate", carBody(map[string]any{"daily_rate": -1}), "daily_rate"},
		{"rate above the limit", carBody(map[string]any{"daily_rate": 100000001}), "daily_rate"},
		{"negative driver fee", carBody(map[string]any{"driver_daily_fee": -5}), "driver_daily_fee"},
		{"description too long", carBody(map[string]any{"description": strings.Repeat("a", 2001)}), "description"},
		{"wrong status", carBody(map[string]any{"status": "hidden"}), "status"},
		{"broken json", "{", "body"},
		{"wrong type", carBody(map[string]any{"year": "two thousand"}), "body"},
	}
	for _, tc := range invalid {
		t.Run("400 "+tc.name, func(t *testing.T) {
			r := call(t, "POST", "/admin/cars", admin, tc.body)
			expectError(t, r, 400, "invalid_request")
			if r.get("error", "details", tc.field) == nil {
				t.Fatalf("details must contain %q, got %v", tc.field, r.get("error", "details"))
			}
		})
	}
}

func TestAdminListAndGetCars(t *testing.T) {
	reset(t)
	_, admin := newUser(t, "admin@example.com", "admin")
	for i, spec := range []map[string]any{
		{"plate_number": "B 100 AAA", "brand": "Toyota", "model": "Avanza", "category": "mpv"},
		{"plate_number": "D 200 BBB", "brand": "Honda", "model": "Brio", "category": "city"},
		{"plate_number": "F 300 CCC", "brand": "Toyota", "model": "Fortuner", "category": "suv", "status": "inactive"},
	} {
		expectStatus(t, call(t, "POST", "/admin/cars", admin, carBody(spec)), 201)
		_ = i
	}

	t.Run("all cars including inactive ones, newest first", func(t *testing.T) {
		r := call(t, "GET", "/admin/cars", admin, nil)
		expectStatus(t, r, 200)
		eq(t, r.num("meta", "total"), 3, "total")
		eq(t, r.str("data", 0, "model"), "Fortuner", "order")
		eq(t, r.str("data", 0, "status"), "inactive", "status is visible")
		eq(t, r.str("data", 0, "plate_number"), "F 300 CCC", "the plate is visible to the admin")
	})
	filters := map[string]int{
		"?status=active": 2, "?status=inactive": 1, "?category=suv": 1, "?category=mpv&status=inactive": 0,
		"?q=toyota": 2, "?q=TOYOTA": 2, "?q=brio": 1, "?q=d%20200": 1, "?q=ccc": 1,
		"?q=%25": 0, "?q=zzz": 0, "?q=%20%20": 3,
	}
	for query, want := range filters {
		t.Run("filter "+query, func(t *testing.T) {
			eq(t, call(t, "GET", "/admin/cars"+query, admin, nil).num("meta", "total"), int64(want), "total")
		})
	}
	t.Run("pagination including out of range", func(t *testing.T) {
		r := call(t, "GET", "/admin/cars?per_page=2&page=2", admin, nil)
		eq(t, r.length("data"), 1, "isi")
		r = call(t, "GET", "/admin/cars?per_page=2&page=9", admin, nil)
		eq(t, r.length("data"), 0, "isi")
		eq(t, r.num("meta", "total"), 3, "the total stays correct")
	})
	t.Run("wrong parameter", func(t *testing.T) {
		for _, query := range []string{"?status=x", "?category=x", "?page=0", "?per_page=101", "?q=" + strings.Repeat("a", 101)} {
			expectError(t, call(t, "GET", "/admin/cars"+query, admin, nil), 400, "invalid_request")
		}
	})
	t.Run("detail with ordered photos", func(t *testing.T) {
		id := scalar[int64](t, "SELECT id FROM cars WHERE slug = 'toyota-avanza-2022'")
		mustExec(t, "INSERT INTO car_photos (car_id, url, position) VALUES ($1, 'b.jpg', 1), ($1, 'a.jpg', 0)", id)
		r := call(t, "GET", adminCarPath(id), admin, nil)
		expectStatus(t, r, 200)
		eq(t, r.str("data", "photos", 0, "url"), "a.jpg", "first photo")
		eq(t, r.str("data", "photos", 1, "url"), "b.jpg", "second photo")
		eq(t, r.str("data", "plate_number"), "B 100 AAA", "plate")
	})
	t.Run("the detail of an inactive car is still visible; a wrong id is 404", func(t *testing.T) {
		id := scalar[int64](t, "SELECT id FROM cars WHERE slug = 'toyota-fortuner-2022'")
		expectStatus(t, call(t, "GET", adminCarPath(id), admin, nil), 200)
		expectError(t, call(t, "GET", adminCarPath(99999), admin, nil), 404, "not_found")
		expectError(t, call(t, "GET", "/admin/cars/abc", admin, nil), 404, "not_found")
	})
}

func TestAdminUpdateCar(t *testing.T) {
	reset(t)
	userID, admin := newUser(t, "admin@example.com", "admin")
	_, customer := newUser(t, "budi@example.com", "customer")
	created := call(t, "POST", "/admin/cars", admin, carBody(nil))
	expectStatus(t, created, 201)
	id := created.dbID("cars")
	other := call(t, "POST", "/admin/cars", admin, carBody(map[string]any{"plate_number": "B 9 ZZZ", "model": "Brio"}))
	expectStatus(t, other, 201)
	_ = userID

	t.Run("update some fields", func(t *testing.T) {
		r := call(t, "PATCH", adminCarPath(id), admin, map[string]any{"seats": 5, "daily_rate": 400000, "description": "New"})
		expectStatus(t, r, 200)
		eq(t, r.num("data", "seats"), 5, "seats")
		eq(t, r.num("data", "daily_rate"), 400000, "daily_rate")
		eq(t, r.str("data", "description"), "New", "description")
		eq(t, r.str("data", "brand"), "Toyota", "other fields are unchanged")
		eq(t, r.num("data", "driver_daily_fee"), 150000, "other fields are unchanged")
	})
	t.Run("renaming does not change the slug", func(t *testing.T) {
		r := call(t, "PATCH", adminCarPath(id), admin, map[string]any{"brand": "Daihatsu", "model": "Xenia"})
		expectStatus(t, r, 200)
		eq(t, r.str("data", "slug"), "toyota-avanza-2022", "stable slug")
		eq(t, r.str("data", "brand"), "Daihatsu", "brand")
		expectStatus(t, call(t, "GET", "/cars/toyota-avanza-2022", "", nil), 200)
	})
	t.Run("the plate is normalized, the car's own plate is fine, another car's plate is rejected", func(t *testing.T) {
		r := call(t, "PATCH", adminCarPath(id), admin, map[string]any{"plate_number": " b 1234 abc "})
		expectStatus(t, r, 200)
		eq(t, r.str("data", "plate_number"), "B 1234 ABC", "plate")
		expectError(t, call(t, "PATCH", adminCarPath(id), admin, map[string]any{"plate_number": "b 9 zzz"}), 409, "plate_taken")
		eq(t, scalar[string](t, "SELECT plate_number FROM cars WHERE id = $1", id), "B 1234 ABC", "the plate is unchanged after the rejection")
	})
	t.Run("null fields and an empty body", func(t *testing.T) {
		expectError(t, call(t, "PATCH", adminCarPath(id), admin, map[string]any{}), 400, "invalid_request")
		expectError(t, call(t, "PATCH", adminCarPath(id), admin, map[string]any{"description": nil}), 400, "invalid_request")
	})
	invalid := map[string]any{
		"blank brand": map[string]any{"brand": ""}, "brand with only spaces": map[string]any{"brand": "  "},
		"blank plate": map[string]any{"plate_number": ""}, "plate with only spaces": map[string]any{"plate_number": "   "},
		"year": map[string]any{"year": 1800}, "seats": map[string]any{"seats": 0}, "rate": map[string]any{"daily_rate": -1},
		"category": map[string]any{"category": "x"}, "status": map[string]any{"status": "x"}, "json": "{",
	}
	for name, body := range invalid {
		t.Run("400 "+name, func(t *testing.T) {
			expectError(t, call(t, "PATCH", adminCarPath(id), admin, body), 400, "invalid_request")
		})
	}
	t.Run("id does not exist", func(t *testing.T) {
		expectError(t, call(t, "PATCH", adminCarPath(99999), admin, map[string]any{"seats": 4}), 404, "not_found")
		expectError(t, call(t, "PATCH", "/admin/cars/abc", admin, map[string]any{"seats": 4}), 404, "not_found")
	})
	t.Run("a rate change does not change existing bookings", func(t *testing.T) {
		booked := book(t, customer, id, "self_drive", 5, 7)
		expectStatus(t, booked, 201)
		eq(t, booked.num("data", "daily_rate"), 400000, "rate at booking time")
		expectStatus(t, call(t, "PATCH", adminCarPath(id), admin, map[string]any{"daily_rate": 999000}), 200)
		detail := call(t, "GET", detailPath(booked.dbID("bookings")), customer, nil)
		eq(t, detail.num("data", "daily_rate"), 400000, "booking rate")
		eq(t, detail.num("data", "total_amount"), 800000, "total bookings")
	})
	t.Run("deactivating hides the car from the public and rejects new bookings without touching old ones", func(t *testing.T) {
		expectStatus(t, call(t, "PATCH", adminCarPath(id), admin, map[string]any{"status": "inactive"}), 200)
		expectError(t, call(t, "GET", "/cars/toyota-avanza-2022", "", nil), 404, "not_found")
		expectError(t, book(t, customer, id, "self_drive", 20, 22), 404, "not_found")
		eq(t, scalar[int](t, "SELECT count(*) FROM bookings WHERE car_id = $1 AND status = 'held'", id), 1, "the old booking is still there")
		expectStatus(t, call(t, "PATCH", adminCarPath(id), admin, map[string]any{"status": "active"}), 200)
		expectStatus(t, call(t, "GET", "/cars/toyota-avanza-2022", "", nil), 200)
	})
	t.Run("updated_at advances", func(t *testing.T) {
		mustExec(t, "SELECT pg_sleep(0.05)")
		before := scalar[string](t, "SELECT updated_at::text FROM cars WHERE id = $1", id)
		expectStatus(t, call(t, "PATCH", adminCarPath(id), admin, map[string]any{"seats": 6}), 200)
		if scalar[string](t, "SELECT updated_at::text FROM cars WHERE id = $1", id) == before {
			t.Fatal("updated_at must change")
		}
	})
}

func TestAdminPhotos(t *testing.T) {
	reset(t)
	_, admin := newUser(t, "admin@example.com", "admin")
	carID := newCar(t, "avanza", 350000, 0)
	otherID := newCar(t, "brio", 250000, 0)
	photoPath := func(id int64) string { return adminCarPath(carID) + "/photos" }

	first := call(t, "POST", photoPath(carID), admin, map[string]any{"url": "https://img.example.com/a.jpg"})
	expectStatus(t, first, 201)
	eq(t, first.num("data", "position"), 0, "first position")
	second := call(t, "POST", photoPath(carID), admin, map[string]any{"url": "https://img.example.com/b.jpg"})
	eq(t, second.num("data", "position"), 1, "next position")
	explicit := call(t, "POST", photoPath(carID), admin, map[string]any{"url": "http://img.example.com/c.jpg", "position": 0})
	expectStatus(t, explicit, 201)
	eq(t, explicit.num("data", "position"), 0, "explicit position")

	t.Run("shows in the public catalog in order", func(t *testing.T) {
		r := call(t, "GET", "/cars/avanza", "", nil)
		eq(t, r.length("data", "photos"), 3, "number of photos")
		eq(t, r.str("data", "photos", 2, "url"), "https://img.example.com/b.jpg", "the photo with the largest position comes last")
	})
	t.Run("invalid url", func(t *testing.T) {
		for _, url := range []string{"", "not a url", "ftp://host/a.jpg", "javascript:alert(1)", "//host/a.jpg", "https://" + strings.Repeat("a", 2050)} {
			expectError(t, call(t, "POST", photoPath(carID), admin, map[string]any{"url": url}), 400, "invalid_request")
		}
		expectError(t, call(t, "POST", photoPath(carID), admin, map[string]any{"url": "https://a/b.jpg", "position": -1}), 400, "invalid_request")
		expectError(t, call(t, "POST", photoPath(carID), admin, map[string]any{"url": "https://a/b.jpg", "position": 1001}), 400, "invalid_request")
		expectError(t, call(t, "POST", photoPath(carID), admin, map[string]any{}), 400, "invalid_request")
		eq(t, scalar[int](t, "SELECT count(*) FROM car_photos"), 3, "no new photo")
	})
	t.Run("car does not exist", func(t *testing.T) {
		expectError(t, call(t, "POST", adminCarPath(99999)+"/photos", admin, map[string]any{"url": "https://a/b.jpg"}), 404, "not_found")
		expectError(t, call(t, "POST", "/admin/cars/abc/photos", admin, map[string]any{"url": "https://a/b.jpg"}), 404, "not_found")
	})
	t.Run("delete a photo", func(t *testing.T) {
		id := first.dbID("car_photos")
		photoPublicID := first.str("data", "id")
		expectError(t, call(t, "DELETE", adminCarPath(otherID)+"/photos/"+photoPublicID, admin, nil), 404, "not_found")
		eq(t, scalar[int](t, "SELECT count(*) FROM car_photos WHERE id = $1", id), 1, "another car's photo is not deleted")
		r := call(t, "DELETE", adminCarPath(carID)+"/photos/"+photoPublicID, admin, nil)
		eq(t, r.status, 204, "status")
		expectError(t, call(t, "DELETE", adminCarPath(carID)+"/photos/"+photoPublicID, admin, nil), 404, "not_found")
		expectError(t, call(t, "DELETE", adminCarPath(carID)+"/photos/abc", admin, nil), 404, "not_found")
		eq(t, call(t, "GET", "/cars/avanza", "", nil).length("data", "photos"), 2, "number of public photos")
	})
}

func TestAdminDrivers(t *testing.T) {
	reset(t)
	userID, admin := newUser(t, "admin@example.com", "admin")
	_, customer := newUser(t, "budi@example.com", "customer")

	create := func(name, phone, license string) response {
		return call(t, "POST", "/admin/drivers", admin, map[string]any{"full_name": name, "phone": phone, "license_number": license})
	}
	r := create("  Andi Wijaya ", " 0811 ", " sim-001 ")
	expectStatus(t, r, 201)
	eq(t, r.str("data", "full_name"), "Andi Wijaya", "name is trimmed")
	eq(t, r.str("data", "license_number"), "SIM-001", "SIM dinormalkan")
	eq(t, r.str("data", "status"), "active", "default status")
	andi := r.dbID("drivers")
	expectStatus(t, create("Budi", "0812", "SIM-002"), 201)
	expectStatus(t, create("Citra", "0813", "SIM-003"), 201)
	_ = userID

	t.Run("one driver can be read by its id", func(t *testing.T) {
		one := call(t, "GET", "/admin/drivers/"+publicOf("drivers", andi), admin, nil)
		expectStatus(t, one, 200)
		eq(t, one.str("data", "full_name"), "Andi Wijaya", "name")
		eq(t, one.str("data", "license_number"), "SIM-001", "license")
		expectError(t, call(t, "GET", "/admin/drivers/"+missingID, admin, nil), 404, "not_found")
		expectError(t, call(t, "GET", "/admin/drivers/not-a-uuid", admin, nil), 404, "not_found")
	})
	t.Run("a duplicate license number is rejected", func(t *testing.T) {
		expectError(t, create("X", "1", "sim-001"), 409, "license_taken")
		expectError(t, create("X", "1", " SIM-001 "), 409, "license_taken")
		eq(t, scalar[int](t, "SELECT count(*) FROM drivers"), 3, "number of drivers")
	})
	t.Run("validation", func(t *testing.T) {
		bad := []map[string]any{
			{"phone": "1", "license_number": "L"}, {"full_name": "X", "license_number": "L"}, {"full_name": "X", "phone": "1"},
			{"full_name": "  ", "phone": "1", "license_number": "L"}, {"full_name": "X", "phone": "  ", "license_number": "L"},
			{"full_name": "X", "phone": "1", "license_number": "  "}, {"full_name": strings.Repeat("a", 101), "phone": "1", "license_number": "L"},
			{"full_name": "X", "phone": strings.Repeat("1", 21), "license_number": "L"},
		}
		for _, body := range bad {
			expectError(t, call(t, "POST", "/admin/drivers", admin, body), 400, "invalid_request")
		}
	})
	t.Run("list, filters and pagination", func(t *testing.T) {
		mustExec(t, "UPDATE drivers SET status = 'inactive' WHERE license_number = 'SIM-003'")
		eq(t, call(t, "GET", "/admin/drivers", admin, nil).num("meta", "total"), 3, "total")
		eq(t, call(t, "GET", "/admin/drivers?status=inactive", admin, nil).num("meta", "total"), 1, "inactive")
		eq(t, call(t, "GET", "/admin/drivers?q=andi", admin, nil).num("meta", "total"), 1, "q name")
		eq(t, call(t, "GET", "/admin/drivers?q=sim-002", admin, nil).num("meta", "total"), 1, "q license number")
		eq(t, call(t, "GET", "/admin/drivers?q=%25", admin, nil).num("meta", "total"), 0, "literal wildcard")
		r := call(t, "GET", "/admin/drivers?per_page=2&page=9", admin, nil)
		eq(t, r.length("data"), 0, "out of range")
		eq(t, r.num("meta", "total"), 3, "the total stays correct")
		eq(t, call(t, "GET", "/admin/drivers", admin, nil).str("data", 0, "full_name"), "Andi Wijaya", "ordered by name")
		expectError(t, call(t, "GET", "/admin/drivers?status=x", admin, nil), 400, "invalid_request")
	})
	t.Run("update data", func(t *testing.T) {
		path := "/admin/drivers/" + publicOf("drivers", andi)
		r := call(t, "PATCH", path, admin, map[string]any{"phone": "0899", "license_number": "sim-009"})
		expectStatus(t, r, 200)
		eq(t, r.str("data", "phone"), "0899", "phone")
		eq(t, r.str("data", "license_number"), "SIM-009", "SIM")
		eq(t, r.str("data", "full_name"), "Andi Wijaya", "the name is unchanged")
		expectError(t, call(t, "PATCH", path, admin, map[string]any{"license_number": "sim-002"}), 409, "license_taken")
		expectStatus(t, call(t, "PATCH", path, admin, map[string]any{"license_number": "SIM-009"}), 200)
		expectError(t, call(t, "PATCH", path, admin, map[string]any{}), 400, "invalid_request")
		expectError(t, call(t, "PATCH", path, admin, map[string]any{"full_name": ""}), 400, "invalid_request")
		expectError(t, call(t, "PATCH", path, admin, map[string]any{"license_number": " "}), 400, "invalid_request")
		expectError(t, call(t, "PATCH", path, admin, map[string]any{"status": "x"}), 400, "invalid_request")
		expectError(t, call(t, "PATCH", "/admin/drivers/"+missingID+"", admin, map[string]any{"phone": "1"}), 404, "not_found")
		expectError(t, call(t, "PATCH", "/admin/drivers/abc", admin, map[string]any{"phone": "1"}), 404, "not_found")
	})
	t.Run("deactivating a driver does not cancel existing bookings", func(t *testing.T) {
		carID := newCar(t, "avanza", 350000, 150000)
		completeDriver(t, andi)
		mustExec(t, "UPDATE drivers SET status = 'inactive' WHERE id <> $1", andi)
		booked := book(t, customer, carID, "with_driver", 5, 7)
		expectStatus(t, booked, 201)
		expectStatus(t, call(t, "PATCH", "/admin/drivers/"+publicOf("drivers", andi), admin, map[string]any{"status": "inactive"}), 200)
		eq(t, scalar[string](t, "SELECT status FROM bookings WHERE id = $1", booked.dbID("bookings")), "held", "booking status")
		expectError(t, book(t, customer, carID, "with_driver", 20, 22), 409, "driver_unavailable")
	})
}

func TestAdminMaintenance(t *testing.T) {
	reset(t)
	otherID, _ := newUser(t, "other@example.com", "customer")
	_, admin := newUser(t, "admin@example.com", "admin")
	_, customer := newUser(t, "budi@example.com", "customer")
	carID := newCar(t, "avanza", 350000, 0)
	path := adminCarPath(carID) + "/maintenance"
	create := func(start, end int, reason any) response {
		body := map[string]any{"start_date": day(start), "end_date": day(end)}
		if reason != nil {
			body["reason"] = reason
		}
		return call(t, "POST", path, admin, body)
	}

	t.Run("succeeds and shows up in the public availability", func(t *testing.T) {
		r := create(10, 12, "Scheduled service")
		expectStatus(t, r, 201)
		eq(t, r.str("data", "start_date"), day(10), "start_date")
		eq(t, r.str("data", "end_date"), day(12), "end_date")
		eq(t, r.str("data", "reason"), "Scheduled service", "reason")
		avail := call(t, "GET", fmt.Sprintf("/cars/avanza/availability?from=%s&to=%s", day(0), day(30)), "", nil)
		eq(t, avail.length("data", "unavailable"), 1, "range in availability")
		expectError(t, book(t, customer, carID, "self_drive", 11, 13), 409, "car_unavailable")
	})
	t.Run("an empty reason becomes null", func(t *testing.T) {
		for _, reason := range []any{nil, "", "   "} {
			start := 20 + len(fmt.Sprint(reason))
			r := create(start*2, start*2+1, reason)
			expectStatus(t, r, 201)
			if r.get("data", "reason") != nil {
				t.Fatalf("reason %q must become null, got %v", reason, r.get("data", "reason"))
			}
		}
	})
	t.Run("overlapping and adjacent", func(t *testing.T) {
		expectError(t, create(11, 14, nil), 409, "block_overlap")
		expectError(t, create(9, 11, nil), 409, "block_overlap")
		expectError(t, create(10, 12, nil), 409, "block_overlap")
		expectStatus(t, create(12, 13, nil), 201)
		expectStatus(t, create(8, 10, nil), 201)
	})
	t.Run("validation", func(t *testing.T) {
		bodies := []any{
			map[string]any{"start_date": day(60), "end_date": day(60)},
			map[string]any{"start_date": day(61), "end_date": day(60)},
			map[string]any{"start_date": day(60)}, map[string]any{"end_date": day(60)},
			map[string]any{"start_date": "tomorrow", "end_date": day(61)},
			map[string]any{"start_date": day(60), "end_date": day(60 + 367)},
			map[string]any{"start_date": day(60), "end_date": day(61), "reason": strings.Repeat("a", 501)},
			"{",
		}
		for _, body := range bodies {
			expectError(t, call(t, "POST", path, admin, body), 400, "invalid_request")
		}
		expectStatus(t, call(t, "POST", path, admin, map[string]any{"start_date": day(100), "end_date": day(100 + 366)}), 201)
	})
	t.Run("ordered list and delete", func(t *testing.T) {
		list := call(t, "GET", path, admin, nil)
		expectStatus(t, list, 200)
		if list.length("data") < 3 {
			t.Fatalf("the list is too short: %v", list.body)
		}
		for i := 1; i < list.length("data"); i++ {
			if list.str("data", i-1, "start_date") > list.str("data", i, "start_date") {
				t.Fatal("the list must be ordered by start_date")
			}
		}
		id := list.str("data", 0, "id")
		otherCar := newCar(t, "brio", 250000, 0)
		expectError(t, call(t, "DELETE", adminCarPath(otherCar)+"/maintenance/"+id, admin, nil), 404, "not_found")
		eq(t, call(t, "DELETE", path+"/"+id, admin, nil).status, 204, "delete")
		expectError(t, call(t, "DELETE", path+"/"+id, admin, nil), 404, "not_found")
		expectError(t, call(t, "DELETE", path+"/abc", admin, nil), 404, "not_found")
	})
	t.Run("after deletion the schedule can be booked", func(t *testing.T) {
		id := scalar[string](t, "SELECT public_id::text FROM maintenance_blocks WHERE car_id = $1 AND lower(period) = $2::date", carID, day(10))
		eq(t, call(t, "DELETE", path+"/"+id, admin, nil).status, 204, "delete")
		expectStatus(t, book(t, customer, carID, "self_drive", 10, 12), 201)
	})
	t.Run("car does not exist", func(t *testing.T) {
		missing := adminCarPath(99999) + "/maintenance"
		expectError(t, call(t, "GET", missing, admin, nil), 404, "not_found")
		expectError(t, call(t, "POST", missing, admin, map[string]any{"start_date": day(1), "end_date": day(2)}), 404, "not_found")
		expectError(t, call(t, "DELETE", missing+"/1", admin, nil), 404, "not_found")
	})

	t.Run("a conflict with an active booking is rejected and names its code", func(t *testing.T) {
		reset(t)
		ownerID, _ := newUser(t, "other@example.com", "customer")
		_, admin := newUser(t, "admin@example.com", "admin")
		carID := newCar(t, "avanza", 350000, 0)
		path := adminCarPath(carID) + "/maintenance"
		for _, status := range []string{"held", "confirmed", "picked_up"} {
			t.Run(status, func(t *testing.T) {
				id := insertBooking(t, ownerID, carID, 200, 203, status)
				code := scalar[string](t, "SELECT code FROM bookings WHERE id = $1", id)
				r := call(t, "POST", path, admin, map[string]any{"start_date": day(201), "end_date": day(202)})
				expectError(t, r, 409, "car_unavailable")
				eq(t, r.str("error", "details", "bookings", 0), code, "code of the conflicting booking")
				mustExec(t, "DELETE FROM bookings WHERE id = $1", id)
			})
		}
		for _, status := range []string{"returned", "completed", "cancelled", "expired"} {
			t.Run(status+" does not conflict", func(t *testing.T) {
				id := insertBooking(t, ownerID, carID, 300, 303, status)
				r := call(t, "POST", path, admin, map[string]any{"start_date": day(301), "end_date": day(302)})
				expectStatus(t, r, 201)
				mustExec(t, "DELETE FROM maintenance_blocks")
				mustExec(t, "DELETE FROM bookings WHERE id = $1", id)
			})
		}
		t.Run("an adjacent booking does not conflict", func(t *testing.T) {
			insertBooking(t, ownerID, carID, 400, 402, "confirmed")
			expectStatus(t, call(t, "POST", path, admin, map[string]any{"start_date": day(402), "end_date": day(404)}), 201)
			expectStatus(t, call(t, "POST", path, admin, map[string]any{"start_date": day(398), "end_date": day(400)}), 201)
		})
		t.Run("a lapsed hold does not block and is marked expired", func(t *testing.T) {
			id := insertBooking(t, ownerID, carID, 500, 503, "held")
			expireHold(t, id)
			expectStatus(t, call(t, "POST", path, admin, map[string]any{"start_date": day(501), "end_date": day(502)}), 201)
			eq(t, scalar[string](t, "SELECT status FROM bookings WHERE id = $1", id), "expired", "hold status")
			eq(t, eventCount(t, id, "held", "expired"), 1, "event")
		})
		t.Run("a conflict with many bookings names them all", func(t *testing.T) {
			insertBooking(t, ownerID, carID, 600, 602, "confirmed")
			insertBooking(t, ownerID, carID, 602, 604, "confirmed")
			r := call(t, "POST", path, admin, map[string]any{"start_date": day(600), "end_date": day(604)})
			expectError(t, r, 409, "car_unavailable")
			eq(t, r.length("error", "details", "bookings"), 2, "number of codes")
		})
	})
	_ = otherID
}

func TestAdminDriverBlocks(t *testing.T) {
	reset(t)
	ownerID, owner := newUser(t, "other@example.com", "customer")
	_, admin := newUser(t, "admin@example.com", "admin")
	driverID := newDriver(t, "Andi")
	carID := newCar(t, "avanza", 350000, 150000)
	path := "/admin/drivers/" + publicOf("drivers", driverID) + "/blocks"
	create := func(start, end int) response {
		return call(t, "POST", path, admin, map[string]any{"start_date": day(start), "end_date": day(end), "reason": "Leave"})
	}

	r := create(10, 13)
	expectStatus(t, r, 201)
	eq(t, r.str("data", "reason"), "Leave", "reason")
	blockID := r.str("data", "id")

	t.Run("leave blocks driver allocation", func(t *testing.T) {
		expectError(t, book(t, owner, carID, "with_driver", 11, 12), 409, "driver_unavailable")
		expectStatus(t, book(t, owner, carID, "self_drive", 11, 12), 201)
		expectStatus(t, bookConfirmed(t, owner, carID, "with_driver", 13, 15), 201)
	})
	t.Run("overlapping and adjacent", func(t *testing.T) {
		expectError(t, create(11, 12), 409, "block_overlap")
		expectStatus(t, create(8, 10), 201)
	})
	t.Run("conflict with an active booking of the driver", func(t *testing.T) {
		expectStatus(t, call(t, "DELETE", path+"/"+blockID, admin, nil), 204)
		busy := bookConfirmed(t, owner, carID, "with_driver", 30, 33)
		expectStatus(t, busy, 201)
		code := busy.str("data", "code")
		other := call(t, "POST", path, admin, map[string]any{"start_date": day(31), "end_date": day(32)})
		expectError(t, other, 409, "driver_unavailable")
		eq(t, other.str("error", "details", "bookings", 0), code, "booking code")
		expectStatus(t, create(33, 35), 201)
	})
	t.Run("list, delete and wrong id", func(t *testing.T) {
		list := call(t, "GET", path, admin, nil)
		expectStatus(t, list, 200)
		if list.length("data") < 2 {
			t.Fatalf("the list is too short: %v", list.body)
		}
		expectError(t, call(t, "DELETE", "/admin/drivers/"+missingID+"/blocks/"+blockID, admin, nil), 404, "not_found")
		expectError(t, call(t, "GET", "/admin/drivers/"+missingID+"/blocks", admin, nil), 404, "not_found")
		expectError(t, call(t, "POST", "/admin/drivers/"+missingID+"/blocks", admin, map[string]any{"start_date": day(1), "end_date": day(2)}), 404, "not_found")
		expectError(t, call(t, "POST", path, admin, map[string]any{"start_date": day(5), "end_date": day(5)}), 400, "invalid_request")
		expectError(t, call(t, "DELETE", path+"/abc", admin, nil), 404, "not_found")
	})
	_ = ownerID
}

func TestConcurrentMaintenanceAndBookingNeverOverlap(t *testing.T) {
	reset(t)
	_, admin := newUser(t, "admin@example.com", "admin")
	users := tokens(t, 4)
	for round := 0; round < 6; round++ {
		carID := newCar(t, fmt.Sprintf("car-%d", round), 350000, 0)
		path := adminCarPath(carID) + "/maintenance"
		parallel(1+len(users), func(i int) response {
			if i == 0 {
				return call(t, "POST", path, admin, map[string]any{"start_date": day(5), "end_date": day(8)})
			}
			return book(t, users[i-1], carID, "self_drive", 5+(i%2), 8+(i%2))
		})
		overlaps := scalar[int](t,
			`SELECT count(*) FROM maintenance_blocks m JOIN bookings b ON b.car_id = m.car_id AND b.period && m.period
			 WHERE b.status IN ('held', 'confirmed', 'picked_up') AND m.car_id = $1`, carID)
		eq(t, overlaps, 0, fmt.Sprintf("round %d: maintenance overlaps an active booking", round))
		mustExec(t, "UPDATE bookings SET status = 'cancelled' WHERE car_id = $1", carID)
	}
}

func TestAdminCarRoutesAcceptTheSlug(t *testing.T) {
	reset(t)
	_, admin := newUser(t, "admin@example.com", "admin")
	created := call(t, "POST", "/admin/cars", admin, carBody(map[string]any{"plate_number": "B 100 AAA", "brand": "Toyota", "model": "Avanza"}))
	expectStatus(t, created, 201)
	slug := created.str("data", "slug")
	path := "/admin/cars/" + slug

	r := call(t, "GET", path, admin, nil)
	expectStatus(t, r, 200)
	eq(t, r.str("data", "id"), created.str("data", "id"), "the same car as by id")

	expectStatus(t, call(t, "PATCH", path, admin, map[string]any{"daily_rate": 375000}), 200)
	eq(t, call(t, "GET", path, admin, nil).num("data", "daily_rate"), 375000, "changed through the slug")
	expectStatus(t, call(t, "GET", path+"/maintenance", admin, nil), 200)
	expectError(t, call(t, "GET", "/admin/cars/no-such-car", admin, nil), 404, "not_found")
}

func TestAdminDeletingCars(t *testing.T) {
	reset(t)
	_, admin := newUser(t, "admin@example.com", "admin")
	_, management := newUser(t, "management@example.com", "management")
	customerID, _ := newUser(t, "budi@example.com", "customer")
	free := newCar(t, "free-car", 350000, 0)
	used := newCar(t, "used-car", 350000, 0)
	gone := newCar(t, "gone-car", 350000, 0)
	mustExec(t, `INSERT INTO car_photos (car_id, url, position) VALUES ($1, 'https://img.test/1.jpg', 0)`, free)
	mustExec(t, `INSERT INTO maintenance_blocks (car_id, period) VALUES ($1, daterange($2::date, $3::date, '[)'))`, free, day(20), day(22))
	insertBooking(t, customerID, used, 5, 7, "completed")

	t.Run("only a role that writes cars may delete", func(t *testing.T) {
		expectError(t, call(t, "POST", "/admin/cars/delete", management, map[string]any{"ids": []string{publicOf("cars", free)}}), 403, "forbidden")
		expectError(t, call(t, "DELETE", adminCarPath(free), management, nil), 403, "forbidden")
		eq(t, scalar[int](t, "SELECT count(*) FROM cars"), 3, "nothing deleted")
	})
	t.Run("the request is checked", func(t *testing.T) {
		expectError(t, call(t, "POST", "/admin/cars/delete", admin, map[string]any{"ids": []string{}}), 400, "invalid_request")
		expectError(t, call(t, "POST", "/admin/cars/delete", admin, map[string]any{"ids": []string{"not-an-id"}}), 400, "invalid_request")
	})
	t.Run("a car a booking used is kept, the others go with their photos and blocks", func(t *testing.T) {
		r := call(t, "POST", "/admin/cars/delete", admin, map[string]any{"ids": []string{publicOf("cars", free), publicOf("cars", used), "00000000-0000-4000-8000-000000000000"}})
		expectStatus(t, r, 200)
		eq(t, r.length("data", "deleted"), 1, "deleted")
		eq(t, r.length("data", "skipped"), 2, "skipped: the used car and the one that does not exist")
		eq(t, scalar[int](t, "SELECT count(*) FROM cars WHERE id = $1", free), 0, "the free car is gone")
		eq(t, scalar[int](t, "SELECT count(*) FROM car_photos"), 0, "its photos are gone")
		eq(t, scalar[int](t, "SELECT count(*) FROM maintenance_blocks"), 0, "its blocks are gone")
		eq(t, scalar[int](t, "SELECT count(*) FROM cars WHERE id = $1", used), 1, "the used car stays")
	})
	t.Run("one car, by its slug", func(t *testing.T) {
		expectStatus(t, call(t, "DELETE", "/admin/cars/gone-car", admin, nil), 204)
		eq(t, scalar[int](t, "SELECT count(*) FROM cars WHERE id = $1", gone), 0, "gone")
		expectError(t, call(t, "DELETE", "/admin/cars/gone-car", admin, nil), 404, "not_found")
	})
	t.Run("a used car cannot be deleted", func(t *testing.T) {
		expectError(t, call(t, "DELETE", adminCarPath(used), admin, nil), 409, "car_used")
	})
}
