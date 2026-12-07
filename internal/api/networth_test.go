package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"eve-flipper/internal/engine"
)

func TestNetWorthStoredSnapshotHonoursCorpExclusion(t *testing.T) {
	database := openAPITestDB(t)
	userID := "u-networth"
	srv := newAuthedIndustryTestServer(t, database, userID)

	detail := netWorthDetail{NetWorth: engine.NetWorth{
		TotalISK: 1300,
		Holders: []engine.NetWorthHolder{
			{Kind: "character", ID: 1, Name: "Pilot", Included: true, WalletISK: 100, TotalISK: 100},
			{Kind: "corporation", ID: 98000001, Name: "Home Corp", Included: true, WalletISK: 1000, TotalISK: 1000},
			{Kind: "corporation", ID: 98000002, Name: "Public Corp", Included: true, AssetsISK: 200, TotalISK: 200},
		},
	}}
	raw, _ := json.Marshal(detail)
	if err := database.UpsertNetWorthSnapshot(userID, time.Now(), detail.NetWorth.TotalISK, string(raw)); err != nil {
		t.Fatal(err)
	}

	put := requestWithUserID(http.MethodPut, "/api/auth/networth/settings", strings.NewReader(`{"excluded_corporation_ids":[98000002]}`), userID)
	rec := httptest.NewRecorder()
	srv.handleAuthNetWorthSettings(rec, put)
	if rec.Code != http.StatusOK {
		t.Fatalf("settings: %d %s", rec.Code, rec.Body.String())
	}

	rec = httptest.NewRecorder()
	srv.handleAuthNetWorth(rec, requestWithUserID(http.MethodGet, "/api/auth/networth", nil, userID))
	if rec.Code != http.StatusOK {
		t.Fatalf("get: %d %s", rec.Code, rec.Body.String())
	}
	var resp netWorthResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if resp.Status != "stored" || resp.NetWorth == nil {
		t.Fatalf("status = %q, networth = %v", resp.Status, resp.NetWorth)
	}
	if resp.NetWorth.TotalISK != 1100 || resp.NetWorth.Breakdown.WalletsISK != 1100 || resp.NetWorth.Breakdown.AssetsISK != 0 {
		t.Fatalf("excluded corp still counted: total=%v breakdown=%+v", resp.NetWorth.TotalISK, resp.NetWorth.Breakdown)
	}
	if resp.NetWorth.Holders[2].Included {
		t.Fatalf("Public Corp should be marked excluded: %+v", resp.NetWorth.Holders[2])
	}
	if len(resp.History) != 1 || len(resp.Excluded) != 1 {
		t.Fatalf("history=%v excluded=%v", resp.History, resp.Excluded)
	}

	rec = httptest.NewRecorder()
	srv.handleAuthNetWorth(rec, requestWithUserID(http.MethodGet, "/api/auth/networth", nil, "someone-else"))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("logged-out user: %d", rec.Code)
	}
}
