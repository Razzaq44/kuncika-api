package app_test

import (
	"testing"
	"time"
)

func TestVouchersAndPromotionsHaveTheirOwnPermissions(t *testing.T) {
	resetDefaults(t)
	_, owner := newSuperadmin(t)
	restoreRoles(t, owner)
	_, voucherStaff := newUser(t, "vouchers@example.com", "admin")
	_, promotionStaff := newUser(t, "promotions@example.com", "management")
	expectStatus(t, call(t, "PUT", permissionsPath+"/admin", owner, map[string]any{"permissions": []string{"voucher.manage"}}), 200)
	expectStatus(t, call(t, "PUT", permissionsPath+"/management", owner, map[string]any{"permissions": []string{"promotion.manage"}}), 200)

	voucher := createPromotion(t, owner, map[string]any{"name": "Welcome", "code": "WELCOME10"})
	expectStatus(t, voucher, 201)
	promotion := createPromotion(t, owner, map[string]any{"name": "Weekend"})
	expectStatus(t, promotion, 201)
	voucherPath := promotionsPath + "/" + voucher.str("data", "id")
	promotionPath := promotionsPath + "/" + promotion.str("data", "id")

	t.Run("a voucher manager sees and changes vouchers only", func(t *testing.T) {
		list := call(t, "GET", promotionsPath, voucherStaff, nil)
		expectStatus(t, list, 200)
		eq(t, list.num("meta", "total"), 1, "only the voucher")
		expectStatus(t, call(t, "GET", promotionsPath+"?kind=voucher", voucherStaff, nil), 200)
		expectError(t, call(t, "GET", promotionsPath+"?kind=promotion", voucherStaff, nil), 403, "forbidden")
		expectStatus(t, call(t, "GET", voucherPath, voucherStaff, nil), 200)
		expectError(t, call(t, "GET", promotionPath, voucherStaff, nil), 403, "forbidden")
		expectError(t, call(t, "PATCH", promotionPath, voucherStaff, map[string]any{"status": "inactive"}), 403, "forbidden")
		expectError(t, call(t, "PUT", promotionPath+"/banner", voucherStaff, map[string]any{"title": "x"}), 403, "forbidden")
		expectError(t, call(t, "DELETE", promotionPath, voucherStaff, nil), 403, "forbidden")
	})
	t.Run("creating is a voucher when it has a code", func(t *testing.T) {
		expectStatus(t, createPromotion(t, voucherStaff, map[string]any{"name": "Second", "code": "SECOND1"}), 201)
		expectError(t, createPromotion(t, voucherStaff, map[string]any{"name": "No code"}), 403, "forbidden")
		expectError(t, createPromotion(t, promotionStaff, map[string]any{"name": "With code", "code": "NOPE123"}), 403, "forbidden")
		expectStatus(t, createPromotion(t, promotionStaff, map[string]any{"name": "Plain"}), 201)
	})
	t.Run("a promotion manager sees promotions only", func(t *testing.T) {
		list := call(t, "GET", promotionsPath, promotionStaff, nil)
		eq(t, list.num("meta", "total"), 2, "the two promotions")
		expectError(t, call(t, "GET", voucherPath, promotionStaff, nil), 403, "forbidden")
		expectError(t, call(t, "GET", promotionsPath+"?kind=voucher", promotionStaff, nil), 403, "forbidden")
	})
	t.Run("the owner holds both and can filter", func(t *testing.T) {
		eq(t, call(t, "GET", promotionsPath+"?kind=voucher", owner, nil).num("meta", "total"), 2, "vouchers")
		eq(t, call(t, "GET", promotionsPath+"?kind=promotion", owner, nil).num("meta", "total"), 2, "promotions")
		eq(t, call(t, "GET", promotionsPath, owner, nil).num("meta", "total"), 4, "everything without a filter")
		expectError(t, call(t, "GET", promotionsPath+"?kind=other", owner, nil), 400, "invalid_request")
	})
	t.Run("a batch delete leaves what the caller may not manage", func(t *testing.T) {
		r := call(t, "POST", promotionsPath+"/delete", voucherStaff, map[string]any{"ids": []string{voucher.str("data", "id"), promotion.str("data", "id")}})
		expectStatus(t, r, 200)
		eq(t, r.length("data", "deleted"), 1, "the voucher")
		eq(t, r.length("data", "skipped"), 1, "the promotion stays")
		eq(t, scalar[int](t, "SELECT count(*) FROM promotions WHERE public_id = $1", promotion.str("data", "id")), 1, "kept")
	})
}

func TestAPromotionCannotBecomeAVoucherOrBack(t *testing.T) {
	resetDefaults(t)
	_, token := newSuperadmin(t)
	promotion := createPromotion(t, token, map[string]any{"name": "Plain"}).str("data", "id")
	voucher := createPromotion(t, token, map[string]any{"name": "Coded", "code": "CODED10"}).str("data", "id")
	expectError(t, call(t, "PUT", promotionsPath+"/"+promotion, token, promotionBody(map[string]any{"code": "NEWCODE"})), 400, "invalid_request")
	expectError(t, call(t, "PUT", promotionsPath+"/"+voucher, token, promotionBody(nil)), 400, "invalid_request")
	expectStatus(t, call(t, "PUT", promotionsPath+"/"+voucher, token, promotionBody(map[string]any{"code": "CODED10", "name": "Renamed"})), 200)
}

func TestAFlashSaleNeedsAnEndTimeAndAQuota(t *testing.T) {
	resetDefaults(t)
	_, token := newSuperadmin(t)
	end := time.Now().Add(6 * time.Hour).Format(time.RFC3339)

	t.Run("without an end time or a quota", func(t *testing.T) {
		expectError(t, createPromotion(t, token, map[string]any{"name": "Flash", "flash_sale": true, "max_redemptions": 20}), 400, "invalid_request")
		expectError(t, createPromotion(t, token, map[string]any{"name": "Flash", "flash_sale": true, "ends_at": end}), 400, "invalid_request")
	})
	t.Run("a voucher cannot be a flash sale", func(t *testing.T) {
		expectError(t, createPromotion(t, token, map[string]any{"name": "Flash", "code": "FLASH10", "flash_sale": true, "ends_at": end, "max_redemptions": 20}), 400, "invalid_request")
	})
	t.Run("with both it is one, and a regular promotion is not", func(t *testing.T) {
		flash := createPromotion(t, token, map[string]any{"name": "Flash", "flash_sale": true, "ends_at": end, "max_redemptions": 20})
		expectStatus(t, flash, 201)
		eq(t, flash.get("data", "flash_sale"), true, "flash sale")
		eq(t, flash.num("data", "max_redemptions"), 20, "quota")
		regular := createPromotion(t, token, map[string]any{"name": "Regular"})
		eq(t, regular.get("data", "flash_sale"), false, "not a flash sale by default")
		id := flash.str("data", "id")
		off := call(t, "PUT", promotionsPath+"/"+id, token, promotionBody(map[string]any{"name": "Flash", "ends_at": end}))
		expectStatus(t, off, 200)
		eq(t, off.get("data", "flash_sale"), false, "a replace without the flag switches it off")
	})
}
