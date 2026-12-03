package app_test

import "testing"

func TestFlashSaleIsLabelledWithTheQuotaLeft(t *testing.T) {
	reset(t)
	_, customer := newUser(t, "budi@example.com", "customer")
	carID := newCar(t, "avanza", 300000, 0)
	newPromotion(t, promoSpec{name: "Flash sale", value: 20, endsHours: hours(6), maxRedemptions: hours(5)})
	mustExec(t, "UPDATE promotions SET flash_sale = true")

	list := call(t, "GET", "/cars", "", nil)
	eq(t, list.get("data", 0, "promotion", "flash_sale"), true, "the list labels the flash sale")
	eq(t, list.num("data", 0, "promotion", "left"), 5, "the whole quota is left")

	expectStatus(t, book(t, customer, carID, "self_drive", 5, 7), 201)
	detail := call(t, "GET", "/cars/avanza", "", nil)
	eq(t, detail.num("data", "promotion", "left"), 4, "a booking takes one off the quota")
	eq(t, detail.get("data", "promotion", "flash_sale"), true, "the car page labels it too")
}

func TestARegularPromotionHasNoLabelAndNoQuota(t *testing.T) {
	reset(t)
	newCar(t, "avanza", 300000, 0)
	newPromotion(t, promoSpec{name: "Year-end sale", value: 10})
	list := call(t, "GET", "/cars", "", nil)
	eq(t, list.get("data", 0, "promotion", "flash_sale"), false, "not a flash sale")
	if list.get("data", 0, "promotion", "left") != nil {
		t.Fatal("a promotion without a quota has no number left")
	}
}

func TestTheCarListCanBeLimitedToTheCarsOnAFlashSale(t *testing.T) {
	reset(t)
	newCar(t, "avanza", 300000, 0)
	other := newCar(t, "brio", 250000, 0)
	_ = other
	newPromotion(t, promoSpec{name: "Flash sale", value: 20, endsHours: hours(6), maxRedemptions: hours(5), carID: &other})
	mustExec(t, "UPDATE promotions SET flash_sale = true")
	newPromotion(t, promoSpec{name: "Year-end sale", value: 10})

	all := call(t, "GET", "/cars", "", nil)
	eq(t, all.length("data"), 2, "without the filter every car is listed")

	flash := call(t, "GET", "/cars?flash_sale=true", "", nil)
	expectStatus(t, flash, 200)
	eq(t, flash.length("data"), 1, "only the car the flash sale applies to")
	eq(t, flash.str("data", 0, "slug"), "brio", "the car of the flash sale")
	eq(t, flash.num("meta", "total"), 1, "the total counts the same cars")

	mustExec(t, "UPDATE promotions SET status = 'inactive' WHERE flash_sale")
	eq(t, call(t, "GET", "/cars?flash_sale=true", "", nil).length("data"), 0, "an inactive flash sale lists nothing")
}

func TestTheCarListCanBeLimitedToTheCarsOnAnyPromotion(t *testing.T) {
	reset(t)
	newCar(t, "avanza", 300000, 0)
	other := newCar(t, "brio", 250000, 0)
	newPromotion(t, promoSpec{name: "Brio week", value: 10, carID: &other})

	promoted := call(t, "GET", "/cars?on_promo=true", "", nil)
	expectStatus(t, promoted, 200)
	eq(t, promoted.length("data"), 1, "only the car a promotion applies to")
	eq(t, promoted.str("data", 0, "slug"), "brio", "the promoted car")
	eq(t, promoted.num("meta", "total"), 1, "the total counts the same cars")

	mustExec(t, "UPDATE promotions SET status = 'inactive'")
	eq(t, call(t, "GET", "/cars?on_promo=true", "", nil).length("data"), 0, "an inactive promotion lists nothing")
}
