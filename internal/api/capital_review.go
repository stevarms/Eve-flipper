package api

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"eve-flipper/internal/engine"
)

// capital_review.go — GET /api/auth/capital/review.
//
// "Where is my ISK, and is it earning its keep?" Reuses the positions view
// for what is held and what it cost, the order desk for escrow, and the
// cached price-history reductions (percentiles, trend, recovery record) the
// holding rules already use. The engine does the judging.

// capitalReviewDerivedWorkers bounds concurrent history lookups. Each is a
// SQLite cache read, and on a miss one ESI history call.
const capitalReviewDerivedWorkers = 6

type capitalReviewResponse struct {
	engine.CapitalReview
	Warnings    []string `json:"warnings,omitempty"`
	GeneratedAt string   `json:"generated_at"`
}

func (s *Server) handleAuthCapitalReview(w http.ResponseWriter, r *http.Request) {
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
	var hurdle float64
	if raw := r.URL.Query().Get("hurdle_pct_day"); raw != "" {
		if v, perr := strconv.ParseFloat(raw, 64); perr == nil && v > 0 && v <= 20 {
			hurdle = v
		}
	}
	resp, err := s.buildCapitalReview(r.Context(), userID, characterID, allScope, parseCharacterIDsFilter(r), hurdle)
	if err != nil {
		writeStatusError(w, err)
		return
	}
	writeJSON(w, resp)
}

// buildCapitalReview is the review without the HTTP wrapper, so the advisor
// can call it as a tool.
func (s *Server) buildCapitalReview(
	ctx context.Context,
	userID string,
	characterID int64,
	allScope bool,
	group map[int64]bool,
	hurdleOverride float64,
) (capitalReviewResponse, error) {
	sessions, err := s.authSessionsForScope(group, userID, characterID, allScope, true)
	if err != nil {
		return capitalReviewResponse{}, authScopeStatusError(err)
	}

	in := engine.CapitalReviewInput{
		HurdleOverridePctDay: hurdleOverride,
		MeasuredReturnPctDay: s.storedMeasuredReturn(userID),
	}
	var warnings []string
	var mu sync.Mutex
	warn := func(msg string) {
		mu.Lock()
		warnings = append(warnings, msg)
		mu.Unlock()
	}

	var wg sync.WaitGroup
	var sellOrders []engine.OrderDeskOrder

	// Escrow and sell orders: ESI-bound, runs alongside everything else.
	wg.Add(1)
	go func() {
		defer wg.Done()
		opt := orderDeskBuildOptions{SalesTaxPercent: 8.0, BrokerFeePercent: 1.0, TargetETADays: 3.0, MinMarginPercent: 3.0}
		if cfg := s.loadConfigForUser(userID); cfg != nil {
			if cfg.SalesTaxPercent > 0 {
				opt.SalesTaxPercent = cfg.SalesTaxPercent
			}
			if cfg.BrokerFeePercent > 0 {
				opt.BrokerFeePercent = cfg.BrokerFeePercent
			}
		}
		desk, deskErr := s.buildOrderDesk(ctx, userID, characterID, allScope, group, opt)
		if deskErr != nil {
			log.Printf("[CAPITAL] order desk: %v", deskErr)
			warn("Open orders could not be read; escrow is missing from the total.")
			return
		}
		var buy, sell float64
		for _, o := range desk.Orders {
			if o.IsBuyOrder {
				buy += o.Notional
			} else {
				sell += o.Notional
			}
		}
		mu.Lock()
		in.BuyOrderISK, in.SellOrderISK = buy, sell
		for _, o := range desk.Orders {
			if !o.IsBuyOrder {
				sellOrders = append(sellOrders, o)
			}
		}
		mu.Unlock()
	}()

	// Wallet balances.
	wg.Add(1)
	go func() {
		defer wg.Done()
		if s.esi == nil {
			return
		}
		var total float64
		for _, sess := range sessions {
			token, tokErr := s.sessions.EnsureValidTokenForUserCharacter(s.sso, userID, sess.CharacterID)
			if tokErr != nil {
				warn("Wallet unreadable for " + sess.CharacterName + ".")
				continue
			}
			bal, balErr := s.esi.GetWalletBalance(sess.CharacterID, token)
			if balErr != nil {
				warn("Wallet unreadable for " + sess.CharacterName + ".")
				continue
			}
			total += bal
		}
		mu.Lock()
		in.WalletISK = total
		mu.Unlock()
	}()

	// Holdings, then their price histories.
	pos, posErr := s.buildPositions(userID, characterID, allScope, group, positionFeeOverride{}, false)
	if posErr != nil {
		wg.Wait()
		return capitalReviewResponse{}, posErr
	}
	if pos.PricingFailed {
		warn("Hub prices could not be fetched; holdings show no value.")
	}
	holdings := make([]engine.CapitalHolding, 0, len(pos.Rows)+len(pos.InUseRows))
	for _, p := range pos.Rows {
		holdings = append(holdings, capitalHoldingFromPosition(p))
	}
	for _, p := range pos.InUseRows {
		holdings = append(holdings, capitalHoldingFromPosition(p))
	}
	wg.Wait()
	holdings = addUntrackedStock(holdings, sellOrders)
	s.fillMissingTypeNames(holdings)
	s.fillCapitalDerived(ctx, holdings)
	in.Holdings = holdings

	return capitalReviewResponse{
		CapitalReview: engine.BuildCapitalReview(in),
		Warnings:      warnings,
		GeneratedAt:   time.Now().UTC().Format(time.RFC3339),
	}, nil
}

// capitalHoldingFromPosition folds a position's in-use units (your own ships
// and their fittings) back into the holding, marked as such: they count toward
// what you are worth, never toward what to sell.
func capitalHoldingFromPosition(p PositionRow) engine.CapitalHolding {
	return engine.CapitalHolding{
		TypeID: p.TypeID, TypeName: p.TypeName,
		Qty: p.Qty + p.InUseQty, TradeableQty: p.TradeableQty, InUseQty: p.InUseQty,
		CostBasis: p.CostBasis + p.AvgUnitCost*float64(p.InUseQty), DaysHeld: p.DaysHeld,
		MarketPrice: p.MarketPrice,
		MarketValue: p.MarketValue + p.MarketPrice*float64(p.InUseQty),
		NetProceeds: p.NetProceeds + p.InUseNetProceeds,
		ListedQty:   p.ListedQty, TargetPrice: p.TargetPrice,
		ReservedQty: p.ReservedQty, RuleNote: p.RuleNote,
		Locations: capitalLocations(p.Locations),
	}
}

// fillCapitalDerived looks up each distinct type's history reductions at the
// hub region, a bounded number at a time. Types are deduplicated because
// positions keep trade and manual rows of the same item apart.
func (s *Server) fillCapitalDerived(ctx context.Context, holdings []engine.CapitalHolding) {
	byType := map[int32]engine.MarketDerived{}
	var types []int32
	for _, h := range holdings {
		if _, seen := byType[h.TypeID]; !seen && h.MarketPrice > 0 {
			byType[h.TypeID] = engine.MarketDerived{}
			types = append(types, h.TypeID)
		}
	}
	var mu sync.Mutex
	sem := make(chan struct{}, capitalReviewDerivedWorkers)
	var wg sync.WaitGroup
	for _, typeID := range types {
		if ctx.Err() != nil {
			break
		}
		wg.Add(1)
		sem <- struct{}{}
		go func(id int32) {
			defer wg.Done()
			defer func() { <-sem }()
			d := s.marketDerivedFor(stockpilePriceRegionID, id)
			mu.Lock()
			byType[id] = d
			mu.Unlock()
		}(typeID)
	}
	wg.Wait()
	for i := range holdings {
		holdings[i].Derived = byType[holdings[i].TypeID]
	}
}

// storedMeasuredReturn reads the user's realized return on capital from the
// last Today plan, which already measured it from the trade journal. Zero
// when there is no plan, it is too old, or the rate was not measured.
func (s *Server) storedMeasuredReturn(userID string) float64 {
	if s.db == nil {
		return 0
	}
	payload, generatedAt, ok := s.db.GetTodayPlan(userID)
	if !ok {
		return 0
	}
	if built, err := time.Parse(time.RFC3339, generatedAt); err != nil || time.Since(built) > 14*24*time.Hour {
		return 0
	}
	var plan engine.TodayPlan
	if err := json.Unmarshal([]byte(payload), &plan); err != nil {
		return 0
	}
	if !plan.Performance.Measured || plan.Performance.ReturnPctPerDay <= 0 {
		return 0
	}
	return plan.Performance.ReturnPctPerDay
}

func capitalLocations(in []PositionLocation) []engine.CapitalLocation {
	if len(in) == 0 {
		return nil
	}
	out := make([]engine.CapitalLocation, len(in))
	for i, l := range in {
		out[i] = engine.CapitalLocation{
			Qty: l.Qty, LocationName: l.LocationName, ContainerName: l.ContainerName,
			Flag: l.Flag, CharacterName: l.CharacterName,
		}
	}
	return out
}

// addUntrackedStock counts what the trade history cannot see.
//
// Positions only knows units it saw bought or built, and reconciles that count
// downward against hangars -- never upward, because extra units have no cost
// basis. For a capital review that is the wrong half: stock bought before the
// wallet archive began is just as much tied-up ISK. So:
//
//   - a type whose hangars plus sell orders hold more than the ledger knows
//     gets the extra as untracked units on its first row, at the same hub price;
//   - a type on sell orders with no position at all becomes an untracked row,
//     valued at what the orders would net if they filled.
func addUntrackedStock(holdings []engine.CapitalHolding, sellOrders []engine.OrderDeskOrder) []engine.CapitalHolding {
	type typeAgg struct {
		first     int
		ledgerQty int64
	}
	byType := map[int32]*typeAgg{}
	for i, h := range holdings {
		if a, ok := byType[h.TypeID]; ok {
			a.ledgerQty += h.Qty
			continue
		}
		byType[h.TypeID] = &typeAgg{first: i, ledgerQty: h.Qty}
	}
	for _, a := range byType {
		h := &holdings[a.first]
		var inHangars int64
		for _, l := range h.Locations {
			inHangars += l.Qty
		}
		extra := inHangars + h.ListedQty - a.ledgerQty
		if extra <= 0 || h.Qty <= 0 || h.MarketPrice <= 0 {
			continue
		}
		keep := 0.0
		if h.MarketValue > 0 {
			keep = h.NetProceeds / h.MarketValue
		}
		h.Qty += extra
		h.TradeableQty += extra
		h.UntrackedQty += extra
		h.MarketValue = h.MarketPrice * float64(h.Qty)
		h.NetProceeds = h.MarketValue * keep
	}

	type orderAgg struct {
		name  string
		qty   int64
		net   float64
		gross float64
	}
	orphan := map[int32]*orderAgg{}
	var order []int32
	for _, o := range sellOrders {
		if _, held := byType[o.TypeID]; held || o.VolumeRemain <= 0 {
			continue
		}
		a, ok := orphan[o.TypeID]
		if !ok {
			a = &orderAgg{name: o.TypeName}
			orphan[o.TypeID] = a
			order = append(order, o.TypeID)
		}
		a.qty += int64(o.VolumeRemain)
		a.net += o.NetNotional
		a.gross += o.Notional
	}
	for _, typeID := range order {
		a := orphan[typeID]
		if a.net <= 0 {
			a.net = a.gross // net unknown: gross overstates by the fees, but zero would hide the ISK
		}
		holdings = append(holdings, engine.CapitalHolding{
			TypeID: typeID, TypeName: a.name,
			Qty: a.qty, TradeableQty: a.qty, UntrackedQty: a.qty, ListedQty: a.qty,
			MarketPrice: a.gross / float64(a.qty), MarketValue: a.gross, NetProceeds: a.net,
		})
	}
	return holdings
}

// fillMissingTypeNames names holdings whose type is newer than the loaded
// SDE (they arrive empty or as "Type #<id>") from ESI's public type lookup,
// which the client caches. Unresolvable ones keep the "Type #<id>" form.
func (s *Server) fillMissingTypeNames(holdings []engine.CapitalHolding) {
	if s.esi == nil {
		return
	}
	for i := range holdings {
		name := strings.TrimSpace(holdings[i].TypeName)
		if name != "" && !strings.HasPrefix(name, "Type #") {
			continue
		}
		if n := strings.TrimSpace(s.esi.TypeName(holdings[i].TypeID)); n != "" {
			holdings[i].TypeName = n
		} else if name == "" {
			holdings[i].TypeName = fmt.Sprintf("Type #%d", holdings[i].TypeID)
		}
	}
}
