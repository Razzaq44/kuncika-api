package app_test

import (
	"fmt"
	"regexp"
	"testing"
)

var uuidPattern = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

func commissionRange() string {
	return "from=" + day(-2) + "&to=" + day(2)
}

func commissionEntries(t *testing.T, token string) response {
	t.Helper()
	r := call(t, "GET", "/commission/entries?"+commissionRange(), token, nil)
	expectStatus(t, r, 200)
	return r
}

func commissionSummary(t *testing.T, token string) response {
	t.Helper()
	r := call(t, "GET", "/commission/summary?"+commissionRange(), token, nil)
	expectStatus(t, r, 200)
	return r
}

func setCommission(t *testing.T, token string, rateBps, flatFee int) {
	t.Helper()
	expectStatus(t, setSetting(t, token, map[string]any{"commission.rate_bps": rateBps, "commission.flat_fee": flatFee}), 200)
}

func payableAt(t *testing.T, rate int64, startOffset int) payable {
	t.Helper()
	n := payableSequence.Add(1)
	userID, token := newUser(t, fmt.Sprintf("commission%d@example.com", n), "customer")
	carID := newCar(t, fmt.Sprintf("commission-car-%d", n), rate, 0)
	created := book(t, token, carID, "self_drive", startOffset, startOffset+3)
	expectStatus(t, created, 201)
	bookingID := created.dbID("bookings")
	paid := call(t, "POST", payPath(bookingID), token, nil)
	expectStatus(t, paid, 200)
	return payable{
		token: token, userID: userID, carID: carID, bookingID: bookingID,
		code: created.str("data", "code"), orderID: paid.str("data", "order_id"),
		gross: created.num("data", "total_amount"),
	}
}

func TestCommissionIsOffByDefault(t *testing.T) {
	resetDefaults(t)
	_, superadmin := newSuperadmin(t)
	p := newPayable(t, 7)
	expectStatus(t, p.notify(t, "settlement", "accept"), 200)
	expectStatus(t, call(t, "POST", cancelPath(p.bookingID), p.token, nil), 200)

	eq(t, scalar[int](t, "SELECT count(*) FROM commission_entries"), 0, "ledger entries")
	summary := commissionSummary(t, superadmin)
	for _, field := range []string{"base_amount", "commission_amount", "operator_amount", "accrued_commission", "reversed_commission", "entries"} {
		eq(t, summary.num("data", field), 0, field)
	}
	eq(t, commissionEntries(t, superadmin).length("data"), 0, "entries listed")
}

func TestCommissionAccrualOnPayment(t *testing.T) {
	cases := []struct {
		name    string
		rateBps int
		flatFee int
		want    int64
	}{
		{"percentage only", 1000, 0, 105000},
		{"percentage and flat fee", 500, 25000, 77500},
		{"flat fee only", 0, 30000, 30000},
		{"the flat fee alone cannot exceed the payment", 0, 2000000, 1050000},
		{"a full percentage takes the whole payment", 10000, 0, 1050000},
		{"percentage plus flat fee is capped at the payment", 9000, 500000, 1050000},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			reset(t)
			_, superadmin := newSuperadmin(t)
			setCommission(t, superadmin, tc.rateBps, tc.flatFee)
			p := newPayable(t, 5)
			expectStatus(t, p.notify(t, "settlement", "accept"), 200)

			entries := commissionEntries(t, superadmin)
			eq(t, entries.length("data"), 1, "one entry")
			eq(t, entries.str("data", 0, "kind"), "accrual", "kind")
			eq(t, entries.num("data", 0, "base_amount"), p.gross, "base is the amount paid")
			eq(t, entries.num("data", 0, "commission_amount"), tc.want, "commission")
			eq(t, entries.num("data", 0, "operator_amount"), p.gross-tc.want, "operator amount")
			eq(t, entries.num("data", 0, "rate_bps"), int64(tc.rateBps), "rate is recorded")
			eq(t, entries.num("data", 0, "flat_fee"), int64(tc.flatFee), "flat fee is recorded")
			eq(t, entries.str("data", 0, "booking_code"), p.code, "booking code")
			if !uuidPattern.MatchString(entries.str("data", 0, "id")) || !uuidPattern.MatchString(entries.str("data", 0, "booking_id")) {
				t.Fatalf("ids must be uuids: %v", entries.get("data", 0))
			}
			if entries.str("data", 0, "booking_id") != publicOf("bookings", p.bookingID) {
				t.Fatal("booking_id must be the booking's public id")
			}

			summary := commissionSummary(t, superadmin)
			eq(t, summary.num("data", "base_amount"), p.gross, "summary base")
			eq(t, summary.num("data", "commission_amount"), tc.want, "summary commission")
			eq(t, summary.num("data", "operator_amount"), p.gross-tc.want, "summary operator amount")
			eq(t, summary.num("data", "accrued_commission"), tc.want, "accrued")
			eq(t, summary.num("data", "reversed_commission"), 0, "reversed")
			eq(t, summary.num("data", "entries"), 1, "entries")
		})
	}

	t.Run("the percentage is rounded down", func(t *testing.T) {
		reset(t)
		_, superadmin := newSuperadmin(t)
		setCommission(t, superadmin, 1000, 0)
		p := payableAt(t, 123457, 5)
		eq(t, p.gross, 370371, "gross")
		expectStatus(t, p.notify(t, "settlement", "accept"), 200)
		eq(t, commissionEntries(t, superadmin).num("data", 0, "commission_amount"), 37037, "commission")
	})
}

func TestCommissionBaseIncludesTheDriverFee(t *testing.T) {
	reset(t)
	_, superadmin := newSuperadmin(t)
	setCommission(t, superadmin, 1000, 0)
	newDriver(t, "Andi")
	_, token := newUser(t, "budi@example.com", "customer")
	carID := newCar(t, "avanza", 350000, 150000)
	created := book(t, token, carID, "with_driver", 10, 12)
	expectStatus(t, created, 201)
	eq(t, created.num("data", "total_amount"), 1000000, "total with the driver")
	paid := call(t, "POST", payPath(created.dbID("bookings")), token, nil)
	expectStatus(t, paid, 200)
	expectStatus(t, notify(t, notificationFor(paid.str("data", "order_id"), "200", "1000000.00", "settlement", "accept", "bank_transfer")), 200)

	entries := commissionEntries(t, superadmin)
	eq(t, entries.num("data", 0, "base_amount"), 1000000, "the base is rental plus driver fee")
	eq(t, entries.num("data", 0, "commission_amount"), 100000, "commission")
}

func TestCommissionIsRecordedOncePerPayment(t *testing.T) {
	reset(t)
	_, superadmin := newSuperadmin(t)
	setCommission(t, superadmin, 1000, 0)
	p := newPayable(t, 5)

	for i := 0; i < 3; i++ {
		expectStatus(t, p.notify(t, "settlement", "accept"), 200)
	}
	expectStatus(t, p.notify(t, "capture", "accept"), 200)
	eq(t, scalar[int](t, "SELECT count(*) FROM commission_entries"), 1, "replayed webhooks add nothing")

	t.Run("a second payment of the same booking is its own accrual", func(t *testing.T) {
		mustExec(t, "INSERT INTO payments (booking_id, order_id, gross_amount) VALUES ($1, 'DOUBLE-COMMISSION', $2)", p.bookingID, p.gross)
		expectStatus(t, notify(t, notificationFor("DOUBLE-COMMISSION", "200", fmt.Sprintf("%d.00", p.gross), "settlement", "accept", "gopay")), 200)
		eq(t, scalar[int](t, "SELECT count(*) FROM commission_entries"), 2, "two payments, two accruals")
	})
}

func TestCommissionIsNotRecordedWithoutAPaidPayment(t *testing.T) {
	reset(t)
	_, superadmin := newSuperadmin(t)
	setCommission(t, superadmin, 1000, 0)

	t.Run("pending, failed and challenged", func(t *testing.T) {
		p := newPayable(t, 5)
		expectStatus(t, p.notify(t, "pending", ""), 200)
		expectStatus(t, p.notify(t, "capture", "challenge"), 200)
		expectStatus(t, p.notify(t, "deny", ""), 200)
	})
	t.Run("a rejected signature", func(t *testing.T) {
		p := newPayable(t, 10)
		payload := notificationFor(p.orderID, "200", fmt.Sprintf("%d.00", p.gross), "settlement", "accept", "gopay")
		payload["signature_key"] = "abc"
		expectError(t, notify(t, payload), 403, "forbidden")
	})
	t.Run("a mismatched amount", func(t *testing.T) {
		p := newPayable(t, 15)
		expectStatus(t, notify(t, notificationFor(p.orderID, "200", "1.00", "settlement", "accept", "gopay")), 200)
	})
	eq(t, scalar[int](t, "SELECT count(*) FROM commission_entries"), 0, "ledger entries")
}

func TestCommissionUsesTheSettingsInForceWhenPaid(t *testing.T) {
	resetDefaults(t)
	_, superadmin := newSuperadmin(t)
	setCommission(t, superadmin, 1000, 0)
	first := newPayable(t, 5)
	second := newPayable(t, 20)
	expectStatus(t, first.notify(t, "settlement", "accept"), 200)

	setCommission(t, superadmin, 2000, 5000)
	expectStatus(t, second.notify(t, "settlement", "accept"), 200)

	eq(t, scalar[int64](t, "SELECT commission_amount FROM commission_entries WHERE booking_id = $1", first.bookingID), 105000, "the first keeps its rate")
	eq(t, scalar[int64](t, "SELECT commission_amount FROM commission_entries WHERE booking_id = $1", second.bookingID), 215000, "the second uses the new rate")
	eq(t, scalar[int](t, "SELECT rate_bps FROM commission_entries WHERE booking_id = $1", first.bookingID), 1000, "recorded rate")

	t.Run("a refund reverses what was accrued, not the current rate", func(t *testing.T) {
		expectStatus(t, call(t, "POST", cancelPath(first.bookingID), first.token, nil), 200)
		eq(t, scalar[int64](t, "SELECT commission_amount FROM commission_entries WHERE booking_id = $1 AND kind = 'reversal'", first.bookingID), -105000, "reversal")
	})
}

func TestCommissionReversalFollowsTheRefund(t *testing.T) {
	resetDefaults(t)
	_, superadmin := newSuperadmin(t)
	_, admin := newUser(t, "admin@example.com", "admin")
	setCommission(t, superadmin, 1000, 0)

	reversal := func(p payable) (base, commission int64) {
		base = scalar[int64](t, "SELECT base_amount FROM commission_entries WHERE booking_id = $1 AND kind = 'reversal'", p.bookingID)
		commission = scalar[int64](t, "SELECT commission_amount FROM commission_entries WHERE booking_id = $1 AND kind = 'reversal'", p.bookingID)
		return
	}

	t.Run("a full refund reverses the whole commission", func(t *testing.T) {
		p := newPayable(t, 7)
		expectStatus(t, p.notify(t, "settlement", "accept"), 200)
		expectStatus(t, call(t, "POST", cancelPath(p.bookingID), p.token, nil), 200)
		base, commission := reversal(p)
		eq(t, base, -p.gross, "reversed base")
		eq(t, commission, -105000, "reversed commission")
	})
	t.Run("a partial refund reverses the same share of the commission", func(t *testing.T) {
		p := newPayable(t, 2)
		expectStatus(t, p.notify(t, "settlement", "accept"), 200)
		expectStatus(t, call(t, "POST", cancelPath(p.bookingID), p.token, nil), 200)
		base, commission := reversal(p)
		eq(t, base, -525000, "reversed base is the refund")
		eq(t, commission, -52500, "reversed commission")
	})
	t.Run("an admin cancellation with its own refund", func(t *testing.T) {
		p := newPayable(t, 20)
		expectStatus(t, p.notify(t, "settlement", "accept"), 200)
		expectStatus(t, call(t, "POST", adminBookingPath(p.bookingID, "cancel"), admin, map[string]any{"refund_amount": 300000}), 200)
		base, commission := reversal(p)
		eq(t, base, -300000, "reversed base")
		eq(t, commission, -30000, "reversed commission")
	})
	t.Run("an admin cancellation without a refund keeps the commission", func(t *testing.T) {
		p := newPayable(t, 25)
		expectStatus(t, p.notify(t, "settlement", "accept"), 200)
		expectStatus(t, call(t, "POST", adminBookingPath(p.bookingID, "cancel"), admin, map[string]any{"refund_amount": 0}), 200)
		eq(t, scalar[int](t, "SELECT count(*) FROM commission_entries WHERE booking_id = $1 AND kind = 'reversal'", p.bookingID), 0, "no reversal")
	})
	t.Run("a cancellation with a 0% refund keeps the commission and records no reversal", func(t *testing.T) {
		expectStatus(t, setSetting(t, superadmin, map[string]any{"refund.partial_percent": 0}), 200)
		p := newPayable(t, 2)
		expectStatus(t, p.notify(t, "settlement", "accept"), 200)
		r := call(t, "POST", cancelPath(p.bookingID), p.token, nil)
		expectStatus(t, r, 200)
		eq(t, r.num("data", "refund_amount"), 0, "refund")
		eq(t, scalar[int](t, "SELECT count(*) FROM commission_entries WHERE booking_id = $1 AND kind = 'reversal'", p.bookingID), 0, "no reversal")
		eq(t, scalar[int](t, "SELECT count(*) FROM commission_entries WHERE booking_id = $1 AND kind = 'accrual'", p.bookingID), 1, "the accrual stays")
		expectStatus(t, setSetting(t, superadmin, map[string]any{"refund.partial_percent": 50}), 200)
	})
	t.Run("the reversal is rounded down", func(t *testing.T) {
		p := payableAt(t, 123457, 30)
		expectStatus(t, p.notify(t, "settlement", "accept"), 200)
		expectStatus(t, call(t, "POST", adminBookingPath(p.bookingID, "cancel"), admin, map[string]any{"refund_amount": 100000}), 200)
		_, commission := reversal(p)
		eq(t, commission, -9999, "37037 * 100000 / 370371 rounded down")
	})
	t.Run("a manual refund of a late payment reverses the commission", func(t *testing.T) {
		p := newPayable(t, 40)
		expectStatus(t, call(t, "POST", cancelPath(p.bookingID), p.token, nil), 200)
		expectStatus(t, p.notify(t, "settlement", "accept"), 200)
		eq(t, scalar[int](t, "SELECT count(*) FROM commission_entries WHERE booking_id = $1", p.bookingID), 1, "the money received accrues")

		expectStatus(t, call(t, "POST", adminBookingPath(p.bookingID, "refund"), admin, map[string]any{"refund_amount": p.gross}), 200)
		base, commission := reversal(p)
		eq(t, base, -p.gross, "reversed base")
		eq(t, commission, -105000, "reversed commission")
	})

	t.Run("the totals net out", func(t *testing.T) {
		summary := commissionSummary(t, superadmin)
		eq(t, summary.num("data", "commission_amount"), summary.num("data", "accrued_commission")-summary.num("data", "reversed_commission"), "net = accrued - reversed")
		eq(t, summary.num("data", "operator_amount"), summary.num("data", "base_amount")-summary.num("data", "commission_amount"), "operator = base - commission")
		eq(t, summary.num("data", "entries"), int64(scalar[int](t, "SELECT count(*) FROM commission_entries")), "entries")
	})
}

func TestCommissionSummaryNetsAFullRefundToZero(t *testing.T) {
	resetDefaults(t)
	_, superadmin := newSuperadmin(t)
	setCommission(t, superadmin, 1000, 0)
	p := newPayable(t, 7)
	expectStatus(t, p.notify(t, "settlement", "accept"), 200)
	expectStatus(t, call(t, "POST", cancelPath(p.bookingID), p.token, nil), 200)

	summary := commissionSummary(t, superadmin)
	eq(t, summary.num("data", "base_amount"), 0, "base")
	eq(t, summary.num("data", "commission_amount"), 0, "commission")
	eq(t, summary.num("data", "operator_amount"), 0, "operator amount")
	eq(t, summary.num("data", "accrued_commission"), 105000, "accrued")
	eq(t, summary.num("data", "reversed_commission"), 105000, "reversed")
	eq(t, summary.num("data", "entries"), 2, "entries")

	entries := commissionEntries(t, superadmin)
	eq(t, entries.str("data", 0, "kind"), "accrual", "the accrual comes first")
	eq(t, entries.str("data", 1, "kind"), "reversal", "then the reversal")
	eq(t, entries.num("data", 1, "base_amount"), -p.gross, "reversals are negative")
}

func TestCommissionReportsAreSuperadminOnly(t *testing.T) {
	reset(t)
	_, customer := newUser(t, "budi@example.com", "customer")
	_, admin := newUser(t, "admin@example.com", "admin")
	_, management := newUser(t, "management@example.com", "management")
	_, superadmin := newSuperadmin(t)

	for _, path := range []string{"/commission/summary?" + commissionRange(), "/commission/entries?" + commissionRange()} {
		for name, token := range map[string]string{"customer": customer, "admin": admin, "management": management} {
			t.Run(path+" "+name, func(t *testing.T) {
				expectError(t, call(t, "GET", path, token, nil), 403, "forbidden")
			})
		}
		t.Run(path+" without a token", func(t *testing.T) {
			expectError(t, call(t, "GET", path, "", nil), 401, "unauthorized")
		})
		t.Run(path+" superadmin", func(t *testing.T) {
			expectStatus(t, call(t, "GET", path, superadmin, nil), 200)
		})
	}
}

func TestCommissionReportValidation(t *testing.T) {
	reset(t)
	_, superadmin := newSuperadmin(t)

	for _, path := range []string{"/commission/summary", "/commission/entries"} {
		bad := map[string]string{
			"missing from":        "?to=" + day(1),
			"missing to":          "?from=" + day(0),
			"malformed from":      "?from=yesterday&to=" + day(1),
			"malformed to":        "?from=" + day(0) + "&to=2026-13-40",
			"to equals from":      "?from=" + day(0) + "&to=" + day(0),
			"to before from":      "?from=" + day(1) + "&to=" + day(0),
			"range above 366 day": "?from=2026-01-01&to=2027-01-04",
		}
		for name, query := range bad {
			t.Run(path+" "+name, func(t *testing.T) {
				expectError(t, call(t, "GET", path+query, superadmin, nil), 400, "invalid_request")
			})
		}
		t.Run(path+" a range of exactly 366 days is allowed", func(t *testing.T) {
			expectStatus(t, call(t, "GET", path+"?from=2026-01-01&to=2027-01-02", superadmin, nil), 200)
		})
	}
	for name, query := range map[string]string{
		"page zero":         "&page=0",
		"per_page zero":     "&per_page=0",
		"per_page too high": "&per_page=201",
		"page not a number": "&page=x",
	} {
		t.Run("entries "+name, func(t *testing.T) {
			expectError(t, call(t, "GET", "/commission/entries?"+commissionRange()+query, superadmin, nil), 400, "invalid_request")
		})
	}
}

func TestCommissionEntriesPaginationAndPeriod(t *testing.T) {
	reset(t)
	_, superadmin := newSuperadmin(t)
	setCommission(t, superadmin, 1000, 0)
	var codes []string
	for i := 0; i < 3; i++ {
		p := newPayable(t, 5+i*10)
		expectStatus(t, p.notify(t, "settlement", "accept"), 200)
		codes = append(codes, p.code)
	}

	first := call(t, "GET", "/commission/entries?"+commissionRange()+"&per_page=2", superadmin, nil)
	expectStatus(t, first, 200)
	eq(t, first.length("data"), 2, "first page")
	eq(t, first.num("meta", "total"), 3, "total")
	eq(t, first.num("meta", "per_page"), 2, "per_page")
	eq(t, first.str("data", 0, "booking_code"), codes[0], "oldest first")
	eq(t, first.str("data", 1, "booking_code"), codes[1], "oldest first")

	second := call(t, "GET", "/commission/entries?"+commissionRange()+"&per_page=2&page=2", superadmin, nil)
	eq(t, second.length("data"), 1, "second page")
	eq(t, second.str("data", 0, "booking_code"), codes[2], "last entry")

	beyond := call(t, "GET", "/commission/entries?"+commissionRange()+"&per_page=2&page=9", superadmin, nil)
	eq(t, beyond.length("data"), 0, "a page past the end is empty")
	eq(t, beyond.num("meta", "total"), 3, "but the total is still right")

	t.Run("entries outside the period are not counted", func(t *testing.T) {
		past := "?from=" + day(-10) + "&to=" + day(-3)
		eq(t, call(t, "GET", "/commission/entries"+past, superadmin, nil).length("data"), 0, "entries in the past")
		eq(t, call(t, "GET", "/commission/summary"+past, superadmin, nil).num("data", "entries"), 0, "summary in the past")
	})
	t.Run("the period is half open and uses the WIB date", func(t *testing.T) {
		today := "?from=" + day(0) + "&to=" + day(1)
		eq(t, call(t, "GET", "/commission/entries"+today, superadmin, nil).length("data"), 3, "today")
		tomorrow := "?from=" + day(1) + "&to=" + day(2)
		eq(t, call(t, "GET", "/commission/entries"+tomorrow, superadmin, nil).length("data"), 0, "tomorrow")
		yesterday := "?from=" + day(-1) + "&to=" + day(0)
		eq(t, call(t, "GET", "/commission/entries"+yesterday, superadmin, nil).length("data"), 0, "the end date is exclusive")
	})
	t.Run("an entry moved to another day is counted on that day", func(t *testing.T) {
		mustExec(t, "UPDATE commission_entries SET created_at = created_at - interval '5 days' WHERE booking_id = (SELECT id FROM bookings WHERE code = $1)", codes[0])
		past := "?from=" + day(-6) + "&to=" + day(-4)
		eq(t, call(t, "GET", "/commission/entries"+past, superadmin, nil).length("data"), 1, "moved entry")
		eq(t, call(t, "GET", "/commission/summary"+past, superadmin, nil).num("data", "commission_amount"), 105000, "moved commission")
	})
}

func TestCommissionPeriodUsesTheWIBDate(t *testing.T) {
	reset(t)
	_, superadmin := newSuperadmin(t)
	setCommission(t, superadmin, 1000, 0)
	p := newPayable(t, 5)
	expectStatus(t, p.notify(t, "settlement", "accept"), 200)

	count := func(from, to string) int {
		return call(t, "GET", "/commission/entries?from="+from+"&to="+to, superadmin, nil).length("data")
	}
	cases := []struct {
		recordedAt       string
		inDay, otherDays [2]string
	}{
		{"2026-06-15 00:30:00+07", [2]string{"2026-06-15", "2026-06-16"}, [2]string{"2026-06-14", "2026-06-15"}},
		{"2026-06-15 23:30:00+07", [2]string{"2026-06-15", "2026-06-16"}, [2]string{"2026-06-16", "2026-06-17"}},
	}
	for _, tc := range cases {
		t.Run(tc.recordedAt, func(t *testing.T) {
			mustExec(t, "UPDATE commission_entries SET created_at = $1::timestamptz", tc.recordedAt)
			eq(t, count(tc.inDay[0], tc.inDay[1]), 1, "counted on its WIB date")
			eq(t, count(tc.otherDays[0], tc.otherDays[1]), 0, "not counted on the neighbouring date")
			eq(t, call(t, "GET", "/commission/summary?from="+tc.inDay[0]+"&to="+tc.inDay[1], superadmin, nil).num("data", "entries"), 1, "summary agrees")
		})
	}
}

func TestCommissionLedgerConstraints(t *testing.T) {
	reset(t)
	_, superadmin := newSuperadmin(t)
	setCommission(t, superadmin, 1000, 0)
	p := newPayable(t, 5)
	expectStatus(t, p.notify(t, "settlement", "accept"), 200)
	paymentID := scalar[int64](t, "SELECT id FROM payments WHERE order_id = $1", p.orderID)

	insert := func(kind string, base, commission int64) error {
		_, err := testPool.Exec(t.Context(),
			`INSERT INTO commission_entries (booking_id, payment_id, kind, base_amount, commission_amount, rate_bps, flat_fee)
			 VALUES ($1, $2, $3, $4, $5, 0, 0)`, p.bookingID, paymentID, kind, base, commission)
		return err
	}
	for name, tc := range map[string]struct {
		kind             string
		base, commission int64
	}{
		"a second accrual for the payment":      {"accrual", 100, 10},
		"a reversal with a positive base":       {"reversal", 100, -10},
		"a reversal with a positive commission": {"reversal", -100, 10},
		"a reversal larger than its base":       {"reversal", -100, -200},
		"an unknown kind":                       {"adjustment", 100, 10},
	} {
		t.Run(name, func(t *testing.T) {
			if err := insert(tc.kind, tc.base, tc.commission); err == nil {
				t.Fatal("the database must reject it")
			}
		})
	}
	t.Run("an accrual with a commission above its base", func(t *testing.T) {
		mustExec(t, "DELETE FROM commission_entries")
		if err := insert("accrual", 100, 101); err == nil {
			t.Fatal("the database must reject it")
		}
		if err := insert("accrual", -100, -10); err == nil {
			t.Fatal("the database must reject a negative accrual")
		}
	})
	t.Run("a second reversal for the payment", func(t *testing.T) {
		if err := insert("reversal", -100, -10); err != nil {
			t.Fatal(err)
		}
		if err := insert("reversal", -50, -5); err == nil {
			t.Fatal("the database must reject it")
		}
	})
}
