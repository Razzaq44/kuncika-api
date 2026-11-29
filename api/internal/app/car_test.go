package app_test

import (
	"fmt"
	"testing"
)

func newCarSpec(t *testing.T, slug, category, transmission string, seats int, rate int64) int64 {
	t.Helper()
	return scalar[int64](t,
		`INSERT INTO cars (slug, plate_number, brand, model, year, category, transmission, seats, fuel_type, daily_rate)
		 VALUES ($1, $1, 'Brand', 'Model', 2022, $2, $3, $4, 'petrol', $5) RETURNING id`,
		slug, category, transmission, seats, rate)
}

func slugs(r response) []string {
	list, _ := r.get("data").([]any)
	out := make([]string, 0, len(list))
	for index := range list {
		out = append(out, r.str("data", index, "slug"))
	}
	return out
}

func equalSlugs(t *testing.T, got []string, want ...string) {
	t.Helper()
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestCarListFilters(t *testing.T) {
	reset(t)
	newCarSpec(t, "city-manual", "city", "manual", 4, 200000)
	newCarSpec(t, "city-auto", "city", "automatic", 5, 250000)
	newCarSpec(t, "suv-auto", "suv", "automatic", 7, 800000)
	newCarSpec(t, "mpv-manual", "mpv", "manual", 7, 350000)
	inactive := newCarSpec(t, "inactive", "mpv", "manual", 7, 100000)
	mustExec(t, "UPDATE cars SET status = 'inactive' WHERE id = $1", inactive)

	t.Run("only active cars, newest first", func(t *testing.T) {
		r := call(t, "GET", "/cars", "", nil)
		expectStatus(t, r, 200)
		equalSlugs(t, slugs(r), "mpv-manual", "suv-auto", "city-auto", "city-manual")
		eq(t, r.num("meta", "total"), 4, "total")
	})

	cases := []struct {
		name  string
		query string
		want  []string
	}{
		{"category", "?category=city&sort=price_asc", []string{"city-manual", "city-auto"}},
		{"transmission", "?transmission=manual&sort=price_asc", []string{"city-manual", "mpv-manual"}},
		{"at least 7 seats", "?seats_min=7&sort=price_asc", []string{"mpv-manual", "suv-auto"}},
		{"at least 8 seats is empty", "?seats_min=8", nil},
		{"a maximum price equal to the rate is included", "?price_max=250000&sort=price_asc", []string{"city-manual", "city-auto"}},
		{"maximum price below all cars", "?price_max=1000", nil},
		{"a minimum price equal to the rate is included", "?price_min=350000&sort=price_asc", []string{"mpv-manual", "suv-auto"}},
		{"minimum price above all cars", "?price_min=900000", nil},
		{"a price range keeps both ends", "?price_min=250000&price_max=350000&sort=price_asc", []string{"city-auto", "mpv-manual"}},
		{"combined filters", "?category=city&transmission=automatic", []string{"city-auto"}},
		{"price ascending", "?sort=price_asc", []string{"city-manual", "city-auto", "mpv-manual", "suv-auto"}},
		{"price descending", "?sort=price_desc", []string{"suv-auto", "mpv-manual", "city-auto", "city-manual"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := call(t, "GET", "/cars"+tc.query, "", nil)
			expectStatus(t, r, 200)
			equalSlugs(t, slugs(r), tc.want...)
		})
	}

	invalid := []string{
		"?category=tank", "?transmission=cvt", "?seats_min=0", "?seats_min=abc", "?price_max=-5", "?price_min=-5", "?price_min=abc",
		"?sort=random", "?page=0", "?per_page=0", "?per_page=101", "?page=abc",
		"?from=2027-01-01", "?to=2027-01-05", "?from=not-a-date&to=2027-01-05",
		"?from=2027-01-05&to=2027-01-05", "?from=2027-01-06&to=2027-01-05", "?from=2027-13-01&to=2027-14-01",
	}
	for _, query := range invalid {
		t.Run("rejected "+query, func(t *testing.T) {
			expectError(t, call(t, "GET", "/cars"+query, "", nil), 400, "invalid_request")
		})
	}

	t.Run("injection through sort is rejected by the whitelist", func(t *testing.T) {
		expectError(t, call(t, "GET", "/cars?sort=c.id%3BDROP%20TABLE%20cars", "", nil), 400, "invalid_request")
		eq(t, scalar[int](t, "SELECT count(*) FROM cars"), 5, "the cars table is intact")
	})
	t.Run("public cache header", func(t *testing.T) {
		eq(t, call(t, "GET", "/cars", "", nil).header.Get("Cache-Control"), "public, max-age=60", "Cache-Control")
	})
}

func TestCarListPagination(t *testing.T) {
	reset(t)
	for i := 1; i <= 5; i++ {
		newCar(t, fmt.Sprintf("car-%d", i), 100000, 0)
	}

	r := call(t, "GET", "/cars?per_page=2&page=1", "", nil)
	equalSlugs(t, slugs(r), "car-5", "car-4")
	eq(t, r.num("meta", "total"), 5, "total on page 1")

	r = call(t, "GET", "/cars?per_page=2&page=3", "", nil)
	equalSlugs(t, slugs(r), "car-1")
	eq(t, r.num("meta", "total"), 5, "total on the last page")

	r = call(t, "GET", "/cars?per_page=2&page=9", "", nil)
	expectStatus(t, r, 200)
	eq(t, r.length("data"), 0, "a page out of range is empty")
	if r.get("data") == nil {
		t.Fatal("data must be [] not null")
	}
	eq(t, r.num("meta", "total"), 5, "the total stays correct on a page out of range")
	eq(t, r.num("meta", "page"), 9, "page")
	eq(t, r.num("meta", "per_page"), 2, "per_page")
}

func TestCarListEmptyIsArray(t *testing.T) {
	reset(t)
	r := call(t, "GET", "/cars", "", nil)
	expectStatus(t, r, 200)
	if _, ok := r.get("data").([]any); !ok {
		t.Fatalf("data must be an empty array, got %v", r.get("data"))
	}
	eq(t, r.num("meta", "total"), 0, "total")
}

func TestCarThumbnailUsesLowestPosition(t *testing.T) {
	reset(t)
	withPhotos := newCar(t, "with-photos", 100000, 0)
	newCar(t, "no-photos", 100000, 0)
	mustExec(t, "INSERT INTO car_photos (car_id, url, position) VALUES ($1, 'b.jpg', 2), ($1, 'a.jpg', 0), ($1, 'c.jpg', 1)", withPhotos)

	r := call(t, "GET", "/cars?sort=price_asc", "", nil)
	byslug := map[string]any{}
	for index, slug := range slugs(r) {
		byslug[slug] = r.get("data", index, "thumbnail_url")
	}
	eq(t, byslug["with-photos"].(string), "a.jpg", "thumbnail")
	if byslug["no-photos"] != nil {
		t.Fatalf("without a photo must be null, got %v", byslug["no-photos"])
	}
}

func TestCarListAvailabilityFilter(t *testing.T) {
	reset(t)
	userID, _ := newUser(t, "budi@example.com", "customer")
	free := newCar(t, "free", 100000, 0)
	_ = free

	blockingCases := map[string]struct {
		status  string
		blocked bool
	}{
		"held-active": {"held", true},
		"confirmed":   {"confirmed", true},
		"picked_up":   {"picked_up", true},
		"returned":    {"returned", false},
		"completed":   {"completed", false},
		"cancelled":   {"cancelled", false},
		"expired":     {"expired", false},
	}
	for slug, tc := range blockingCases {
		carID := newCar(t, slug, 100000, 0)
		insertBooking(t, userID, carID, 5, 8, tc.status)
	}
	staleHoldCar := newCar(t, "held-lapsed", 100000, 0)
	staleID := insertBooking(t, userID, staleHoldCar, 5, 8, "held")
	expireHold(t, staleID)
	maintenanceCar := newCar(t, "maintenance", 100000, 0)
	mustExec(t, "INSERT INTO maintenance_blocks (car_id, period) VALUES ($1, daterange($2::date, $3::date, '[)'))", maintenanceCar, day(5), day(8))

	window := func(from, to int) []string {
		r := call(t, "GET", fmt.Sprintf("/cars?from=%s&to=%s&sort=price_asc&per_page=100", day(from), day(to)), "", nil)
		expectStatus(t, r, 200)
		return slugs(r)
	}
	contains := func(list []string, slug string) bool {
		for _, item := range list {
			if item == slug {
				return true
			}
		}
		return false
	}

	inside := window(5, 8)
	for slug, tc := range blockingCases {
		eq(t, !contains(inside, slug), tc.blocked, "blocked: "+slug)
	}
	if !contains(inside, "free") || !contains(inside, "held-lapsed") {
		t.Fatalf("a free car and a lapsed hold must appear: %v", inside)
	}
	if contains(inside, "maintenance") {
		t.Fatal("a car under maintenance must not appear")
	}

	t.Run("adjacent ranges do not conflict", func(t *testing.T) {
		if got := window(8, 10); !contains(got, "confirmed") || !contains(got, "maintenance") {
			t.Fatalf("[8,10) must not conflict with [5,8): %v", got)
		}
		if got := window(3, 5); !contains(got, "confirmed") {
			t.Fatalf("[3,5) must not conflict with [5,8): %v", got)
		}
	})
	t.Run("a partial overlap is detected", func(t *testing.T) {
		for _, w := range [][2]int{{4, 6}, {7, 9}, {6, 7}, {1, 20}} {
			if got := window(w[0], w[1]); contains(got, "confirmed") {
				t.Fatalf("[%d,%d) must conflict with [5,8): %v", w[0], w[1], got)
			}
		}
	})
	t.Run("without a date filter every active car appears", func(t *testing.T) {
		r := call(t, "GET", "/cars?per_page=100", "", nil)
		eq(t, r.num("meta", "total"), 10, "total")
	})
}

func TestCarDetail(t *testing.T) {
	reset(t)
	id := newCar(t, "avanza", 350000, 150000)
	mustExec(t, "UPDATE cars SET description = 'MPV keluarga' WHERE id = $1", id)
	mustExec(t, "INSERT INTO car_photos (car_id, url, position) VALUES ($1, 'two.jpg', 1), ($1, 'one.jpg', 0)", id)
	inactive := newCar(t, "inactive", 100000, 0)
	mustExec(t, "UPDATE cars SET status = 'inactive' WHERE id = $1", inactive)
	newCar(t, "no-photos", 100000, 0)

	t.Run("complete, with ordered photos", func(t *testing.T) {
		r := call(t, "GET", "/cars/avanza", "", nil)
		expectStatus(t, r, 200)
		eq(t, r.str("data", "description"), "MPV keluarga", "description")
		eq(t, r.str("data", "photos", 0, "url"), "one.jpg", "first photo")
		eq(t, r.str("data", "photos", 1, "url"), "two.jpg", "second photo")
		eq(t, r.str("data", "thumbnail_url"), "one.jpg", "thumbnail")
		eq(t, r.num("data", "driver_daily_fee"), 150000, "driver_daily_fee")
		eq(t, r.header.Get("Cache-Control"), "public, max-age=60", "Cache-Control")
	})
	t.Run("the plate number never leaks", func(t *testing.T) {
		r := call(t, "GET", "/cars/avanza", "", nil)
		for _, key := range []string{"plate_number", "status", "created_at"} {
			if r.get("data", key) != nil {
				t.Fatalf("field %s must not appear in the public response", key)
			}
		}
	})
	t.Run("without photos produces an empty array", func(t *testing.T) {
		r := call(t, "GET", "/cars/no-photos", "", nil)
		expectStatus(t, r, 200)
		if _, ok := r.get("data", "photos").([]any); !ok {
			t.Fatalf("photos must be [], got %v", r.get("data", "photos"))
		}
		if r.get("data", "thumbnail_url") != nil || r.get("data", "description") != nil {
			t.Fatal("thumbnail and description must be null")
		}
	})
	t.Run("missing and inactive are both 404", func(t *testing.T) {
		expectError(t, call(t, "GET", "/cars/does-not-exist", "", nil), 404, "not_found")
		expectError(t, call(t, "GET", "/cars/inactive", "", nil), 404, "not_found")
		expectError(t, call(t, "GET", "/cars/AVANZA", "", nil), 404, "not_found")
	})
}

func TestCarAvailability(t *testing.T) {
	reset(t)
	userID, _ := newUser(t, "budi@example.com", "customer")
	carID := newCar(t, "avanza", 350000, 0)
	insertBooking(t, userID, carID, 10, 12, "confirmed")
	insertBooking(t, userID, carID, 2, 4, "picked_up")
	insertBooking(t, userID, carID, 20, 22, "cancelled")
	insertBooking(t, userID, carID, 25, 27, "completed")
	stale := insertBooking(t, userID, carID, 30, 32, "held")
	expireHold(t, stale)
	insertBooking(t, userID, carID, 40, 42, "held")
	mustExec(t, "INSERT INTO maintenance_blocks (car_id, period) VALUES ($1, daterange($2::date, $3::date, '[)'))", carID, day(5), day(7))

	path := func(slug string, from, to int) string {
		return fmt.Sprintf("/cars/%s/availability?from=%s&to=%s", slug, day(from), day(to))
	}

	t.Run("combines bookings and maintenance in order", func(t *testing.T) {
		r := call(t, "GET", path("avanza", 0, 60), "", nil)
		expectStatus(t, r, 200)
		eq(t, r.str("data", "car_id"), publicOf("cars", carID), "car_id")
		eq(t, r.length("data", "unavailable"), 4, "number of ranges")
		want := [][2]int{{2, 4}, {5, 7}, {10, 12}, {40, 42}}
		for index, w := range want {
			eq(t, r.str("data", "unavailable", index, "start_date"), day(w[0]), fmt.Sprintf("start %d", index))
			eq(t, r.str("data", "unavailable", index, "end_date"), day(w[1]), fmt.Sprintf("end %d", index))
		}
		eq(t, r.header.Get("Cache-Control"), "public, max-age=60", "Cache-Control")
	})
	t.Run("only ranges that intersect the window", func(t *testing.T) {
		r := call(t, "GET", path("avanza", 9, 11), "", nil)
		eq(t, r.length("data", "unavailable"), 1, "number of ranges")
	})
	t.Run("an adjacent window produces no range", func(t *testing.T) {
		r := call(t, "GET", path("avanza", 12, 15), "", nil)
		expectStatus(t, r, 200)
		eq(t, r.length("data", "unavailable"), 0, "number of ranges")
		if r.get("data", "unavailable") == nil {
			t.Fatal("unavailable must be [] not null")
		}
	})
	t.Run("the window is limited to 366 days", func(t *testing.T) {
		expectStatus(t, call(t, "GET", path("avanza", 0, 366), "", nil), 200)
		expectError(t, call(t, "GET", path("avanza", 0, 367), "", nil), 400, "invalid_request")
	})
	t.Run("wrong parameter", func(t *testing.T) {
		for _, query := range []string{
			"", "?from=" + day(1), "?to=" + day(2), "?from=x&to=y",
			"?from=" + day(5) + "&to=" + day(5), "?from=" + day(6) + "&to=" + day(5),
		} {
			expectError(t, call(t, "GET", "/cars/avanza/availability"+query, "", nil), 400, "invalid_request")
		}
	})
	t.Run("car does not exist or is inactive", func(t *testing.T) {
		expectError(t, call(t, "GET", path("does-not-exist", 0, 5), "", nil), 404, "not_found")
		mustExec(t, "UPDATE cars SET status = 'inactive' WHERE id = $1", carID)
		expectError(t, call(t, "GET", path("avanza", 0, 5), "", nil), 404, "not_found")
	})
}

func TestCarCategoryCounts(t *testing.T) {
	reset(t)
	newCarSpec(t, "city-manual", "city", "manual", 4, 200000)
	newCarSpec(t, "city-auto", "city", "automatic", 5, 250000)
	newCarSpec(t, "suv-auto", "suv", "automatic", 7, 800000)
	newCarSpec(t, "mpv-manual", "mpv", "manual", 7, 350000)
	inactive := newCarSpec(t, "inactive", "mpv", "manual", 7, 100000)
	mustExec(t, "UPDATE cars SET status = 'inactive' WHERE id = $1", inactive)

	t.Run("counts active cars per category and leaves out empty ones", func(t *testing.T) {
		r := call(t, "GET", "/cars/category-counts", "", nil)
		expectStatus(t, r, 200)
		eq(t, r.num("data", "city"), 2, "city")
		eq(t, r.num("data", "suv"), 1, "suv")
		eq(t, r.num("data", "mpv"), 1, "mpv")
		if r.get("data").(map[string]any)["luxury"] != nil {
			t.Fatalf("an empty category must be left out: %v", r.get("data"))
		}
	})
	t.Run("applies the other filters and ignores the category and paging", func(t *testing.T) {
		r := call(t, "GET", "/cars/category-counts?transmission=manual&category=suv&page=3&per_page=1", "", nil)
		expectStatus(t, r, 200)
		eq(t, r.num("data", "city"), 1, "city")
		eq(t, r.num("data", "mpv"), 1, "mpv")
		eq(t, len(r.get("data").(map[string]any)), 2, "categories")
	})
	t.Run("applies a price range", func(t *testing.T) {
		r := call(t, "GET", "/cars/category-counts?price_min=250000&price_max=350000", "", nil)
		expectStatus(t, r, 200)
		eq(t, r.num("data", "city"), 1, "city")
		eq(t, r.num("data", "mpv"), 1, "mpv")
	})
	t.Run("rejects bad filters like the list does", func(t *testing.T) {
		for _, query := range []string{"?transmission=cvt", "?price_min=-5", "?from=2027-01-01", "?from=2027-01-06&to=2027-01-05"} {
			expectStatus(t, call(t, "GET", "/cars/category-counts"+query, "", nil), 400)
		}
	})
}
