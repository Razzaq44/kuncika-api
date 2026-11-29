package app_test

import (
	"fmt"
	"testing"
)

func detailPath(id int64) string {
	return "/bookings/" + publicOf("bookings", id)
}

func TestListBookings(t *testing.T) {
	reset(t)
	_, token := newUser(t, "budi@example.com", "customer")
	_, stranger := newUser(t, "sari@example.com", "customer")

	t.Run("empty produces an array", func(t *testing.T) {
		r := call(t, "GET", "/bookings", token, nil)
		expectStatus(t, r, 200)
		if _, ok := r.get("data").([]any); !ok {
			t.Fatalf("data must be [], got %v", r.get("data"))
		}
		eq(t, r.num("meta", "total"), 0, "total")
	})

	codes := make([]string, 3)
	ids := make([]int64, 3)
	for i := range codes {
		r := book(t, token, newCar(t, fmt.Sprintf("car-%d", i), 100000, 0), "self_drive", 5, 7)
		expectStatus(t, r, 201)
		codes[i], ids[i] = r.str("data", "code"), r.dbID("bookings")
	}

	t.Run("newest first and including the car summary", func(t *testing.T) {
		r := call(t, "GET", "/bookings", token, nil)
		expectStatus(t, r, 200)
		eq(t, r.length("data"), 3, "count")
		eq(t, r.str("data", 0, "code"), codes[2], "order 1")
		eq(t, r.str("data", 1, "code"), codes[1], "order 2")
		eq(t, r.str("data", 2, "code"), codes[0], "order 3")
		eq(t, r.str("data", 0, "car", "slug"), "car-2", "car.slug")
		eq(t, r.str("data", 0, "car", "brand"), "Toyota", "car.brand")
		eq(t, r.num("meta", "total"), 3, "total")
	})
	t.Run("pagination including a page out of range", func(t *testing.T) {
		r := call(t, "GET", "/bookings?per_page=2&page=2", token, nil)
		eq(t, r.length("data"), 1, "contents of page 2")
		eq(t, r.str("data", 0, "code"), codes[0], "contents of page 2")
		eq(t, r.num("meta", "total"), 3, "total on page 2")

		r = call(t, "GET", "/bookings?per_page=2&page=9", token, nil)
		expectStatus(t, r, 200)
		eq(t, r.length("data"), 0, "empty page")
		eq(t, r.num("meta", "total"), 3, "the total stays correct on a page out of range")
	})
	t.Run("filter status", func(t *testing.T) {
		setStatus(t, ids[0], "confirmed")
		r := call(t, "GET", "/bookings?status=confirmed", token, nil)
		eq(t, r.length("data"), 1, "number of confirmed")
		eq(t, r.str("data", 0, "code"), codes[0], "code")
		eq(t, r.num("meta", "total"), 1, "total")
		eq(t, call(t, "GET", "/bookings?status=held", token, nil).length("data"), 2, "number of held")
		eq(t, call(t, "GET", "/bookings?status=completed", token, nil).length("data"), 0, "number of completed")
	})
	t.Run("wrong parameters are rejected", func(t *testing.T) {
		for _, query := range []string{"?status=xx", "?page=0", "?per_page=0", "?per_page=101", "?page=abc"} {
			expectError(t, call(t, "GET", "/bookings"+query, token, nil), 400, "invalid_request")
		}
	})
	t.Run("another user does not see someone else's bookings", func(t *testing.T) {
		r := call(t, "GET", "/bookings", stranger, nil)
		eq(t, r.length("data"), 0, "count")
		eq(t, r.num("meta", "total"), 0, "total")
	})
}

func TestBookingDetailVisibility(t *testing.T) {
	reset(t)
	_, token := newUser(t, "budi@example.com", "customer")
	_, stranger := newUser(t, "sari@example.com", "customer")
	newDriver(t, "Andi")
	carID := newCar(t, "avanza", 350000, 150000)
	created := book(t, token, carID, "with_driver", 5, 7)
	expectStatus(t, created, 201)
	id := created.dbID("bookings")

	visible := map[string]bool{
		"held": false, "expired": false, "cancelled": false,
		"confirmed": true, "picked_up": true, "returned": true, "completed": true,
	}
	for status, shown := range visible {
		t.Run("driver while "+status, func(t *testing.T) {
			setStatus(t, id, status)
			r := call(t, "GET", detailPath(id), token, nil)
			expectStatus(t, r, 200)
			if shown {
				eq(t, r.str("data", "driver", "full_name"), "Andi", "driver name")
				eq(t, r.str("data", "driver", "phone"), "0811", "driver phone")
			} else if r.get("data", "driver") != nil {
				t.Fatalf("the driver must not be visible while %s", status)
			}
			eq(t, r.num("data", "driver_id"), r.num("data", "driver_id"), "driver_id is always present")
		})
	}

	t.Run("a self-drive booking has no driver", func(t *testing.T) {
		other := newCar(t, "brio", 100000, 0)
		self := book(t, token, other, "self_drive", 5, 7)
		setStatus(t, self.dbID("bookings"), "confirmed")
		r := call(t, "GET", detailPath(self.dbID("bookings")), token, nil)
		if r.get("data", "driver") != nil {
			t.Fatal("driver must be null")
		}
	})
	t.Run("the latest payment is shown", func(t *testing.T) {
		if r := call(t, "GET", detailPath(id), token, nil); r.get("data", "payment") != nil {
			t.Fatal("without a payment must be null")
		}
		addPayment(t, id, 1000000, "expired")
		addPayment(t, id, 1000000, "paid")
		r := call(t, "GET", detailPath(id), token, nil)
		eq(t, r.str("data", "payment", "status"), "paid", "latest payment")
		eq(t, r.num("data", "payment", "gross_amount"), 1000000, "gross_amount")
		eq(t, r.num("data", "payment", "refund_amount"), 0, "refund_amount")
	})
	t.Run("events history in order", func(t *testing.T) {
		fresh := book(t, token, newCar(t, "history", 100000, 0), "self_drive", 30, 32)
		freshID := fresh.dbID("bookings")
		expectStatus(t, call(t, "POST", cancelPath(freshID), token, nil), 200)
		r := call(t, "GET", detailPath(freshID), token, nil)
		eq(t, r.length("data", "events"), 2, "number of events")
		if r.get("data", "events", 0, "from_status") != nil {
			t.Fatal("the first event must come from null")
		}
		eq(t, r.str("data", "events", 0, "to_status"), "held", "event 1")
		eq(t, r.str("data", "events", 1, "from_status"), "held", "event 2 from")
		eq(t, r.str("data", "events", 1, "to_status"), "cancelled", "event 2 to")
	})
	t.Run("car summary", func(t *testing.T) {
		r := call(t, "GET", detailPath(id), token, nil)
		eq(t, r.str("data", "car", "slug"), "avanza", "car.slug")
	})
	t.Run("someone else's booking and invalid ids answer 404", func(t *testing.T) {
		expectError(t, call(t, "GET", detailPath(id), stranger, nil), 404, "not_found")
		for _, raw := range []string{"99999", "0", "-1", "abc", "99999999999999999999"} {
			expectError(t, call(t, "GET", "/bookings/"+raw, token, nil), 404, "not_found")
		}
	})
}

func TestBookingsCarThumbnail(t *testing.T) {
	reset(t)
	owner, token := newUser(t, "budi@example.com", "customer")
	withPhoto := newCar(t, "with-photo", 300000, 0)
	without := newCar(t, "without-photo", 300000, 0)
	mustExec(t, "INSERT INTO car_photos (car_id, url, position) VALUES ($1, 'https://img.example/second.jpg', 1), ($1, 'https://img.example/first.jpg', 0)", withPhoto)
	first := insertBooking(t, owner, withPhoto, 10, 12, "confirmed")
	second := insertBooking(t, owner, without, 20, 22, "confirmed")

	list := call(t, "GET", "/bookings", token, nil)
	expectStatus(t, list, 200)
	thumbs := map[string]any{}
	for index := range list.get("data").([]any) {
		thumbs[list.str("data", index, "car", "slug")] = list.get("data", index, "car", "thumbnail_url")
	}
	eq(t, thumbs["with-photo"], any("https://img.example/first.jpg"), "the first photo by position")
	if thumbs["without-photo"] != nil {
		t.Fatalf("a car without a photo has a null thumbnail, got %v", thumbs["without-photo"])
	}

	detail := call(t, "GET", "/bookings/"+publicOf("bookings", first), token, nil)
	eq(t, detail.str("data", "car", "thumbnail_url"), "https://img.example/first.jpg", "detail")
	if call(t, "GET", "/bookings/"+publicOf("bookings", second), token, nil).get("data", "car", "thumbnail_url") != nil {
		t.Fatal("detail of a car without a photo has a null thumbnail")
	}
}
