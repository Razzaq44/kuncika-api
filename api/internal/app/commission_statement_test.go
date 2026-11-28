package app_test

import (
	"fmt"
	"regexp"
	"strings"
	"sync"
	"testing"
)

const statementsPath = "/commission/statements"

var statementNumber = regexp.MustCompile(`^CS-\d{5}$`)

type billingFixture struct {
	superadminID int64
	superadmin   string
	payments     []payable
}

func newBillingFixture(t *testing.T, ages ...int) billingFixture {
	t.Helper()
	resetDefaults(t)
	id, token := newSuperadmin(t)
	setCommission(t, token, 1000, 0)
	fixture := billingFixture{superadminID: id, superadmin: token}
	for index, age := range ages {
		p := newPayable(t, 5+index*10)
		expectStatus(t, p.notify(t, "settlement", "accept"), 200)
		backdate(t, p.bookingID, age)
		fixture.payments = append(fixture.payments, p)
	}
	return fixture
}

func backdate(t *testing.T, bookingID int64, days int) {
	t.Helper()
	mustExec(t, "UPDATE commission_entries SET created_at = created_at - make_interval(days => $2) WHERE booking_id = $1", bookingID, days)
}

func issueStatement(t *testing.T, token, periodEnd string) response {
	t.Helper()
	return call(t, "POST", statementsPath, token, map[string]any{"period_end": periodEnd})
}

func statementPath(r response, suffix string) string {
	return statementsPath + "/" + r.str("data", "id") + suffix
}

func statementDBID(t *testing.T, r response) int64 {
	t.Helper()
	return scalar[int64](t, "SELECT id FROM commission_statements WHERE public_id = $1", r.str("data", "id"))
}

func TestStatementPreviewAndIssue(t *testing.T) {
	f := newBillingFixture(t, 5, 3, 0)

	t.Run("a preview counts only what is unbilled and before the date", func(t *testing.T) {
		preview := call(t, "GET", statementsPath+"/preview?period_end="+day(0), f.superadmin, nil)
		expectStatus(t, preview, 200)
		eq(t, preview.num("data", "entries"), 2, "entries")
		eq(t, preview.num("data", "base_amount"), 2100000, "base")
		eq(t, preview.num("data", "commission_amount"), 210000, "commission")
		eq(t, preview.num("data", "operator_amount"), 1890000, "operator amount")
		eq(t, preview.num("data", "accrued_commission"), 210000, "accrued")
		eq(t, preview.num("data", "reversed_commission"), 0, "reversed")
		eq(t, preview.str("data", "period_start"), day(-5), "the oldest entry")
		eq(t, preview.str("data", "period_end"), day(0), "period end")

		older := call(t, "GET", statementsPath+"/preview?period_end="+day(-4), f.superadmin, nil)
		eq(t, older.num("data", "entries"), 1, "an earlier cut-off")
		empty := call(t, "GET", statementsPath+"/preview?period_end="+day(-10), f.superadmin, nil)
		expectStatus(t, empty, 200)
		eq(t, empty.num("data", "entries"), 0, "nothing that early")
		if empty.get("data", "period_start") != nil {
			t.Fatal("period_start is null when there is nothing to bill")
		}
		eq(t, scalar[int](t, "SELECT count(*) FROM commission_statements"), 0, "a preview changes nothing")
	})

	issued := issueStatement(t, f.superadmin, day(0))
	t.Run("issuing bills those entries", func(t *testing.T) {
		expectStatus(t, issued, 201)
		if !statementNumber.MatchString(issued.str("data", "number")) {
			t.Fatalf("unexpected number %q", issued.str("data", "number"))
		}
		eq(t, issued.str("data", "status"), "issued", "status")
		eq(t, issued.str("data", "period_start"), day(-5), "period start")
		eq(t, issued.str("data", "period_end"), day(0), "period end")
		eq(t, issued.num("data", "base_amount"), 2100000, "base")
		eq(t, issued.num("data", "commission_amount"), 210000, "commission")
		eq(t, issued.num("data", "operator_amount"), 1890000, "operator amount")
		eq(t, issued.num("data", "accrued_commission"), 210000, "accrued")
		eq(t, issued.num("data", "reversed_commission"), 0, "reversed")
		eq(t, issued.num("data", "entries"), 2, "entries")
		eq(t, issued.str("data", "due_date"), day(14), "due in 14 days by default")
		eq(t, issued.get("data", "overdue"), any(false), "overdue")
		for _, field := range []string{"paid_at", "payment_reference", "voided_at", "void_reason"} {
			if issued.get("data", field) != nil {
				t.Fatalf("%s must be null on a new statement", field)
			}
		}
		if !uuidPattern.MatchString(issued.str("data", "id")) {
			t.Fatalf("the id must be a uuid: %q", issued.str("data", "id"))
		}
		eq(t, scalar[int64](t, "SELECT issued_by FROM commission_statements WHERE number = $1", issued.str("data", "number")), f.superadminID, "issued_by")
	})
	t.Run("the entries know their statement", func(t *testing.T) {
		list := wideEntries(t, f.superadmin)
		billed, unbilled := 0, 0
		for index := 0; index < list.length("data"); index++ {
			if list.get("data", index, "statement") == nil {
				unbilled++
				continue
			}
			eq(t, list.str("data", index, "statement"), issued.str("data", "number"), "statement of a billed entry")
			billed++
		}
		eq(t, billed, 2, "billed entries")
		eq(t, unbilled, 1, "the entry of today stays unbilled")

		lines := call(t, "GET", statementPath(issued, "/entries"), f.superadmin, nil)
		expectStatus(t, lines, 200)
		eq(t, lines.length("data"), 2, "lines")
		eq(t, lines.num("meta", "total"), 2, "total")
		eq(t, lines.num("data", 0, "commission_amount")+lines.num("data", 1, "commission_amount"), issued.num("data", "commission_amount"), "the lines add up to the statement")
		eq(t, lines.str("data", 0, "booking_code"), f.payments[0].code, "oldest first")
	})
	t.Run("nothing is billed twice", func(t *testing.T) {
		again := issueStatement(t, f.superadmin, day(0))
		expectError(t, again, 409, "nothing_to_bill")
		preview := call(t, "GET", statementsPath+"/preview?period_end="+day(0), f.superadmin, nil)
		eq(t, preview.num("data", "entries"), 0, "the billed entries are gone from the preview")
		eq(t, scalar[int](t, "SELECT count(*) FROM commission_statements"), 1, "still one statement")
	})
	t.Run("a later entry goes into the next statement", func(t *testing.T) {
		backdate(t, f.payments[2].bookingID, 1)
		second := issueStatement(t, f.superadmin, day(0))
		expectStatus(t, second, 201)
		eq(t, second.num("data", "entries"), 1, "entries")
		eq(t, second.num("data", "commission_amount"), 105000, "commission")
		eq(t, second.str("data", "period_start"), day(-1), "period start")
		if second.str("data", "number") <= issued.str("data", "number") {
			t.Fatalf("numbers must increase: %s then %s", issued.str("data", "number"), second.str("data", "number"))
		}
	})
	t.Run("the period summary still sees billed entries", func(t *testing.T) {
		summary := call(t, "GET", "/commission/summary?from="+day(-30)+"&to="+day(2), f.superadmin, nil)
		expectStatus(t, summary, 200)
		eq(t, summary.num("data", "commission_amount"), 315000, "the ledger is unchanged by billing")
	})
	t.Run("statements agree with their lines", func(t *testing.T) {
		rows := scalar[int](t, `SELECT count(*) FROM commission_statements s WHERE
			s.base_amount <> (SELECT COALESCE(sum(base_amount), 0) FROM commission_entries WHERE statement_id = s.id)
			OR s.commission_amount <> (SELECT COALESCE(sum(commission_amount), 0) FROM commission_entries WHERE statement_id = s.id)
			OR s.entries <> (SELECT count(*) FROM commission_entries WHERE statement_id = s.id)`)
		eq(t, rows, 0, "statements whose totals differ from their lines")
	})
}

func TestStatementRejectsBadDates(t *testing.T) {
	f := newBillingFixture(t, 5)
	bad := map[string]any{
		"a future date":      day(1),
		"a far future date":  "2099-01-01",
		"an impossible date": "2026-13-40",
		"text":               "yesterday",
		"a blank date":       "",
		"a number":           20261101,
	}
	for name, value := range bad {
		t.Run("issue: "+name, func(t *testing.T) {
			expectError(t, call(t, "POST", statementsPath, f.superadmin, map[string]any{"period_end": value}), 400, "invalid_request")
		})
	}
	t.Run("issue: a missing date", func(t *testing.T) {
		expectError(t, call(t, "POST", statementsPath, f.superadmin, map[string]any{}), 400, "invalid_request")
	})
	t.Run("issue: no body", func(t *testing.T) {
		expectError(t, call(t, "POST", statementsPath, f.superadmin, nil), 400, "invalid_request")
	})
	t.Run("issue: broken JSON", func(t *testing.T) {
		expectError(t, call(t, "POST", statementsPath, f.superadmin, "{"), 400, "invalid_request")
	})
	for name, query := range map[string]string{
		"missing":   "",
		"future":    "?period_end=" + day(1),
		"malformed": "?period_end=soon",
	} {
		t.Run("preview: "+name, func(t *testing.T) {
			expectError(t, call(t, "GET", statementsPath+"/preview"+query, f.superadmin, nil), 400, "invalid_request")
		})
	}
	t.Run("today is allowed", func(t *testing.T) {
		expectStatus(t, call(t, "GET", statementsPath+"/preview?period_end="+day(0), f.superadmin, nil), 200)
	})
	t.Run("a bad request bills nothing", func(t *testing.T) {
		eq(t, scalar[int](t, "SELECT count(*) FROM commission_statements"), 0, "statements")
		eq(t, scalar[int](t, "SELECT count(*) FROM commission_entries WHERE statement_id IS NOT NULL"), 0, "billed entries")
	})
	t.Run("a date before every entry has nothing to bill", func(t *testing.T) {
		expectError(t, issueStatement(t, f.superadmin, day(-30)), 409, "nothing_to_bill")
	})
}

func TestStatementDueDateFollowsTheSetting(t *testing.T) {
	cases := []struct {
		days int
		want func() string
	}{{0, func() string { return day(0) }}, {3, func() string { return day(3) }}, {365, func() string { return day(365) }}}
	for _, tc := range cases {
		t.Run(fmt.Sprintf("%d days", tc.days), func(t *testing.T) {
			f := newBillingFixture(t, 5)
			expectStatus(t, setSetting(t, f.superadmin, map[string]any{"commission.due_days": tc.days}), 200)
			issued := issueStatement(t, f.superadmin, day(0))
			expectStatus(t, issued, 201)
			eq(t, issued.str("data", "due_date"), tc.want(), "due date")
			eq(t, issued.get("data", "overdue"), any(false), "a statement due today is not overdue")
		})
	}
}

func TestStatementCreditForARefundedPayment(t *testing.T) {
	f := newBillingFixture(t, 6)
	first := issueStatement(t, f.superadmin, day(0))
	expectStatus(t, first, 201)
	eq(t, first.num("data", "commission_amount"), 105000, "the first statement bills the accrual")

	expectStatus(t, call(t, "POST", cancelPath(f.payments[0].bookingID), f.payments[0].token, nil), 200)
	backdate(t, f.payments[0].bookingID, 0)
	mustExec(t, "UPDATE commission_entries SET created_at = created_at - interval '1 day' WHERE kind = 'reversal'")

	credit := issueStatement(t, f.superadmin, day(0))
	expectStatus(t, credit, 201)
	eq(t, credit.num("data", "entries"), 1, "entries")
	eq(t, credit.num("data", "base_amount"), -1050000, "the refunded base is negative")
	eq(t, credit.num("data", "commission_amount"), -105000, "the commission is a credit")
	eq(t, credit.num("data", "accrued_commission"), 0, "accrued")
	eq(t, credit.num("data", "reversed_commission"), 105000, "reversed")
	eq(t, credit.num("data", "operator_amount"), -945000, "operator amount")
	eq(t, first.num("data", "commission_amount")+credit.num("data", "commission_amount"), 0, "over time the refund nets out")
}

func TestStatementMarkPaid(t *testing.T) {
	f := newBillingFixture(t, 5, 4)
	issued := issueStatement(t, f.superadmin, day(0))
	expectStatus(t, issued, 201)

	t.Run("a reference is trimmed and stored", func(t *testing.T) {
		paid := call(t, "POST", statementPath(issued, "/paid"), f.superadmin, map[string]any{"reference": "  TRF-2026-001  "})
		expectStatus(t, paid, 200)
		eq(t, paid.str("data", "status"), "paid", "status")
		eq(t, paid.str("data", "payment_reference"), "TRF-2026-001", "reference")
		if paid.str("data", "paid_at") == "" {
			t.Fatal("paid_at must be set")
		}
		eq(t, paid.get("data", "overdue"), any(false), "overdue")
		eq(t, scalar[int64](t, "SELECT paid_by FROM commission_statements WHERE public_id = $1", issued.str("data", "id")), f.superadminID, "paid_by")
		eq(t, scalar[int](t, "SELECT count(*) FROM commission_entries WHERE statement_id = $1", statementDBID(t, issued)), 2, "the entries stay billed")
	})
	t.Run("paying twice is rejected", func(t *testing.T) {
		expectError(t, call(t, "POST", statementPath(issued, "/paid"), f.superadmin, nil), 409, "invalid_state")
	})
	t.Run("a paid statement cannot be voided", func(t *testing.T) {
		expectError(t, call(t, "POST", statementPath(issued, "/void"), f.superadmin, nil), 409, "invalid_state")
		eq(t, call(t, "GET", statementPath(issued, ""), f.superadmin, nil).str("data", "status"), "paid", "still paid")
		eq(t, scalar[int](t, "SELECT count(*) FROM commission_entries WHERE statement_id = $1", statementDBID(t, issued)), 2, "the entries stay billed")
	})
	t.Run("the body is optional and a blank reference becomes null", func(t *testing.T) {
		for name, body := range map[string]any{"no body": nil, "blank reference": map[string]any{"reference": "   "}, "null reference": map[string]any{"reference": nil}, "empty object": map[string]any{}} {
			f2 := &f
			statement := f2.freshStatement(t)
			expectStatus(t, statement, 201)
			paid := call(t, "POST", statementPath(statement, "/paid"), f2.superadmin, body)
			expectStatus(t, paid, 200)
			if paid.get("data", "payment_reference") != nil {
				t.Fatalf("%s: the reference must be null", name)
			}
		}
	})
	t.Run("an invalid reference is rejected", func(t *testing.T) {
		f2 := &f
		statement := f2.freshStatement(t)
		for name, body := range map[string]any{"too long": map[string]any{"reference": strings.Repeat("x", 101)}, "a number": map[string]any{"reference": 5}, "broken JSON": "{"} {
			expectError(t, call(t, "POST", statementPath(statement, "/paid"), f2.superadmin, body), 400, "invalid_request")
			eq(t, call(t, "GET", statementPath(statement, ""), f2.superadmin, nil).str("data", "status"), "issued", name+": still issued")
		}
		expectStatus(t, call(t, "POST", statementPath(statement, "/paid"), f2.superadmin, map[string]any{"reference": strings.Repeat("x", 100)}), 200)
	})
	t.Run("unknown statements", func(t *testing.T) {
		expectError(t, call(t, "POST", statementsPath+"/"+missingUUID+"/paid", f.superadmin, nil), 404, "not_found")
		expectError(t, call(t, "POST", statementsPath+"/12/paid", f.superadmin, nil), 404, "not_found")
		expectError(t, call(t, "POST", statementsPath+"/not-a-uuid/paid", f.superadmin, nil), 404, "not_found")
	})
}

const missingUUID = "00000000-0000-4000-8000-000000000000"

func TestStatementVoid(t *testing.T) {
	f := newBillingFixture(t, 5, 4)
	issued := issueStatement(t, f.superadmin, day(0))
	expectStatus(t, issued, 201)

	voided := call(t, "POST", statementPath(issued, "/void"), f.superadmin, map[string]any{"reason": "  issued for the wrong month  "})
	t.Run("voiding releases the entries", func(t *testing.T) {
		expectStatus(t, voided, 200)
		eq(t, voided.str("data", "status"), "void", "status")
		eq(t, voided.str("data", "void_reason"), "issued for the wrong month", "reason")
		if voided.str("data", "voided_at") == "" {
			t.Fatal("voided_at must be set")
		}
		eq(t, voided.get("data", "overdue"), any(false), "a void statement is never overdue")
		eq(t, scalar[int64](t, "SELECT voided_by FROM commission_statements WHERE public_id = $1", issued.str("data", "id")), f.superadminID, "voided_by")
		eq(t, scalar[int](t, "SELECT count(*) FROM commission_entries WHERE statement_id IS NOT NULL"), 0, "no entry is billed any more")
		preview := call(t, "GET", statementsPath+"/preview?period_end="+day(0), f.superadmin, nil)
		eq(t, preview.num("data", "entries"), 2, "the entries are unbilled again")
		lines := call(t, "GET", statementPath(issued, "/entries"), f.superadmin, nil)
		eq(t, lines.length("data"), 0, "a voided statement bills nothing")
		eq(t, lines.num("meta", "total"), 0, "total")
	})
	t.Run("the voided statement stays on record", func(t *testing.T) {
		detail := call(t, "GET", statementPath(issued, ""), f.superadmin, nil)
		eq(t, detail.str("data", "status"), "void", "status")
		eq(t, detail.num("data", "commission_amount"), 210000, "its totals are kept")
	})
	t.Run("a void statement cannot be voided or paid", func(t *testing.T) {
		expectError(t, call(t, "POST", statementPath(issued, "/void"), f.superadmin, nil), 409, "invalid_state")
		expectError(t, call(t, "POST", statementPath(issued, "/paid"), f.superadmin, nil), 409, "invalid_state")
	})
	t.Run("the entries can be billed again with a new number", func(t *testing.T) {
		again := issueStatement(t, f.superadmin, day(0))
		expectStatus(t, again, 201)
		eq(t, again.num("data", "entries"), 2, "entries")
		eq(t, again.num("data", "commission_amount"), 210000, "commission")
		if again.str("data", "number") == issued.str("data", "number") {
			t.Fatal("a new statement gets a new number")
		}
		eq(t, scalar[int](t, "SELECT count(*) FROM commission_entries WHERE statement_id = $1", statementDBID(t, again)), 2, "billed by the new statement")
	})
	t.Run("the reason and the body are optional", func(t *testing.T) {
		for name, body := range map[string]any{"no body": nil, "blank reason": map[string]any{"reason": "  "}, "null reason": map[string]any{"reason": nil}} {
			f2 := &f
			statement := f2.freshStatement(t)
			void := call(t, "POST", statementPath(statement, "/void"), f2.superadmin, body)
			expectStatus(t, void, 200)
			if void.get("data", "void_reason") != nil {
				t.Fatalf("%s: the reason must be null", name)
			}
		}
	})
	t.Run("an invalid reason is rejected", func(t *testing.T) {
		f2 := &f
		statement := f2.freshStatement(t)
		expectError(t, call(t, "POST", statementPath(statement, "/void"), f2.superadmin, map[string]any{"reason": strings.Repeat("x", 201)}), 400, "invalid_request")
		expectError(t, call(t, "POST", statementPath(statement, "/void"), f2.superadmin, map[string]any{"reason": 5}), 400, "invalid_request")
		eq(t, call(t, "GET", statementPath(statement, ""), f2.superadmin, nil).str("data", "status"), "issued", "still issued")
		expectStatus(t, call(t, "POST", statementPath(statement, "/void"), f2.superadmin, map[string]any{"reason": strings.Repeat("x", 200)}), 200)
	})
	t.Run("unknown statements", func(t *testing.T) {
		expectError(t, call(t, "POST", statementsPath+"/"+missingUUID+"/void", f.superadmin, nil), 404, "not_found")
		expectError(t, call(t, "POST", statementsPath+"/xyz/void", f.superadmin, nil), 404, "not_found")
	})
}

func TestStatementListing(t *testing.T) {
	f := newBillingFixture(t, 9, 8, 7, 6)
	var numbers []string
	var statements []response
	for _, cutoff := range []string{day(-8), day(-7), day(-6), day(-5)} {
		statement := issueStatement(t, f.superadmin, cutoff)
		expectStatus(t, statement, 201)
		statements = append(statements, statement)
		numbers = append(numbers, statement.str("data", "number"))
	}
	expectStatus(t, call(t, "POST", statementPath(statements[0], "/paid"), f.superadmin, nil), 200)
	expectStatus(t, call(t, "POST", statementPath(statements[1], "/void"), f.superadmin, nil), 200)

	t.Run("newest first", func(t *testing.T) {
		list := call(t, "GET", statementsPath, f.superadmin, nil)
		expectStatus(t, list, 200)
		eq(t, list.length("data"), 4, "statements")
		eq(t, list.num("meta", "total"), 4, "total")
		for index := 0; index < 4; index++ {
			eq(t, list.str("data", index, "number"), numbers[3-index], fmt.Sprintf("position %d", index))
		}
	})
	t.Run("filtering by status", func(t *testing.T) {
		for status, want := range map[string]int64{"issued": 2, "paid": 1, "void": 1} {
			list := call(t, "GET", statementsPath+"?status="+status, f.superadmin, nil)
			expectStatus(t, list, 200)
			eq(t, list.num("meta", "total"), want, status+" total")
			for index := 0; index < list.length("data"); index++ {
				eq(t, list.str("data", index, "status"), status, "status of a listed statement")
			}
		}
	})
	t.Run("pagination", func(t *testing.T) {
		first := call(t, "GET", statementsPath+"?per_page=3", f.superadmin, nil)
		eq(t, first.length("data"), 3, "first page")
		second := call(t, "GET", statementsPath+"?per_page=3&page=2", f.superadmin, nil)
		eq(t, second.length("data"), 1, "second page")
		eq(t, second.str("data", 0, "number"), numbers[0], "the oldest is last")
		beyond := call(t, "GET", statementsPath+"?per_page=3&page=9", f.superadmin, nil)
		eq(t, beyond.length("data"), 0, "past the end")
		eq(t, beyond.num("meta", "total"), 4, "the total is still right")
		eq(t, call(t, "GET", statementsPath+"?status=paid&per_page=1&page=5", f.superadmin, nil).num("meta", "total"), 1, "a filtered total past the end")
	})
	t.Run("invalid parameters", func(t *testing.T) {
		for _, query := range []string{"?status=open", "?status=", "?page=0", "?per_page=0", "?per_page=101", "?page=x"} {
			expectError(t, call(t, "GET", statementsPath+query, f.superadmin, nil), 400, "invalid_request")
		}
	})
	t.Run("one statement and its lines", func(t *testing.T) {
		detail := call(t, "GET", statementPath(statements[3], ""), f.superadmin, nil)
		expectStatus(t, detail, 200)
		eq(t, detail.str("data", "number"), numbers[3], "number")
		lines := call(t, "GET", statementPath(statements[3], "/entries?per_page=1&page=1"), f.superadmin, nil)
		eq(t, lines.length("data"), 1, "one line per page")
		eq(t, lines.num("meta", "total"), 1, "total lines")
		for _, query := range []string{"?page=0", "?per_page=0", "?per_page=201"} {
			expectError(t, call(t, "GET", statementPath(statements[3], "/entries"+query), f.superadmin, nil), 400, "invalid_request")
		}
		beyond := call(t, "GET", statementPath(statements[3], "/entries?page=4"), f.superadmin, nil)
		eq(t, beyond.length("data"), 0, "past the end")
		eq(t, beyond.num("meta", "total"), 1, "total")
	})
	t.Run("unknown statements", func(t *testing.T) {
		for _, path := range []string{statementsPath + "/" + missingUUID, statementsPath + "/" + missingUUID + "/entries", statementsPath + "/7", statementsPath + "/nope/entries"} {
			expectError(t, call(t, "GET", path, f.superadmin, nil), 404, "not_found")
		}
	})
}

func TestStatementOverdue(t *testing.T) {
	f := newBillingFixture(t, 5, 4, 3)
	overdue := issueStatement(t, f.superadmin, day(-4))
	dueToday := issueStatement(t, f.superadmin, day(-3))
	paid := issueStatement(t, f.superadmin, day(-2))
	for _, statement := range []response{overdue, dueToday, paid} {
		expectStatus(t, statement, 201)
	}
	setDue := func(statement response, offset int) {
		mustExec(t, "UPDATE commission_statements SET due_date = $2::date WHERE public_id = $1", statement.str("data", "id"), day(offset))
	}
	setDue(overdue, -1)
	setDue(dueToday, 0)
	setDue(paid, -10)
	expectStatus(t, call(t, "POST", statementPath(paid, "/paid"), f.superadmin, nil), 200)

	flag := func(statement response) any {
		return call(t, "GET", statementPath(statement, ""), f.superadmin, nil).get("data", "overdue")
	}
	eq(t, flag(overdue), any(true), "an issued statement past its due date")
	eq(t, flag(dueToday), any(false), "due today")
	eq(t, flag(paid), any(false), "a paid statement is never overdue")

	list := call(t, "GET", statementsPath, f.superadmin, nil)
	flagged := 0
	for index := 0; index < list.length("data"); index++ {
		if list.get("data", index, "overdue") == true {
			flagged++
		}
	}
	eq(t, flagged, 1, "overdue statements in the list")

	expectStatus(t, call(t, "POST", statementPath(overdue, "/void"), f.superadmin, nil), 200)
	eq(t, flag(overdue), any(false), "a void statement is never overdue")
}

func TestStatementsAreSuperadminOnly(t *testing.T) {
	f := newBillingFixture(t, 5)
	issued := issueStatement(t, f.superadmin, day(0))
	expectStatus(t, issued, 201)
	_, customer := newUser(t, "budi@example.com", "customer")
	_, admin := newUser(t, "admin@example.com", "admin")
	_, management := newUser(t, "management@example.com", "management")

	id := issued.str("data", "id")
	routes := []struct{ method, path string }{
		{"GET", statementsPath},
		{"GET", statementsPath + "/preview?period_end=" + day(0)},
		{"GET", statementsPath + "/" + id},
		{"GET", statementsPath + "/" + id + "/entries"},
		{"POST", statementsPath},
		{"POST", statementsPath + "/" + id + "/paid"},
		{"POST", statementsPath + "/" + id + "/void"},
	}
	body := map[string]any{"period_end": day(0)}
	for _, route := range routes {
		for name, token := range map[string]string{"customer": customer, "admin": admin, "management": management} {
			t.Run(route.method+" "+route.path+" as "+name, func(t *testing.T) {
				expectError(t, call(t, route.method, route.path, token, body), 403, "forbidden")
			})
		}
		t.Run(route.method+" "+route.path+" without a token", func(t *testing.T) {
			expectError(t, call(t, route.method, route.path, "", body), 401, "unauthorized")
		})
	}
	t.Run("the rejected calls changed nothing", func(t *testing.T) {
		detail := call(t, "GET", statementPath(issued, ""), f.superadmin, nil)
		eq(t, detail.str("data", "status"), "issued", "status")
		eq(t, scalar[int](t, "SELECT count(*) FROM commission_statements"), 1, "statements")
	})
}

func TestConcurrentStatementIssuing(t *testing.T) {
	f := newBillingFixture(t, 9, 8, 7, 6, 5, 4)
	results := make(chan response, 8)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			results <- issueStatement(t, f.superadmin, day(0))
		}()
	}
	close(start)
	wg.Wait()
	close(results)

	created, refused := 0, 0
	for r := range results {
		switch r.status {
		case 201:
			created++
		case 409:
			refused++
		default:
			t.Fatalf("unexpected status %d: %v", r.status, r.body)
		}
	}
	eq(t, created, 1, "one statement is issued")
	eq(t, refused, 7, "the others find nothing to bill")
	eq(t, scalar[int](t, "SELECT count(*) FROM commission_statements"), 1, "statements")
	eq(t, scalar[int](t, "SELECT count(*) FROM commission_entries WHERE statement_id IS NULL"), 0, "every entry is billed")
	eq(t, scalar[int](t, "SELECT entries FROM commission_statements"), 6, "the statement holds all six")
}

func TestConcurrentPaidAndVoid(t *testing.T) {
	f := newBillingFixture(t)
	for round := 0; round < 40; round++ {
		issued := f.freshStatement(t)
		databaseID := statementDBID(t, issued)

		start := make(chan struct{})
		results := make(chan response, 2)
		for _, action := range []string{"/paid", "/void"} {
			go func() {
				<-start
				results <- call(t, "POST", statementPath(issued, action), f.superadmin, nil)
			}()
		}
		close(start)
		first, second := <-results, <-results
		if !((first.status == 200 && second.status == 409) || (first.status == 409 && second.status == 200)) {
			t.Fatalf("round %d: exactly one action must win, got %d and %d", round, first.status, second.status)
		}
		status := scalar[string](t, "SELECT status FROM commission_statements WHERE id = $1", databaseID)
		billed := scalar[int](t, "SELECT count(*) FROM commission_entries WHERE statement_id = $1", databaseID)
		switch status {
		case "paid":
			eq(t, int64(billed), issued.num("data", "entries"), "a paid statement keeps its entries")
		case "void":
			eq(t, billed, 0, "a void statement releases its entries")
		default:
			t.Fatalf("round %d: unexpected status %s", round, status)
		}
	}
}

func TestStatementConstraints(t *testing.T) {
	f := newBillingFixture(t, 5)
	issued := issueStatement(t, f.superadmin, day(0))
	expectStatus(t, issued, 201)
	id := statementDBID(t, issued)

	reject := func(name, query string, args ...any) {
		t.Run(name, func(t *testing.T) {
			if _, err := testPool.Exec(t.Context(), query, args...); err == nil {
				t.Fatal("the database must reject it")
			}
		})
	}
	reject("paid without a timestamp", "UPDATE commission_statements SET status = 'paid' WHERE id = $1", id)
	reject("a timestamp without the paid status", "UPDATE commission_statements SET paid_at = now() WHERE id = $1", id)
	reject("void without a timestamp", "UPDATE commission_statements SET status = 'void' WHERE id = $1", id)
	reject("an unknown status", "UPDATE commission_statements SET status = 'open' WHERE id = $1", id)
	reject("a duplicate number", `INSERT INTO commission_statements (number, status, period_start, period_end, base_amount, commission_amount,
		accrued_commission, reversed_commission, entries, issued_by, due_date)
		SELECT number, 'issued', period_start, period_end, 1, 1, 1, 0, 1, issued_by, due_date FROM commission_statements WHERE id = $1`, id)
	reject("a period that ends before it starts", "UPDATE commission_statements SET period_end = period_start WHERE id = $1", id)
	reject("a statement without entries", "UPDATE commission_statements SET entries = 0 WHERE id = $1", id)
	reject("an entry billed by a statement that does not exist", "UPDATE commission_entries SET statement_id = 999999")
}

func TestStatementTotalsStayConsistentThroughAWorkflow(t *testing.T) {
	f := newBillingFixture(t, 12, 11, 10, 9, 8)
	first := issueStatement(t, f.superadmin, day(-9))
	expectStatus(t, first, 201)
	second := issueStatement(t, f.superadmin, day(-8))
	expectStatus(t, second, 201)
	expectStatus(t, call(t, "POST", statementPath(first, "/void"), f.superadmin, nil), 200)
	third := issueStatement(t, f.superadmin, day(0))
	expectStatus(t, third, 201)
	expectStatus(t, call(t, "POST", statementPath(second, "/paid"), f.superadmin, nil), 200)

	eq(t, third.num("data", "entries"), 4, "the voided statement's entries are billed again")
	eq(t, scalar[int](t, "SELECT count(*) FROM commission_entries WHERE statement_id IS NULL"), 0, "everything is billed")
	eq(t, scalar[int64](t, "SELECT sum(commission_amount) FROM commission_statements WHERE status <> 'void'"), scalar[int64](t, "SELECT sum(commission_amount) FROM commission_entries"), "the live statements add up to the ledger")
	mismatches := scalar[int](t, `SELECT count(*) FROM commission_statements s WHERE s.status <> 'void' AND (
		s.base_amount <> (SELECT sum(base_amount) FROM commission_entries WHERE statement_id = s.id)
		OR s.commission_amount <> (SELECT sum(commission_amount) FROM commission_entries WHERE statement_id = s.id)
		OR s.entries <> (SELECT count(*) FROM commission_entries WHERE statement_id = s.id))`)
	eq(t, mismatches, 0, "statements that disagree with their lines")
}

func (f *billingFixture) addEntry(t *testing.T, age int) payable {
	t.Helper()
	p := newPayable(t, 5+len(f.payments)*10)
	expectStatus(t, p.notify(t, "settlement", "accept"), 200)
	backdate(t, p.bookingID, age)
	f.payments = append(f.payments, p)
	return p
}

func (f *billingFixture) freshStatement(t *testing.T) response {
	t.Helper()
	f.addEntry(t, 5)
	statement := issueStatement(t, f.superadmin, day(0))
	expectStatus(t, statement, 201)
	return statement
}

func wideEntries(t *testing.T, token string) response {
	t.Helper()
	r := call(t, "GET", "/commission/entries?from="+day(-30)+"&to="+day(2)+"&per_page=200", token, nil)
	expectStatus(t, r, 200)
	return r
}
