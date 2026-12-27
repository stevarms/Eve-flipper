package api

import (
	"encoding/json"
	"fmt"
	"log"
	"math"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/sync/errgroup"

	"eve-flipper/internal/auth"
	"eve-flipper/internal/db"
	"eve-flipper/internal/engine"
	"eve-flipper/internal/esi"
)

// Positions answers one question per row: should I sell this today?
//
// Two sources feed it, and they are never merged:
//
//   - FIFO open positions derived from real ESI transactions by the trade
//     journal engine — everything bought (or manufactured) and not yet sold.
//   - Manual holdings the user typed in, for stock the transaction history
//     cannot see: loot, contract buys, corp hangar transfers, anything
//     acquired before the wallet history window.
//
// A type present in both appears as two rows. Averaging a guessed cost basis
// into a measured one would quietly corrupt the number the whole tab exists
// to show.

// PositionRow is one holding, priced.
type PositionRow struct {
	TypeID      int32   `json:"type_id"`
	TypeName    string  `json:"type_name"`
	Source      string  `json:"source"` // trade | manufacture | orphan | manual
	Qty         int64   `json:"qty"`
	AvgUnitCost float64 `json:"avg_unit_cost"`
	CostBasis   float64 `json:"cost_basis"`
	OldestDate  string  `json:"oldest_date,omitempty"`
	DaysHeld    int     `json:"days_held"`

	// Live pricing. MarketPrice is zero when the hub has no sell order for
	// the type, in which case the value/unrealized fields stay zero and the
	// UI shows "no price" rather than a fabricated loss.
	// Locations is where the holding physically sits, biggest pile first.
	// Empty means no asset coverage for this type -- a manual row, or a
	// character whose assets could not be read -- not an empty hangar.
	Locations []PositionLocation `json:"locations,omitempty"`

	// Phantom marks a holding the ledger believes in that nothing holds. Only
	// ever set when every asset source was read, so it is a statement about
	// your hangars rather than about our access to them.
	Phantom bool `json:"phantom,omitempty"`

	// LedgerQty is what the FIFO ledger thought you held, kept when the count
	// was corrected downward against your hangars. Zero when the two agreed.
	LedgerQty int64 `json:"ledger_qty,omitempty"`
	// Reconciled marks a row whose quantity and cost basis were rebuilt from
	// what is actually there. The difference is LedgerQty - Qty.
	Reconciled bool `json:"reconciled,omitempty"`
	// InUseQty is the part of LedgerQty - Qty that is not gone but in use: an
	// assembled ship, or fitted to / carried in one. Not stock, not a write-off.
	InUseQty int64 `json:"in_use_qty,omitempty"`
	// InUseNetProceeds is what the in-use units would fetch at the hub after
	// fees, so a liquidation total can still count them.
	InUseNetProceeds float64 `json:"in_use_net_proceeds,omitempty"`

	MarketPrice   float64 `json:"market_price"`
	MarketValue   float64 `json:"market_value"`
	NetProceeds   float64 `json:"net_proceeds"`
	UnrealizedISK float64 `json:"unrealized_isk"`
	UnrealizedPct float64 `json:"unrealized_pct"`

	// Already on the book?
	ListedQty   int64   `json:"listed_qty"`
	ListedPrice float64 `json:"listed_price"`

	// Manual-entry fields, zero/empty for derived rows.
	ManualID int64  `json:"manual_id,omitempty"`
	Note     string `json:"note,omitempty"`

	// --- Holding rule (holding_rules, keyed by type) ---
	//
	// The two reasons a thing you own is not for sale today. Both apply to
	// derived and manual rows alike, which is why they are keyed by type
	// rather than carried on the position.

	// TargetPrice is the unit price at or above which you want to sell.
	// Zero means the holding trades normally.
	TargetPrice float64 `json:"target_price,omitempty"`
	// TargetPercentile is the trailing-year percentile the target came from,
	// zero when it was typed in. TargetBasis is "percentile" or "manual".
	TargetPercentile float64 `json:"target_percentile,omitempty"`
	TargetBasis      string  `json:"target_basis,omitempty"`
	// TargetMet is whether the market has reached the target. False with a
	// target set is the "waiting" state; there is no third option, so the UI
	// never has to infer it from a price comparison of its own.
	TargetMet bool `json:"target_met,omitempty"`
	// TargetProgressPct is how far the current price has come toward the
	// target, 0-100, for the progress readout. Zero when there is no target
	// or no price to compare against.
	TargetProgressPct float64 `json:"target_progress_pct,omitempty"`

	// ReservedQty is units held back from trading entirely -- the ships you
	// actually fly. TradeableQty is Qty less that, and is what every
	// sell-side figure on this row is computed from.
	ReservedQty  int64 `json:"reserved_qty,omitempty"`
	TradeableQty int64 `json:"tradeable_qty"`

	// RuleNote is the holding rule's note, distinct from Note above, which
	// belongs to a manual entry.
	RuleNote string `json:"rule_note,omitempty"`
}

// PositionsResponse wraps the rows with the caveats the header has to state.
type PositionsResponse struct {
	Rows             []PositionRow `json:"rows"`
	PricingFailed    bool          `json:"pricing_failed"`
	OrdersFailed     bool          `json:"orders_failed"`
	// StockLevels is every stockpile minimum against what is there now, so the
	// page can say what is running low without opening Stockpiles.
	StockLevels []PositionStockLevel `json:"stock_levels,omitempty"`
	// PhantomCount is how many rows were withheld as stock the ledger still
	// believes in but no hangar holds. Reported so the omission is visible.
	PhantomCount int `json:"phantom_count"`
	// PhantomCostBasis is what those rows were contributing to the totals,
	// which is the part that was quietly inflating portfolio value.
	PhantomCostBasis float64 `json:"phantom_cost_basis"`
	// ReconciledCount is rows kept but corrected downward, and
	// ReconciledWriteOffISK the cost basis removed from the totals by those
	// corrections. Separate from the phantom figures because a row that shrank
	// is a different story from one that vanished.
	ReconciledCount      int     `json:"reconciled_count"`
	ReconciledWriteOffISK float64 `json:"reconciled_write_off_isk"`
	// AssetsFailed means at least one hangar could not be read, so a row with
	// no locations proves nothing. Without this flag a missing scope and
	// genuinely missing stock look identical.
	AssetsFailed bool `json:"assets_failed"`
	// InUseRows are holdings left out of Rows because every unit is in use
	// (your own ship, or fitted to it). Not stock, but still worth something,
	// so the capital review counts them apart from what is for sale.
	InUseRows []PositionRow `json:"in_use_rows,omitempty"`
	SalesTaxPercent  float64       `json:"sales_tax_percent"`
	BrokerFeePercent float64       `json:"broker_fee_percent"`
	TotalCostBasis   float64       `json:"total_cost_basis"`
	TotalMarketValue float64       `json:"total_market_value"`
	TotalUnrealized  float64       `json:"total_unrealized"`
	GeneratedAt      string        `json:"generated_at"`
}

// positionFees resolves the sell-side fee pair — the shared profile
// (fee_profile.go) overridden by query params, the same convention
// handleAuthOrderDesk uses.
//
// It resolves against a character rather than reading config directly so that
// unrealized P&L here is charged the same rates the trade journal charges the
// realized side. Reading config alone left this tab quoting a fee snapshot the
// character had long since trained out of.
func (s *Server) positionFees(userID string, characterID int64, r *http.Request) (salesTax, brokerFee float64) {
	return s.positionFeesWith(userID, characterID, positionFeeOverrideFromQuery(r))
}

// positionFeeOverride is the query-parameter override expressed without an
// http.Request, so the Today builder can reuse fee resolution. A nil field
// means "no override" — distinct from an override of zero, which is a legal
// rate at a citadel with no broker fee.
type positionFeeOverride struct {
	SalesTax  *float64
	BrokerFee *float64
}

func positionFeeOverrideFromQuery(r *http.Request) positionFeeOverride {
	var out positionFeeOverride
	if r == nil {
		return out
	}
	if v := r.URL.Query().Get("sales_tax"); v != "" {
		if f, err := strconv.ParseFloat(v, 64); err == nil && f >= 0 && f <= 100 {
			out.SalesTax = &f
		}
	}
	if v := r.URL.Query().Get("broker_fee"); v != "" {
		if f, err := strconv.ParseFloat(v, 64); err == nil && f >= 0 && f <= 100 {
			out.BrokerFee = &f
		}
	}
	return out
}

func (s *Server) positionFeesWith(userID string, characterID int64, over positionFeeOverride) (salesTax, brokerFee float64) {
	profile := s.resolveFeeProfile(userID, characterID)
	salesTax, brokerFee = profile.SalesTaxPercent, profile.BrokerFeePercent
	if over.SalesTax != nil {
		salesTax = *over.SalesTax
	}
	if over.BrokerFee != nil {
		brokerFee = *over.BrokerFee
	}
	return salesTax, brokerFee
}

// positionScopeFilter translates the character-scope convention used by the
// rail's scope picker (character_id=<id> / scope=all) into the wallet filter
// the journal archive speaks.
func positionScopeFilter(characterID int64, all bool, sessionCharID int64) *db.WalletScopeFilter {
	if all || (characterID <= 0 && sessionCharID <= 0) {
		return &db.WalletScopeFilter{IncludeAll: true}
	}
	id := characterID
	if id <= 0 {
		id = sessionCharID
	}
	return &db.WalletScopeFilter{IncludeCharacters: []int64{id}}
}

// collapsePositionsByType folds the engine's per-station open positions back
// into one row per type + source.
//
// The engine splits trade lots by station because the P&L projection needs a
// per-station cost basis. This tab has no station column, so two rows for the
// same item would read as a duplicate rather than as two locations. Adding that
// column is the better answer; until then, collapse.
func collapsePositionsByType(in []engine.JournalOpenPosition) []engine.JournalOpenPosition {
	type key struct {
		typeID int32
		source engine.LotSource
	}
	order := make([]key, 0, len(in))
	agg := make(map[key]*engine.JournalOpenPosition, len(in))
	for _, p := range in {
		if p.Qty <= 0 {
			continue
		}
		k := key{typeID: p.TypeID, source: p.Source}
		cur, ok := agg[k]
		if !ok {
			merged := p
			// Location is meaningless once stations are merged; leaving a
			// single station's id here would mislabel the whole row.
			merged.LocationID = 0
			merged.LocationName = ""
			agg[k] = &merged
			order = append(order, k)
			continue
		}
		cur.Qty += p.Qty
		cur.CostBasis += p.CostBasis
		if p.OldestDate != "" && (cur.OldestDate == "" || p.OldestDate < cur.OldestDate) {
			cur.OldestDate = p.OldestDate
		}
	}
	out := make([]engine.JournalOpenPosition, 0, len(order))
	for _, k := range order {
		p := agg[k]
		if p.Qty > 0 {
			p.AvgUnitCost = p.CostBasis / float64(p.Qty)
		}
		out = append(out, *p)
	}
	return out
}

func (s *Server) handleAuthPositions(w http.ResponseWriter, r *http.Request) {
	userID := userIDFromRequest(r)
	if userID == "" {
		writeError(w, http.StatusUnauthorized, "not logged in")
		return
	}

	characterID, allScope, err := parseAuthScope(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	// ?include_phantom=1 brings back stock the ledger believes in but no
	// hangar holds -- for reconciling the ledger, not for trading from.
	includePhantom := r.URL.Query().Get("include_phantom") == "1"
	group := parseCharacterIDsFilter(r)
	override := positionFeeOverrideFromQuery(r)

	// The last answer is kept for the plain scopes, so the page can show it at
	// once (?stored=1) while a fresh one is fetched behind it.
	storeKind := ""
	if group == nil && !includePhantom && override == (positionFeeOverride{}) {
		storeKind = positionsStoreKind(characterID, allScope)
	}
	if r.URL.Query().Get("stored") == "1" {
		if storeKind != "" && s.db != nil {
			if payload, _, ok := s.db.GetAdvisorRun(userID, storeKind); ok && json.Valid([]byte(payload)) {
				writeJSON(w, json.RawMessage(payload))
				return
			}
		}
		writeJSON(w, nil)
		return
	}

	resp, err := s.buildPositions(userID, characterID, allScope, group, override, includePhantom)
	if err != nil {
		writeStatusError(w, err)
		return
	}
	// A page with no prices would be a worse first paint than an older one.
	if storeKind != "" && !resp.PricingFailed {
		s.saveAdvisorRun(userID, storeKind, resp.GeneratedAt, resp)
	}
	writeJSON(w, resp)
}

func positionsStoreKind(characterID int64, all bool) string {
	switch {
	case all:
		return "positions:all"
	case characterID > 0:
		return fmt.Sprintf("positions:%d", characterID)
	default:
		return "" // "whoever is active", which can change between two reads
	}
}

// buildPositions is the positions payload without the HTTP wrapper, so the
// Today work order can ask "what am I holding, and is it in profit" without
// going back out through the network.
func (s *Server) buildPositions(
	userID string,
	characterID int64,
	allScope bool,
	group map[int64]bool,
	feeOverride positionFeeOverride,
	includePhantom bool,
) (PositionsResponse, error) {
	// Manual rows are readable with no EVE session at all — that is the
	// whole point of them, and it keeps the tab useful before SSO.
	manual := []db.ManualPosition{}
	if s.db != nil {
		manual = s.db.GetManualPositionsForUser(userID)
	}

	// Derived rows need a session. Absent one, the manual rows still render.
	var derived []engine.JournalOpenPosition
	var sessionCharID int64
	sessions, sessErr := s.authSessionsForScope(group, userID, characterID, allScope, true)
	// Hangars and orders do not depend on what is held, so both start now and
	// run behind the ledger work instead of after it.
	var assets ownedAssetRead
	var orders sellOrderRead
	var reads sync.WaitGroup
	if sessErr == nil && len(sessions) > 0 && s.esi != nil && s.sessions != nil {
		reads.Go(func() { assets.indexes, assets.complete = s.loadOwnedAssetIndexes(userID, sessions) })
		reads.Go(func() { orders = s.fetchListedSellQuantities(userID, sessions) })
	}
	if sessErr == nil && len(sessions) > 0 {
		sessionCharID = sessions[0].CharacterID
		filter := positionScopeFilter(characterID, allScope, sessionCharID)
		result, jErr := s.loadTradeJournalResultFor(userID, filter, time.Time{}, engine.FIFOModeStrictDate, journalFeeRates{})
		if jErr != nil {
			log.Printf("[POSITIONS] journal compute: %v", jErr)
		} else if result != nil {
			derived = collapsePositionsByType(result.OpenPositions)
		}
	}

	// After the session lookup: the fee profile needs a character to read
	// skills from, and sessionCharID is the one whose positions these are.
	feeCharID := characterID
	if feeCharID <= 0 {
		feeCharID = sessionCharID
	}
	salesTax, brokerFee := s.positionFeesWith(userID, feeCharID, feeOverride)

	rows := make([]PositionRow, 0, len(derived)+len(manual))
	for _, p := range derived {
		if p.Qty <= 0 {
			continue
		}
		rows = append(rows, PositionRow{
			TypeID:      p.TypeID,
			TypeName:    p.TypeName,
			Source:      string(p.Source),
			Qty:         p.Qty,
			AvgUnitCost: p.AvgUnitCost,
			CostBasis:   p.CostBasis,
			OldestDate:  p.OldestDate,
		})
	}
	for _, m := range manual {
		rows = append(rows, PositionRow{
			TypeID:      m.TypeID,
			TypeName:    m.TypeName,
			Source:      "manual",
			Qty:         m.Quantity,
			AvgUnitCost: m.UnitCost,
			CostBasis:   m.UnitCost * float64(m.Quantity),
			OldestDate:  m.AcquiredAt,
			ManualID:    m.ID,
			TargetPrice: m.TargetPrice,
			Note:        m.Note,
		})
	}

	if len(rows) == 0 {
		reads.Wait()
		return PositionsResponse{
			Rows:             []PositionRow{},
			StockLevels:      s.positionStockLevels(userID, assets.indexes),
			AssetsFailed:     len(sessions) > 0 && !assets.complete,
			OrdersFailed:     orders.failed,
			SalesTaxPercent:  salesTax,
			BrokerFeePercent: brokerFee,
			GeneratedAt:      time.Now().UTC().Format(time.RFC3339),
		}, nil
	}

	s.fillPositionNames(rows)

	typeIDs := make([]int32, 0, len(rows))
	seen := make(map[int32]bool, len(rows))
	for _, row := range rows {
		if row.TypeID > 0 && !seen[row.TypeID] {
			seen[row.TypeID] = true
			typeIDs = append(typeIDs, row.TypeID)
		}
	}
	prices, pricingFailed := s.fetchHubSellPrices(typeIDs)
	reads.Wait()
	s.mu.RLock()
	sdeForAssets := s.sdeData.Load()
	s.mu.RUnlock()
	locations, inUse, assetsComplete := s.buildPositionLocations(assets.indexes, assets.complete, sdeForAssets, seen)

	now := time.Now().UTC()
	resp := PositionsResponse{
		PricingFailed:    pricingFailed,
		OrdersFailed:     orders.failed,
		StockLevels:      s.positionStockLevels(userID, assets.indexes),
		// No sessions at all is not an asset failure -- manual-only rows are a
		// supported state, and flagging it would put a warning on a page that
		// is working exactly as intended.
		AssetsFailed: len(sessions) > 0 && !assetsComplete,
		SalesTaxPercent:  salesTax,
		BrokerFeePercent: brokerFee,
		GeneratedAt:      now.Format(time.RFC3339),
	}

	keepRate := 1.0 - (salesTax+brokerFee)/100.0
	if keepRate < 0 {
		keepRate = 0
	}
	for i := range rows {
		row := &rows[i]
		row.DaysHeld = daysSince(row.OldestDate, now)
		row.ListedQty = orders.qty[row.TypeID]
		row.Locations = locations[row.TypeID]
		row.ListedPrice = orders.price[row.TypeID]

		reconcilePositionRow(row, assetsComplete, inUse[row.TypeID])
		if px, ok := prices[row.TypeID]; ok && px > 0 {
			row.MarketPrice = px
			row.MarketValue = px * float64(row.Qty)
			// A position is not in profit until it clears the sell-side
			// broker fee and sales tax, so unrealized is stated net.
			row.NetProceeds = row.MarketValue * keepRate
			row.UnrealizedISK = row.NetProceeds - row.CostBasis
			row.InUseNetProceeds = px * float64(row.InUseQty) * keepRate
			if row.CostBasis > 0 {
				row.UnrealizedPct = row.UnrealizedISK / row.CostBasis * 100
			}
		}
		if row.Phantom {
			// Kept out of the totals as well as the list. Leaving the cost
			// basis in would keep inflating portfolio value by stock that does
			// not exist, which is the more expensive half of the problem.
			//
			// Reported under the phantom figures rather than the reconciled
			// ones: a row that went to zero is withheld, not corrected, and
			// counting it in both would double-report the same ISK.
			resp.PhantomCount++
			resp.PhantomCostBasis += row.AvgUnitCost * float64(row.LedgerQty)
			// Cleared so the row cannot also be reported as merely corrected:
			// it was withheld, and counting it in both figures would
			// double-report the same ISK.
			row.Reconciled = false
			continue
		}
		if row.Reconciled {
			resp.ReconciledCount++
			resp.ReconciledWriteOffISK += row.AvgUnitCost * float64(row.LedgerQty-row.Qty-row.InUseQty)
		}
		if row.Qty <= 0 {
			// Everything left is in use (your own ship, or fitted to it): not
			// stock, so nothing to total or list.
			continue
		}
		resp.TotalCostBasis += row.CostBasis
		resp.TotalMarketValue += row.MarketValue
		resp.TotalUnrealized += row.UnrealizedISK
	}

	// Dropped rather than flagged-and-shown: a list you have to mentally filter
	// is not a list. The count and cost basis are reported so the omission is
	// visible, and includePhantom brings them back for anyone reconciling.
	//
	// Rows wholly in use are dropped either way: they are not missing, they
	// are being flown.
	{
		kept := rows[:0]
		for _, row := range rows {
			switch {
			case row.Qty > 0 || (row.Phantom && includePhantom):
				kept = append(kept, row)
			case row.InUseQty > 0:
				resp.InUseRows = append(resp.InUseRows, row)
			}
		}
		rows = kept
	}

	applyHoldingRules(rows, s.holdingRulesFor(userID))

	// Biggest unrealized swing first — the rows worth a decision today.
	sort.SliceStable(rows, func(i, j int) bool {
		return math.Abs(rows[i].UnrealizedISK) > math.Abs(rows[j].UnrealizedISK)
	})
	resp.Rows = rows
	return resp, nil
}

// fillPositionNames backfills type names from the SDE. FIFO rows usually
// carry one already; manual rows only do if the client resolved the name.
func (s *Server) fillPositionNames(rows []PositionRow) {
	s.mu.RLock()
	sdeData := s.sdeData.Load()
	s.mu.RUnlock()
	if sdeData == nil {
		return
	}
	for i := range rows {
		if rows[i].TypeName != "" {
			continue
		}
		if t, ok := sdeData.Types[rows[i].TypeID]; ok {
			rows[i].TypeName = t.Name
		}
	}
}

// ownedAssetRead is what loadOwnedAssetIndexes returned, kept for later.
type ownedAssetRead struct {
	indexes  []positionAssetIndex
	complete bool
}

// sellOrderRead is the user's open sell orders per type: units still listed, the
// cheapest price among them, and whether some character could not be read.
type sellOrderRead struct {
	qty    map[int32]int64
	price  map[int32]float64
	failed bool
}

// fetchListedSellQuantities sums the user's open sell orders per type so a row
// can say "already listed ×N" instead of prompting a duplicate listing. It never
// errors the request: a missing orders fetch degrades the column, not the page.
func (s *Server) fetchListedSellQuantities(userID string, sessions []*auth.Session) sellOrderRead {
	out := sellOrderRead{qty: map[int32]int64{}, price: map[int32]float64{}}
	var mu sync.Mutex
	var g errgroup.Group
	g.SetLimit(ownedAssetFetchLimit)
	for _, sess := range sessions {
		g.Go(func() error {
			token, err := s.sessions.EnsureValidTokenForUserCharacter(s.sso, userID, sess.CharacterID)
			var orders []esi.CharacterOrder
			if err == nil {
				orders, err = s.esi.GetCharacterOrders(sess.CharacterID, token)
			}
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				out.failed = true
				return nil
			}
			for _, o := range orders {
				if o.IsBuyOrder {
					continue
				}
				out.qty[o.TypeID] += int64(o.VolumeRemain)
				if cur, ok := out.price[o.TypeID]; !ok || o.Price < cur {
					out.price[o.TypeID] = o.Price
				}
			}
			return nil
		})
	}
	_ = g.Wait()
	return out
}

// daysSince parses the loosely-typed date strings both sources produce
// (RFC3339 from ESI, plain dates from hand entry) and returns whole days held.
func daysSince(date string, now time.Time) int {
	date = strings.TrimSpace(date)
	if date == "" {
		return 0
	}
	for _, layout := range []string{time.RFC3339, "2006-01-02T15:04:05", "2006-01-02"} {
		if t, err := time.Parse(layout, date); err == nil {
			d := int(now.Sub(t).Hours() / 24)
			if d < 0 {
				return 0
			}
			return d
		}
	}
	return 0
}

func (s *Server) handleAuthPositionSave(w http.ResponseWriter, r *http.Request) {
	userID := userIDFromRequest(r)
	if userID == "" || s.db == nil {
		writeError(w, http.StatusUnauthorized, "not logged in")
		return
	}
	var body db.ManualPosition
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid body: "+err.Error())
		return
	}
	if body.TypeName == "" {
		s.mu.RLock()
		sdeData := s.sdeData.Load()
		s.mu.RUnlock()
		if sdeData != nil {
			if t, ok := sdeData.Types[body.TypeID]; ok {
				body.TypeName = t.Name
			}
		}
	}
	saved, err := s.db.SaveManualPositionForUser(userID, body)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, saved)
}

func (s *Server) handleAuthPositionDelete(w http.ResponseWriter, r *http.Request) {
	userID := userIDFromRequest(r)
	if userID == "" || s.db == nil {
		writeError(w, http.StatusUnauthorized, "not logged in")
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("invalid position id %q", r.PathValue("id")))
		return
	}
	if err := s.db.DeleteManualPositionForUser(userID, id); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, map[string]any{"ok": true})
}

// holdingRulesFor reads the user's per-type selling constraints.
func (s *Server) holdingRulesFor(userID string) map[int32]db.HoldingRule {
	if s.db == nil {
		return map[int32]db.HoldingRule{}
	}
	return s.db.GetHoldingRules(userID)
}

// applyHoldingRules stamps each row with its rule and derives the two figures
// that depend on it.
//
// TradeableQty is always set, rule or not, so every consumer can read one
// field instead of remembering to subtract. That matters because the
// subtraction is the whole point: a position of six Gnosis with two reserved
// is a position of four as far as selling is concerned, and a caller that
// forgets would quietly advise selling the ships being flown.
func applyHoldingRules(rows []PositionRow, rules map[int32]db.HoldingRule) {
	for i := range rows {
		row := &rows[i]
		row.TradeableQty = row.Qty

		rule, ok := rules[row.TypeID]
		if !ok {
			continue
		}

		if rule.ReservedQty > 0 {
			row.ReservedQty = rule.ReservedQty
			row.TradeableQty = row.Qty - rule.ReservedQty
			if row.TradeableQty < 0 {
				// Reserved more than is held: the position shrank since the
				// rule was set. Nothing is for sale, which is the safe read.
				row.TradeableQty = 0
			}
		}

		row.RuleNote = rule.Note
		if rule.TargetPrice <= 0 {
			continue
		}
		row.TargetPrice = rule.TargetPrice
		row.TargetPercentile = rule.TargetPercentile
		row.TargetBasis = rule.TargetBasis
		if row.MarketPrice > 0 {
			row.TargetMet = row.MarketPrice >= rule.TargetPrice
			row.TargetProgressPct = clampPercent(row.MarketPrice / rule.TargetPrice * 100)
		}
	}
}

func clampPercent(v float64) float64 {
	if math.IsNaN(v) || v < 0 {
		return 0
	}
	if v > 100 {
		return 100
	}
	return v
}

// reconcilePositionRow corrects one holding's count against what is actually
// held, and marks it phantom when nothing is.
//
// Assets are ground truth for how much you have; the ledger is ground truth for
// what a unit cost. Believing the ledger's quantity is how a row comes to report
// 510 of something you own two of, and prices all 510 into portfolio value.
//
// The ledger reaches that state honestly: it sees production and purchases, and
// only the disposals that landed in the archive. Output consumed as an industry
// material, reprocessed, or sold before tracking began all leave stock it still
// believes in.
//
// Does nothing unless every asset source was read. A partial read cannot
// distinguish "sold" from "in a hangar we could not see", and guessing in that
// state would delete real holdings.
//
// inUse is how many units of the type are assembled ships or aboard one. They
// leave the sellable count like sold stock does, but they are not missing: a
// row that is entirely in use is dropped quietly rather than called a phantom,
// and only the unexplained remainder counts as a correction.
func reconcilePositionRow(row *PositionRow, assetsComplete bool, inUse int64) {
	// Manual rows were typed in by hand and never claimed to be in a hangar,
	// so there is nothing to reconcile them against.
	if !assetsComplete || row.Source == "manual" {
		return
	}

	var inHangars int64
	for _, l := range row.Locations {
		inHangars += l.Qty
	}
	// Stock in a sell order is added back before comparing. Listing an item
	// removes it from the hangar and from /assets, so without this every
	// fully-listed holding would read as gone -- the exact opposite of the
	// truth, on the tab whose job includes telling you what is on the market.
	have := inHangars + row.ListedQty

	// Only ever downward. Holding more than the ledger knows about is untracked
	// stock with no cost basis to price it by, and inventing one would corrupt
	// the number this tab exists to show.
	if have < row.Qty {
		shortfall := row.Qty - have
		row.InUseQty = min(max(inUse, 0), shortfall)
		row.LedgerQty = row.Qty
		row.Reconciled = shortfall > row.InUseQty
		row.Qty = have
		// Unit cost is per-unit and survives untouched; the basis is rebuilt
		// from it so the two cannot disagree.
		row.CostBasis = row.AvgUnitCost * float64(have)
	}
	row.Phantom = row.Qty <= 0 && row.InUseQty == 0
}
