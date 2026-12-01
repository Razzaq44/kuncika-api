package app_test

import "testing"

func quotedPromotion(t *testing.T, slug string) string {
	t.Helper()
	r := call(t, "GET", quotePath(slug, 5, 7, ""), "", nil)
	expectStatus(t, r, 200)
	if r.get("data", "promotion") == nil {
		return ""
	}
	return r.str("data", "promotion", "name")
}

func TestAPromotionAppliesToAllCarsSomeTypesOrChosenCars(t *testing.T) {
	reset(t)
	_, token := newSuperadmin(t)
	city := newCarSpec(t, "agya", "city", "manual", 5, 300000)
	sedan := newCarSpec(t, "camry", "sedan", "automatic", 5, 700000)
	suv := newCarSpec(t, "fortuner", "suv", "automatic", 7, 900000)
	mpv := newCarSpec(t, "hiace", "mpv", "manual", 14, 800000)
	luxury := newCarSpec(t, "alphard", "luxury", "automatic", 7, 1500000)
	_ = []int64{city, sedan, suv, mpv, luxury}

	t.Run("all cars", func(t *testing.T) {
		r := createPromotion(t, token, map[string]any{"name": "Everything", "scope": "all"})
		expectStatus(t, r, 201)
		for _, slug := range []string{"agya", "camry", "fortuner", "hiace", "alphard"} {
			eq(t, quotedPromotion(t, slug), "Everything", slug)
		}
		mustExec(t, "DELETE FROM promotions")
	})
	t.Run("several types", func(t *testing.T) {
		r := createPromotion(t, token, map[string]any{"name": "City and SUV", "scope": "selected", "categories": []string{"city", "suv"}})
		expectStatus(t, r, 201)
		eq(t, stringsAt(t, r, "data", "categories")[1], "suv", "both types are kept")
		eq(t, quotedPromotion(t, "agya"), "City and SUV", "city")
		eq(t, quotedPromotion(t, "fortuner"), "City and SUV", "suv")
		eq(t, quotedPromotion(t, "camry"), "", "sedan is left out")
		eq(t, quotedPromotion(t, "hiace"), "", "mpv is left out")
		mustExec(t, "DELETE FROM promotions")
	})
	t.Run("chosen cars", func(t *testing.T) {
		ids := []string{publicOf("cars", city), publicOf("cars", sedan), publicOf("cars", mpv), publicOf("cars", luxury)}
		r := createPromotion(t, token, map[string]any{"name": "Four units", "scope": "selected", "car_ids": ids})
		expectStatus(t, r, 201)
		eq(t, r.length("data", "cars"), 4, "four cars")
		eq(t, r.str("data", "cars", 0, "name") != "", true, "each car has a name")
		for _, slug := range []string{"agya", "camry", "hiace", "alphard"} {
			eq(t, quotedPromotion(t, slug), "Four units", slug)
		}
		eq(t, quotedPromotion(t, "fortuner"), "", "the unit that was not chosen")
	})
	t.Run("the catalog shows the same cars", func(t *testing.T) {
		list := call(t, "GET", "/cars?per_page=50", "", nil)
		withPromotion := 0
		for index := 0; index < list.length("data"); index++ {
			if list.get("data", index, "promotion") != nil {
				withPromotion++
			}
		}
		eq(t, withPromotion, 4, "four cars carry the promotion")
	})
	t.Run("a replace may change the scope", func(t *testing.T) {
		id := call(t, "GET", promotionsPath+"?kind=promotion", token, nil).str("data", 0, "id")
		r := call(t, "PUT", promotionsPath+"/"+id, token, promotionBody(map[string]any{"name": "Now types", "scope": "selected", "categories": []string{"luxury"}}))
		expectStatus(t, r, 200)
		eq(t, r.length("data", "cars"), 0, "the chosen cars are gone")
		eq(t, quotedPromotion(t, "alphard"), "Now types", "luxury")
		eq(t, quotedPromotion(t, "agya"), "", "no longer chosen")
	})
	t.Run("a promotion for chosen cars matches nothing once they are gone, and never all cars", func(t *testing.T) {
		mustExec(t, "DELETE FROM promotions")
		only := createPromotion(t, token, map[string]any{"name": "Only the Camry", "scope": "selected", "car_ids": []string{publicOf("cars", sedan)}})
		expectStatus(t, only, 201)
		mustExec(t, "DELETE FROM cars WHERE id = $1", sedan)
		eq(t, scalar[int](t, "SELECT count(*) FROM promotions"), 1, "the promotion stays")
		eq(t, quotedPromotion(t, "agya"), "", "not all cars")
		eq(t, call(t, "GET", promotionsPath+"/"+only.str("data", "id"), token, nil).length("data", "cars"), 0, "no cars left")
	})
}

func TestThePromotionCarPickerNeedsNoCarPermission(t *testing.T) {
	resetDefaults(t)
	_, owner := newSuperadmin(t)
	restoreRoles(t, owner)
	_, staff := newUser(t, "vouchers@example.com", "admin")
	_, customer := newUser(t, "budi@example.com", "customer")
	expectStatus(t, call(t, "PUT", permissionsPath+"/admin", owner, map[string]any{"permissions": []string{"voucher.manage"}}), 200)
	newCarSpec(t, "agya", "city", "manual", 5, 300000)
	newCarSpec(t, "camry", "sedan", "automatic", 5, 700000)

	r := call(t, "GET", promotionsPath+"/cars", staff, nil)
	expectStatus(t, r, 200)
	eq(t, r.length("data"), 2, "both cars")
	eq(t, call(t, "GET", promotionsPath+"/cars?q=cam", staff, nil).length("data"), 1, "searched by name")
	expectError(t, call(t, "GET", promotionsPath+"/cars", customer, nil), 403, "forbidden")
	expectError(t, call(t, "GET", promotionsPath+"/cars", "", nil), 401, "unauthorized")
}

func TestTypesAndChosenCarsWorkTogether(t *testing.T) {
	reset(t)
	_, token := newSuperadmin(t)
	newCarSpec(t, "fortuner", "suv", "automatic", 7, 900000)
	newCarSpec(t, "alphard", "luxury", "automatic", 7, 1500000)
	brio := newCarSpec(t, "brio", "city", "manual", 5, 350000)
	newCarSpec(t, "agya", "city", "manual", 5, 300000)
	newCarSpec(t, "camry", "sedan", "automatic", 5, 700000)

	r := createPromotion(t, token, map[string]any{"name": "SUV, Luxury and Brio", "scope": "selected", "categories": []string{"suv", "luxury"}, "car_ids": []string{publicOf("cars", brio)}})
	expectStatus(t, r, 201)
	eq(t, r.length("data", "categories"), 2, "two types")
	eq(t, r.length("data", "cars"), 1, "and one car")
	for _, slug := range []string{"fortuner", "alphard", "brio"} {
		eq(t, quotedPromotion(t, slug), "SUV, Luxury and Brio", slug)
	}
	eq(t, quotedPromotion(t, "agya"), "", "another city car is left out")
	eq(t, quotedPromotion(t, "camry"), "", "a sedan is left out")
	expectError(t, createPromotion(t, token, map[string]any{"name": "Nothing chosen", "scope": "selected"}), 400, "invalid_request")
	expectError(t, createPromotion(t, token, map[string]any{"name": "All with a type", "scope": "all", "categories": []string{"suv"}}), 400, "invalid_request")
}
