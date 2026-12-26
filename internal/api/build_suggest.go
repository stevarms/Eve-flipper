package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"math"
	"net/http"
	"sort"
	"sync"
	"time"

	"eve-flipper/internal/db"
	"eve-flipper/internal/engine"
	"eve-flipper/internal/esi"
)

// build_suggest.go — "what should I build with what I have?"
//
// Runs the blueprint scan over owned blueprints, sizes a batch for the best
// rows, prices those batches again at that size, and hands the result to
// engine.SuggestBuilds together with the stock on hand and two sell books: the
// markets around the build system and the hub.

const (
	buildSuggestCandidates     = 60
	buildSuggestLimit          = 25
	buildSuggestNearJumps      = 8
	buildSuggestMaxNearJumps   = 20
	buildSuggestMaxCapital     = 3e9
	buildSuggestMaxJobDays     = 14.0
	buildSuggestMaxParallel    = 10
	defaultHaulISKPerM3Jump    = 1.0 // about what public freight services charge
	advisorRunStaleAfter       = 12 * time.Hour
	buildSuggestRoughLossSlack = 0.05
)

type buildSuggestRequest struct {
	Scan profitableScanRequest `json:"scan"`
	// NearJumps is how far from the build system still counts as the local
	// market.
	NearJumps  int     `json:"near_jumps"`
	MaxCapital float64 `json:"max_capital"` // per batch
	SellDays   float64 `json:"sell_days"`
	// HaulISKPerM3Jump overrides the configured freight rate; null uses it.
	HaulISKPerM3Jump *float64 `json:"haul_isk_per_m3_jump"`
}

type buildSuggestRow struct {
	engine.BuildSuggestion
	ProductName string `json:"product_name"`
	// Scan is the row the blueprint scanner produced, which is what creating a
	// batch needs.
	Scan profitableScanRow `json:"scan"`
}

type buildSuggestResult struct {
	GeneratedAt      string            `json:"generated_at"`
	BuildSystem      string            `json:"build_system"`
	HubSystem        string            `json:"hub_system"`
	HubJumps         int               `json:"hub_jumps"`
	NearJumps        int               `json:"near_jumps"`
	NearCompared     bool              `json:"near_compared"` // false when there is no separate local market
	HaulISKPerM3Jump float64           `json:"haul_isk_per_m3_jump"`
	Considered       int               `json:"considered"`
	Rows             []buildSuggestRow `json:"rows"`
	Warnings         []string          `json:"warnings"`
}

// advisorRunEnvelope wraps the stored result of a suggestion sweep.
type advisorRunEnvelope struct {
	Result      json.RawMessage `json:"result"`
	GeneratedAt string          `json:"generated_at,omitempty"`
	AgeSeconds  float64         `json:"age_seconds"`
	Stale       bool            `json:"stale"`
}

func (s *Server) storedAdvisorRun(userID, kind string) advisorRunEnvelope {
	env := advisorRunEnvelope{Stale: true, Result: json.RawMessage("null")}
	if s.db == nil {
		return env
	}
	payload, generatedAt, ok := s.db.GetAdvisorRun(userID, kind)
	if !ok || !json.Valid([]byte(payload)) {
		return env
	}
	env.Result, env.GeneratedAt = json.RawMessage(payload), generatedAt
	if built, err := time.Parse(time.RFC3339, generatedAt); err == nil {
		env.AgeSeconds = time.Since(built).Seconds()
		env.Stale = time.Since(built) > advisorRunStaleAfter
	}
	return env
}

func (s *Server) saveAdvisorRun(userID, kind, generatedAt string, result any) {
	if s.db == nil {
		return
	}
	payload, err := json.Marshal(result)
	if err == nil {
		err = s.db.SaveAdvisorRun(userID, kind, generatedAt, string(payload))
	}
	if err != nil {
		log.Printf("[ADVISOR] store %s: %v", kind, err)
	}
}

// haulRate resolves the freight rate: the request, then the saved setting, then
// a going rate. Free hauling would make every far market look good.
func (s *Server) haulRate(userID string, override *float64) float64 {
	if override != nil && *override >= 0 {
		return *override
	}
	if cfg := s.loadConfigForUser(userID); cfg != nil && cfg.ShippingCostPerM3Jump > 0 {
		return cfg.ShippingCostPerM3Jump
	}
	return defaultHaulISKPerM3Jump
}

func (s *Server) handleBuildSuggestions(w http.ResponseWriter, r *http.Request) {
	userID, ok := s.requireIndustryAuthUser(w, r)
	if !ok {
		return
	}
	writeJSON(w, s.storedAdvisorRun(userID, db.AdvisorRunBuilds))
}

func (s *Server) handleBuildSuggestionsRun(w http.ResponseWriter, r *http.Request) {
	userID, ok := s.requireIndustryAuthUser(w, r)
	if !ok {
		return
	}
	if !s.isReady() {
		writeError(w, 503, "SDE not loaded yet")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, defaultAPIRequestBodyMaxBytes)
	var req buildSuggestRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil && !errors.Is(err, io.EOF) {
		writeError(w, 400, "invalid json")
		return
	}
	if err := prepareProfitableScanRequest(&req.Scan); err != nil {
		writeError(w, 400, err.Error())
		return
	}

	em, ok := beginNdjson(w, r)
	if !ok {
		return
	}
	defer em.Done()
	result, err := s.runBuildSuggestions(r.Context(), userID, req, parseCharacterIDsFilter(r), em.Progress)
	if err != nil {
		em.Error(err.Error())
		return
	}
	s.saveAdvisorRun(userID, db.AdvisorRunBuilds, result.GeneratedAt, result)
	em.Result(result)
}

func (s *Server) runBuildSuggestions(
	ctx context.Context,
	userID string,
	req buildSuggestRequest,
	charFilter map[int64]bool,
	progress func(string),
) (buildSuggestResult, error) {
	out := buildSuggestResult{
		GeneratedAt: time.Now().UTC().Format(time.RFC3339),
		Rows:        []buildSuggestRow{},
		Warnings:    []string{},
	}
	// Only what the pilot can build today: owned blueprints, no thresholds that
	// would hide a row before it has been sized.
	scan := req.Scan
	scan.IncludeUnowned = false
	scan.SkipBlueprintFetch = false
	scan.ReuseGroups = nil
	scan.MinISKPerHour, scan.MinProfit, scan.MinMarginPct = 0, 0, 0

	run, err := s.runProfitableScan(ctx, userID, scan, charFilter, progress)
	if err != nil {
		return out, err
	}
	if err := ctx.Err(); err != nil {
		return out, err
	}
	out.Warnings = append(out.Warnings, run.Response.Warnings...)

	s.mu.RLock()
	sdeData := s.sdeData.Load()
	s.mu.RUnlock()

	// --- Where the build happens, and what is around it ---
	nearJumps := req.NearJumps
	if nearJumps <= 0 {
		nearJumps = buildSuggestNearJumps
	}
	nearJumps = min(nearJumps, buildSuggestMaxNearJumps)
	out.NearJumps = nearJumps
	out.HaulISKPerM3Jump = s.haulRate(userID, req.HaulISKPerM3Jump)
	out.BuildSystem, out.HubSystem = scan.BuildSystemName, scan.PricingSystemName

	var nearSystems map[int32]int
	if run.SystemID != 0 {
		nearSystems = sdeData.Universe.SystemsWithinRadius(run.SystemID, nearJumps)
	} else {
		out.Warnings = append(out.Warnings, "Set a build system to compare nearby prices with the hub.")
	}
	if run.SystemID != 0 && run.PricingSystemID != 0 {
		out.HubJumps = sdeData.Universe.ShortestPath(run.PricingSystemID, run.SystemID)
		if out.HubJumps < 0 {
			out.HubJumps = 0
			out.Warnings = append(out.Warnings, "No gate route between the hub and the build system, so hauling is not costed.")
		}
	}

	// --- What is already owned ---
	progress("Counting materials you own")
	sessions, err := s.authSessionsForScope(charFilter, userID, scan.CharacterID, scan.Scope == "all", true)
	if err != nil {
		return out, err
	}
	stock := s.loadOwnedStock(userID, sessions, sdeData, func(systemID int32) bool {
		if nearSystems == nil {
			return true
		}
		_, ok := nearSystems[systemID]
		return ok
	})
	out.Warnings = append(out.Warnings, stock.Warnings...)
	owned := make(map[int32]int64, len(stock.Units))
	for typeID, u := range stock.Units {
		owned[typeID] = u.Near + u.Far
	}
	onHand := func(productTypeID int32) int64 { return owned[productTypeID] + stock.Outgoing[productTypeID] }

	// --- Size the most promising rows, then price them at that size ---
	base := profitableScanParams(scan, run.SystemID, run.PricingSystemID, run.OwnedBlueprints)
	revenueMult := base.SellRevenueMultiplier()
	if base.RevenueModel == "sell_to_buy" {
		revenueMult = base.InstantSellTaxOnlyMultiplier()
	}
	picks := pickBuildRows(run.Response.Rows, revenueMult, req, onHand)
	out.Considered = len(run.Response.Rows)

	prices, err := run.Analyzer.LoadMarketPricesForParams(base)
	if err != nil {
		return out, fmt.Errorf("market prices: %w", err)
	}
	cands := make([]engine.BuildCandidate, len(picks))
	var (
		wg   sync.WaitGroup
		mu   sync.Mutex
		done int
		sem  = make(chan struct{}, profitableScanWorkers)
	)
	for i := range picks {
		if ctx.Err() != nil {
			break
		}
		wg.Add(1)
		sem <- struct{}{}
		go func(i int) {
			defer wg.Done()
			defer func() { <-sem }()
			analyzer := run.Analyzer // per-call state lives on the receiver
			params := buildSuggestParams(base, picks[i], scan, prices)
			params.OwnedStock = owned
			res, err := analyzer.Analyze(params, func(string) {})
			mu.Lock()
			defer mu.Unlock()
			done++
			progress(fmt.Sprintf("Pricing batch %d/%d: %s", done, len(picks), picks[i].row.ProductName))
			if err != nil {
				log.Printf("[BUILDS] %s: %v", picks[i].row.ProductName, err)
				return
			}
			cands[i] = buildCandidate(i, picks[i], res, s.packagedVolumeForExecution)
			cands[i].OnHand = onHand(picks[i].row.ProductTypeID)
		}(i)
	}
	wg.Wait()
	if err := ctx.Err(); err != nil {
		return out, err
	}

	// --- The two markets ---
	hubSell, _, err := run.Analyzer.LoadMarketBooksForParams(base)
	if err != nil {
		return out, fmt.Errorf("hub order book: %w", err)
	}
	opts := engine.BuildSuggestOptions{
		Hub:              bookQuote(hubSell),
		HubJumps:         out.HubJumps,
		HaulISKPerM3Jump: out.HaulISKPerM3Jump,
		Limit:            buildSuggestLimit,
	}
	if nearSystems != nil && out.HubJumps > nearJumps {
		progress("Reading the markets near your build system")
		needed := map[int32]bool{}
		for _, c := range cands {
			for _, m := range c.Materials {
				needed[m.TypeID] = true
			}
		}
		nearSell, warnings := s.sellBooksInSystems(sdeData.Universe.RegionsInSet(nearSystems), nearSystems, needed)
		out.Warnings = append(out.Warnings, warnings...)
		opts.Near = bookQuote(nearSell)
		out.NearCompared = true
	}

	for _, sug := range engine.SuggestBuilds(cands, stock.Units, opts) {
		var i int
		if _, err := fmt.Sscanf(sug.Key, "%d", &i); err != nil || i < 0 || i >= len(picks) {
			continue
		}
		row := picks[i].row
		sug.Key = fmt.Sprintf("%d-%d-%s-%v", row.BlueprintTypeID, row.ProductTypeID, row.ScanMode, row.IsBPO)
		out.Rows = append(out.Rows, buildSuggestRow{BuildSuggestion: sug, ProductName: row.ProductName, Scan: row})
	}
	return out, nil
}

// buildPick is a scan row with the batch size chosen for it.
type buildPick struct {
	row     profitableScanRow
	runs    int64
	netUnit float64
	// parallel is how many jobs can run side by side: one per blueprint.
	parallel int64
	rank     float64
}

// groundedUnitPrice is what a unit can be expected to sell for once built: the
// lowest of the month's average, the last week's average and today's ask.
func groundedUnitPrice(row profitableScanRow) float64 {
	price := row.RegionalAvgPrice30d
	if row.RegionalAvgPrice7d > 0 {
		price = math.Min(price, row.RegionalAvgPrice7d)
	}
	if row.UnitAskPrice > 0 {
		price = math.Min(price, row.UnitAskPrice)
	}
	return price
}

// pickBuildRows sizes every row and keeps the best. Rows with no trade history
// are dropped: without it there is no telling whether the batch would sell.
func pickBuildRows(rows []profitableScanRow, revenueMult float64, req buildSuggestRequest, onHand func(int32) int64) []buildPick {
	maxCapital := req.MaxCapital
	if maxCapital <= 0 {
		maxCapital = buildSuggestMaxCapital
	}
	picks := make([]buildPick, 0, len(rows))
	for _, row := range rows {
		if !row.Owned || row.TotalQuantity <= 0 || row.Runs <= 0 || row.ProductDailyVolume <= 0 {
			continue
		}
		p := buildPick{row: row, netUnit: groundedUnitPrice(row) * revenueMult, parallel: max(row.OwnedQuantity, 1)}
		if p.netUnit <= 0 {
			continue
		}
		unitCost := row.OptimalBuildCost / float64(row.TotalQuantity)
		// Slightly under water at hub prices is kept: cheaper local materials
		// can turn it around.
		if p.netUnit < unitCost*(1-buildSuggestRoughLossSlack) {
			continue
		}
		size := engine.BuildSizeInput{
			UnitsPerRun:   int64(max(row.OutputQtyPerRun, 1)),
			UnitCost:      unitCost,
			SecondsPerRun: float64(row.ManufacturingTime) / float64(row.Runs),
			DailyVolume:   float64(row.ProductDailyVolume),
			OnHand:        float64(onHand(row.ProductTypeID)),
			SellDays:      req.SellDays,
			MaxCapital:    maxCapital,
		}
		switch row.ScanMode {
		case "t2_invention", "t3_invention":
			_, _, bpcRuns, _, _ := buildDecryptor(row).EffectiveInventionParamsForBase(row.OutputBPCRuns)
			size.RunStep = int64(bpcRuns)
			p.parallel = buildSuggestMaxParallel
			if row.AttemptsCap >= 0 {
				copies := math.Floor(float64(row.AttemptsCap) * row.InventionProbability)
				if copies < 1 {
					continue
				}
				size.MaxRuns = int64(copies) * int64(bpcRuns)
			}
		default:
			if !row.IsBPO {
				if row.AvailableRuns <= 0 {
					continue
				}
				size.MaxRuns = row.AvailableRuns
			}
		}
		p.parallel = min(p.parallel, buildSuggestMaxParallel)
		size.MaxJobDays = buildSuggestMaxJobDays * float64(p.parallel)
		if p.runs = engine.SizeBuildRuns(size); p.runs <= 0 {
			continue
		}
		units := float64(p.runs * size.UnitsPerRun)
		sellDays := (units + size.OnHand) / (size.DailyVolume * engine.BuildSuggestMarketShare)
		p.rank = (p.netUnit - unitCost) * units / math.Max(sellDays, 1)
		picks = append(picks, p)
	}
	sort.SliceStable(picks, func(i, j int) bool { return picks[i].rank > picks[j].rank })
	if len(picks) > buildSuggestCandidates {
		picks = picks[:buildSuggestCandidates]
	}
	return picks
}

// buildDecryptor is the decryptor the scan found best for an invention row.
func buildDecryptor(row profitableScanRow) engine.Decryptor {
	for _, d := range engine.Decryptors {
		if d.Key == row.BestDecryptorKey {
			return d
		}
	}
	return engine.Decryptors[0]
}

// buildSuggestParams is the analyzer input for one pick at its chosen size.
func buildSuggestParams(base engine.IndustryParams, p buildPick, scan profitableScanRequest, prices map[int32]float64) engine.IndustryParams {
	params := base
	params.TypeID = p.row.ProductTypeID
	params.Runs = int32(min(p.runs, int64(industryAnalyzeMaxRuns)))
	params.MaterialEfficiency = p.row.ME
	params.TimeEfficiency = p.row.TE
	params.ActivityMode = "manufacturing"
	switch p.row.ScanMode {
	case "reaction":
		params.ActivityMode = "reaction"
	case "t2_invention", "t3_invention":
		params.ActivityMode = "invention"
		dec := buildDecryptor(p.row)
		_, _, outputRuns, _, cost := dec.EffectiveInventionParamsForBase(p.row.OutputBPCRuns)
		if dec.TypeID > 0 && prices[dec.TypeID] > 0 {
			cost = prices[dec.TypeID]
		}
		// The row's probability already has skills and decryptor in it.
		params.InventionChance = p.row.InventionProbability * 100
		params.InventionOutputRuns = outputRuns
		params.DecryptorCost = cost
	}
	return params
}

// buildCandidate turns an analysis into the engine's input. Everything the
// analysis charges beyond the shopping list is job fees and invention.
func buildCandidate(i int, p buildPick, res *engine.IndustryAnalysis, volume func(int32, float64) float64) engine.BuildCandidate {
	c := engine.BuildCandidate{
		Key:            fmt.Sprintf("%d", i),
		ProductTypeID:  p.row.ProductTypeID,
		Runs:           int64(res.Runs),
		Units:          int64(res.TotalQuantity),
		ProductUnitVol: volume(p.row.ProductTypeID, 0),
		NetUnitRevenue: p.netUnit,
		DailyVolume:    float64(p.row.ProductDailyVolume),
		JobSeconds:     float64(res.ManufacturingTime) / float64(max(p.parallel, 1)),
	}
	var materials float64
	for _, m := range res.FlatMaterials {
		if m == nil || m.Quantity <= 0 {
			continue
		}
		materials += m.TotalPrice
		c.Materials = append(c.Materials, engine.BuildMaterialNeed{
			TypeID: m.TypeID, TypeName: m.TypeName, Qty: int64(m.Quantity),
			UnitVolume: volume(m.TypeID, 0),
			UnitValue:  m.TotalPrice / float64(m.Quantity),
		})
	}
	c.OtherCost = math.Max(res.OptimalBuildCost-materials, 0)
	return c
}

// bookQuote prices a purchase by walking a sell book.
func bookQuote(book map[int32][]esi.MarketOrder) engine.BuildQuote {
	return func(typeID int32, qty int64) (float64, int64) {
		orders := book[typeID]
		if len(orders) == 0 || qty <= 0 || qty > math.MaxInt32 {
			return 0, 0
		}
		plan := engine.ComputeExecutionPlan(orders, int32(qty), true)
		return plan.TotalCost, int64(plan.VolumeFilled)
	}
}

// sellBooksInSystems groups the sell orders for some types across a set of
// systems. Player structures are left out: the pilot may not be able to dock.
func (s *Server) sellBooksInSystems(regions map[int32]bool, systems map[int32]int, types map[int32]bool) (map[int32][]esi.MarketOrder, []string) {
	book := map[int32][]esi.MarketOrder{}
	var warnings []string
	for regionID := range regions {
		orders, err := s.esi.FetchRegionOrders(regionID, "sell")
		if err != nil {
			log.Printf("[BUILDS] orders for region %d: %v", regionID, err)
			warnings = append(warnings, "Some nearby markets could not be read, so local prices may be incomplete.")
			continue
		}
		for _, o := range orders {
			if o.IsBuyOrder || !types[o.TypeID] || engine.IsPlayerStructureLocationID(o.LocationID) {
				continue
			}
			if _, ok := systems[o.SystemID]; ok {
				book[o.TypeID] = append(book[o.TypeID], o)
			}
		}
	}
	return book, warnings
}

// advisorBuilds is the advisor's view of the last run.
func (s *Server) advisorBuilds(scope advisorScope, limit int) (any, string, error) {
	env := s.storedAdvisorRun(scope.userID, db.AdvisorRunBuilds)
	var res *buildSuggestResult
	if err := json.Unmarshal(env.Result, &res); err != nil || res == nil {
		return map[string]any{
			"status": "No build suggestions have been run yet. Ask the pilot to open Industry, Find blueprints, Suggested for you, and press Suggest batches.",
		}, "not run yet", nil
	}
	type buy struct {
		Item  string `json:"item"`
		Qty   int64  `json:"qty"`
		From  string `json:"from"`
		Cost  string `json:"cost"`
		Other string `json:"other_market_cost,omitempty"`
	}
	type row struct {
		Item         string  `json:"item"`
		Runs         int64   `json:"runs"`
		Units        int64   `json:"units"`
		Profit       string  `json:"profit"`
		ReturnPct    float64 `json:"return_pct"`
		ProfitPerDay string  `json:"profit_per_day_until_sold"`
		CashNeeded   string  `json:"cash_needed"`
		OwnedPct     float64 `json:"materials_owned_pct"`
		BuildDays    float64 `json:"build_days"`
		SellDays     float64 `json:"sell_days"`
		OnHand       int64   `json:"product_already_on_hand,omitempty"`
		AllNear      string  `json:"profit_buying_all_nearby,omitempty"`
		AllHub       string  `json:"profit_buying_all_at_hub,omitempty"`
		HubTripSaves string  `json:"hub_trip_saves,omitempty"`
		HubTripM3    float64 `json:"hub_trip_m3,omitempty"`
		ToBuy        []buy   `json:"to_buy_biggest,omitempty"`
	}
	from := map[string]string{engine.BuildSourceNear: "nearby", engine.BuildSourceHub: "hub"}
	rows := []row{}
	for i, r := range res.Rows {
		if i >= limit {
			break
		}
		line := row{
			Item: r.ProductName, Runs: r.Runs, Units: r.Units,
			Profit: isk(r.Profit), ReturnPct: round1(r.ReturnPct), ProfitPerDay: isk(r.ProfitPerDay),
			CashNeeded: isk(r.CashNeeded), OwnedPct: round1(r.OwnedPct),
			BuildDays: round1(r.BuildDays), SellDays: round1(r.SellDays), OnHand: r.OnHand,
		}
		if res.NearCompared && r.AllNearPossible {
			line.AllNear = isk(r.ProfitAllNear)
		}
		if res.NearCompared && r.AllHubPossible {
			line.AllHub = isk(r.ProfitAllHub)
		}
		if r.HubTripSaves > 0 {
			line.HubTripSaves, line.HubTripM3 = isk(r.HubTripSaves), math.Round(r.HubTripM3)
		}
		for _, m := range r.Materials {
			if m.ToBuy <= 0 || len(line.ToBuy) >= 4 {
				break
			}
			b := buy{Item: m.TypeName, Qty: m.ToBuy, From: from[m.Source], Cost: isk(m.BuyCost)}
			if m.Source == engine.BuildSourceHub && m.NearCost > 0 {
				b.Other = isk(m.NearCost)
			} else if m.Source == engine.BuildSourceNear && m.HubCost > 0 {
				b.Other = isk(m.HubCost)
			}
			line.ToBuy = append(line.ToBuy, b)
		}
		rows = append(rows, line)
	}
	out := map[string]any{
		"generated_at": env.GeneratedAt, "stale": env.Stale,
		"build_system": res.BuildSystem, "hub": res.HubSystem, "hub_jumps": res.HubJumps,
		"batches": rows,
		"notes":   "Each batch is sized to about a month of sales by default at a tenth of the market. Owned materials are charged at market value, not free, and are never counted for two batches. Ranked by profit per day the ISK is tied up.",
	}
	if len(res.Warnings) > 0 {
		out["warnings"] = res.Warnings
	}
	summary := fmt.Sprintf("%d batches", len(rows))
	if env.Stale {
		summary += ", stale"
	}
	return out, summary, nil
}
