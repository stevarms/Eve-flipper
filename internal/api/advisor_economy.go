package api

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"eve-flipper/internal/auth"
	"eve-flipper/internal/db"
	"eve-flipper/internal/engine"
)

// advisor_economy.go — advisor/MCP tools for the pilot's whole economy
// beyond market stock: net worth across every wallet, live industry jobs,
// PI colonies, LP and PLEX. Skills and capacity live in advisor_skills.go.
//
// Each tool is a thin method that gathers inputs and a pure shape function
// that turns them into the compact JSON the model reads, so the shaping is
// testable without ESI. Every tool covers all of the user's characters and
// turns a per-character failure into a warnings entry.

const netWorthStoredMaxAge = time.Hour

// --- get_net_worth -----------------------------------------------------------

type nwHolderRow struct {
	Kind       string `json:"kind"`
	Name       string `json:"name"`
	Wallet     string `json:"wallet"`
	Assets     string `json:"assets"`
	SellOrders string `json:"sell_orders"`
	BuyEscrow  string `json:"buy_escrow"`
	Total      string `json:"total"`
	Included   bool   `json:"included"`
	Error      string `json:"error,omitempty"`
}

type nwAssetRow struct {
	Item  string `json:"item"`
	Qty   int64  `json:"qty"`
	Value string `json:"value"`
}

type nwTrendPoint struct {
	Date  string `json:"date"`
	Total string `json:"total"`
}

func shapeNetWorth(nw engine.NetWorth, asOf, source string, history []db.NetWorthPoint, warnings []string, typeName func(int32) string) map[string]any {
	holders := append([]engine.NetWorthHolder(nil), nw.Holders...)
	sort.SliceStable(holders, func(i, j int) bool {
		if holders[i].Included != holders[j].Included {
			return holders[i].Included
		}
		return holders[i].TotalISK > holders[j].TotalISK
	})
	hrows := make([]nwHolderRow, 0, len(holders))
	for _, h := range holders {
		name := strings.TrimSpace(h.Name)
		if name == "" {
			name = fmt.Sprintf("%s %d", h.Kind, h.ID)
		}
		hrows = append(hrows, nwHolderRow{
			Kind: h.Kind, Name: name,
			Wallet: isk(h.WalletISK), Assets: isk(h.AssetsISK),
			SellOrders: isk(h.SellOrdersISK), BuyEscrow: isk(h.BuyEscrowISK),
			Total: isk(h.TotalISK), Included: h.Included, Error: h.Error,
		})
		if h.Error != "" {
			warnings = append(warnings, fmt.Sprintf("%s: some data could not be fetched (%s); figures cover the rest", name, h.Error))
		}
	}
	assets := make([]nwAssetRow, 0, advisorMaxToolRows)
	for i, a := range nw.TopAssets {
		if i >= advisorMaxToolRows {
			break
		}
		name := strings.TrimSpace(a.TypeName)
		if name == "" || strings.HasPrefix(name, "Type #") {
			name = typeName(a.TypeID)
		}
		assets = append(assets, nwAssetRow{Item: name, Qty: a.Quantity, Value: isk(a.ValueISK)})
	}
	trend := make([]nwTrendPoint, 0, len(history))
	if len(history) > 30 {
		history = history[len(history)-30:]
	}
	for _, p := range history {
		trend = append(trend, nwTrendPoint{Date: p.Date, Total: isk(p.TotalISK)})
	}
	return map[string]any{
		"as_of":  asOf,
		"source": source,
		"total":  isk(nw.TotalISK),
		"breakdown": map[string]string{
			"wallets":     isk(nw.Breakdown.WalletsISK),
			"assets":      isk(nw.Breakdown.AssetsISK),
			"sell_orders": isk(nw.Breakdown.SellOrdersISK),
			"buy_escrow":  isk(nw.Breakdown.BuyEscrowISK),
		},
		"holders":        hrows,
		"top_assets":     assets,
		"trend_30d":      trend,
		"unpriced_types": nw.UnpricedTypes,
		"warnings":       nonNilStrings(warnings),
	}
}

func (s *Server) advisorNetWorth(scope advisorScope) (any, string, error) {
	if s.sessions == nil || len(s.sessions.ListForUser(scope.userID)) == 0 {
		return nil, "", fmt.Errorf("not logged in")
	}
	excluded := s.netWorthExcluded(scope.userID)
	var nw engine.NetWorth
	var warnings []string
	asOf, source := "", ""

	if s.db != nil {
		if snap, err := s.db.GetLatestNetWorthSnapshot(scope.userID); err == nil && snap != nil && snap.Detail != "" {
			if at, perr := time.Parse(time.RFC3339, snap.UpdatedAt); perr == nil && time.Since(at) < netWorthStoredMaxAge {
				var detail netWorthDetail
				if json.Unmarshal([]byte(snap.Detail), &detail) == nil {
					nw = applyNetWorthExclusions(detail.NetWorth, excluded)
					warnings = detail.Warnings
					asOf, source = snap.UpdatedAt, "stored"
				}
			}
		}
	}
	if source == "" {
		detail, at, err := s.refreshNetWorth(scope.userID, excluded)
		if err != nil {
			return nil, "", err
		}
		nw, warnings = detail.NetWorth, detail.Warnings
		asOf, source = at.Format(time.RFC3339), "fresh"
	}

	var history []db.NetWorthPoint
	if s.db != nil {
		history, _ = s.db.ListNetWorthHistory(scope.userID, time.Now().UTC().AddDate(0, 0, -29))
	}
	s.mu.RLock()
	sdeData := s.sdeData.Load()
	s.mu.RUnlock()
	out := shapeNetWorth(nw, asOf, source, history, warnings, func(id int32) string { return s.typeNameOrPlaceholder(sdeData, id) })
	return out, fmt.Sprintf("%s total across %d holders (%s)", isk(nw.TotalISK), len(nw.Holders), source), nil
}

// --- get_industry_jobs -------------------------------------------------------

type jobSlotUse struct {
	Used int `json:"used"`
	Max  int `json:"max"`
}

type jobsCharacterRow struct {
	Character     string      `json:"character"`
	Manufacturing *jobSlotUse `json:"manufacturing,omitempty"`
	Science       *jobSlotUse `json:"science,omitempty"`
	Reactions     *jobSlotUse `json:"reactions,omitempty"`
	NextFinish    string      `json:"next_finish,omitempty"`
	Note          string      `json:"note,omitempty"`
}

type jobRow struct {
	Character string  `json:"character"`
	Owner     string  `json:"owner"`
	Activity  string  `json:"activity"`
	Product   string  `json:"product"`
	Runs      int     `json:"runs"`
	Status    string  `json:"status"`
	Where     string  `json:"where"`
	Ends      string  `json:"ends"`
	HoursLeft float64 `json:"hours_left"`

	end time.Time
}

func industryActivityName(id int) string {
	switch id {
	case 1:
		return "manufacturing"
	case 3:
		return "te_research"
	case 4:
		return "me_research"
	case 5:
		return "copying"
	case 8:
		return "invention"
	case 9, 11:
		return "reactions"
	default:
		return fmt.Sprintf("activity_%d", id)
	}
}

// industrySlotClass is which slot pool an activity draws from.
func industrySlotClass(activityID int) string {
	switch activityID {
	case 1:
		return "manufacturing"
	case 3, 4, 5, 8:
		return "science"
	case 9, 11:
		return "reactions"
	}
	return ""
}

// industryJobStatus turns ESI's status into the tool's. ESI keeps a finished
// job "active" until it is delivered, so an active job past its end date is
// ready.
func industryJobStatus(esiStatus string, end time.Time, now time.Time) string {
	switch esiStatus {
	case "active":
		if !end.IsZero() && !end.After(now) {
			return "ready"
		}
		return "active"
	case "ready", "paused", "delivered", "cancelled", "reverted":
		return esiStatus
	default:
		return esiStatus
	}
}

type industryJobsInput struct {
	Jobs             []db.IndustryESIJob
	CharacterNames   map[int64]string
	CharacterOrder   []int64
	Capacity         map[int64]characterCapacity
	TypeName         func(int32) string
	FacilityName     func(facilityID, characterID int64) string
	IncludeCompleted bool
	Now              time.Time
	Warnings         []string
}

func shapeIndustryJobs(in industryJobsInput) map[string]any {
	type slotCount struct{ manufacturing, science, reactions int }
	used := map[int64]*slotCount{}
	next := map[int64]time.Time{}
	summary := map[string]int{"active": 0, "ready_to_deliver": 0, "paused": 0}

	rows := make([]jobRow, 0, len(in.Jobs))
	for _, j := range in.Jobs {
		end, _ := time.Parse(time.RFC3339, j.EndDate)
		status := industryJobStatus(j.Status, end, in.Now)
		occupying := status == "active" || status == "ready" || status == "paused"
		switch status {
		case "active":
			summary["active"]++
			if n, ok := next[j.CharacterID]; !ok || end.Before(n) {
				next[j.CharacterID] = end
			}
		case "ready":
			summary["ready_to_deliver"]++
		case "paused":
			summary["paused"]++
		}
		if occupying {
			c := used[j.CharacterID]
			if c == nil {
				c = &slotCount{}
				used[j.CharacterID] = c
			}
			switch industrySlotClass(int(j.ActivityID)) {
			case "manufacturing":
				c.manufacturing++
			case "science":
				c.science++
			case "reactions":
				c.reactions++
			}
		}
		if !occupying && !in.IncludeCompleted {
			continue
		}
		product := j.ProductTypeID
		if product == 0 {
			product = j.BlueprintTypeID
		}
		owner := "character"
		if j.CorporationID != 0 {
			owner = "corporation"
		}
		name := in.CharacterNames[j.CharacterID]
		if name == "" {
			name = fmt.Sprintf("Character %d", j.CharacterID)
		}
		hours := 0.0
		if !end.IsZero() && end.After(in.Now) {
			hours = round1(end.Sub(in.Now).Hours())
		}
		rows = append(rows, jobRow{
			Character: name, Owner: owner,
			Activity: industryActivityName(int(j.ActivityID)),
			Product:  in.TypeName(product),
			Runs:     int(j.Runs), Status: status,
			Where: in.FacilityName(j.FacilityID, j.CharacterID),
			Ends:  j.EndDate, HoursLeft: hours, end: end,
		})
	}
	rank := func(st string) int {
		switch st {
		case "ready":
			return 0
		case "active":
			return 1
		case "paused":
			return 2
		}
		return 3
	}
	sort.SliceStable(rows, func(i, k int) bool {
		if rank(rows[i].Status) != rank(rows[k].Status) {
			return rank(rows[i].Status) < rank(rows[k].Status)
		}
		return rows[i].end.Before(rows[k].end)
	})
	total := len(rows)
	if len(rows) > advisorMaxToolRows*2 {
		rows = rows[:advisorMaxToolRows*2]
	}

	byChar := make([]jobsCharacterRow, 0, len(in.CharacterOrder))
	for _, id := range in.CharacterOrder {
		r := jobsCharacterRow{Character: in.CharacterNames[id]}
		c := used[id]
		if c == nil {
			c = &slotCount{}
		}
		if capy, ok := in.Capacity[id]; ok {
			r.Manufacturing = &jobSlotUse{Used: c.manufacturing, Max: capy.ManufacturingSlots}
			r.Science = &jobSlotUse{Used: c.science, Max: capy.ScienceSlots}
			r.Reactions = &jobSlotUse{Used: c.reactions, Max: capy.ReactionSlots}
		} else {
			r.Manufacturing = &jobSlotUse{Used: c.manufacturing}
			r.Science = &jobSlotUse{Used: c.science}
			r.Reactions = &jobSlotUse{Used: c.reactions}
			r.Note = "skills unreadable: slot maximums unknown"
		}
		if n, ok := next[id]; ok {
			r.NextFinish = n.UTC().Format(time.RFC3339)
		}
		byChar = append(byChar, r)
	}
	return map[string]any{
		"summary":      summary,
		"by_character": byChar,
		"jobs":         rows,
		"job_count":    total,
		"warnings":     nonNilStrings(in.Warnings),
	}
}

func (s *Server) advisorIndustryJobs(scope advisorScope, includeCompleted bool) (any, string, error) {
	sessions, err := s.authSessionsForScope(nil, scope.userID, scope.characterID, scope.allScope, true)
	if err != nil {
		return nil, "", err
	}
	jobs, jobErrs := s.fetchTrackedIndustryJobs(scope.userID)
	inScope := map[int64]bool{}
	names := map[int64]string{}
	order := make([]int64, 0, len(sessions))
	tokens := map[int64]string{}
	for _, sess := range sessions {
		inScope[sess.CharacterID] = true
		names[sess.CharacterID] = sess.CharacterName
		order = append(order, sess.CharacterID)
		if tok, terr := s.sessions.EnsureValidTokenForUserCharacter(s.sso, scope.userID, sess.CharacterID); terr == nil {
			tokens[sess.CharacterID] = tok
		}
	}
	filtered := jobs[:0]
	for _, j := range jobs {
		if inScope[j.CharacterID] {
			filtered = append(filtered, j)
		}
	}
	capacity, capWarn := s.capacityByCharacter(scope.userID, sessions)
	warnings := append(warningsFromErrors(jobErrs), capWarn...)

	s.mu.RLock()
	sdeData := s.sdeData.Load()
	s.mu.RUnlock()
	facilityCache := map[int64]string{}
	facility := func(facilityID, characterID int64) string {
		if facilityID <= 0 {
			return "unknown facility"
		}
		if n, ok := facilityCache[facilityID]; ok {
			return n
		}
		var n string
		if isPlayerStructure(facilityID) {
			n = strings.TrimSpace(s.esi.StructureName(facilityID, tokens[characterID]))
			if n == "" || strings.HasPrefix(n, "Location ") {
				n = fmt.Sprintf("Structure %d", facilityID)
			}
		} else {
			n = s.esi.StationName(facilityID)
		}
		facilityCache[facilityID] = n
		return n
	}
	out := shapeIndustryJobs(industryJobsInput{
		Jobs: filtered, CharacterNames: names, CharacterOrder: order, Capacity: capacity,
		TypeName:     func(id int32) string { return s.typeNameOrPlaceholder(sdeData, id) },
		FacilityName: facility, IncludeCompleted: includeCompleted, Now: time.Now().UTC(),
		Warnings: warnings,
	})
	sum := out["summary"].(map[string]int)
	return out, fmt.Sprintf("%d active, %d ready to deliver, %d paused", sum["active"], sum["ready_to_deliver"], sum["paused"]), nil
}

// warningsFromErrors rewrites "<name>: <error>" strings with the fix.
func warningsFromErrors(errs []string) []string {
	out := make([]string, 0, len(errs))
	for _, e := range errs {
		name, rest, ok := strings.Cut(e, ": ")
		if !ok {
			out = append(out, e)
			continue
		}
		out = append(out, characterWarning(name, fmt.Errorf("%s", rest)))
	}
	return out
}

// --- get_pi_colonies ---------------------------------------------------------

type piColonyRow struct {
	Character         string `json:"character"`
	System            string `json:"system"`
	PlanetType        string `json:"planet_type"`
	ExpiredExtractors int    `json:"expired_extractors"`
	IdleFactories     int    `json:"idle_factories"`
	ExtractorExpires  string `json:"extractor_expires,omitempty"`
	NetISKPerDay      string `json:"net_isk_per_day"`
	Status            string `json:"status"`

	expires time.Time
}

type piCharacterRow struct {
	Character    string `json:"character"`
	Colonies     int    `json:"colonies"`
	MaxColonies  int    `json:"max_colonies,omitempty"`
	Unused       int    `json:"unused_colony_slots,omitempty"`
	Stalled      int    `json:"stalled"`
	NetISKPerDay string `json:"net_isk_per_day"`
}

// piColonyStatus: stalled when an extractor program has run out or a
// factory has no schematic, expiring_24h when the next program ends within
// a day, unknown when ESI gave no detail.
func piColonyStatus(r piPlanetRow, now time.Time) (string, time.Time) {
	var exp time.Time
	if r.NextExpiry != "" {
		exp, _ = time.Parse(time.RFC3339, r.NextExpiry)
	}
	switch {
	case r.Status == "detail_unavailable":
		return "unknown", exp
	case r.ExpiredExtractorPins > 0 || r.IdleFactoryPins > 0:
		return "stalled", exp
	case !exp.IsZero() && exp.Sub(now) <= 24*time.Hour:
		return "expiring_24h", exp
	default:
		return "running", exp
	}
}

func shapePIColonies(rows []piPlanetRow, characterOrder []int64, names map[int64]string, capacity map[int64]characterCapacity, warnings []string, now time.Time) map[string]any {
	type agg struct {
		colonies, stalled int
		net               float64
	}
	per := map[int64]*agg{}
	colonies := make([]piColonyRow, 0, len(rows))
	var totalNet, lost float64
	stalled := 0
	for _, r := range rows {
		status, exp := piColonyStatus(r, now)
		a := per[r.CharacterID]
		if a == nil {
			a = &agg{}
			per[r.CharacterID] = a
		}
		a.colonies++
		a.net += r.NetISKPerDay
		totalNet += r.NetISKPerDay
		if status == "stalled" {
			a.stalled++
			stalled++
			// Expired extractors still report their programmed output, so
			// the share that has stopped is what the colony is losing.
			if r.ExtractorPins > 0 && r.ExpiredExtractorPins > 0 {
				lost += r.ExtractorValueISKPerDay * float64(r.ExpiredExtractorPins) / float64(r.ExtractorPins)
			}
		}
		system := r.SolarSystemName
		if system == "" {
			system = fmt.Sprintf("System %d", r.SolarSystemID)
		}
		name := r.CharacterName
		if name == "" {
			name = names[r.CharacterID]
		}
		row := piColonyRow{
			Character: name, System: system, PlanetType: r.PlanetType,
			ExpiredExtractors: r.ExpiredExtractorPins, IdleFactories: r.IdleFactoryPins,
			NetISKPerDay: isk(r.NetISKPerDay), Status: status, expires: exp,
		}
		if !exp.IsZero() {
			row.ExtractorExpires = exp.UTC().Format(time.RFC3339)
		}
		colonies = append(colonies, row)
	}
	rank := map[string]int{"stalled": 0, "expiring_24h": 1, "unknown": 2, "running": 3}
	sort.SliceStable(colonies, func(i, j int) bool {
		if rank[colonies[i].Status] != rank[colonies[j].Status] {
			return rank[colonies[i].Status] < rank[colonies[j].Status]
		}
		ei, ej := colonies[i].expires, colonies[j].expires
		if ei.IsZero() != ej.IsZero() {
			return !ei.IsZero()
		}
		return ei.Before(ej)
	})
	total := len(colonies)
	if len(colonies) > advisorMaxToolRows*2 {
		colonies = colonies[:advisorMaxToolRows*2]
	}

	byChar := make([]piCharacterRow, 0, len(characterOrder))
	for _, id := range characterOrder {
		a := per[id]
		if a == nil {
			a = &agg{}
		}
		r := piCharacterRow{Character: names[id], Colonies: a.colonies, Stalled: a.stalled, NetISKPerDay: isk(a.net)}
		if c, ok := capacity[id]; ok {
			r.MaxColonies = c.MaxColonies
			if c.MaxColonies > a.colonies {
				r.Unused = c.MaxColonies - a.colonies
			}
		}
		byChar = append(byChar, r)
	}
	summary := map[string]any{
		"colonies":        total,
		"stalled":         stalled,
		"net_isk_per_day": isk(totalNet),
	}
	if lost > 0 {
		summary["lost_isk_per_day_stalled"] = isk(lost)
	}
	return map[string]any{
		"summary":      summary,
		"by_character": byChar,
		"colonies":     colonies,
		"warnings":     nonNilStrings(warnings),
	}
}

func (s *Server) advisorPIColonies(scope advisorScope) (any, string, error) {
	sessions, err := s.authSessionsForScope(nil, scope.userID, scope.characterID, scope.allScope, true)
	if err != nil {
		return nil, "", err
	}
	resp, err := s.buildPIPlanets(scope.userID, scope.characterID, scope.allScope, nil)
	if err != nil {
		return nil, "", err
	}
	names := map[int64]string{}
	order := make([]int64, 0, len(sessions))
	for _, sess := range sessions {
		names[sess.CharacterID] = sess.CharacterName
		order = append(order, sess.CharacterID)
	}
	capacity, capWarn := s.capacityByCharacter(scope.userID, sessions)
	warnings := append(warningsFromErrors(resp.Warnings), capWarn...)
	out := shapePIColonies(resp.Planets, order, names, capacity, warnings, time.Now().UTC())
	if timer := s.advisorPIAlphaTimer(scope.userID, time.Now().UTC()); timer != nil {
		out["alpha_accounts_manual_timer"] = timer
	}
	sum := out["summary"].(map[string]any)
	return out, fmt.Sprintf("%d colonies, %d stalled", sum["colonies"], sum["stalled"]), nil
}

// --- get_lp_balances ---------------------------------------------------------

// lpHolder is one holder of LP with a corporation: a character (read from
// ESI) or a player corporation (typed by the user, since ESI cannot read
// corporation LP; Source and AsOf say so).
type lpHolder struct {
	Character   string `json:"character,omitempty"`
	Corporation string `json:"corporation,omitempty"`
	LP          int64  `json:"lp"`
	Source      string `json:"source,omitempty"`
	AsOf        string `json:"as_of,omitempty"`
}

type lpCorpRow struct {
	Corporation string     `json:"corporation"`
	LP          int64      `json:"lp"`
	CorpLP      int64      `json:"corp_lp,omitempty"`
	HeldBy      []lpHolder `json:"held_by"`
}

type characterLP struct {
	Character string
	Balances  []lpBalance
	Reason    string
}

func lpReasonWarning(name, reason string) string {
	switch reason {
	case "missing_scope":
		return name + ": missing esi-characters.read_loyalty.v1 (re-authenticate)"
	case "token":
		return name + ": login expired (re-authenticate)"
	default:
		return name + ": LP could not be read from ESI"
	}
}

func shapeLPBalances(chars []characterLP, corp []db.CorpLPEntry) map[string]any {
	byCorp := map[int32]*lpCorpRow{}
	var warnings []string
	for _, c := range chars {
		if c.Reason != "" {
			warnings = append(warnings, lpReasonWarning(c.Character, c.Reason))
			continue
		}
		for _, b := range c.Balances {
			if b.LoyaltyPoints <= 0 {
				continue
			}
			row := byCorp[b.CorporationID]
			if row == nil {
				row = &lpCorpRow{Corporation: b.Name}
				byCorp[b.CorporationID] = row
			}
			row.LP += b.LoyaltyPoints
			row.HeldBy = append(row.HeldBy, lpHolder{Character: c.Character, LP: b.LoyaltyPoints})
		}
	}
	for _, e := range corp {
		if e.LoyaltyPoints <= 0 {
			continue
		}
		row := byCorp[e.CorporationID]
		if row == nil {
			row = &lpCorpRow{Corporation: e.CorporationName}
			byCorp[e.CorporationID] = row
		}
		row.LP += e.LoyaltyPoints
		row.CorpLP += e.LoyaltyPoints
		row.HeldBy = append(row.HeldBy, lpHolder{Corporation: e.HolderName, LP: e.LoyaltyPoints, Source: "entered by hand", AsOf: e.UpdatedAt})
	}
	rows := make([]lpCorpRow, 0, len(byCorp))
	for _, r := range byCorp {
		sort.Slice(r.HeldBy, func(i, j int) bool { return r.HeldBy[i].LP > r.HeldBy[j].LP })
		rows = append(rows, *r)
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].LP > rows[j].LP })
	return map[string]any{
		"total_by_corporation": rows,
		"valuation":            "LP is not valued here. To price it, run the LP Store tab for the corporation.",
		"corp_lp_note":         "ESI cannot read corporation LP. Corporation holders are balances the user typed in the LP Store tab, as of the date shown; they may be out of date.",
		"warnings":             nonNilStrings(warnings),
	}
}

func (s *Server) advisorLPBalances(scope advisorScope) (any, string, error) {
	sessions, err := s.authSessionsForScope(nil, scope.userID, scope.characterID, scope.allScope, true)
	if err != nil {
		return nil, "", err
	}
	chars := make([]characterLP, len(sessions))
	done := make(chan struct{}, len(sessions))
	for i, sess := range sessions {
		go func(i int, sess *auth.Session) {
			bal, reason := s.characterLPBalances(scope.userID, sess)
			chars[i] = characterLP{Character: sess.CharacterName, Balances: bal, Reason: reason}
			done <- struct{}{}
		}(i, sess)
	}
	for range sessions {
		<-done
	}
	corp, err := s.db.ListCorpLP(scope.userID)
	if err != nil {
		corp = nil
	}
	out := shapeLPBalances(chars, corp)
	return out, fmt.Sprintf("LP held with %d corporations", len(out["total_by_corporation"].([]lpCorpRow))), nil
}

// --- get_plex_market ---------------------------------------------------------

func shapePLEXMarket(d engine.PLEXDashboard, omegaPLEX int) map[string]any {
	p := d.PLEXPrice
	out := map[string]any{
		"price": map[string]any{
			"buy":            isk(p.BuyPrice),
			"sell":           isk(p.SellPrice),
			"spread":         isk(p.Spread),
			"spread_pct":     round2(p.SpreadPct),
			"volume_24h":     p.Volume24h,
			"percentile_90d": round1(p.Percentile90d),
		},
		"signal": map[string]any{
			"action":     d.Signal.Action,
			"confidence": round1(d.Signal.Confidence),
			"reasons":    nonNilStrings(d.Signal.Reasons),
		},
		"vault_note": "The account PLEX vault is not readable through ESI; only PLEX in hangars appears (as an asset in the capital review and net worth).",
	}
	if ind := d.Indicators; ind != nil {
		out["trend"] = map[string]any{
			"change_24h_pct":  round2(ind.Change24h),
			"change_7d_pct":   round2(ind.Change7d),
			"change_30d_pct":  round2(ind.Change30d),
			"sma7":            isk(ind.SMA7),
			"sma30":           isk(ind.SMA30),
			"rsi14":           round1(ind.RSI),
			"ccp_sale_signal": ind.CCPSaleSignal,
		}
	}
	// Where today's price sits in the last 30 daily averages.
	if n := len(d.History); n > 0 && p.SellPrice > 0 {
		hist := d.History
		if n > 30 {
			hist = hist[n-30:]
		}
		below := 0
		for _, h := range hist {
			if h.Average < p.SellPrice {
				below++
			}
		}
		out["percentile_30d"] = round1(100 * float64(below) / float64(len(hist)))
	}
	if omegaPLEX > 0 && p.SellPrice > 0 {
		out["omega"] = map[string]any{
			"plex_per_month":            omegaPLEX,
			"isk_per_month_per_account": isk(float64(omegaPLEX) * p.SellPrice),
			"note":                      "Buying PLEX at the current sell price. Multiply by the number of Omega accounts.",
		}
	}
	return out
}

func (s *Server) advisorPLEXMarket(scope advisorScope) (any, string, error) {
	if !s.isReady() {
		return nil, "", fmt.Errorf("SDE not loaded yet")
	}
	salesTax, brokerFee := 3.6, 1.0
	if cfg := s.loadConfigForUser(scope.userID); cfg != nil {
		if cfg.SalesTaxPercent > 0 && cfg.SalesTaxPercent <= 100 {
			salesTax = cfg.SalesTaxPercent
		}
		if cfg.BrokerFeePercent >= 0 && cfg.BrokerFeePercent <= 100 && cfg.BrokerFeePercent != 0 {
			brokerFee = cfg.BrokerFeePercent
		}
	}
	d, err := s.plexDashboardFor(salesTax, brokerFee, engine.NESPrices{}, 0)
	if err != nil {
		return nil, "", err
	}
	_, _, omega := engine.NESPrices{}.Resolve()
	out := shapePLEXMarket(d, omega)
	return out, fmt.Sprintf("PLEX %s sell, signal %s", isk(d.PLEXPrice.SellPrice), d.Signal.Action), nil
}
