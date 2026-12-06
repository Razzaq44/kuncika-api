package app_test

import "testing"

func putRates(t *testing.T, token string, rates []map[string]any) response {
	t.Helper()
	return call(t, "PUT", "/commission/rates", token, map[string]any{"rates": rates})
}

func rateOf(r response, paymentType string) int {
	for index := 0; index < r.length("data"); index++ {
		if r.str("data", index, "payment_type") == paymentType {
			return index
		}
	}
	return -1
}

func TestCommissionRatesStartWithNoMdr(t *testing.T) {
	reset(t)
	_, superadmin := newSuperadmin(t)
	r := call(t, "GET", "/commission/rates", superadmin, nil)
	expectStatus(t, r, 200)
	if r.length("data") < 5 {
		t.Fatalf("every payment method is listed, got %d", r.length("data"))
	}
	index := rateOf(r, "qris")
	if index < 0 {
		t.Fatal("QRIS is listed")
	}
	eq(t, r.str("data", index, "label"), "QRIS", "label")
	eq(t, r.num("data", index, "mdr_bps"), 0, "no MDR yet")
	if r.get("data", index, "commission_bps") != nil {
		t.Fatal("commission follows the setting until a rate is set")
	}
}

func TestCommissionRatesAreForTheSuperadminOnly(t *testing.T) {
	reset(t)
	_, admin := newUser(t, "rates-admin@example.com", "admin")
	expectStatus(t, call(t, "GET", "/commission/rates", admin, nil), 403)
	expectStatus(t, putRates(t, admin, nil), 403)
}

func TestCommissionRatesAreValidated(t *testing.T) {
	reset(t)
	_, superadmin := newSuperadmin(t)
	expectStatus(t, putRates(t, superadmin, []map[string]any{{"payment_type": "cash", "mdr_bps": 10}}), 400)
	expectStatus(t, putRates(t, superadmin, []map[string]any{{"payment_type": "qris", "mdr_bps": 10001}}), 400)
	expectStatus(t, putRates(t, superadmin, []map[string]any{{"payment_type": "qris", "mdr_bps": 10, "commission_bps": -1}}), 400)
	expectStatus(t, putRates(t, superadmin, []map[string]any{{"payment_type": "qris", "mdr_bps": 10}, {"payment_type": "qris", "mdr_bps": 20}}), 400)
	r := call(t, "GET", "/commission/rates", superadmin, nil)
	eq(t, r.num("data", rateOf(r, "qris"), "mdr_bps"), 0, "a refused change stores nothing")
}

func TestCommissionRatesAreStoredAndReplaced(t *testing.T) {
	reset(t)
	_, superadmin := newSuperadmin(t)
	r := putRates(t, superadmin, []map[string]any{
		{"payment_type": "qris", "mdr_bps": 70, "commission_bps": 800},
		{"payment_type": "credit_card", "mdr_bps": 290},
	})
	expectStatus(t, r, 200)
	eq(t, r.num("data", rateOf(r, "qris"), "mdr_bps"), 70, "qris mdr")
	eq(t, r.num("data", rateOf(r, "qris"), "commission_bps"), 800, "qris commission")
	eq(t, r.num("data", rateOf(r, "credit_card"), "mdr_bps"), 290, "card mdr")
	if r.get("data", rateOf(r, "credit_card"), "commission_bps") != nil {
		t.Fatal("a card without its own commission follows the setting")
	}

	again := putRates(t, superadmin, []map[string]any{{"payment_type": "gopay", "mdr_bps": 150}})
	expectStatus(t, again, 200)
	eq(t, again.num("data", rateOf(again, "gopay"), "mdr_bps"), 150, "gopay mdr")
	eq(t, again.num("data", rateOf(again, "qris"), "mdr_bps"), 0, "a method that is not sent goes back to nothing")
}

func TestCommissionIsCalculatedAfterTheMdrOfTheMethod(t *testing.T) {
	reset(t)
	_, superadmin := newSuperadmin(t)
	setCommission(t, superadmin, 500, 0)
	expectStatus(t, putRates(t, superadmin, []map[string]any{{"payment_type": "bank_transfer", "mdr_bps": 200, "commission_bps": 1000}}), 200)
	p := newPayable(t, 5)
	expectStatus(t, p.notify(t, "settlement", "accept"), 200)

	entries := commissionEntries(t, superadmin)
	eq(t, entries.length("data"), 1, "one entry")
	mdr := p.gross * 200 / 10000
	commission := (p.gross - mdr) * 1000 / 10000
	eq(t, entries.num("data", 0, "base_amount"), p.gross, "base is the amount paid")
	eq(t, entries.num("data", 0, "mdr_amount"), mdr, "MDR")
	eq(t, entries.num("data", 0, "commission_amount"), commission, "commission is taken after the MDR")
	eq(t, entries.num("data", 0, "operator_amount"), p.gross-mdr-commission, "the partner bears the MDR")
	eq(t, entries.num("data", 0, "rate_bps"), 1000, "the method's rate is recorded, not the setting")

	summary := commissionSummary(t, superadmin)
	eq(t, summary.num("data", "mdr_amount"), mdr, "summary MDR")
	eq(t, summary.num("data", "operator_amount"), p.gross-mdr-commission, "summary operator amount")
}

func TestAMethodWithoutARateFollowsTheSetting(t *testing.T) {
	reset(t)
	_, superadmin := newSuperadmin(t)
	setCommission(t, superadmin, 500, 0)
	expectStatus(t, putRates(t, superadmin, []map[string]any{{"payment_type": "qris", "mdr_bps": 70}}), 200)
	p := newPayable(t, 5)
	expectStatus(t, p.notify(t, "settlement", "accept"), 200)

	entries := commissionEntries(t, superadmin)
	eq(t, entries.num("data", 0, "mdr_amount"), 0, "no MDR for a method without a rate")
	eq(t, entries.num("data", 0, "commission_amount"), p.gross*500/10000, "the setting applies")
	eq(t, entries.num("data", 0, "rate_bps"), 500, "setting rate")
}

func TestAStatementCarriesTheMdrAndWhatThePartnerKeeps(t *testing.T) {
	reset(t)
	_, superadmin := newSuperadmin(t)
	setCommission(t, superadmin, 0, 0)
	expectStatus(t, putRates(t, superadmin, []map[string]any{{"payment_type": "bank_transfer", "mdr_bps": 200, "commission_bps": 1000}}), 200)
	p := newPayable(t, 5)
	expectStatus(t, p.notify(t, "settlement", "accept"), 200)
	backdate(t, p.bookingID, 3)
	mdr := p.gross * 200 / 10000
	commission := (p.gross - mdr) * 1000 / 10000

	preview := call(t, "GET", "/commission/statements/preview?period_end="+day(0), superadmin, nil)
	expectStatus(t, preview, 200)
	eq(t, preview.num("data", "mdr_amount"), mdr, "preview MDR")
	eq(t, preview.num("data", "operator_amount"), p.gross-mdr-commission, "preview operator amount")

	issued := issueStatement(t, superadmin, day(0))
	expectStatus(t, issued, 201)
	eq(t, issued.num("data", "mdr_amount"), mdr, "statement MDR")
	eq(t, issued.num("data", "commission_amount"), commission, "statement commission")
	eq(t, issued.num("data", "operator_amount"), p.gross-mdr-commission, "statement operator amount")
	lines := call(t, "GET", statementPath(issued, "/entries"), superadmin, nil)
	expectStatus(t, lines, 200)
	eq(t, lines.num("data", 0, "mdr_amount"), mdr, "the line carries the MDR")
}
