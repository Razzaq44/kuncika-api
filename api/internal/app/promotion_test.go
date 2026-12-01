package app_test

import (
	"fmt"
	"sync"
	"testing"
	"time"
)

type promoSpec struct {
	code           string
	name           string
	kind           string
	value          int64
	startsHours    int
	endsHours      *int
	maxRedemptions *int
	minDays        *int
	carID          *int64
	category       string
	status         string
	combinable     bool
}

func hours(n int) *int { return &n }

func newPromotion(t *testing.T, spec promoSpec) int64 {
	t.Helper()
	if spec.kind == "" {
		spec.kind = "percent"
	}
	if spec.name == "" {
		spec.name = "Sample promotion"
	}
	if spec.status == "" {
		spec.status = "active"
	}
	var code, category any
	if spec.code != "" {
		code = spec.code
	}
	if spec.category != "" {
		category = spec.category
	}
	var ends any
	if spec.endsHours != nil {
		ends = time.Now().Add(time.Duration(*spec.endsHours) * time.Hour)
	}
	scope, categories := "all", []string{}
	switch {
	case spec.carID != nil:
		scope = "selected"
	case category != nil:
		scope, categories = "selected", []string{spec.category}
	}
	id := scalar[int64](t,
		`INSERT INTO promotions (code, name, discount_type, discount_value, starts_at, ends_at, max_redemptions, min_days, scope, categories, status, combinable)
		 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12) RETURNING id`,
		code, spec.name, spec.kind, spec.value, time.Now().Add(time.Duration(spec.startsHours)*time.Hour), ends,
		spec.maxRedemptions, spec.minDays, scope, categories, spec.status, spec.combinable)
	if spec.carID != nil {
		mustExec(t, `INSERT INTO promotion_cars (promotion_id, car_id) VALUES ($1, $2)`, id, *spec.carID)
	}
	return id
}

func quotePath(slug string, startOffset, endOffset int, extra string) string {
	return fmt.Sprintf("/cars/%s/quote?start_date=%s&end_date=%s%s", slug, day(startOffset), day(endOffset), extra)
}

func TestQuoteWithoutAPromotion(t *testing.T) {
	reset(t)
	newCar(t, "avanza", 300000, 100000)

	r := call(t, "GET", quotePath("avanza", 5, 7, ""), "", nil)
	expectStatus(t, r, 200)
	eq(t, r.num("data", "days"), 2, "days")
	eq(t, r.num("data", "subtotal_amount"), 600000, "subtotal")
	eq(t, r.num("data", "discount_amount"), 0, "discount")
	eq(t, r.num("data", "total_amount"), 600000, "total")
	if r.get("data", "promotion") != nil {
		t.Fatalf("no promotion expected: %v", r.get("data", "promotion"))
	}

	withDriver := call(t, "GET", quotePath("avanza", 5, 7, "&rental_type=with_driver"), "", nil)
	eq(t, withDriver.num("data", "subtotal_amount"), 800000, "subtotal with a driver")

	expectError(t, call(t, "GET", quotePath("missing", 5, 7, ""), "", nil), 404, "not_found")
	expectStatus(t, call(t, "GET", quotePath("avanza", 7, 5, ""), "", nil), 400)
	expectStatus(t, call(t, "GET", quotePath("avanza", -3, 2, ""), "", nil), 400)
}

func TestAutomaticPromotions(t *testing.T) {
	reset(t)
	newCar(t, "avanza", 300000, 100000)
	newPromotion(t, promoSpec{name: "Ten percent", value: 10, category: "mpv"})

	t.Run("the best automatic promotion applies to the whole rental", func(t *testing.T) {
		newPromotion(t, promoSpec{name: "Hundred thousand off", kind: "fixed", value: 100000})
		r := call(t, "GET", quotePath("avanza", 5, 7, "&rental_type=with_driver"), "", nil)
		expectStatus(t, r, 200)
		eq(t, r.str("data", "promotion", "name"), "Hundred thousand off", "the larger discount wins")
		eq(t, r.num("data", "discount_amount"), 100000, "discount")
		eq(t, r.num("data", "total_amount"), 700000, "total")
	})

	t.Run("a promotion is left out when it is outside its window, inactive, for another category or too short", func(t *testing.T) {
		reset(t)
		newCar(t, "avanza", 300000, 100000)
		newPromotion(t, promoSpec{name: "Ended", value: 50, startsHours: -48, endsHours: hours(-1)})
		newPromotion(t, promoSpec{name: "Later", value: 50, startsHours: 24})
		newPromotion(t, promoSpec{name: "Off", value: 50, status: "inactive"})
		newPromotion(t, promoSpec{name: "Luxury only", value: 50, category: "luxury"})
		newPromotion(t, promoSpec{name: "Long rentals", value: 50, minDays: hours(5)})
		r := call(t, "GET", quotePath("avanza", 5, 7, ""), "", nil)
		eq(t, r.num("data", "discount_amount"), 0, "discount")
	})

	t.Run("a fixed discount never exceeds the subtotal", func(t *testing.T) {
		reset(t)
		newCar(t, "avanza", 100000, 0)
		newPromotion(t, promoSpec{name: "Big", kind: "fixed", value: 5000000})
		r := call(t, "GET", quotePath("avanza", 5, 7, ""), "", nil)
		eq(t, r.num("data", "discount_amount"), 200000, "discount")
		eq(t, r.num("data", "total_amount"), 0, "total")
	})

	t.Run("the car list and the car page show the headline promotion", func(t *testing.T) {
		reset(t)
		newCar(t, "avanza", 300000, 100000)
		newCar(t, "second", 300000, 100000)
		newPromotion(t, promoSpec{name: "Flash sale", value: 20, endsHours: hours(6), category: "mpv"})
		list := call(t, "GET", "/cars", "", nil)
		eq(t, list.str("data", 0, "promotion", "name"), "Flash sale", "list")
		eq(t, list.num("data", 0, "promotion", "discount_value"), 20, "value")
		detail := call(t, "GET", "/cars/avanza", "", nil)
		eq(t, detail.str("data", "promotion", "name"), "Flash sale", "detail")
		if detail.str("data", "promotion", "ends_at") == "" {
			t.Fatal("a flash sale shows when it ends")
		}
		mustExec(t, "UPDATE promotions SET status = 'inactive'")
		if call(t, "GET", "/cars/avanza", "", nil).get("data", "promotion") != nil {
			t.Fatal("an inactive promotion is not shown")
		}
	})
}

func TestVoucherCodes(t *testing.T) {
	reset(t)
	newCar(t, "avanza", 300000, 0)
	newPromotion(t, promoSpec{code: "WELCOME10", name: "Welcome", value: 10})
	newPromotion(t, promoSpec{name: "Automatic twenty", value: 20})

	t.Run("the largest single discount wins and the quote says whether the code was used", func(t *testing.T) {
		smaller := call(t, "GET", quotePath("avanza", 5, 7, "&voucher_code=welcome10"), "", nil)
		expectStatus(t, smaller, 200)
		eq(t, smaller.str("data", "promotion", "name"), "Automatic twenty", "the automatic discount is larger")
		eq(t, smaller.num("data", "discount_amount"), 120000, "discount")
		eq(t, smaller.get("data", "voucher_applied"), false, "the code was not used")

		newPromotion(t, promoSpec{code: "BIG", name: "Big", kind: "fixed", value: 200000})
		larger := call(t, "GET", quotePath("avanza", 5, 7, "&voucher_code=big"), "", nil)
		eq(t, larger.str("data", "promotion", "code"), "BIG", "code")
		eq(t, larger.num("data", "discount_amount"), 200000, "discount")
		eq(t, larger.get("data", "voucher_applied"), true, "the code was used")

		without := call(t, "GET", quotePath("avanza", 5, 7, ""), "", nil)
		eq(t, without.str("data", "promotion", "name"), "Automatic twenty", "without a code the automatic one applies")
		eq(t, without.get("data", "voucher_applied"), false, "no code")
	})

	t.Run("a bad code says why next to the code field", func(t *testing.T) {
		reasons := map[string]string{
			"NOSUCH":  "this code does not exist",
			"EXPIRED": "this code has expired",
			"LATER":   "this code is not valid yet",
			"OFF":     "this code is not active",
			"LONG":    "this code needs a rental of at least 5 days",
		}
		newPromotion(t, promoSpec{code: "EXPIRED", value: 10, startsHours: -48, endsHours: hours(-1)})
		newPromotion(t, promoSpec{code: "LATER", value: 10, startsHours: 24})
		newPromotion(t, promoSpec{code: "OFF", value: 10, status: "inactive"})
		newPromotion(t, promoSpec{code: "LONG", value: 10, minDays: hours(5)})
		for code, reason := range reasons {
			r := call(t, "GET", quotePath("avanza", 5, 7, "&voucher_code="+code), "", nil)
			expectError(t, r, 400, "invalid_request")
			eq(t, r.str("error", "details", "voucher_code"), reason, code)
		}
	})
}

func bookWith(t *testing.T, token string, carID int64, startOffset, endOffset int, code string, key string) response {
	t.Helper()
	payload := map[string]any{"car_id": publicOf("cars", carID), "rental_type": "self_drive", "start_date": day(startOffset), "end_date": day(endOffset)}
	if code != "" {
		payload["voucher_code"] = code
	}
	headers := map[string]string{}
	if key != "" {
		headers["Idempotency-Key"] = key
	}
	return callWith(t, "POST", "/bookings", token, headers, payload)
}

func TestBookingWithAPromotion(t *testing.T) {
	reset(t)
	_, token := newUser(t, "budi@example.com", "customer")
	carID := newCar(t, "avanza", 300000, 100000)
	promoID := newPromotion(t, promoSpec{code: "WELCOME10", name: "Welcome", value: 10})

	t.Run("the booking is priced with the code and the discount is recorded", func(t *testing.T) {
		created := bookWith(t, token, carID, 10, 12, "welcome10", "")
		expectStatus(t, created, 201)
		eq(t, created.num("data", "subtotal_amount"), 600000, "subtotal")
		eq(t, created.num("data", "discount_amount"), 60000, "discount")
		eq(t, created.num("data", "total_amount"), 540000, "total is the amount to pay")
		eq(t, created.str("data", "promotion", "name"), "Welcome", "promotion")
		eq(t, created.str("data", "promotion", "code"), "WELCOME10", "code")
		eq(t, scalar[int64](t, "SELECT promotion_id FROM bookings WHERE id = $1", created.dbID("bookings")), promoID, "stored promotion")

		read := call(t, "GET", "/bookings/"+created.str("data", "id"), token, nil)
		eq(t, read.num("data", "discount_amount"), 60000, "read back")

		pay := call(t, "POST", "/bookings/"+created.str("data", "id")+"/pay", token, nil)
		expectStatus(t, pay, 200)
		eq(t, nested(fakeSnap.lastCall().body, "transaction_details", "gross_amount").(float64), 540000.0, "Midtrans is asked for the discounted total")
	})

	t.Run("a booking without a code or promotion costs the full price", func(t *testing.T) {
		created := bookWith(t, token, carID, 20, 22, "", "")
		expectStatus(t, created, 201)
		eq(t, created.num("data", "discount_amount"), 0, "discount")
		eq(t, created.num("data", "total_amount"), 600000, "total")
		if created.get("data", "promotion") != nil {
			t.Fatal("no promotion expected")
		}
	})

	t.Run("a bad code creates no booking and names the field", func(t *testing.T) {
		before := scalar[int64](t, "SELECT count(*) FROM bookings")
		r := bookWith(t, token, carID, 30, 32, "NOSUCH", "")
		expectError(t, r, 400, "invalid_request")
		eq(t, r.str("error", "details", "voucher_code"), "this code does not exist", "reason")
		eq(t, scalar[int64](t, "SELECT count(*) FROM bookings"), before, "bookings")
	})
}

func TestVoucherUsageLimit(t *testing.T) {
	reset(t)
	_, first := newUser(t, "budi@example.com", "customer")
	_, second := newUser(t, "ani@example.com", "customer")
	carID := newCar(t, "avanza", 300000, 0)
	newPromotion(t, promoSpec{code: "ONCE", name: "Once", value: 10, maxRedemptions: hours(1)})

	one := bookWith(t, first, carID, 10, 12, "ONCE", "")
	expectStatus(t, one, 201)

	blocked := bookWith(t, second, carID, 20, 22, "ONCE", "")
	expectError(t, blocked, 400, "invalid_request")
	eq(t, blocked.str("error", "details", "voucher_code"), "this code has been used up", "reason")

	t.Run("a cancelled booking gives the use back", func(t *testing.T) {
		expectStatus(t, call(t, "POST", "/bookings/"+one.str("data", "id")+"/cancel", first, nil), 200)
		expectStatus(t, bookWith(t, second, carID, 20, 22, "ONCE", ""), 201)
	})

	t.Run("an expired hold gives the use back too", func(t *testing.T) {
		reset(t)
		_, a := newUser(t, "budi@example.com", "customer")
		_, b := newUser(t, "ani@example.com", "customer")
		car := newCar(t, "avanza", 300000, 0)
		newPromotion(t, promoSpec{code: "ONCE", value: 10, maxRedemptions: hours(1)})
		held := bookWith(t, a, car, 10, 12, "ONCE", "")
		expectStatus(t, held, 201)
		expireHold(t, held.dbID("bookings"))
		expectStatus(t, bookWith(t, b, car, 20, 22, "ONCE", ""), 201)
	})
}

func TestVoucherIdempotency(t *testing.T) {
	reset(t)
	_, token := newUser(t, "budi@example.com", "customer")
	carID := newCar(t, "avanza", 300000, 0)
	newPromotion(t, promoSpec{code: "WELCOME10", value: 10})
	newPromotion(t, promoSpec{code: "OTHER", value: 20})

	first := bookWith(t, token, carID, 10, 12, "WELCOME10", "retry-key-0001")
	expectStatus(t, first, 201)
	again := bookWith(t, token, carID, 10, 12, "welcome10", "retry-key-0001")
	expectStatus(t, again, 201)
	eq(t, again.str("data", "id"), first.str("data", "id"), "the same booking is returned")
	expectError(t, bookWith(t, token, carID, 10, 12, "OTHER", "retry-key-0001"), 422, "idempotency_key_reuse")
}

func TestVoucherLimitHoldsUnderConcurrency(t *testing.T) {
	reset(t)
	const buyers = 6
	tokens := make([]string, buyers)
	for index := range tokens {
		_, tokens[index] = newUser(t, fmt.Sprintf("buyer%d@example.com", index), "customer")
	}
	carID := newCar(t, "avanza", 300000, 0)
	newPromotion(t, promoSpec{code: "ONCE", value: 10, maxRedemptions: hours(1)})

	statuses := make([]int, buyers)
	var wg sync.WaitGroup
	for index := range tokens {
		wg.Add(1)
		go func() {
			defer wg.Done()
			statuses[index] = bookWith(t, tokens[index], carID, 10+index*3, 12+index*3, "ONCE", "").status
		}()
	}
	wg.Wait()

	created := 0
	for _, status := range statuses {
		if status == 201 {
			created++
		}
	}
	eq(t, created, 1, "only one booking may use a code limited to one use")
	eq(t, scalar[int64](t, "SELECT count(*) FROM bookings WHERE promotion_id IS NOT NULL"), 1, "stored uses")
}

func TestPriceOrderAndFiltersUseThePriceAfterPercentPromotions(t *testing.T) {
	reset(t)
	newCarSpec(t, "pricey-mpv", "mpv", "manual", 7, 300000)
	newCarSpec(t, "cheap-city", "city", "manual", 4, 280000)
	newPromotion(t, promoSpec{name: "MPV sale", value: 20, category: "mpv"})

	t.Run("the cheapest car is the one that costs least after the discount", func(t *testing.T) {
		equalSlugs(t, slugs(call(t, "GET", "/cars?sort=price_asc", "", nil)), "pricey-mpv", "cheap-city")
		equalSlugs(t, slugs(call(t, "GET", "/cars?sort=price_desc", "", nil)), "cheap-city", "pricey-mpv")
	})

	t.Run("the price filters compare with the discounted daily price", func(t *testing.T) {
		equalSlugs(t, slugs(call(t, "GET", "/cars?price_max=250000", "", nil)), "pricey-mpv")
		equalSlugs(t, slugs(call(t, "GET", "/cars?price_min=270000&sort=price_asc", "", nil)), "cheap-city")
		counts := call(t, "GET", "/cars/category-counts?price_max=250000", "", nil)
		eq(t, counts.num("data", "mpv"), 1, "mpv counted")
		eq(t, len(counts.get("data").(map[string]any)), 1, "categories")
	})

	t.Run("a promotion with a minimum rental length counts only when the dates are long enough", func(t *testing.T) {
		reset(t)
		newCarSpec(t, "pricey-mpv", "mpv", "manual", 7, 300000)
		newCarSpec(t, "cheap-city", "city", "manual", 4, 280000)
		newPromotion(t, promoSpec{name: "Long rentals", value: 50, category: "mpv", minDays: hours(5)})
		equalSlugs(t, slugs(call(t, "GET", "/cars?sort=price_asc", "", nil)), "cheap-city", "pricey-mpv")
		long := fmt.Sprintf("/cars?sort=price_asc&from=%s&to=%s", day(10), day(15))
		equalSlugs(t, slugs(call(t, "GET", long, "", nil)), "pricey-mpv", "cheap-city")
		short := fmt.Sprintf("/cars?sort=price_asc&from=%s&to=%s", day(10), day(12))
		equalSlugs(t, slugs(call(t, "GET", short, "", nil)), "cheap-city", "pricey-mpv")
	})

	t.Run("fixed, voucher, ended and inactive promotions do not change the daily price", func(t *testing.T) {
		reset(t)
		newCarSpec(t, "pricey-mpv", "mpv", "manual", 7, 300000)
		newCarSpec(t, "cheap-city", "city", "manual", 4, 280000)
		newPromotion(t, promoSpec{name: "Fixed", kind: "fixed", value: 100000, category: "mpv"})
		newPromotion(t, promoSpec{code: "CODE", value: 50, category: "mpv"})
		newPromotion(t, promoSpec{name: "Ended", value: 50, category: "mpv", startsHours: -48, endsHours: hours(-1)})
		newPromotion(t, promoSpec{name: "Off", value: 50, category: "mpv", status: "inactive"})
		equalSlugs(t, slugs(call(t, "GET", "/cars?sort=price_asc", "", nil)), "cheap-city", "pricey-mpv")
	})
}
