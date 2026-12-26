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
	"strings"
	"sync"
	"time"

	"eve-flipper/internal/db"
	"eve-flipper/internal/engine"
	"eve-flipper/internal/esi"
	"eve-flipper/internal/sde"
)

// haul_suggest.go — "what should I load up, and is the trip worth my time?"
//
// Reads the order books of the trade hubs, loads one ship for every pair of
// them, and ranks the trips by ISK per hour of flying. engine.PlanHaul decides
// what goes in the hold.

type haulHub struct {
	Name      string
	SystemID  int32
	StationID int64
	RegionID  int32
}

var haulHubs = []haulHub{
	{"Jita", 30000142, 60003760, 10000002},
	{"Amarr", 30002187, 60008494, 10000043},
	{"Dodixie", 30002659, 60011866, 10000032},
	{"Rens", 30002510, 60004588, 10000030},
	{"Hek", 30002053, 60005686, 10000042},
}

const (
	haulTypesPerPair    = 60 // types whose price history is looked up, per trip
	haulHistoryWorkers  = 10
	haulDangerTrips     = 6
	haulDefaultMinLine  = 2e6
	haulDefaultMinHour  = 50e6
	haulDefaultCapital  = 1e9
	haulDefaultSellDays = 7.0
	haulMinutesPerJump  = 2.0
	haulHighSec         = 0.45
)

type haulSuggestRequest struct {
	Hubs           []string `json:"hubs"`
	CargoM3        float64  `json:"cargo_m3"`
	MaxCapital     float64  `json:"max_capital"`
	MinutesPerJump float64  `json:"minutes_per_jump"`
	SellDays       float64  `json:"sell_days"`
	MinISKPerHour  float64  `json:"min_isk_per_hour"`
	AllowLowSec    bool     `json:"allow_low_sec"`
}

type haulSuggestTrip struct {
	engine.HaulTrip
	From string `json:"from"`
	To   string `json:"to"`
	// The best load for the way back, so a round trip can be judged.
	BackProfit         float64  `json:"back_profit"`
	RoundISKPerHour    float64  `json:"round_isk_per_hour"`
	WorthIt            bool     `json:"worth_it"`
	DangerousSystems   []string `json:"dangerous_systems"`
	DangerChecked      bool     `json:"danger_checked"`
	PassesLowSec       bool     `json:"passes_low_sec"`
	SharePaidOnArrival float64  `json:"share_paid_on_arrival"`
}

type haulSuggestResult struct {
	GeneratedAt    string            `json:"generated_at"`
	CargoM3        float64           `json:"cargo_m3"`
	MaxCapital     float64           `json:"max_capital"`
	MinutesPerJump float64           `json:"minutes_per_jump"`
	SellDays       float64           `json:"sell_days"`
	MinISKPerHour  float64           `json:"min_isk_per_hour"`
	Rows           []haulSuggestTrip `json:"rows"`
	Warnings       []string          `json:"warnings"`
}

func (s *Server) handleHaulSuggestions(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, s.storedAdvisorRun(userIDFromRequest(r), db.AdvisorRunRoutes))
}

func (s *Server) handleHaulSuggestionsRun(w http.ResponseWriter, r *http.Request) {
	userID := userIDFromRequest(r)
	if !s.isReady() {
		writeError(w, http.StatusServiceUnavailable, "SDE not loaded yet")
		return
	}
	var req haulSuggestRequest
	r.Body = http.MaxBytesReader(w, r.Body, defaultAPIRequestBodyMaxBytes)
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil && !errors.Is(err, io.EOF) {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	hubs := pickHaulHubs(req.Hubs)
	if len(hubs) < 2 {
		writeError(w, http.StatusBadRequest, "pick at least two trade hubs")
		return
	}

	em, ok := beginNdjson(w, r)
	if !ok {
		return
	}
	defer em.Done()
	result, err := s.runHaulSuggestions(r.Context(), userID, req, hubs, em.Progress)
	if err != nil {
		em.Error(err.Error())
		return
	}
	s.saveAdvisorRun(userID, db.AdvisorRunRoutes, result.GeneratedAt, result)
	em.Result(result)
}

// pickHaulHubs matches names against the known hubs; none named means all.
func pickHaulHubs(names []string) []haulHub {
	if len(names) == 0 {
		return haulHubs
	}
	var out []haulHub
	for _, h := range haulHubs {
		for _, n := range names {
			if strings.EqualFold(strings.TrimSpace(n), h.Name) {
				out = append(out, h)
				break
			}
		}
	}
	return out
}

func (req *haulSuggestRequest) fillDefaults(cargo, capital float64) {
	set := func(v *float64, def float64) {
		if *v <= 0 {
			*v = def
		}
	}
	if cargo <= 0 {
		cargo = 5000
	}
	if capital <= 0 {
		capital = haulDefaultCapital
	}
	set(&req.CargoM3, cargo)
	set(&req.MaxCapital, capital)
	set(&req.MinutesPerJump, haulMinutesPerJump)
	set(&req.SellDays, haulDefaultSellDays)
	set(&req.MinISKPerHour, haulDefaultMinHour)
}

// hubBook is one station's orders by type.
type hubBook struct {
	asks map[int32][]esi.MarketOrder
	bids map[int32][]esi.MarketOrder
}

func newHubBook(orders []esi.MarketOrder, stationID int64) hubBook {
	b := hubBook{asks: map[int32][]esi.MarketOrder{}, bids: map[int32][]esi.MarketOrder{}}
	for _, o := range orders {
		if o.LocationID != stationID {
			continue
		}
		if o.IsBuyOrder {
			b.bids[o.TypeID] = append(b.bids[o.TypeID], o)
		} else {
			b.asks[o.TypeID] = append(b.asks[o.TypeID], o)
		}
	}
	return b
}

// haulItems lists the types that look worth moving between two books, most
// promising first. Price history is filled in later.
func haulItems(from, to hubBook, sdeData *sde.Data, opts engine.HaulOptions, limit int) []engine.HaulItem {
	type ranked struct {
		item  engine.HaulItem
		score float64
	}
	var all []ranked
	for typeID, asks := range from.asks {
		t := sdeData.Types[typeID]
		if t == nil || t.Volume <= 0 || engine.IsMarketDisabledTypeID(typeID) {
			continue
		}
		it := engine.HaulItem{TypeID: typeID, TypeName: t.Name, UnitM3: t.Volume, Asks: asks, Bids: to.bids[typeID]}
		for _, o := range to.asks[typeID] {
			if o.Price > 0 && (it.DestAsk == 0 || o.Price < it.DestAsk) {
				it.DestAsk = o.Price
			}
		}
		if score := engine.RoughHaulPotential(it, opts); score >= opts.MinLineProfit && score > 0 {
			all = append(all, ranked{it, score})
		}
	}
	sort.Slice(all, func(i, j int) bool {
		if all[i].score != all[j].score {
			return all[i].score > all[j].score
		}
		return all[i].item.TypeID < all[j].item.TypeID
	})
	if len(all) > limit {
		all = all[:limit]
	}
	out := make([]engine.HaulItem, len(all))
	for i, r := range all {
		out[i] = r.item
	}
	return out
}

// tradedAverages summarises a region's history: volume-weighted price over 30
// and 7 days, and units per day over 30.
func tradedAverages(entries []esi.HistoryEntry, now time.Time) (avg30, avg7, daily float64) {
	from30 := now.AddDate(0, 0, -30).Format("2006-01-02")
	from7 := now.AddDate(0, 0, -7).Format("2006-01-02")
	var v30, isk30, v7, isk7 float64
	for _, e := range entries {
		if e.Date < from30 || e.Volume <= 0 || e.Average <= 0 {
			continue
		}
		v := float64(e.Volume)
		v30 += v
		isk30 += v * e.Average
		if e.Date >= from7 {
			v7 += v
			isk7 += v * e.Average
		}
	}
	if v30 > 0 {
		avg30 = isk30 / v30
	}
	if v7 > 0 {
		avg7 = isk7 / v7
	}
	return avg30, avg7, v30 / 30
}

// regionHistory reads an item's price history, from the local cache first.
func (s *Server) regionHistory(regionID, typeID int32) []esi.HistoryEntry {
	if s.db != nil {
		if entries, ok := s.db.GetMarketHistory(regionID, typeID); ok {
			return entries
		}
	}
	entries, err := s.esi.FetchMarketHistory(regionID, typeID)
	if err != nil {
		return nil
	}
	if s.db != nil {
		s.db.SetMarketHistory(regionID, typeID, entries)
	}
	return entries
}

func (s *Server) runHaulSuggestions(
	ctx context.Context,
	userID string,
	req haulSuggestRequest,
	hubs []haulHub,
	progress func(string),
) (haulSuggestResult, error) {
	cfg := s.loadConfigForUser(userID)
	if cfg != nil {
		req.fillDefaults(cfg.CargoCapacity, cfg.MaxInvestment)
	} else {
		req.fillDefaults(0, 0)
	}
	out := haulSuggestResult{
		GeneratedAt: time.Now().UTC().Format(time.RFC3339),
		CargoM3:     req.CargoM3, MaxCapital: req.MaxCapital, MinutesPerJump: req.MinutesPerJump,
		SellDays: req.SellDays, MinISKPerHour: req.MinISKPerHour,
		Rows: []haulSuggestTrip{}, Warnings: []string{},
	}
	sdeData := s.sdeData.Load()
	fees := s.resolveFeeProfile(userID, 0)

	// --- Every hub's order book ---
	books := map[string]hubBook{}
	for _, h := range hubs {
		if err := ctx.Err(); err != nil {
			return out, err
		}
		progress("Reading orders in " + h.Name)
		orders, err := s.esi.FetchRegionOrders(h.RegionID, "all")
		if err != nil {
			log.Printf("[ROUTES] orders for %s: %v", h.Name, err)
			out.Warnings = append(out.Warnings, h.Name+" could not be read and was left out.")
			continue
		}
		books[h.Name] = newHubBook(orders, h.StationID)
	}

	// --- What looks worth moving on each trip ---
	type leg struct {
		from, to haulHub
		opts     engine.HaulOptions
		items    []engine.HaulItem
		low      bool
	}
	var legs []*leg
	for _, from := range hubs {
		for _, to := range hubs {
			a, okA := books[from.Name]
			b, okB := books[to.Name]
			if from.Name == to.Name || !okA || !okB {
				continue
			}
			safe := sdeData.Universe.ShortestPathMinSecurity(from.SystemID, to.SystemID, haulHighSec)
			jumps := safe
			if req.AllowLowSec {
				jumps = sdeData.Universe.ShortestPath(from.SystemID, to.SystemID)
			}
			if jumps <= 0 {
				continue
			}
			l := &leg{from: from, to: to, low: safe <= 0 || jumps < safe, opts: engine.HaulOptions{
				Jumps: jumps, MinutesPerJump: req.MinutesPerJump, CargoM3: req.CargoM3, MaxCapital: req.MaxCapital,
				SalesTaxPercent: fees.SalesTaxPercent, BrokerFeePercent: fees.BrokerFeePercent,
				SellDays: req.SellDays, MarketShare: engine.BuildSuggestMarketShare, MinLineProfit: haulDefaultMinLine,
			}}
			l.items = haulItems(a, b, sdeData, l.opts, haulTypesPerPair)
			legs = append(legs, l)
		}
	}

	// --- What those items really trade for at the destination ---
	type lookup struct{ region, typeID int32 }
	type traded struct{ avg30, avg7, daily float64 }
	found := map[lookup]traded{}
	var queue []lookup
	for _, l := range legs {
		for _, it := range l.items {
			k := lookup{l.to.RegionID, it.TypeID}
			if _, dup := found[k]; !dup {
				found[k] = traded{}
				queue = append(queue, k)
			}
		}
	}
	var (
		wg   sync.WaitGroup
		mu   sync.Mutex
		done int
		sem  = make(chan struct{}, haulHistoryWorkers)
		now  = time.Now().UTC()
	)
	for _, k := range queue {
		if ctx.Err() != nil {
			break
		}
		wg.Add(1)
		sem <- struct{}{}
		go func(k lookup) {
			defer wg.Done()
			defer func() { <-sem }()
			var t traded
			t.avg30, t.avg7, t.daily = tradedAverages(s.regionHistory(k.region, k.typeID), now)
			mu.Lock()
			found[k] = t
			done++
			if done%50 == 0 {
				progress(fmt.Sprintf("Checking real sale prices %d/%d", done, len(queue)))
			}
			mu.Unlock()
		}(k)
	}
	wg.Wait()
	if err := ctx.Err(); err != nil {
		return out, err
	}

	// --- Load each ship ---
	trips := map[[2]string]engine.HaulTrip{}
	low := map[[2]string]bool{}
	for _, l := range legs {
		for i := range l.items {
			t := found[lookup{l.to.RegionID, l.items[i].TypeID}]
			l.items[i].Avg30, l.items[i].Avg7, l.items[i].Daily = t.avg30, t.avg7, t.daily
		}
		key := [2]string{l.from.Name, l.to.Name}
		trips[key] = engine.PlanHaul(l.items, l.opts)
		low[key] = l.low
	}
	out.Rows = rankHaulTrips(trips, low, req.MinISKPerHour)

	// --- Is the way there camped? ---
	if ganker := s.ganker.Load(); ganker != nil && len(out.Rows) > 0 {
		progress("Checking recent kills on the best routes")
		bySystem := map[string]int32{}
		for _, h := range hubs {
			bySystem[h.Name] = h.SystemID
		}
		minSec := haulHighSec
		if req.AllowLowSec {
			minSec = 0
		}
		for i := range out.Rows {
			if i >= haulDangerTrips || ctx.Err() != nil {
				break
			}
			row := &out.Rows[i]
			systems, err := ganker.CheckRoute(bySystem[row.From], bySystem[row.To], minSec)
			if err != nil {
				continue
			}
			row.DangerChecked = true
			for _, sys := range systems {
				if sys.DangerLevel == "red" {
					row.DangerousSystems = append(row.DangerousSystems, fmt.Sprintf("%s (%d)", sys.SystemName, sys.KillsTotal))
				}
			}
		}
	}
	return out, ctx.Err()
}

// rankHaulTrips pairs each trip with the way back and sorts by ISK per hour.
func rankHaulTrips(trips map[[2]string]engine.HaulTrip, low map[[2]string]bool, minPerHour float64) []haulSuggestTrip {
	rows := []haulSuggestTrip{}
	for key, trip := range trips {
		if len(trip.Lines) == 0 {
			continue
		}
		row := haulSuggestTrip{
			HaulTrip: trip, From: key[0], To: key[1],
			PassesLowSec: low[key], DangerousSystems: []string{},
			WorthIt: trip.ISKPerHour >= minPerHour,
		}
		minutes := trip.Minutes
		if back, ok := trips[[2]string{key[1], key[0]}]; ok {
			row.BackProfit = back.Profit
			minutes += back.Minutes
		} else {
			minutes *= 2
		}
		row.RoundISKPerHour = (trip.Profit + row.BackProfit) / (minutes / 60)
		row.SharePaidOnArrival = trip.InstantProfit / trip.Profit * 100
		rows = append(rows, row)
	}
	sort.Slice(rows, func(i, j int) bool {
		if rows[i].ISKPerHour != rows[j].ISKPerHour {
			return rows[i].ISKPerHour > rows[j].ISKPerHour
		}
		return rows[i].From+rows[i].To < rows[j].From+rows[j].To
	})
	return rows
}

// advisorRoutes is the advisor's view of the last run.
func (s *Server) advisorRoutes(scope advisorScope, limit int) (any, string, error) {
	env := s.storedAdvisorRun(scope.userID, db.AdvisorRunRoutes)
	var res *haulSuggestResult
	if err := json.Unmarshal(env.Result, &res); err != nil || res == nil {
		return map[string]any{
			"status": "No hauling routes have been looked up yet. Ask the pilot to open Find trades, Hauling, and press Find routes.",
		}, "not run yet", nil
	}
	type item struct {
		Item     string  `json:"item"`
		Qty      int64   `json:"qty"`
		PayMax   string  `json:"pay_at_most_each"`
		SellFor  string  `json:"sell_for_each"`
		How      string  `json:"how"`
		Profit   string  `json:"profit"`
		SellDays float64 `json:"sell_days,omitempty"`
	}
	type row struct {
		Route         string   `json:"route"`
		Jumps         int      `json:"jumps"`
		Minutes       float64  `json:"minutes"`
		ISKPerHour    string   `json:"isk_per_hour"`
		RoundTrip     string   `json:"isk_per_hour_with_return_load"`
		WorthIt       bool     `json:"meets_pilots_minimum"`
		BuyCost       string   `json:"buy_cost"`
		Profit        string   `json:"profit"`
		PaidOnArrival string   `json:"profit_paid_on_arrival"`
		M3            float64  `json:"m3"`
		SellDays      float64  `json:"days_to_sell_the_rest"`
		LowSec        bool     `json:"passes_low_sec,omitempty"`
		Danger        []string `json:"systems_with_recent_kills,omitempty"`
		Items         []item   `json:"items"`
	}
	how := map[string]string{engine.HaulSellInstant: "sell to buy orders", engine.HaulSellList: "list a sell order"}
	rows := []row{}
	for i, t := range res.Rows {
		if i >= min(limit, 8) {
			break
		}
		line := row{
			Route: t.From + " to " + t.To, Jumps: t.Jumps, Minutes: math.Round(t.Minutes),
			ISKPerHour: isk(t.ISKPerHour), RoundTrip: isk(t.RoundISKPerHour), WorthIt: t.WorthIt,
			BuyCost: isk(t.BuyCost), Profit: isk(t.Profit), PaidOnArrival: isk(t.InstantProfit),
			M3: math.Round(t.M3), SellDays: round1(t.SellDays), LowSec: t.PassesLowSec, Danger: t.DangerousSystems,
		}
		for j, l := range t.Lines {
			if j >= 8 {
				break
			}
			line.Items = append(line.Items, item{
				Item: l.TypeName, Qty: l.Qty, PayMax: isk(l.MaxBuyPrice), SellFor: isk(l.MinSellPrice),
				How: how[l.Sell], Profit: isk(l.Profit), SellDays: round1(l.SellDays),
			})
		}
		rows = append(rows, line)
	}
	summary := fmt.Sprintf("%d routes", len(rows))
	if env.Stale {
		summary += ", stale"
	}
	out := map[string]any{
		"generated_at": env.GeneratedAt, "stale": env.Stale, "routes": rows,
		"cargo_m3": res.CargoM3, "budget": isk(res.MaxCapital), "pilots_minimum_isk_per_hour": isk(res.MinISKPerHour),
		"notes": "Prices move within hours: tell the pilot to re-run before flying if this is stale. Listed units are priced at what the item has really traded for and capped at a tenth of demand.",
	}
	if len(res.Warnings) > 0 {
		out["warnings"] = res.Warnings
	}
	return out, summary, nil
}
