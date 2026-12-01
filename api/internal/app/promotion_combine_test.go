package app_test

import "testing"

func TestAVoucherAndAPromotionApplyTogetherOnlyWhenBothAllowIt(t *testing.T) {
	// the car costs 300000 a day, so a two day rental is 600000
	setup := func(t *testing.T, promoCombines, voucherCombines bool) {
		t.Helper()
		reset(t)
		newCar(t, "avanza", 300000, 0)
		newPromotion(t, promoSpec{name: "Weekend", value: 20, combinable: promoCombines})
		newPromotion(t, promoSpec{code: "WELCOME10", name: "Welcome", value: 10, combinable: voucherCombines})
	}
	quote := func(t *testing.T) response {
		t.Helper()
		r := call(t, "GET", quotePath("avanza", 5, 7, "&voucher_code=WELCOME10"), "", nil)
		expectStatus(t, r, 200)
		return r
	}

	t.Run("both allow it: the promotion first, then the voucher on what is left", func(t *testing.T) {
		setup(t, true, true)
		r := quote(t)
		eq(t, r.num("data", "promotion_discount_amount"), 120000, "20 percent of 600000")
		eq(t, r.num("data", "voucher_discount_amount"), 48000, "10 percent of the remaining 480000")
		eq(t, r.num("data", "discount_amount"), 168000, "the two added up")
		eq(t, r.num("data", "total_amount"), 432000, "total")
		eq(t, r.str("data", "promotion", "name"), "Weekend", "the promotion")
		eq(t, r.str("data", "voucher", "name"), "Welcome", "the voucher")
		eq(t, r.get("data", "voucher_applied"), true, "the code was used")
	})
	t.Run("the promotion refuses: only the larger of the two applies", func(t *testing.T) {
		setup(t, false, true)
		r := quote(t)
		eq(t, r.num("data", "discount_amount"), 120000, "the promotion alone")
		eq(t, r.str("data", "promotion", "name"), "Weekend", "the promotion")
		if r.get("data", "voucher") != nil {
			t.Fatal("no voucher is applied beside a promotion that does not combine")
		}
		eq(t, r.get("data", "voucher_applied"), false, "the code was not used")
	})
	t.Run("the voucher refuses: only the larger of the two applies", func(t *testing.T) {
		setup(t, true, false)
		r := quote(t)
		eq(t, r.num("data", "discount_amount"), 120000, "the promotion alone")
		eq(t, r.get("data", "voucher_applied"), false, "the code was not used")
	})
	t.Run("neither allows it and the voucher is the larger", func(t *testing.T) {
		reset(t)
		newCar(t, "avanza", 300000, 0)
		newPromotion(t, promoSpec{name: "Small", value: 5})
		newPromotion(t, promoSpec{code: "BIG30", name: "Big", value: 30})
		r := call(t, "GET", quotePath("avanza", 5, 7, "&voucher_code=BIG30"), "", nil)
		eq(t, r.num("data", "discount_amount"), 180000, "the voucher alone")
		eq(t, r.str("data", "promotion", "name"), "Big", "it is the promotion of the quote")
		eq(t, r.get("data", "voucher_applied"), true, "used")
	})
	t.Run("a combinable promotion that gives less can still win once the voucher is added", func(t *testing.T) {
		reset(t)
		newCar(t, "avanza", 300000, 0)
		newPromotion(t, promoSpec{name: "Bigger alone", value: 25, combinable: false})
		newPromotion(t, promoSpec{name: "Smaller but friendly", value: 20, combinable: true})
		newPromotion(t, promoSpec{code: "WELCOME10", name: "Welcome", value: 10, combinable: true})
		r := call(t, "GET", quotePath("avanza", 5, 7, "&voucher_code=WELCOME10"), "", nil)
		eq(t, r.str("data", "promotion", "name"), "Smaller but friendly", "the combination beats the larger single promotion")
		eq(t, r.num("data", "discount_amount"), 168000, "120000 and 48000")
	})
	t.Run("without a code only the promotion applies, as before", func(t *testing.T) {
		setup(t, true, true)
		r := call(t, "GET", quotePath("avanza", 5, 7, ""), "", nil)
		eq(t, r.num("data", "discount_amount"), 120000, "the promotion")
		if r.get("data", "voucher") != nil {
			t.Fatal("no voucher")
		}
	})
	t.Run("the discount never goes past the price", func(t *testing.T) {
		reset(t)
		newCar(t, "avanza", 100000, 0)
		newPromotion(t, promoSpec{name: "Most of it", kind: "fixed", value: 150000, combinable: true})
		newPromotion(t, promoSpec{code: "REST", name: "Rest", kind: "fixed", value: 150000, combinable: true})
		r := call(t, "GET", quotePath("avanza", 5, 7, "&voucher_code=REST"), "", nil)
		eq(t, r.num("data", "discount_amount"), 200000, "capped at the subtotal")
		eq(t, r.num("data", "total_amount"), 0, "total")
	})
}

func TestACombinedBookingRecordsBothDiscountsAndBothUses(t *testing.T) {
	reset(t)
	_, token := newUser(t, "budi@example.com", "customer")
	carID := newCar(t, "avanza", 300000, 0)
	promo := newPromotion(t, promoSpec{name: "Weekend", value: 20, combinable: true, maxRedemptions: hours(1)})
	voucher := newPromotion(t, promoSpec{code: "WELCOME10", name: "Welcome", value: 10, combinable: true, maxRedemptions: hours(1)})

	created := bookWith(t, token, carID, 10, 12, "WELCOME10", "")
	expectStatus(t, created, 201)
	eq(t, created.num("data", "discount_amount"), 168000, "both discounts")
	eq(t, created.num("data", "voucher_discount_amount"), 48000, "the voucher part")
	eq(t, created.num("data", "total_amount"), 432000, "the amount to pay")
	eq(t, created.str("data", "promotion", "name"), "Weekend", "promotion")
	eq(t, created.str("data", "voucher", "code"), "WELCOME10", "voucher")
	id := created.dbID("bookings")
	eq(t, scalar[int64](t, "SELECT promotion_id FROM bookings WHERE id = $1", id), promo, "stored promotion")
	eq(t, scalar[int64](t, "SELECT voucher_id FROM bookings WHERE id = $1", id), voucher, "stored voucher")

	read := call(t, "GET", "/bookings/"+created.str("data", "id"), token, nil)
	eq(t, read.str("data", "voucher", "name"), "Welcome", "read back")

	t.Run("each of the two counts the use", func(t *testing.T) {
		_, other := newUser(t, "ani@example.com", "customer")
		blocked := bookWith(t, other, carID, 20, 22, "WELCOME10", "")
		expectError(t, blocked, 400, "invalid_request")
		eq(t, blocked.str("error", "details", "voucher_code"), "this code has been used up", "the voucher is used up")
		plain := bookWith(t, other, carID, 20, 22, "", "")
		expectStatus(t, plain, 201)
		eq(t, plain.num("data", "discount_amount"), 0, "the promotion is used up too")
	})
	t.Run("a promotion that a booking used cannot be deleted", func(t *testing.T) {
		_, owner := newSuperadmin(t)
		for _, id := range []int64{promo, voucher} {
			expectError(t, call(t, "DELETE", promotionsPath+"/"+publicOf("promotions", id), owner, nil), 409, "promotion_used")
		}
	})
}

func TestCombinableIsStoredAndEditable(t *testing.T) {
	resetDefaults(t)
	_, token := newSuperadmin(t)
	r := createPromotion(t, token, map[string]any{"name": "Friendly", "combinable": true})
	expectStatus(t, r, 201)
	eq(t, r.get("data", "combinable"), true, "stored")
	eq(t, createPromotion(t, token, map[string]any{"name": "Default"}).get("data", "combinable"), false, "off unless asked for")
	id := r.str("data", "id")
	off := call(t, "PUT", promotionsPath+"/"+id, token, promotionBody(map[string]any{"name": "Friendly"}))
	eq(t, off.get("data", "combinable"), false, "a replace without it switches it off")
	voucher := createPromotion(t, token, map[string]any{"name": "Coded", "code": "CODED10", "combinable": true})
	eq(t, voucher.get("data", "combinable"), true, "vouchers too")
}
