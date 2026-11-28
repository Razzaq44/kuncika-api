package app_test

import (
	"fmt"
	"testing"
)

type reportBooking struct {
	car     int64
	start   string
	end     string
	status  string
	rental  string
	rate    int64
	fee     int64
	late    int64
	payment string
}

type reportData struct {
	management string
	cars       map[string]int64
}

func addReportBooking(t *testing.T, userID, driverID int64, b reportBooking) int64 {
	t.Helper()
	rental := b.rental
	if rental == "" {
		rental = "self_drive"
	}
	var driver any
	fee := int64(0)
	if rental == "with_driver" {
		driver, fee = driverID, b.fee
	}
	id := scalar[int64](t,
		`INSERT INTO bookings (code, user_id, car_id, driver_id, rental_type, period, status, daily_rate, driver_daily_fee, late_fee, hold_expires_at)
		 VALUES ('R-' || clock_timestamp()::text || random()::text, $1, $2, $3, $4,
		         daterange($5::date, $6::date, '[)'), $7, $8, $9, $10,
		         CASE WHEN $7::text = 'held' THEN now() + interval '10 minutes' END)
		 RETURNING id`,
		userID, b.car, driver, rental, b.start, b.end, b.status, b.rate, fee, b.late)
	if b.payment != "" {
		addPayment(t, id, scalar[int64](t, "SELECT total_amount FROM bookings WHERE id = $1", id), b.payment)
	}
	return id
}

func newReportFixture(t *testing.T) reportData {
	t.Helper()
	reset(t)
	_, management := newUser(t, "mgmt@example.com", "management")
	userID, _ := newUser(t, "budi@example.com", "customer")
	driverID := newDriver(t, "Andi")

	cars := map[string]int64{
		"a": newCar(t, "car-a", 100000, 0),
		"b": newCar(t, "car-b", 200000, 50000),
		"c": newCar(t, "car-c", 100000, 0),
		"d": newCar(t, "car-d", 100000, 0),
		"e": newCar(t, "car-e", 100000, 0),
	}
	mustExec(t, "UPDATE cars SET status = 'inactive' WHERE id IN ($1, $2)", cars["c"], cars["d"])
	a, b, d := cars["a"], cars["b"], cars["d"]

	for _, booking := range []reportBooking{
		{car: a, start: "2027-03-01", end: "2027-03-03", status: "confirmed", rate: 100000, payment: "paid"},
		{car: a, start: "2027-03-03", end: "2027-03-06", status: "completed", rate: 100000, late: 50000, payment: "paid"},
		{car: b, start: "2027-03-02", end: "2027-03-04", status: "returned", rental: "with_driver", rate: 200000, fee: 50000, payment: "paid"},
		{car: b, start: "2027-03-10", end: "2027-03-12", status: "picked_up", rate: 200000, payment: "paid"},
		{car: b, start: "2027-03-20", end: "2027-03-23", status: "held", rate: 200000},
		{car: a, start: "2027-03-15", end: "2027-03-17", status: "cancelled", rate: 100000, payment: "refunded"},
		{car: a, start: "2027-03-18", end: "2027-03-20", status: "expired", rate: 100000},
		{car: a, start: "2027-03-25", end: "2027-03-27", status: "confirmed", rate: 100000},
		{car: a, start: "2027-02-27", end: "2027-03-02", status: "completed", rate: 100000, payment: "paid"},
		{car: b, start: "2027-04-01", end: "2027-04-03", status: "completed", rate: 200000, payment: "paid"},
		{car: a, start: "2027-03-29", end: "2027-04-02", status: "confirmed", rate: 100000, payment: "paid"},
		{car: a, start: "2027-03-12", end: "2027-03-13", status: "cancelled", rate: 100000, payment: "paid"},
		{car: d, start: "2027-03-05", end: "2027-03-07", status: "completed", rate: 100000},
	} {
		addReportBooking(t, userID, driverID, booking)
	}
	for _, block := range []struct {
		car        int64
		start, end string
	}{{a, "2027-03-13", "2027-03-15"}, {b, "2027-02-27", "2027-03-02"}, {cars["e"], "2027-02-25", "2027-04-05"}} {
		mustExec(t, "INSERT INTO maintenance_blocks (car_id, period) VALUES ($1, daterange($2::date, $3::date, '[)'))", block.car, block.start, block.end)
	}
	return reportData{management: management, cars: cars}
}

func rangeQuery(from, to string) string {
	return fmt.Sprintf("?from=%s&to=%s", from, to)
}

func floatEq(t *testing.T, got any, want float64, what string) {
	t.Helper()
	value, _ := got.(float64)
	if value != want {
		t.Fatalf("%s: got %v, want %v", what, got, want)
	}
}

func TestReportSummary(t *testing.T) {
	data := newReportFixture(t)
	r := call(t, "GET", "/reports/summary"+rangeQuery("2027-03-01", "2027-04-01"), data.management, nil)
	expectStatus(t, r, 200)

	eq(t, r.str("data", "from"), "2027-03-01", "from")
	eq(t, r.str("data", "to"), "2027-04-01", "to")
	eq(t, r.num("data", "revenue"), 1850000, "revenue: 200000 + 350000 + 500000 + 400000 + 400000")
	eq(t, r.num("data", "bookings"), 5, "number of bookings counted")
	eq(t, r.num("data", "late_fees"), 50000, "late fee")
	eq(t, r.num("data", "average_booking_value"), 370000, "average")
	eq(t, r.num("data", "needs_review"), 1, "needs review")
	var statusTotal int64
	for status, want := range map[string]int64{
		"confirmed": 3, "completed": 2, "returned": 1, "picked_up": 1, "held": 1, "cancelled": 2, "expired": 1,
	} {
		eq(t, r.num("data", "bookings_by_status", status), want, "status "+status)
		statusTotal += want
	}
	eq(t, statusTotal, 11, "all bookings that start in March")

	t.Run("grouped by the rental start date", func(t *testing.T) {
		february := call(t, "GET", "/reports/summary"+rangeQuery("2027-02-01", "2027-03-01"), data.management, nil)
		eq(t, february.num("data", "revenue"), 300000, "the booking that starts on February 27 and ends on March 2")
		eq(t, february.num("data", "bookings"), 1, "count")
		april := call(t, "GET", "/reports/summary"+rangeQuery("2027-04-01", "2027-05-01"), data.management, nil)
		eq(t, april.num("data", "revenue"), 400000, "the booking that starts on April 1")
	})
	t.Run("the end date is excluded, the start date is included", func(t *testing.T) {
		eq(t, call(t, "GET", "/reports/summary"+rangeQuery("2027-03-02", "2027-03-03"), data.management, nil).num("data", "revenue"), 500000, "only March 2")
		eq(t, call(t, "GET", "/reports/summary"+rangeQuery("2027-03-03", "2027-03-04"), data.management, nil).num("data", "revenue"), 350000, "only March 3")
		eq(t, call(t, "GET", "/reports/summary"+rangeQuery("2027-03-04", "2027-03-10"), data.management, nil).num("data", "revenue"), 0, "nothing starts between March 4 and 9")
	})
	t.Run("empty period", func(t *testing.T) {
		empty := call(t, "GET", "/reports/summary"+rangeQuery("2030-01-01", "2030-02-01"), data.management, nil)
		eq(t, empty.num("data", "revenue"), 0, "revenue")
		eq(t, empty.num("data", "bookings"), 0, "bookings")
		eq(t, empty.num("data", "average_booking_value"), 0, "average without division by zero")
		eq(t, empty.num("data", "bookings_by_status", "held"), 0, "all statuses are still present")
		eq(t, empty.num("data", "bookings_by_status", "expired"), 0, "all statuses are still present")
		if empty.get("data", "bookings_by_status", "picked_up") == nil {
			t.Fatal("the status keys must be present even when zero")
		}
	})
	t.Run("a duplicate paid payment does not double the revenue", func(t *testing.T) {
		first := scalar[int64](t, "SELECT id FROM bookings WHERE lower(period) = '2027-03-01' AND car_id = $1", data.cars["a"])
		addPayment(t, first, 200000, "paid")
		again := call(t, "GET", "/reports/summary"+rangeQuery("2027-03-01", "2027-04-01"), data.management, nil)
		eq(t, again.num("data", "revenue"), 1850000, "revenue")
		eq(t, again.num("data", "bookings"), 5, "bookings")
	})
}

func TestReportRevenueSeries(t *testing.T) {
	data := newReportFixture(t)
	revenue := func(query string) response {
		r := call(t, "GET", "/reports/revenue"+query, data.management, nil)
		expectStatus(t, r, 200)
		return r
	}

	t.Run("daily fills days without revenue with zero", func(t *testing.T) {
		r := revenue(rangeQuery("2027-03-01", "2027-04-01"))
		eq(t, r.str("data", "group_by"), "day", "group_by default")
		eq(t, r.length("data", "points"), 31, "number of points")
		want := map[string][2]int64{
			"2027-03-01": {200000, 1}, "2027-03-02": {500000, 1}, "2027-03-03": {350000, 1},
			"2027-03-10": {400000, 1}, "2027-03-29": {400000, 1},
		}
		var total int64
		for index := 0; index < 31; index++ {
			period := r.str("data", "points", index, "period")
			expected := want[period]
			eq(t, r.num("data", "points", index, "revenue"), expected[0], "revenue "+period)
			eq(t, r.num("data", "points", index, "bookings"), expected[1], "bookings "+period)
			total += r.num("data", "points", index, "revenue")
		}
		eq(t, r.str("data", "points", 0, "period"), "2027-03-01", "first point")
		eq(t, r.str("data", "points", 30, "period"), "2027-03-31", "last point, the end date is excluded")
		eq(t, total, 1850000, "the sum of the points equals the summary")
	})
	t.Run("weekly starts on Monday", func(t *testing.T) {
		r := revenue(rangeQuery("2027-03-01", "2027-04-01") + "&group_by=week")
		eq(t, r.length("data", "points"), 5, "number of weeks")
		expected := []struct {
			period   string
			revenue  int64
			bookings int64
		}{{"2027-03-01", 1050000, 3}, {"2027-03-08", 400000, 1}, {"2027-03-15", 0, 0}, {"2027-03-22", 0, 0}, {"2027-03-29", 400000, 1}}
		for index, want := range expected {
			eq(t, r.str("data", "points", index, "period"), want.period, "period")
			eq(t, r.num("data", "points", index, "revenue"), want.revenue, "revenue "+want.period)
			eq(t, r.num("data", "points", index, "bookings"), want.bookings, "bookings "+want.period)
		}
	})
	t.Run("the first week starts before the start date when the start is not a Monday", func(t *testing.T) {
		r := revenue(rangeQuery("2027-03-04", "2027-03-10") + "&group_by=week")
		eq(t, r.length("data", "points"), 2, "number of weeks")
		eq(t, r.str("data", "points", 0, "period"), "2027-03-01", "label of the first week")
		eq(t, r.str("data", "points", 1, "period"), "2027-03-08", "label of the second week")
		eq(t, r.num("data", "points", 0, "revenue"), 0, "nothing starts between March 4 and 9")
	})
	t.Run("monthly", func(t *testing.T) {
		r := revenue(rangeQuery("2027-03-01", "2027-04-01") + "&group_by=month")
		eq(t, r.length("data", "points"), 1, "number of months")
		eq(t, r.num("data", "points", 0, "revenue"), 1850000, "revenue")
		eq(t, r.num("data", "points", 0, "bookings"), 5, "bookings")

		wide := revenue(rangeQuery("2027-02-15", "2027-04-15") + "&group_by=month")
		eq(t, wide.length("data", "points"), 3, "number of months")
		for index, want := range []struct {
			period  string
			revenue int64
		}{{"2027-02-01", 300000}, {"2027-03-01", 1850000}, {"2027-04-01", 400000}} {
			eq(t, wide.str("data", "points", index, "period"), want.period, "period")
			eq(t, wide.num("data", "points", index, "revenue"), want.revenue, "revenue "+want.period)
		}
	})
	t.Run("the sum of all points always equals the summary", func(t *testing.T) {
		for _, window := range [][2]string{{"2027-02-15", "2027-04-15"}, {"2027-03-02", "2027-03-30"}, {"2027-01-01", "2027-12-31"}} {
			summary := call(t, "GET", "/reports/summary"+rangeQuery(window[0], window[1]), data.management, nil).num("data", "revenue")
			for _, unit := range []string{"day", "week", "month"} {
				r := revenue(rangeQuery(window[0], window[1]) + "&group_by=" + unit)
				var total int64
				for index := 0; index < r.length("data", "points"); index++ {
					total += r.num("data", "points", index, "revenue")
				}
				eq(t, total, summary, fmt.Sprintf("%s..%s per %s", window[0], window[1], unit))
			}
		}
	})
	t.Run("one full day", func(t *testing.T) {
		r := revenue(rangeQuery("2027-03-02", "2027-03-03"))
		eq(t, r.length("data", "points"), 1, "number of points")
		eq(t, r.num("data", "points", 0, "revenue"), 500000, "revenue")
	})
	t.Run("a period without data still produces zero points", func(t *testing.T) {
		r := revenue(rangeQuery("2030-01-01", "2030-01-08"))
		eq(t, r.length("data", "points"), 7, "number of points")
		eq(t, r.num("data", "points", 3, "revenue"), 0, "revenue")
	})
}

func TestReportUtilization(t *testing.T) {
	data := newReportFixture(t)
	r := call(t, "GET", "/reports/utilization"+rangeQuery("2027-03-01", "2027-04-01"), data.management, nil)
	expectStatus(t, r, 200)

	eq(t, r.num("data", "days"), 31, "number of days")
	eq(t, r.length("data", "cars"), 4, "an inactive car without usage is not shown")
	expected := []struct {
		slug                         string
		used, maintenance, available int64
		percent                      float64
		status                       string
	}{
		{"car-a", 10, 2, 29, 34.5, "active"},
		{"car-b", 4, 1, 30, 13.3, "active"},
		{"car-d", 2, 0, 31, 6.5, "inactive"},
		{"car-e", 0, 31, 0, 0, "active"},
	}
	for index, want := range expected {
		eq(t, r.str("data", "cars", index, "slug"), want.slug, fmt.Sprintf("order %d", index))
		eq(t, r.num("data", "cars", index, "used_days"), want.used, want.slug+" used_days")
		eq(t, r.num("data", "cars", index, "maintenance_days"), want.maintenance, want.slug+" maintenance_days")
		eq(t, r.num("data", "cars", index, "available_days"), want.available, want.slug+" available_days")
		floatEq(t, r.get("data", "cars", index, "utilization_percent"), want.percent, want.slug+" utilization_percent")
		eq(t, r.str("data", "cars", index, "status"), want.status, want.slug+" status")
	}
	eq(t, r.num("data", "fleet", "used_days"), 16, "fleet used_days")
	eq(t, r.num("data", "fleet", "available_days"), 90, "fleet available_days")
	floatEq(t, r.get("data", "fleet", "utilization_percent"), 17.8, "fleet utilization_percent")

	t.Run("a day covered by two bookings counts once, and maintenance days do not count as used", func(t *testing.T) {
		userID := scalar[int64](t, "SELECT id FROM users WHERE email = 'budi@example.com'")
		driverID := scalar[int64](t, "SELECT id FROM drivers LIMIT 1")
		car := newCar(t, "car-f", 100000, 0)
		addReportBooking(t, userID, driverID, reportBooking{car: car, start: "2027-06-01", end: "2027-06-05", status: "completed", rate: 100000})
		addReportBooking(t, userID, driverID, reportBooking{car: car, start: "2027-06-02", end: "2027-06-04", status: "completed", rate: 100000})
		mustExec(t, "INSERT INTO maintenance_blocks (car_id, period) VALUES ($1, daterange('2027-06-03', '2027-06-06', '[)'))", car)

		june := call(t, "GET", "/reports/utilization"+rangeQuery("2027-06-01", "2027-07-01"), data.management, nil)
		for index := 0; index < june.length("data", "cars"); index++ {
			if june.str("data", "cars", index, "slug") == "car-f" {
				eq(t, june.num("data", "cars", index, "used_days"), 2, "only June 1 and 2")
				eq(t, june.num("data", "cars", index, "maintenance_days"), 3, "June 3 to 5")
				eq(t, june.num("data", "cars", index, "available_days"), 27, "30 - 3")
				floatEq(t, june.get("data", "cars", index, "utilization_percent"), 7.4, "2 / 27")
				return
			}
		}
		t.Fatal("car-f was not found in the report")
	})

	t.Run("used days only come from confirmed, picked_up, returned and completed bookings", func(t *testing.T) {
		held := call(t, "GET", "/reports/utilization"+rangeQuery("2027-03-20", "2027-03-23"), data.management, nil)
		for index := 0; index < held.length("data", "cars"); index++ {
			if held.str("data", "cars", index, "slug") == "car-b" {
				eq(t, held.num("data", "cars", index, "used_days"), 0, "the hold is not counted")
			}
		}
	})
	t.Run("a booking that crosses the range boundary only counts its intersection", func(t *testing.T) {
		edge := call(t, "GET", "/reports/utilization"+rangeQuery("2027-03-01", "2027-03-02"), data.management, nil)
		for index := 0; index < edge.length("data", "cars"); index++ {
			if edge.str("data", "cars", index, "slug") == "car-a" {
				eq(t, edge.num("data", "cars", index, "used_days"), 1, "only March 1 (the Feb 27 to Mar 2 booking and the March 1 booking)")
				floatEq(t, edge.get("data", "cars", index, "utilization_percent"), 100, "full")
			}
		}
	})
	t.Run("a period without usage: active cars still show with zero percent", func(t *testing.T) {
		empty := call(t, "GET", "/reports/utilization"+rangeQuery("2030-01-01", "2030-02-01"), data.management, nil)
		eq(t, empty.length("data", "cars"), 4, "only active cars")
		eq(t, empty.num("data", "fleet", "used_days"), 0, "used_days")
		eq(t, empty.num("data", "fleet", "available_days"), 124, "4 cars x 31 days")
		floatEq(t, empty.get("data", "fleet", "utilization_percent"), 0, "percent")
	})
	t.Run("stable order for the same percentage", func(t *testing.T) {
		empty := call(t, "GET", "/reports/utilization"+rangeQuery("2030-01-01", "2030-02-01"), data.management, nil)
		eq(t, empty.str("data", "cars", 0, "slug"), "car-a", "ordered by slug")
		eq(t, empty.str("data", "cars", 2, "slug"), "car-e", "ordered by slug")
	})
}

func TestReportTopCars(t *testing.T) {
	data := newReportFixture(t)
	r := call(t, "GET", "/reports/top-cars"+rangeQuery("2027-03-01", "2027-04-01"), data.management, nil)
	expectStatus(t, r, 200)
	eq(t, r.length("data"), 2, "only cars that earned revenue")
	eq(t, r.str("data", 0, "slug"), "car-a", "rank 1")
	eq(t, r.num("data", 0, "revenue"), 950000, "revenue A: 200000 + 350000 + 400000")
	eq(t, r.num("data", 0, "bookings"), 3, "bookings A")
	eq(t, r.num("data", 0, "days"), 9, "days A: 2 + 3 + 4")
	eq(t, r.str("data", 1, "slug"), "car-b", "rank 2")
	eq(t, r.num("data", 1, "revenue"), 900000, "revenue B: 500000 + 400000")
	eq(t, r.num("data", 1, "bookings"), 2, "bookings B")
	eq(t, r.num("data", 1, "days"), 4, "days B")

	t.Run("limit", func(t *testing.T) {
		one := call(t, "GET", "/reports/top-cars"+rangeQuery("2027-03-01", "2027-04-01")+"&limit=1", data.management, nil)
		eq(t, one.length("data"), 1, "count")
		eq(t, one.str("data", 0, "slug"), "car-a", "rank 1")
		eq(t, call(t, "GET", "/reports/top-cars"+rangeQuery("2027-03-01", "2027-04-01")+"&limit=50", data.management, nil).length("data"), 2, "limit 50")
	})
	t.Run("the sum over all cars equals the summary", func(t *testing.T) {
		summary := call(t, "GET", "/reports/summary"+rangeQuery("2027-02-01", "2027-05-01"), data.management, nil).num("data", "revenue")
		all := call(t, "GET", "/reports/top-cars"+rangeQuery("2027-02-01", "2027-05-01")+"&limit=50", data.management, nil)
		var total int64
		for index := 0; index < all.length("data"); index++ {
			total += all.num("data", index, "revenue")
		}
		eq(t, total, summary, "total")
	})
	t.Run("equal revenue is ordered by number of bookings and then slug", func(t *testing.T) {
		reset(t)
		_, management := newUser(t, "mgmt@example.com", "management")
		userID, _ := newUser(t, "budi@example.com", "customer")
		driverID := newDriver(t, "Andi")
		x, y, z := newCar(t, "x-car", 100000, 0), newCar(t, "y-car", 100000, 0), newCar(t, "z-car", 100000, 0)
		addReportBooking(t, userID, driverID, reportBooking{car: z, start: "2027-05-01", end: "2027-05-03", status: "completed", rate: 100000, payment: "paid"})
		addReportBooking(t, userID, driverID, reportBooking{car: y, start: "2027-05-01", end: "2027-05-02", status: "completed", rate: 100000, payment: "paid"})
		addReportBooking(t, userID, driverID, reportBooking{car: y, start: "2027-05-02", end: "2027-05-03", status: "completed", rate: 100000, payment: "paid"})
		addReportBooking(t, userID, driverID, reportBooking{car: x, start: "2027-05-01", end: "2027-05-03", status: "completed", rate: 100000, payment: "paid"})
		ties := call(t, "GET", "/reports/top-cars"+rangeQuery("2027-05-01", "2027-06-01"), management, nil)
		eq(t, ties.str("data", 0, "slug"), "y-car", "the car with more bookings wins")
		eq(t, ties.str("data", 1, "slug"), "x-car", "alphabetical slug for the rest")
		eq(t, ties.str("data", 2, "slug"), "z-car", "alphabetical slug for the rest")
	})
	t.Run("an empty period produces an array", func(t *testing.T) {
		reset(t)
		_, management := newUser(t, "mgmt@example.com", "management")
		empty := call(t, "GET", "/reports/top-cars"+rangeQuery("2030-01-01", "2030-02-01"), management, nil)
		if _, ok := empty.get("data").([]any); !ok {
			t.Fatalf("data must be [], got %v", empty.get("data"))
		}
	})
}

func TestReportRentalType(t *testing.T) {
	data := newReportFixture(t)
	r := call(t, "GET", "/reports/rental-type"+rangeQuery("2027-03-01", "2027-04-01"), data.management, nil)
	expectStatus(t, r, 200)
	eq(t, r.length("data"), 2, "always two rows")
	eq(t, r.str("data", 0, "rental_type"), "self_drive", "row 1")
	eq(t, r.num("data", 0, "revenue"), 1350000, "self_drive revenue")
	eq(t, r.num("data", 0, "bookings"), 4, "self_drive bookings")
	eq(t, r.num("data", 0, "days"), 11, "self_drive days: 2 + 3 + 2 + 4")
	eq(t, r.num("data", 0, "average_booking_value"), 337500, "self_drive average")
	eq(t, r.str("data", 1, "rental_type"), "with_driver", "row 2")
	eq(t, r.num("data", 1, "revenue"), 500000, "with_driver revenue: 2 x (200000 + 50000)")
	eq(t, r.num("data", 1, "bookings"), 1, "with_driver bookings")
	eq(t, r.num("data", 1, "days"), 2, "with_driver days")
	eq(t, r.num("data", 1, "average_booking_value"), 500000, "with_driver average")

	t.Run("the sum of both types equals the summary", func(t *testing.T) {
		summary := call(t, "GET", "/reports/summary"+rangeQuery("2027-03-01", "2027-04-01"), data.management, nil).num("data", "revenue")
		eq(t, r.num("data", 0, "revenue")+r.num("data", 1, "revenue"), summary, "total")
	})
	t.Run("an empty period still shows both types with zero", func(t *testing.T) {
		empty := call(t, "GET", "/reports/rental-type"+rangeQuery("2030-01-01", "2030-02-01"), data.management, nil)
		eq(t, empty.length("data"), 2, "number of rows")
		eq(t, empty.num("data", 1, "revenue"), 0, "revenue")
		eq(t, empty.num("data", 1, "average_booking_value"), 0, "average without division by zero")
	})
}

func TestReportValidationAndAccess(t *testing.T) {
	data := newReportFixture(t)
	_, admin := newUser(t, "admin@example.com", "admin")
	_, customer := newUser(t, "client@example.com", "customer")
	endpoints := []string{"summary", "revenue", "utilization", "top-cars", "rental-type"}

	t.Run("only the management role", func(t *testing.T) {
		for _, endpoint := range endpoints {
			path := "/reports/" + endpoint + rangeQuery("2027-03-01", "2027-04-01")
			expectStatus(t, call(t, "GET", path, data.management, nil), 200)
			expectError(t, call(t, "GET", path, admin, nil), 403, "forbidden")
			expectError(t, call(t, "GET", path, customer, nil), 403, "forbidden")
			expectError(t, call(t, "GET", path, "", nil), 401, "unauthorized")
		}
	})
	t.Run("invalid date range", func(t *testing.T) {
		bad := []string{
			"", "?from=2027-03-01", "?to=2027-04-01", "?from=x&to=y", "?from=2027-03-01&to=2027-03-01",
			"?from=2027-04-01&to=2027-03-01", "?from=2027-13-01&to=2027-14-01", "?from=01-03-2027&to=01-04-2027",
			"?from=2027-01-01&to=2028-01-03",
		}
		for _, endpoint := range endpoints {
			for _, query := range bad {
				expectError(t, call(t, "GET", "/reports/"+endpoint+query, data.management, nil), 400, "invalid_request")
			}
		}
	})
	t.Run("the range is limited to 366 days", func(t *testing.T) {
		for _, endpoint := range endpoints {
			expectStatus(t, call(t, "GET", "/reports/"+endpoint+rangeQuery("2027-01-01", "2028-01-02"), data.management, nil), 200)
			expectError(t, call(t, "GET", "/reports/"+endpoint+rangeQuery("2027-01-01", "2028-01-03"), data.management, nil), 400, "invalid_request")
		}
	})
	t.Run("group_by and limit", func(t *testing.T) {
		expectError(t, call(t, "GET", "/reports/revenue"+rangeQuery("2027-03-01", "2027-04-01")+"&group_by=year", data.management, nil), 400, "invalid_request")
		for _, limit := range []string{"0", "51", "-1", "abc"} {
			expectError(t, call(t, "GET", "/reports/top-cars"+rangeQuery("2027-03-01", "2027-04-01")+"&limit="+limit, data.management, nil), 400, "invalid_request")
		}
	})
	t.Run("reports do not change data", func(t *testing.T) {
		before := scalar[int](t, "SELECT count(*) FROM bookings")
		call(t, "GET", "/reports/summary"+rangeQuery("2027-03-01", "2027-04-01"), data.management, nil)
		eq(t, scalar[int](t, "SELECT count(*) FROM bookings"), before, "number of bookings")
	})
}
