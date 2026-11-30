package app_test

import "testing"

const storefrontPath = "/storefront"

func newBannerPromotion(t *testing.T, spec promoSpec, title string, position int, bannerStatus string) string {
	t.Helper()
	id := newPromotion(t, spec)
	mustExec(t, `INSERT INTO promotion_banners (promotion_id, title, body, link, link_label, position, status) VALUES ($1, $2, 'Text', '/?category=suv', 'See SUVs', $3, $4)`, id, title, position, bannerStatus)
	return publicOf("promotions", id)
}

func TestStorefrontHasNoBannersByDefault(t *testing.T) {
	resetDefaults(t)
	r := call(t, "GET", storefrontPath, "", nil)
	expectStatus(t, r, 200)
	banners, _ := r.get("data", "banners").([]any)
	if r.get("data", "banners") == nil || len(banners) != 0 {
		t.Fatalf("a deployment with no banner promotion shows an empty list: %v", r.get("data"))
	}
}

func TestStorefrontShowsTheBannersOfLivePromotionsInOrder(t *testing.T) {
	resetDefaults(t)
	second := newBannerPromotion(t, promoSpec{name: "Second", value: 10}, "Second banner", 2, "active")
	first := newBannerPromotion(t, promoSpec{name: "First", value: 15}, "First banner", 1, "active")

	r := call(t, "GET", storefrontPath, "", nil)
	expectStatus(t, r, 200)
	eq(t, r.str("data", "banners", 0, "title"), "First banner", "first title")
	eq(t, r.str("data", "banners", 0, "id"), first, "first id is the promotion's")
	eq(t, r.str("data", "banners", 0, "text"), "Text", "text")
	eq(t, r.str("data", "banners", 0, "link"), "/?category=suv", "link")
	eq(t, r.str("data", "banners", 0, "link_label"), "See SUVs", "link label")
	eq(t, r.str("data", "banners", 1, "title"), "Second banner", "second title")
	eq(t, r.str("data", "banners", 1, "id"), second, "second id")

	t.Run("anyone can read them, signed in or not", func(t *testing.T) {
		_, customer := newUser(t, "customer@example.com", "customer")
		expectStatus(t, call(t, "GET", storefrontPath, customer, nil), 200)
	})
}

func TestBannersFollowTheirPromotionAndTheirOwnSwitch(t *testing.T) {
	resetDefaults(t)
	newBannerPromotion(t, promoSpec{name: "Live", value: 10}, "Live", 0, "active")
	newBannerPromotion(t, promoSpec{name: "Banner off", value: 10}, "Banner off", 1, "inactive")
	newBannerPromotion(t, promoSpec{name: "Promotion off", value: 10, status: "inactive"}, "Promotion off", 2, "active")
	newBannerPromotion(t, promoSpec{name: "Not yet", value: 10, startsHours: 48}, "Not yet", 3, "active")
	newBannerPromotion(t, promoSpec{name: "Ended", value: 10, startsHours: -48, endsHours: hours(-1)}, "Ended", 4, "active")
	newBannerPromotion(t, promoSpec{name: "Limited", value: 10, maxRedemptions: hours(1)}, "Limited", 5, "active")

	r := call(t, "GET", storefrontPath, "", nil)
	expectStatus(t, r, 200)
	titles := []string{}
	for index := 0; r.get("data", "banners", index) != nil; index++ {
		titles = append(titles, r.str("data", "banners", index, "title"))
	}
	want := []string{"Live", "Limited"}
	if len(titles) != len(want) || titles[0] != want[0] || titles[1] != want[1] {
		t.Fatalf("only banners that are on, of promotions that are live, are shown: got %v, want %v", titles, want)
	}
}

func TestPromotionWithoutABannerShowsNothing(t *testing.T) {
	resetDefaults(t)
	newPromotion(t, promoSpec{name: "No banner", value: 10})
	r := call(t, "GET", storefrontPath, "", nil)
	if r.get("data", "banners", 0) != nil {
		t.Fatal("a promotion with no banner adds nothing to the storefront")
	}
}
