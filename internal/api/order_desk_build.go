package api

import (
	"context"
	"fmt"
	"log"
	"math"
	"net/http"
	"strconv"
	"strings"
	"sync"

	"eve-flipper/internal/engine"
	"eve-flipper/internal/esi"
)

// order_desk_build.go — the order desk as a function rather than a handler.
//
// Building the desk is the most expensive authenticated thing the app does:
// every character's orders, then an ESI order book and price history per
// (region, type) pair, plus a full FIFO journal pass for cost basis. Two
// callers now want that payload — the Orders tab via GET /api/auth/orders/desk
// and the Today work order — and neither should own the fan-out.
//
// The handler keeps only what a handler is for: reading query parameters and
// turning an error into a status code.

// statusError carries the HTTP status a failure should surface as, so a
// builder can report "not logged in" without importing the handler's
// judgement about what that means.
type statusError struct {
	status int
	msg    string
}

func (e statusError) Error() string { return e.msg }

// Status returns the HTTP status to respond with, defaulting to 500.
func (e statusError) Status() int {
	if e.status == 0 {
		return http.StatusInternalServerError
	}
	return e.status
}

// writeStatusError responds with err's own status when it carries one, and
// 500 otherwise.
func writeStatusError(w http.ResponseWriter, err error) {
	if se, ok := err.(statusError); ok {
		writeError(w, se.Status(), se.msg)
		return
	}
	writeError(w, http.StatusInternalServerError, err.Error())
}

type orderDeskBuildOptions struct {
	SalesTaxPercent    float64
	BrokerFeePercent   float64
	TargetETADays      float64
	MinMarginPercent   float64
	LowballDiscountPct float64
	RepriceJumpPct     float64
}

// buildOrderDesk fetches every input the desk needs and computes it.
//
// allScope tolerates a per-character failure and carries on with the rest;
// single-character mode surfaces it, because there is nothing left to show.
func (s *Server) buildOrderDesk(
	ctx context.Context,
	userID string,
	characterID int64,
	allScope bool,
	group map[int64]bool,
	opt orderDeskBuildOptions,
) (engine.OrderDeskResponse, error) {
	selectedSessions, err := s.authSessionsForScope(group, userID, characterID, allScope, true)
	if err != nil {
		return engine.OrderDeskResponse{}, authScopeStatusError(err)
	}

	engineOpts := engine.OrderDeskOptions{
		SalesTaxPercent:    opt.SalesTaxPercent,
		BrokerFeePercent:   opt.BrokerFeePercent,
		TargetETADays:      opt.TargetETADays,
		WarnExpiryDays:     2,
		MinMarginPercent:   opt.MinMarginPercent,
		LowballDiscountPct: opt.LowballDiscountPct,
		RepriceJumpPct:     opt.RepriceJumpPct,
	}

	// The same per-type rules Positions and Today read — set a target once and
	// every tab that could advise selling under it stops doing so. Split into
	// three maps because the engine holds no db types, and the zero entries are
	// dropped so a row with a cleared target does not read as a target of 0.
	if rules := s.holdingRulesFor(userID); len(rules) > 0 {
		targets := make(map[int32]float64, len(rules))
		ceilings := make(map[int32]float64, len(rules))
		patient := make(map[int32]bool, len(rules))
		for typeID, rule := range rules {
			if rule.TargetPrice > 0 {
				targets[typeID] = rule.TargetPrice
			}
			if rule.MaxBidPrice > 0 {
				ceilings[typeID] = rule.MaxBidPrice
			}
			if rule.PatientBid {
				patient[typeID] = true
			}
		}
		engineOpts.TargetPriceByType = targets
		engineOpts.MaxBidByType = ceilings
		engineOpts.PatientBidTypes = patient
	}

	var orders []esi.CharacterOrder
	// Remember which order belongs to which owner so the response can carry
	// owner tags on each row. The type lives in order_desk_corp.go because a
	// corporation is an owner too.
	ownerByOrderID := make(map[int64]orderOwner)
	// Tokens by character, kept for resolving player-structure names below:
	// /universe/structures/{id}/ answers only to a character with docking
	// access, which is the one whose order sits there.
	tokenByCharacter := make(map[int64]string, len(selectedSessions))
	for _, sess := range selectedSessions {
		token, tokenErr := s.sessions.EnsureValidTokenForUserCharacter(s.sso, userID, sess.CharacterID)
		if tokenErr != nil {
			log.Printf("[AUTH] OrderDesk token error (%s): %v", sess.CharacterName, tokenErr)
			if !allScope {
				return engine.OrderDeskResponse{}, statusError{http.StatusUnauthorized, tokenErr.Error()}
			}
			continue
		}
		tokenByCharacter[sess.CharacterID] = token
		charOrders, fetchErr := s.esi.GetCharacterOrders(sess.CharacterID, token)
		if fetchErr != nil {
			log.Printf("[AUTH] OrderDesk orders error (%s): %v", sess.CharacterName, fetchErr)
			if !allScope {
				return engine.OrderDeskResponse{}, statusError{
					http.StatusInternalServerError, "failed to fetch orders: " + fetchErr.Error()}
			}
			continue
		}
		for _, o := range charOrders {
			ownerByOrderID[o.OrderID] = orderOwner{
				kind:             orderOwnerKindCharacter,
				id:               sess.CharacterID,
				name:             sess.CharacterName,
				feeCharacterID:   sess.CharacterID,
				feeCharacterName: sess.CharacterName,
			}
		}
		orders = append(orders, charOrders...)
	}

	// Corporation wallets hold orders too, and a corp book the desk never asked
	// for reads as no competition. Warnings rather than an error: one
	// unreachable corporation should not cost the user the rest of the desk.
	corpOrders, corpOwners, warnings := s.corpOrdersForDesk(userID, selectedSessions)
	orders = append(orders, corpOrders...)
	for id, owner := range corpOwners {
		ownerByOrderID[id] = owner
	}

	if len(orders) == 0 {
		// The warnings matter most on exactly this path: an empty desk with an
		// unreadable corp book is indistinguishable from an empty desk unless
		// it says so.
		empty := engine.ComputeOrderDesk(nil, nil, nil, nil, engineOpts)
		empty.Warnings = warnings
		return empty, nil
	}

	// Enrich names for UI readability.
	s.mu.RLock()
	sdeData := s.sdeData.Load()
	s.mu.RUnlock()
	if sdeData != nil {
		locationIDs := make(map[int64]bool, len(orders))
		for _, o := range orders {
			locationIDs[o.LocationID] = true
		}
		s.esi.PrefetchStationNames(locationIDs)
		for i := range orders {
			orders[i].LocationName = s.esi.StationName(orders[i].LocationID)
		}
		resolveOrderTypeNames(orders, func(typeID int32) (string, bool) {
			t, ok := sdeData.Types[typeID]
			if !ok || t == nil {
				return "", false
			}
			return t.Name, true
		}, s.esi.TypeName)
		resolveOrderStructureNames(orders, ownerByOrderID, tokenByCharacter, s.esi.StructureName)
	}

	// Range awareness for buy rows. Both inputs come from here because the
	// engine holds no SDE: a system per station of ours, and a jump count
	// between two systems. ShortestPath is BFS with a path cache, so the
	// desk pays for each system pair once per process.
	if sdeData != nil && sdeData.Universe != nil {
		stationSystem := make(map[int64]int32, len(orders))
		for _, o := range orders {
			if _, seen := stationSystem[o.LocationID]; seen {
				continue
			}
			if sysID, ok := s.marketSystemID(sdeData, o.LocationID); ok {
				stationSystem[o.LocationID] = sysID
			}
		}
		engineOpts.StationSystemID = stationSystem
		engineOpts.JumpsBetween = sdeData.Universe.ShortestPath
	}

	// Where a buy row's stock is assumed to be sold. Placing bids a jump or
	// two out of the hub, at a range that still reaches it, is how you avoid
	// the hub's broker fee — and those stations have no sell side, so the
	// desk used to report no margin at all on them. The canonical hub of each
	// hub region is the default, and the trade station you configured wins in
	// its own region.
	exitStations := make(map[int32]int64, len(dispositionHubs)+1)
	for _, hub := range dispositionHubs {
		exitStations[hub.RegionID] = hub.StationID
	}
	if cfg := s.loadConfigForUser(userID); cfg != nil && cfg.TargetMarketLocationID > 0 {
		if regionID, ok := s.marketRegionID(sdeData, cfg.TargetMarketLocationID); ok {
			exitStations[regionID] = cfg.TargetMarketLocationID
		}
	}
	engineOpts.ExitStationByRegion = exitStations

	type regionType struct {
		regionID int32
		typeID   int32
	}
	pairs := make(map[regionType]bool)
	for _, o := range orders {
		pairs[regionType{regionID: o.RegionID, typeID: o.TypeID}] = true
	}

	type fetchResult struct {
		orders []esi.MarketOrder
		err    error
	}
	books := make(map[regionType]fetchResult)
	history := make(map[engine.OrderDeskHistoryKey][]esi.HistoryEntry)
	percentiles := make(map[engine.OrderDeskHistoryKey]engine.PricePercentiles)
	var mu sync.Mutex
	var wg sync.WaitGroup
	sem := make(chan struct{}, 10)

	// The FIFO trade journal is the only source that knows what held stock
	// actually cost, which is the one thing the book cannot tell us about a
	// sell order. Run it against the book fan-out rather than after it, so
	// a cold journal cache costs no extra wall-clock.
	var costBasisByType map[int32]float64
	wg.Add(1)
	go func() {
		defer wg.Done()
		costBasisByType = s.orderDeskCostBasisByType(userID)
	}()

	for pair := range pairs {
		wg.Add(1)
		go func(rt regionType) {
			defer wg.Done()

			sem <- struct{}{}
			ro, fetchErr := s.esi.FetchRegionOrdersByTypeContext(ctx, rt.regionID, rt.typeID)
			<-sem

			var entries []esi.HistoryEntry
			var ok bool
			if s.db != nil {
				entries, ok = s.db.GetMarketHistory(rt.regionID, rt.typeID)
			}
			if !ok {
				fresh, histErr := s.esi.FetchMarketHistory(rt.regionID, rt.typeID)
				if histErr == nil {
					entries = fresh
					if s.db != nil && len(entries) > 0 {
						s.db.SetMarketHistory(rt.regionID, rt.typeID, entries)
					}
				}
			}

			// Percentiles cannot come from the history above: that cache is
			// capped at 90 days on purpose and CalcPricePercentiles wants a
			// year, so it would refuse on every row. The derived cache holds a
			// few hundred bytes per pair and fetches the full series itself on
			// a miss, so it borrows the same semaphore slot the book used.
			sem <- struct{}{}
			derived := s.marketDerivedFor(rt.regionID, rt.typeID)
			<-sem

			mu.Lock()
			books[rt] = fetchResult{orders: ro, err: fetchErr}
			key := engine.NewOrderDeskHistoryKey(rt.regionID, rt.typeID)
			if len(entries) > 0 {
				history[key] = entries
			}
			if derived.Percentiles.Basis == engine.PercentileBasisHistory {
				percentiles[key] = derived.Percentiles
			}
			mu.Unlock()
		}(pair)
	}
	wg.Wait()

	var allRegional []esi.MarketOrder
	unavailableBooks := make(map[engine.OrderDeskHistoryKey]bool)
	for rt, fr := range books {
		if fr.err == nil {
			allRegional = append(allRegional, fr.orders...)
			continue
		}
		unavailableBooks[engine.NewOrderDeskHistoryKey(rt.regionID, rt.typeID)] = true
	}

	engineOpts.CostBasisByType = costBasisByType
	engineOpts.PercentilesByKey = percentiles
	result := engine.ComputeOrderDesk(orders, allRegional, history, unavailableBooks, engineOpts)

	// Stamp owner tags for multi-character views (Orders tab). Always
	// populate — single-character requests just repeat the same identity
	// per row, and the frontend can still use it.
	result.Warnings = warnings
	for i := range result.Orders {
		if owner, ok := ownerByOrderID[result.Orders[i].OrderID]; ok {
			result.Orders[i].CharacterID = owner.id
			result.Orders[i].CharacterName = owner.name
			result.Orders[i].OwnerKind = owner.kind
			result.Orders[i].FeeCharacterID = owner.feeCharacterID
			result.Orders[i].FeeCharacterName = owner.feeCharacterName
		}
		// A margin quoted somewhere the stock is not has to name the place.
		// The engine only knows the id; naming is this layer's job, the same
		// way it is for the orders' own locations above.
		if id := result.Orders[i].ExitLocationID; id > 0 && s.esi != nil {
			result.Orders[i].ExitLocationName = s.esi.StationName(id)
		}
	}
	return result, nil
}

// authScopeStatusError maps authSessionsForScope's error to the status the
// handlers have always used for it.
func authScopeStatusError(err error) error {
	if err == nil {
		return nil
	}
	if strings.Contains(err.Error(), "not logged in") {
		return statusError{http.StatusUnauthorized, err.Error()}
	}
	return statusError{http.StatusBadRequest, err.Error()}
}

func (s *Server) handleAuthOrderDesk(w http.ResponseWriter, r *http.Request) {
	userID := userIDFromRequest(r)

	characterID, allScope, err := parseAuthScope(r)
	if err != nil {
		writeError(w, 400, err.Error())
		return
	}

	opt := orderDeskBuildOptions{
		SalesTaxPercent:    8.0,
		BrokerFeePercent:   1.0,
		TargetETADays:      3.0,
		MinMarginPercent:   3.0,
		LowballDiscountPct: 20.0,
		RepriceJumpPct:     25.0,
	}
	if cfg := s.loadConfigForUser(userID); cfg != nil {
		opt.SalesTaxPercent = cfg.SalesTaxPercent
	}
	q := r.URL.Query()
	parseFloatParam(q.Get("sales_tax"), 0, 100, &opt.SalesTaxPercent)
	parseFloatParam(q.Get("broker_fee"), 0, 100, &opt.BrokerFeePercent)
	parseFloatParamExclusiveMin(q.Get("target_eta_days"), 0, 60, &opt.TargetETADays)
	parseFloatParamExclusiveMin(q.Get("min_margin_pct"), 0, 100, &opt.MinMarginPercent)
	parseFloatParamExclusiveMin(q.Get("lowball_pct"), 0, 99, &opt.LowballDiscountPct)
	parseFloatParamExclusiveMin(q.Get("reprice_jump_pct"), 0, 1000, &opt.RepriceJumpPct)

	result, err := s.buildOrderDesk(r.Context(), userID, characterID, allScope, parseCharacterIDsFilter(r), opt)
	if err != nil {
		writeStatusError(w, err)
		return
	}
	writeJSON(w, result)
}

// parseFloatParam assigns *dst only when raw parses to a real number inside
// [min, max]. NaN fails every comparison, so the explicit check is what stops
// the literal "NaN" — which strconv accepts — from reaching the response.
func parseFloatParam(raw string, min, max float64, dst *float64) {
	v, ok := parseBoundedFloat(raw, min, max, false)
	if ok {
		*dst = v
	}
}

// parseFloatParamExclusiveMin is the same with a strict lower bound, for the
// parameters where zero is not a legal value.
func parseFloatParamExclusiveMin(raw string, min, max float64, dst *float64) {
	v, ok := parseBoundedFloat(raw, min, max, true)
	if ok {
		*dst = v
	}
}

func parseBoundedFloat(raw string, min, max float64, exclusiveMin bool) (float64, bool) {
	if raw == "" {
		return 0, false
	}
	f, err := strconv.ParseFloat(raw, 64)
	if err != nil {
		return 0, false
	}
	// strconv accepts the literal "NaN", and every comparison against NaN
	// is false, so a range check alone would let it through into the
	// response. This is the bug writeJSON's encoder failure was hiding.
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return 0, false
	}
	if exclusiveMin && !(f > min) {
		return 0, false
	}
	if !exclusiveMin && f < min {
		return 0, false
	}
	if f > max {
		return 0, false
	}
	return f, true
}

// resolveOrderTypeNames names every order's item. The SDE is the first
// source; a type newer than the loaded SDE falls back to ESI's public
// /universe/types/{id}/ (cached by the client), and failing that to
// "Type #<id>" -- the same placeholder the corp provider uses, so a character
// order and a corp order of one unknown type never read differently.
func resolveOrderTypeNames(
	orders []esi.CharacterOrder,
	sdeName func(typeID int32) (string, bool),
	esiName func(typeID int32) string,
) {
	resolved := make(map[int32]string)
	for i := range orders {
		typeID := orders[i].TypeID
		if name, ok := resolved[typeID]; ok {
			orders[i].TypeName = name
			continue
		}
		name := ""
		if n, ok := sdeName(typeID); ok {
			name = strings.TrimSpace(n)
		}
		if name == "" && esiName != nil {
			name = strings.TrimSpace(esiName(typeID))
		}
		if name == "" {
			name = fmt.Sprintf("Type #%d", typeID)
		}
		resolved[typeID] = name
		orders[i].TypeName = name
	}
}

// resolveOrderStructureNames replaces the tokenless placeholder on orders at
// player structures with the structure's name, asking with the token of the
// character that owns the order (for a corp order, the character who issued
// it, else any character in scope). Unresolvable structures read
// "Structure <id>". Lookups run with bounded concurrency; the ESI client
// caches names and remembers denials, so repeat builds are cheap.
func resolveOrderStructureNames(
	orders []esi.CharacterOrder,
	owners map[int64]orderOwner,
	tokenByCharacter map[int64]string,
	structureName func(structureID int64, token string) string,
) {
	anyToken := ""
	for _, tok := range tokenByCharacter {
		if tok != "" {
			anyToken = tok
			break
		}
	}
	tokenFor := make(map[int64]string)
	for _, o := range orders {
		if !isPlayerStructure(o.LocationID) {
			continue
		}
		if tok := tokenFor[o.LocationID]; tok != "" {
			continue
		}
		tok := ""
		if owner, ok := owners[o.OrderID]; ok {
			tok = tokenByCharacter[owner.feeCharacterID]
			if tok == "" && owner.kind == orderOwnerKindCharacter {
				tok = tokenByCharacter[owner.id]
			}
		}
		if tok == "" {
			tok = anyToken
		}
		tokenFor[o.LocationID] = tok
	}
	if len(tokenFor) == 0 {
		return
	}

	names := make(map[int64]string, len(tokenFor))
	var mu sync.Mutex
	var wg sync.WaitGroup
	sem := make(chan struct{}, 8)
	for id, tok := range tokenFor {
		wg.Add(1)
		go func(id int64, tok string) {
			defer wg.Done()
			sem <- struct{}{}
			name := strings.TrimSpace(structureName(id, tok))
			<-sem
			if name == "" || strings.HasPrefix(name, "Location ") {
				name = fmt.Sprintf("Structure %d", id)
			}
			mu.Lock()
			names[id] = name
			mu.Unlock()
		}(id, tok)
	}
	wg.Wait()
	for i := range orders {
		if name, ok := names[orders[i].LocationID]; ok {
			orders[i].LocationName = name
		}
	}
}
