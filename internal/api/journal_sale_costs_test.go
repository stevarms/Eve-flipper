package api

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"eve-flipper/internal/corp"
	"eve-flipper/internal/db"
	"eve-flipper/internal/engine"
	"eve-flipper/internal/esi"
)

const praxisTypeID = int32(47466)

func daysAgo(n int) string {
	return time.Now().UTC().AddDate(0, 0, -n).Format(time.RFC3339)
}

func journalSince(t *testing.T, s *Server, userID string, since time.Time) *engine.TradeJournalResult {
	t.Helper()
	res, err := s.loadTradeJournalResultFor(userID, &db.WalletScopeFilter{IncludeAll: true}, since, engine.FIFOModeStrictDate, journalFeeRates{})
	if err != nil {
		t.Fatal(err)
	}
	return res
}

// Stock held longer than the selected period still has a cost. The buys used
// to be cut off at the same date as the sales, so on the default 30 days
// anything held for longer showed no buy price.
func TestJournalMatchesBuysOlderThanThePeriod(t *testing.T) {
	database := openAPITestDB(t)
	s := &Server{db: database}
	const userID = "long-hold"
	if _, err := database.UpsertWalletTransactionsForUser(userID, 1, []esi.WalletTransaction{
		{TransactionID: 1, Date: daysAgo(90), TypeID: praxisTypeID, UnitPrice: 203e6, Quantity: 15, IsBuy: true},
		{TransactionID: 2, Date: daysAgo(80), TypeID: praxisTypeID, UnitPrice: 230e6, Quantity: 5},
		{TransactionID: 3, Date: daysAgo(1), TypeID: praxisTypeID, UnitPrice: 240e6, Quantity: 10},
	}); err != nil {
		t.Fatal(err)
	}

	month := journalSince(t, s, userID, time.Now().UTC().AddDate(0, 0, -30))
	if len(month.Lots) != 1 {
		t.Fatalf("got %d rows, want only the sale inside the window: %+v", len(month.Lots), month.Lots)
	}
	lot := month.Lots[0]
	if lot.Source != engine.LotSourceTrade || lot.BuyUnitPrice != 203e6 || lot.MatchedQty != 10 {
		t.Errorf("lot = %+v, want 10 units matched at 203m", lot)
	}
	if month.Totals.BuyISK != 0 || month.Totals.SellISK != 2400e6 {
		t.Errorf("period volumes = %v bought, %v sold; the older trades must not count", month.Totals.BuyISK, month.Totals.SellISK)
	}
	if len(month.OpenPositions) != 0 {
		t.Errorf("open positions = %+v, want none left", month.OpenPositions)
	}
}

func TestSaleCostPricesOnlyUnmatchedUnits(t *testing.T) {
	database := openAPITestDB(t)
	s := &Server{db: database}
	const userID = "sale-cost"
	if _, err := database.UpsertWalletTransactionsForUser(userID, 1, []esi.WalletTransaction{
		{TransactionID: 1, Date: daysAgo(9), TypeID: praxisTypeID, UnitPrice: 210e6, Quantity: 5, IsBuy: true},
		{TransactionID: 2, Date: daysAgo(1), TypeID: praxisTypeID, UnitPrice: 240e6, Quantity: 15},
	}); err != nil {
		t.Fatal(err)
	}
	put := func(body string) int {
		req := httptest.NewRequest(http.MethodPut, "/api/auth/journal/sale-costs", strings.NewReader(body))
		req = req.WithContext(context.WithValue(req.Context(), userIDContextKey, userID))
		rec := httptest.NewRecorder()
		s.handleTradeJournalSaleCosts(rec, req)
		return rec.Code
	}

	before := journalSince(t, s, userID, time.Time{})
	if before.Totals.UnattributedISK != 2400e6 {
		t.Fatalf("unattributed = %v, want the 10 unmatched units", before.Totals.UnattributedISK)
	}

	if code := put(fmt.Sprintf(`{"type_id":%d,"sell_txn_ids":[2],"unit_cost":202500000}`, praxisTypeID)); code != 200 {
		t.Fatalf("save returned %d", code)
	}
	after := journalSince(t, s, userID, time.Time{})
	if len(after.Lots) != 2 {
		t.Fatalf("lots = %+v, want a matched row and a priced one", after.Lots)
	}
	if l := after.Lots[0]; l.ManualCost || l.BuyUnitPrice != 210e6 || l.MatchedQty != 5 {
		t.Errorf("recorded purchase = %+v, want 5 units at 210m untouched", l)
	}
	l := after.Lots[1]
	if !l.ManualCost || l.Source != engine.LotSourceTrade || l.MatchedQty != 10 || l.BuyUnitPrice != 202.5e6 {
		t.Errorf("typed price = %+v, want 10 units at 202.5m", l)
	}
	if want := l.SellGross - l.SellFees - 2025e6; math.Abs(l.NetProfit-want) > 1 {
		t.Errorf("profit = %v, want %v", l.NetProfit, want)
	}
	if want := after.Lots[0].NetProfit + l.NetProfit; math.Abs(after.Totals.TradingPnL-want) > 1 {
		t.Errorf("trading P&L = %v, want %v", after.Totals.TradingPnL, want)
	}
	if after.Totals.UnattributedISK != 0 {
		t.Errorf("unattributed = %v, want 0", after.Totals.UnattributedISK)
	}

	if code := put(fmt.Sprintf(`{"type_id":%d,"sell_txn_ids":[2],"unit_cost":null}`, praxisTypeID)); code != 200 {
		t.Fatalf("remove returned %d", code)
	}
	if got := journalSince(t, s, userID, time.Time{}).Totals.UnattributedISK; got != 2400e6 {
		t.Errorf("unattributed after removing = %v, want it back", got)
	}
	for _, bad := range []string{`{"type_id":1,"sell_txn_ids":[]}`, `{"type_id":1,"sell_txn_ids":[2],"unit_cost":-1}`} {
		if code := put(bad); code != 400 {
			t.Errorf("%s returned %d, want 400", bad, code)
		}
	}
}

// Seven divisions whose wallets synced but whose corporation refuses its job
// list are one problem, and not an unsynced wallet.
func TestCorpJobsRefusalIsOneEntryWithAReason(t *testing.T) {
	database := openAPITestDB(t)
	s := &Server{db: database}
	const userID = "corp-roles"
	for div := 1; div <= 7; div++ {
		if _, err := database.UpsertCorpWalletTransactionsForUser(userID, 98000001, div, nil); err != nil {
			t.Fatal(err)
		}
	}
	refusal := errors.New(`corp industry: ESI 403: {"error":"Character does not have required role(s)"}`)
	s.recordSyncResult(userID, "corp:98000001", syncKindIndustry, refusal)

	filter := &db.WalletScopeFilter{IncludeAll: true}
	_, stale := s.walletMetaForFilter(userID, filter)
	if len(stale) != 1 {
		t.Fatalf("got %d entries, want 1: %+v", len(stale), stale)
	}
	e := stale[0]
	if e["wallet_key"] != "corp:98000001" || e["kind"] != "industry" || e["reason"] != "role" || e["recently_failed"] != true {
		t.Errorf("entry = %+v", e)
	}

	// Once somebody can read them, the entry and its reason both go.
	if _, err := database.UpsertCorpIndustryJobsForUser(userID, 98000001, nil); err != nil {
		t.Fatal(err)
	}
	s.recordSyncResult(userID, "corp:98000001", syncKindIndustry, nil)
	if _, stale := s.walletMetaForFilter(userID, filter); len(stale) != 0 {
		t.Errorf("still stale after a good read: %+v", stale)
	}
	if left, _ := database.WalletSyncErrorsForUser(userID); len(left) != 0 {
		t.Errorf("stored errors = %+v, want none", left)
	}
}

// A corporation the user has left can never sync again. It must not be reported
// as behind, and its trades must keep pricing later sales.
func TestFormerCorpIsNotReportedButKeepsItsTrades(t *testing.T) {
	database := openAPITestDB(t)
	s := &Server{db: database}
	const userID = "changed-corp"
	const oldCorp, newCorp = int32(98000001), int32(98000002)
	for _, c := range []int32{oldCorp, newCorp} {
		for div := 1; div <= 7; div++ {
			var txns []corp.CorpTransaction
			if c == oldCorp && div == 1 {
				txns = []corp.CorpTransaction{{TransactionID: 1, Date: daysAgo(60), TypeID: praxisTypeID, UnitPrice: 203e6, Quantity: 15, IsBuy: true}}
			}
			if _, err := database.UpsertCorpWalletTransactionsForUser(userID, int64(c), div, txns); err != nil {
				t.Fatal(err)
			}
		}
	}
	if _, err := database.UpsertCorpIndustryJobsForUser(userID, int64(newCorp), nil); err != nil {
		t.Fatal(err)
	}
	if _, err := database.UpsertWalletTransactionsForUser(userID, 1, []esi.WalletTransaction{
		{TransactionID: 2, Date: daysAgo(1), TypeID: praxisTypeID, UnitPrice: 240e6, Quantity: 15},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := database.UpsertIndustryJobsForUser(userID, 1, nil); err != nil {
		t.Fatal(err)
	}

	s.markFormerCorps(userID, map[int32]bool{newCorp: true})
	filter := &db.WalletScopeFilter{IncludeAll: true}
	if _, stale := s.walletMetaForFilter(userID, filter); len(stale) != 0 {
		t.Errorf("former corporation still reported: %+v", stale)
	}
	res := journalSince(t, s, userID, time.Now().UTC().AddDate(0, 0, -30))
	if len(res.Lots) != 1 || res.Lots[0].BuyUnitPrice != 203e6 {
		t.Errorf("lots = %+v, want the sale priced from the old corporation's purchase", res.Lots)
	}

	// Rejoining brings the report back.
	s.markFormerCorps(userID, map[int32]bool{oldCorp: true, newCorp: true})
	if _, stale := s.walletMetaForFilter(userID, filter); len(stale) != 1 {
		t.Errorf("after rejoining got %+v, want one entry", stale)
	}
}

type jobsReader struct {
	corp.CorpDataProvider
	jobs []corp.CorpIndustryJob
	err  error
}

func (r jobsReader) GetIndustryJobs() ([]corp.CorpIndustryJob, error) { return r.jobs, r.err }

func TestCorpIndustryJobsTriesEveryMember(t *testing.T) {
	refused := jobsReader{err: errors.New("ESI 403")}
	jobs, err := corpIndustryJobsFromAny([]corp.CorpDataProvider{refused, jobsReader{jobs: []corp.CorpIndustryJob{{JobID: 7}}}})
	if err != nil || len(jobs) != 1 {
		t.Errorf("got %v, %v; want the second member's job", jobs, err)
	}
	if _, err := corpIndustryJobsFromAny([]corp.CorpDataProvider{refused}); err == nil {
		t.Error("everyone refused but no error was returned")
	}
}

func TestSyncFailureReason(t *testing.T) {
	for msg, want := range map[string]string{
		"token: refresh failed": "login",
		`industry: ESI 403: {"error":"token is not valid for scope(s)"}`: "login",
		"corp txns: corp transactions div 1: ESI 403: forbidden":         "role",
		"wallet: ESI 502: bad gateway":                                   "other",
	} {
		if got := syncFailureReason(msg); got != want {
			t.Errorf("%q = %q, want %q", msg, got, want)
		}
	}
}
