package app_test

import (
	"bytes"
	"image"
	"image/jpeg"
	"image/png"
	"regexp"
	"strings"
	"testing"
	"time"
)

const promotionsPath = "/admin/promotions"

func promotionBody(overrides map[string]any) map[string]any {
	body := map[string]any{"name": "Year-end", "discount_type": "percent", "discount_value": 15}
	for key, value := range overrides {
		body[key] = value
	}
	return body
}

func createPromotion(t *testing.T, token string, overrides map[string]any) response {
	t.Helper()
	return call(t, "POST", promotionsPath, token, promotionBody(overrides))
}

func TestPromotionsAreForTheRoleThatMayManageThem(t *testing.T) {
	resetDefaults(t)
	_, customer := newUser(t, "budi@example.com", "customer")
	_, admin := newUser(t, "admin@example.com", "admin")
	_, management := newUser(t, "management@example.com", "management")
	_, superadmin := newSuperadmin(t)
	for name, token := range map[string]string{"customer": customer, "admin": admin, "management": management} {
		t.Run(name+" is forbidden", func(t *testing.T) {
			expectError(t, call(t, "GET", promotionsPath, token, nil), 403, "forbidden")
			expectError(t, createPromotion(t, token, nil), 403, "forbidden")
		})
	}
	t.Run("without a token", func(t *testing.T) {
		expectError(t, call(t, "GET", promotionsPath, "", nil), 401, "unauthorized")
	})
	t.Run("the superadmin is allowed", func(t *testing.T) {
		expectStatus(t, call(t, "GET", promotionsPath, superadmin, nil), 200)
	})
	eq(t, scalar[int](t, "SELECT count(*) FROM promotions"), 0, "forbidden attempts create nothing")
}

func TestCreatingAPromotion(t *testing.T) {
	resetDefaults(t)
	_, token := newSuperadmin(t)

	r := createPromotion(t, token, map[string]any{"code": "YEAREND", "max_redemptions": 50, "min_days": 2, "scope": "selected", "categories": []string{"suv"}, "ends_at": time.Now().Add(72 * time.Hour).Format(time.RFC3339)})
	expectStatus(t, r, 201)
	eq(t, r.str("data", "name"), "Year-end", "name")
	eq(t, r.str("data", "code"), "YEAREND", "code")
	eq(t, r.str("data", "scope"), "selected", "scope")
	eq(t, stringsAt(t, r, "data", "categories")[0], "suv", "category")
	eq(t, r.str("data", "status"), "active", "status defaults to active")
	eq(t, r.num("data", "redeemed"), 0, "redeemed")
	if r.get("data", "live") != true {
		t.Fatal("a promotion that has started and is active is live")
	}
	if r.get("data", "banner") != nil {
		t.Fatal("a new promotion has no banner")
	}

	t.Run("for one car", func(t *testing.T) {
		carID := newCar(t, "honda-brio", 350000, 0)
		r := createPromotion(t, token, map[string]any{"name": "One car", "scope": "selected", "car_ids": []string{publicOf("cars", carID)}})
		expectStatus(t, r, 201)
		eq(t, r.str("data", "cars", 0, "id"), publicOf("cars", carID), "car")
	})
	t.Run("the code is trimmed, and a blank code means automatic", func(t *testing.T) {
		r := createPromotion(t, token, map[string]any{"name": "Auto", "code": "   "})
		expectStatus(t, r, 201)
		if r.get("data", "code") != nil {
			t.Fatal("a blank code is no code")
		}
	})
	t.Run("an inactive promotion is not live", func(t *testing.T) {
		r := createPromotion(t, token, map[string]any{"name": "Off", "status": "inactive"})
		expectStatus(t, r, 201)
		if r.get("data", "live") != false {
			t.Fatal("inactive is not live")
		}
	})
}

func TestPromotionInputIsChecked(t *testing.T) {
	resetDefaults(t)
	_, token := newSuperadmin(t)
	createPromotion(t, token, map[string]any{"code": "TAKEN"})
	newCar(t, "honda-brio", 350000, 0)
	start := time.Now().Add(24 * time.Hour)

	invalid := map[string]map[string]any{
		"no name":                   {"name": ""},
		"a name over 100":           {"name": strings.Repeat("a", 101)},
		"a percent over 100":        {"discount_value": 101},
		"a zero discount":           {"discount_value": 0},
		"an unknown type":           {"discount_type": "bogus"},
		"a code that is too short":  {"code": "ab"},
		"a code with a space":       {"code": "a b c"},
		"an end before the start":   {"starts_at": start.Format(time.RFC3339), "ends_at": start.Add(-time.Hour).Format(time.RFC3339)},
		"a car that does not exist": {"scope": "selected", "car_ids": []string{"00000000-0000-4000-8000-000000000000"}},
		"an unknown car type":       {"scope": "selected", "categories": []string{"boat"}},
		"selected with nothing":     {"scope": "selected"},
		"all cars with a type":      {"scope": "all", "categories": []string{"suv"}},
		"a zero redemption limit":   {"max_redemptions": 0},
	}
	for name, overrides := range invalid {
		t.Run(name, func(t *testing.T) {
			expectError(t, createPromotion(t, token, overrides), 400, "invalid_request")
		})
	}
	t.Run("a code another promotion uses, in any letter case", func(t *testing.T) {
		expectError(t, createPromotion(t, token, map[string]any{"code": "taken"}), 409, "code_taken")
	})
	t.Run("a fixed amount may exceed 100", func(t *testing.T) {
		expectStatus(t, createPromotion(t, token, map[string]any{"name": "Fixed", "discount_type": "fixed", "discount_value": 50000}), 201)
	})
}

func TestListingAndReadingPromotions(t *testing.T) {
	resetDefaults(t)
	_, token := newSuperadmin(t)
	first := createPromotion(t, token, map[string]any{"name": "Alpha sale", "code": "ALPHA"})
	createPromotion(t, token, map[string]any{"name": "Beta sale", "status": "inactive"})
	createPromotion(t, token, map[string]any{"name": "Gamma"})

	r := call(t, "GET", promotionsPath, token, nil)
	expectStatus(t, r, 200)
	eq(t, r.num("meta", "total"), 3, "total")
	eq(t, r.str("data", 0, "name"), "Gamma", "newest first")

	t.Run("filtered by status", func(t *testing.T) {
		r := call(t, "GET", promotionsPath+"?status=inactive", token, nil)
		eq(t, r.num("meta", "total"), 1, "inactive")
		eq(t, r.str("data", 0, "name"), "Beta sale", "which")
	})
	t.Run("searched by name or code", func(t *testing.T) {
		eq(t, call(t, "GET", promotionsPath+"?q=sale", token, nil).num("meta", "total"), 2, "by name")
		eq(t, call(t, "GET", promotionsPath+"?q=alpha", token, nil).num("meta", "total"), 1, "by name or code, any case")
	})
	t.Run("paged", func(t *testing.T) {
		r := call(t, "GET", promotionsPath+"?per_page=2&page=2", token, nil)
		eq(t, r.num("meta", "total"), 3, "total")
		eq(t, r.str("data", 0, "name"), "Alpha sale", "second page")
	})
	t.Run("one promotion, and a missing one", func(t *testing.T) {
		id := first.str("data", "id")
		eq(t, call(t, "GET", promotionsPath+"/"+id, token, nil).str("data", "code"), "ALPHA", "code")
		expectError(t, call(t, "GET", promotionsPath+"/00000000-0000-0000-0000-000000000000", token, nil), 404, "not_found")
		expectError(t, call(t, "GET", promotionsPath+"/not-an-id", token, nil), 404, "not_found")
	})
	t.Run("a bad page size", func(t *testing.T) {
		expectError(t, call(t, "GET", promotionsPath+"?per_page=500", token, nil), 400, "invalid_request")
	})
}

func TestReplacingAPromotion(t *testing.T) {
	resetDefaults(t)
	_, token := newSuperadmin(t)
	created := createPromotion(t, token, map[string]any{"min_days": 3, "scope": "selected", "categories": []string{"mpv"}, "ends_at": time.Now().Add(48 * time.Hour).Format(time.RFC3339)})
	id := created.str("data", "id")

	r := call(t, "PUT", promotionsPath+"/"+id, token, promotionBody(map[string]any{"name": "Renamed", "discount_type": "fixed", "discount_value": 75000, "status": "inactive"}))
	expectStatus(t, r, 200)
	eq(t, r.str("data", "name"), "Renamed", "name")
	eq(t, r.str("data", "discount_type"), "fixed", "type")
	eq(t, r.num("data", "discount_value"), 75000, "value")
	eq(t, r.str("data", "status"), "inactive", "status")
	if r.get("data", "min_days") != nil || r.get("data", "scope") != "all" || r.get("data", "ends_at") != nil {
		t.Fatalf("a replace clears what it leaves out: %v", r.get("data"))
	}
	t.Run("it keeps its banner", func(t *testing.T) {
		expectStatus(t, call(t, "PUT", promotionsPath+"/"+id+"/banner", token, map[string]any{"title": "Kept"}), 200)
		r := call(t, "PUT", promotionsPath+"/"+id, token, promotionBody(nil))
		eq(t, r.str("data", "banner", "title"), "Kept", "banner")
	})
	t.Run("a missing promotion and a taken code", func(t *testing.T) {
		expectError(t, call(t, "PUT", promotionsPath+"/00000000-0000-0000-0000-000000000000", token, promotionBody(nil)), 404, "not_found")
		createPromotion(t, token, map[string]any{"name": "Holder", "code": "HOLDER"})
		other := createPromotion(t, token, map[string]any{"name": "Other", "code": "OTHER"}).str("data", "id")
		expectError(t, call(t, "PUT", promotionsPath+"/"+other, token, promotionBody(map[string]any{"code": "holder"})), 409, "code_taken")
		expectStatus(t, call(t, "PUT", promotionsPath+"/"+other, token, promotionBody(map[string]any{"code": "OTHER"})), 200)
	})
}

func TestPromotionBanners(t *testing.T) {
	resetDefaults(t)
	_, token := newSuperadmin(t)
	id := createPromotion(t, token, nil).str("data", "id")
	path := promotionsPath + "/" + id + "/banner"

	r := call(t, "PUT", path, token, map[string]any{"title": "Year-end rates", "text": "Book before 20 December.", "link": "/?category=suv", "link_label": "See SUVs", "position": 2})
	expectStatus(t, r, 200)
	eq(t, r.str("data", "banner", "title"), "Year-end rates", "title")
	eq(t, r.str("data", "banner", "text"), "Book before 20 December.", "text")
	eq(t, r.str("data", "banner", "link"), "/?category=suv", "link")
	eq(t, r.num("data", "banner", "position"), 2, "position")
	eq(t, r.str("data", "banner", "status"), "active", "active by default")

	t.Run("setting it again replaces it", func(t *testing.T) {
		r := call(t, "PUT", path, token, map[string]any{"title": "New headline", "status": "inactive"})
		eq(t, r.str("data", "banner", "title"), "New headline", "title")
		eq(t, r.str("data", "banner", "link"), "", "the rest is cleared")
		eq(t, r.str("data", "banner", "status"), "inactive", "switched off")
		eq(t, scalar[int](t, "SELECT count(*) FROM promotion_banners"), 1, "one banner per promotion")
	})
	t.Run("only the title is required", func(t *testing.T) {
		expectStatus(t, call(t, "PUT", path, token, map[string]any{"title": "Only this"}), 200)
	})
	t.Run("unsafe or oversized input is refused", func(t *testing.T) {
		bad := map[string]map[string]any{
			"no title":             {"title": ""},
			"a title over 80":      {"title": strings.Repeat("a", 81)},
			"a text over 200":      {"title": "x", "text": strings.Repeat("a", 201)},
			"a label over 40":      {"title": "x", "link_label": strings.Repeat("a", 41)},
			"a script link":        {"title": "x", "link": "javascript:alert(1)"},
			"a plain http link":    {"title": "x", "link": "http://example.com"},
			"a protocol-relative":  {"title": "x", "link": "//evil.example.com"},
			"a link with a space":  {"title": "x", "link": "/a b"},
			"a title with newline": {"title": "one\ntwo"},
			"a negative position":  {"title": "x", "position": -1},
			"an unknown status":    {"title": "x", "status": "maybe"},
		}
		for name, body := range bad {
			t.Run(name, func(t *testing.T) {
				expectError(t, call(t, "PUT", path, token, body), 400, "invalid_request")
			})
		}
		expectStatus(t, call(t, "PUT", path, token, map[string]any{"title": "x", "link": "https://example.com/promo"}), 200)
	})
	t.Run("it is shown with the promotion", func(t *testing.T) {
		eq(t, call(t, "GET", promotionsPath+"/"+id, token, nil).str("data", "banner", "title"), "x", "detail")
		eq(t, call(t, "GET", promotionsPath, token, nil).str("data", 0, "banner", "title"), "x", "list")
	})
	t.Run("removing it", func(t *testing.T) {
		expectStatus(t, call(t, "DELETE", path, token, nil), 204)
		if call(t, "GET", promotionsPath+"/"+id, token, nil).get("data", "banner") != nil {
			t.Fatal("the promotion has no banner after it is removed")
		}
		expectError(t, call(t, "DELETE", path, token, nil), 404, "not_found")
	})
	t.Run("a missing promotion", func(t *testing.T) {
		missing := promotionsPath + "/00000000-0000-0000-0000-000000000000/banner"
		expectError(t, call(t, "PUT", missing, token, map[string]any{"title": "x"}), 404, "not_found")
		expectError(t, call(t, "DELETE", missing, token, nil), 404, "not_found")
	})
	t.Run("forbidden to the others", func(t *testing.T) {
		_, admin := newUser(t, "admin@example.com", "admin")
		expectError(t, call(t, "PUT", path, admin, map[string]any{"title": "x"}), 403, "forbidden")
		expectError(t, call(t, "DELETE", path, admin, nil), 403, "forbidden")
	})
}

func TestDeletingAPromotionKeepsNoBanner(t *testing.T) {
	resetDefaults(t)
	id := newPromotion(t, promoSpec{name: "Gone", value: 10})
	mustExec(t, `INSERT INTO promotion_banners (promotion_id, title) VALUES ($1, 'Gone')`, id)
	mustExec(t, `DELETE FROM promotions WHERE id = $1`, id)
	eq(t, scalar[int](t, "SELECT count(*) FROM promotion_banners"), 0, "the banner goes with its promotion")
}

func imagePath(id string) string { return promotionsPath + "/" + id + "/banner/image" }

func promotionWithBanner(t *testing.T, token string) string {
	t.Helper()
	id := createPromotion(t, token, nil).str("data", "id")
	expectStatus(t, call(t, "PUT", promotionsPath+"/"+id+"/banner", token, map[string]any{"title": "Year-end rates"}), 200)
	return id
}

func TestSwitchingAPromotionOnAndOff(t *testing.T) {
	resetDefaults(t)
	_, token := newSuperadmin(t)
	created := createPromotion(t, token, map[string]any{"name": "Switch me"})
	id := created.str("data", "id")
	expectStatus(t, call(t, "PUT", promotionsPath+"/"+id+"/banner", token, map[string]any{"title": "Shown while on"}), 200)

	off := call(t, "PATCH", promotionsPath+"/"+id, token, map[string]any{"status": "inactive"})
	expectStatus(t, off, 200)
	eq(t, off.str("data", "status"), "inactive", "status")
	if off.get("data", "live") != false {
		t.Fatal("an inactive promotion is not live")
	}
	eq(t, off.str("data", "name"), "Switch me", "nothing else changes")
	eq(t, off.str("data", "banner", "title"), "Shown while on", "the banner is kept")
	if call(t, "GET", storefrontPath, "", nil).get("data", "banners", 0) != nil {
		t.Fatal("switching a promotion off takes its banner off the storefront")
	}

	on := call(t, "PATCH", promotionsPath+"/"+id, token, map[string]any{"status": "active"})
	if on.get("data", "live") != true {
		t.Fatal("switching it back on makes it live again")
	}
	eq(t, call(t, "GET", storefrontPath, "", nil).str("data", "banners", 0, "title"), "Shown while on", "the banner returns")

	t.Run("a bad status and a missing promotion", func(t *testing.T) {
		expectError(t, call(t, "PATCH", promotionsPath+"/"+id, token, map[string]any{"status": "paused"}), 400, "invalid_request")
		expectError(t, call(t, "PATCH", promotionsPath+"/"+id, token, map[string]any{}), 400, "invalid_request")
		expectError(t, call(t, "PATCH", promotionsPath+"/00000000-0000-0000-0000-000000000000", token, map[string]any{"status": "active"}), 404, "not_found")
	})
	t.Run("forbidden to the others", func(t *testing.T) {
		_, admin := newUser(t, "admin@example.com", "admin")
		expectError(t, call(t, "PATCH", promotionsPath+"/"+id, admin, map[string]any{"status": "inactive"}), 403, "forbidden")
	})
}

func TestBannerImage(t *testing.T) {
	resetDefaults(t)
	_, token := newSuperadmin(t)
	id := promotionWithBanner(t, token)
	upload := func(token, id, filename string, data []byte) response {
		return multipartRequest(t, testRouter, imagePath(id), token, "file", filename, "application/octet-stream", data, nil)
	}

	t.Run("stores a JPEG or PNG and records its public URL on the banner", func(t *testing.T) {
		for _, sample := range []struct {
			name      string
			data      []byte
			extension string
		}{{"banner.jpg", bannerJPEG(1600, 500), "jpg"}, {"banner.png", bannerPNG(1600, 500), "png"}} {
			before := fakeStore.uploadCount()
			r := upload(token, id, sample.name, sample.data)
			expectStatus(t, r, 200)
			eq(t, fakeStore.uploadCount()-before, 1, "uploads")
			path := fakeStore.lastUpload().path
			if !regexp.MustCompile(`^promotions/` + id + `/[0-9a-f]{24}\.` + sample.extension + `$`).MatchString(path) {
				t.Fatalf("unexpected object path %q", path)
			}
			eq(t, r.str("data", "banner", "image_url"), fakeStorageURL+"/storage/v1/object/public/"+testStorageBucket+"/"+path, "public URL")
		}
	})
	t.Run("a new image replaces the old one, which is deleted from storage", func(t *testing.T) {
		old := call(t, "GET", promotionsPath+"/"+id, token, nil).str("data", "banner", "image_url")
		before := len(fakeStore.deleted())
		expectStatus(t, upload(token, id, "next.jpg", bannerJPEG(1920, 600)), 200)
		deleted := fakeStore.deleted()
		eq(t, len(deleted)-before, 1, "the old object is deleted")
		if !strings.HasSuffix(old, deleted[len(deleted)-1]) {
			t.Fatalf("deleted %q, expected the old image %q", deleted[len(deleted)-1], old)
		}
	})
	t.Run("the image reaches the storefront", func(t *testing.T) {
		url := call(t, "GET", promotionsPath+"/"+id, token, nil).str("data", "banner", "image_url")
		eq(t, call(t, "GET", storefrontPath, "", nil).str("data", "banners", 0, "image_url"), url, "storefront image")
	})
	t.Run("setting the banner again keeps the image", func(t *testing.T) {
		url := call(t, "GET", promotionsPath+"/"+id, token, nil).str("data", "banner", "image_url")
		r := call(t, "PUT", promotionsPath+"/"+id+"/banner", token, map[string]any{"title": "New headline"})
		eq(t, r.str("data", "banner", "image_url"), url, "image kept")
	})
	t.Run("only JPEG and PNG, up to 5 MB, and a real image", func(t *testing.T) {
		before := fakeStore.uploadCount()
		expectError(t, upload(token, id, "a.webp", webpBytes), 400, "invalid_request")
		expectError(t, upload(token, id, "a.jpg", []byte("<?php echo 1;")), 400, "invalid_request")
		expectError(t, upload(token, id, "empty.jpg", nil), 400, "invalid_request")
		expectError(t, upload(token, id, "broken.jpg", jpegBytes), 400, "invalid_request")
		big := append(bannerPNG(1600, 500), bytes.Repeat([]byte{1}, 5<<20)...)
		expectError(t, upload(token, id, "big.png", big), 413, "file_too_large")
		eq(t, fakeStore.uploadCount()-before, 0, "rejected files never reach the storage")
		valid := bannerPNG(1600, 500)
		exact := append(valid, bytes.Repeat([]byte{1}, (5<<20)-len(valid))...)
		expectStatus(t, upload(token, id, "exact.png", exact), 200)
	})
	t.Run("the standard size: 16:5, 1200 to 4000 px wide", func(t *testing.T) {
		before := fakeStore.uploadCount()
		for name, image := range map[string][]byte{
			"a square":              bannerPNG(1000, 1000),
			"a portrait":            bannerPNG(500, 1600),
			"16:9":                  bannerPNG(1600, 900),
			"too narrow":            bannerPNG(1000, 312),
			"too wide":              bannerPNG(4800, 1500),
			"a ratio a bit too far": bannerPNG(1600, 440),
		} {
			t.Run(name, func(t *testing.T) {
				expectError(t, upload(token, id, "x.png", image), 400, "invalid_request")
			})
		}
		eq(t, fakeStore.uploadCount()-before, 0, "wrong sizes never reach the storage")
		for name, image := range map[string][]byte{"the minimum": bannerPNG(1200, 375), "the standard": bannerJPEG(1600, 500), "twice the standard": bannerPNG(3200, 1000), "the largest": bannerJPEG(4000, 1250), "a rounding of the ratio": bannerPNG(1601, 500)} {
			t.Run("accepts "+name, func(t *testing.T) {
				expectStatus(t, upload(token, id, "ok.img", image), 200)
			})
		}
	})
	t.Run("a missing file field", func(t *testing.T) {
		expectError(t, multipartRequest(t, testRouter, imagePath(id), token, "", "", "", nil, nil), 400, "invalid_request")
	})
	t.Run("needs a banner first, and a promotion that exists", func(t *testing.T) {
		bare := createPromotion(t, token, map[string]any{"name": "No banner"}).str("data", "id")
		expectError(t, upload(token, bare, "a.jpg", bannerJPEG(1600, 500)), 409, "banner_missing")
		expectError(t, upload(token, "00000000-0000-0000-0000-000000000000", "a.jpg", bannerJPEG(1600, 500)), 404, "not_found")
	})
	t.Run("removing the image deletes it from storage", func(t *testing.T) {
		before := len(fakeStore.deleted())
		expectStatus(t, call(t, "DELETE", imagePath(id), token, nil), 204)
		eq(t, len(fakeStore.deleted())-before, 1, "storage delete")
		if call(t, "GET", promotionsPath+"/"+id, token, nil).get("data", "banner", "image_url") != nil {
			t.Fatal("no image after it is removed")
		}
		expectError(t, call(t, "DELETE", imagePath(id), token, nil), 404, "not_found")
	})
	t.Run("removing the banner deletes its image too", func(t *testing.T) {
		expectStatus(t, upload(token, id, "again.png", bannerPNG(1600, 500)), 200)
		before := len(fakeStore.deleted())
		expectStatus(t, call(t, "DELETE", promotionsPath+"/"+id+"/banner", token, nil), 204)
		eq(t, len(fakeStore.deleted())-before, 1, "storage delete")
	})
	t.Run("forbidden to the others", func(t *testing.T) {
		_, admin := newUser(t, "admin@example.com", "admin")
		expectError(t, upload(admin, id, "a.jpg", bannerJPEG(1600, 500)), 403, "forbidden")
		expectError(t, call(t, "DELETE", imagePath(id), admin, nil), 403, "forbidden")
	})
}

func bannerPNG(width, height int) []byte {
	var out bytes.Buffer
	_ = png.Encode(&out, image.NewRGBA(image.Rect(0, 0, width, height)))
	return out.Bytes()
}

func bannerJPEG(width, height int) []byte {
	var out bytes.Buffer
	_ = jpeg.Encode(&out, image.NewRGBA(image.Rect(0, 0, width, height)), nil)
	return out.Bytes()
}

func TestDeletingPromotions(t *testing.T) {
	reset(t)
	_, token := newSuperadmin(t)
	_, customer := newUser(t, "budi@example.com", "customer")
	carID := newCar(t, "avanza", 300000, 100000)
	unused := createPromotion(t, token, map[string]any{"name": "Spare"}).str("data", "id")
	withBanner := promotionWithBanner(t, token)
	newPromotion(t, promoSpec{code: "USED", name: "Used", value: 50})
	used := call(t, "GET", promotionsPath+"?q=USED", token, nil).str("data", 0, "id")
	expectStatus(t, bookWith(t, customer, carID, 10, 12, "USED", ""), 201)

	t.Run("one promotion nobody used", func(t *testing.T) {
		expectStatus(t, call(t, "DELETE", promotionsPath+"/"+unused, token, nil), 204)
		expectError(t, call(t, "GET", promotionsPath+"/"+unused, token, nil), 404, "not_found")
		expectError(t, call(t, "DELETE", promotionsPath+"/"+unused, token, nil), 404, "not_found")
	})
	t.Run("a promotion a booking used is refused", func(t *testing.T) {
		expectError(t, call(t, "DELETE", promotionsPath+"/"+used, token, nil), 409, "promotion_used")
		expectStatus(t, call(t, "GET", promotionsPath+"/"+used, token, nil), 200)
	})
	t.Run("several at once leave the used ones", func(t *testing.T) {
		other := createPromotion(t, token, map[string]any{"name": "Other"}).str("data", "id")
		missing := "00000000-0000-0000-0000-000000000000"
		r := call(t, "POST", promotionsPath+"/delete", token, map[string]any{"ids": []string{withBanner, used, other, other, missing}})
		expectStatus(t, r, 200)
		eq(t, len(r.get("data", "deleted").([]any)), 2, "deleted")
		eq(t, len(r.get("data", "skipped").([]any)), 2, "skipped")
		eq(t, r.str("data", "skipped", 0), used, "the used one is skipped")
		eq(t, scalar[int](t, "SELECT count(*) FROM promotions"), 1, "only the used promotion is left")
		eq(t, scalar[int](t, "SELECT count(*) FROM promotion_banners"), 0, "the banner goes with its promotion")
	})
	t.Run("a bad request", func(t *testing.T) {
		expectError(t, call(t, "POST", promotionsPath+"/delete", token, map[string]any{"ids": []string{}}), 400, "invalid_request")
		expectError(t, call(t, "POST", promotionsPath+"/delete", token, map[string]any{"ids": []string{"nope"}}), 400, "invalid_request")
		expectError(t, call(t, "POST", promotionsPath+"/delete", token, map[string]any{}), 400, "invalid_request")
	})
	t.Run("forbidden to the others", func(t *testing.T) {
		_, admin := newUser(t, "admin@example.com", "admin")
		expectError(t, call(t, "DELETE", promotionsPath+"/"+used, admin, nil), 403, "forbidden")
		expectError(t, call(t, "POST", promotionsPath+"/delete", admin, map[string]any{"ids": []string{used}}), 403, "forbidden")
	})
}
