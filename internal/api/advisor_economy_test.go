package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"eve-flipper/internal/db"
	"eve-flipper/internal/engine"
	"eve-flipper/internal/esi"
	"eve-flipper/internal/sde"
)

var testNow = time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)

func toJSONMap(t *testing.T, v any) map[string]any {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	return m
}

func TestShapeNetWorth(t *testing.T) {
	nw := engine.NetWorth{
		TotalISK:  29.9e9,
		Breakdown: engine.NetWorthBreakdown{WalletsISK: 5e9, AssetsISK: 20e9, SellOrdersISK: 4e9, BuyEscrowISK: 0.9e9},
		Holders: []engine.NetWorthHolder{
			{Kind: "character", ID: 1, Name: "Small Alt", Included: true, TotalISK: 1e9},
			{Kind: "corporation", ID: 2, Name: "Excluded Corp", Included: false, TotalISK: 50e9},
			{Kind: "corporation", ID: 3, Name: "Main Corp", Included: true, TotalISK: 20e9, WalletISK: 3e9, Error: "assets"},
		},
		UnpricedTypes: 12,
	}
	for i := 0; i < 20; i++ {
		nw.TopAssets = append(nw.TopAssets, engine.NetWorthAsset{TypeID: int32(1000 + i), TypeName: fmt.Sprintf("Item %d", i), Quantity: 1, ValueISK: float64(20-i) * 1e8})
	}
	nw.TopAssets[0].TypeName = "" // a type the SDE did not know
	var hist []db.NetWorthPoint
	for i := 0; i < 40; i++ {
		hist = append(hist, db.NetWorthPoint{Date: testNow.AddDate(0, 0, i-39).Format("2006-01-02"), TotalISK: 1e9})
	}
	out := toJSONMap(t, shapeNetWorth(nw, "2026-12-13T10:00:00Z", "stored", hist, nil,
		func(id int32) string { return fmt.Sprintf("Type #%d", id) }))

	if out["total"] != "29.90B" || out["source"] != "stored" {
		t.Fatalf("total/source = %v / %v", out["total"], out["source"])
	}
	holders := out["holders"].([]any)
	if first := holders[0].(map[string]any); first["name"] != "Main Corp" || first["wallet"] != "3.00B" {
		t.Fatalf("included holders should sort by total first, got %v", first)
	}
	if last := holders[2].(map[string]any); last["name"] != "Excluded Corp" || last["included"] != false {
		t.Fatalf("excluded holder should stay listed last as excluded, got %v", last)
	}
	assets := out["top_assets"].([]any)
	if len(assets) != advisorMaxToolRows {
		t.Fatalf("top assets = %d, want cap %d", len(assets), advisorMaxToolRows)
	}
	if assets[0].(map[string]any)["item"] != "Type #1000" {
		t.Fatalf("blank asset name should fall back, got %v", assets[0])
	}
	if n := len(out["trend_30d"].([]any)); n != 30 {
		t.Fatalf("trend points = %d, want 30", n)
	}
	w := out["warnings"].([]any)
	if len(w) != 1 || !strings.Contains(w[0].(string), "Main Corp") {
		t.Fatalf("holder error should become a warning, got %v", w)
	}
}

func TestShapeIndustryJobs(t *testing.T) {
	past := testNow.Add(-2 * time.Hour).Format(time.RFC3339)
	soon := testNow.Add(5 * time.Hour).Format(time.RFC3339)
	later := testNow.Add(30 * time.Hour).Format(time.RFC3339)
	jobs := []db.IndustryESIJob{
		{JobID: 1, CharacterID: 10, ActivityID: 1, ProductTypeID: 501, Runs: 10, Status: "active", FacilityID: 1044752365771, EndDate: later},
		{JobID: 2, CharacterID: 10, ActivityID: 1, ProductTypeID: 502, Runs: 1, Status: "active", FacilityID: 60003760, EndDate: past},
		{JobID: 3, CharacterID: 10, ActivityID: 8, BlueprintTypeID: 503, Runs: 3, Status: "active", FacilityID: 60003760, EndDate: soon},
		{JobID: 4, CharacterID: 20, CorporationID: 99, ActivityID: 11, ProductTypeID: 504, Runs: 2, Status: "paused", FacilityID: 60003760, EndDate: later},
		{JobID: 5, CharacterID: 10, ActivityID: 1, ProductTypeID: 505, Runs: 1, Status: "delivered", FacilityID: 60003760, EndDate: past},
	}
	in := industryJobsInput{
		Jobs:           jobs,
		CharacterNames: map[int64]string{10: "Tyr Isgar", 20: "Alt Two", 30: "No Skills"},
		CharacterOrder: []int64{10, 20, 30},
		Capacity: map[int64]characterCapacity{
			10: {ManufacturingSlots: 11, ScienceSlots: 11, ReactionSlots: 1},
			20: {ManufacturingSlots: 1, ScienceSlots: 1, ReactionSlots: 1},
		},
		TypeName: func(id int32) string {
			if id == 501 {
				return "Modulated Strip Miner II"
			}
			return fmt.Sprintf("Type #%d", id)
		},
		FacilityName: func(fid, cid int64) string {
			if fid == 1044752365771 {
				return "Botane - IChooseYou Market and Industry"
			}
			return "Jita IV - Moon 4 - Caldari Navy Assembly Plant"
		},
		Now:      testNow,
		Warnings: []string{"Broken Alt: login expired (re-authenticate the character)"},
	}
	out := toJSONMap(t, shapeIndustryJobs(in))

	sum := out["summary"].(map[string]any)
	if sum["active"].(float64) != 2 || sum["ready_to_deliver"].(float64) != 1 || sum["paused"].(float64) != 1 {
		t.Fatalf("summary = %v", sum)
	}
	rows := out["jobs"].([]any)
	if len(rows) != 4 {
		t.Fatalf("delivered job should be hidden by default, got %d rows", len(rows))
	}
	first := rows[0].(map[string]any)
	if first["status"] != "ready" || first["product"] != "Type #502" {
		t.Fatalf("an active job past its end date must be ready and sort first, got %v", first)
	}
	if second := rows[1].(map[string]any); second["activity"] != "invention" || second["product"] != "Type #503" {
		t.Fatalf("active jobs sort by end; invention names its blueprint, got %v", second)
	}
	if third := rows[2].(map[string]any); third["where"] != "Botane - IChooseYou Market and Industry" || third["product"] != "Modulated Strip Miner II" {
		t.Fatalf("structure facility should be named, got %v", third)
	}
	if corp := rows[3].(map[string]any); corp["owner"] != "corporation" || corp["activity"] != "reactions" {
		t.Fatalf("corp reaction job, got %v", corp)
	}
	byChar := out["by_character"].([]any)
	tyr := byChar[0].(map[string]any)
	if m := tyr["manufacturing"].(map[string]any); m["used"].(float64) != 2 || m["max"].(float64) != 11 {
		t.Fatalf("ready job still occupies a slot: manufacturing = %v", m)
	}
	if sc := tyr["science"].(map[string]any); sc["used"].(float64) != 1 {
		t.Fatalf("invention uses a science slot: %v", sc)
	}
	if alt := byChar[1].(map[string]any)["reactions"].(map[string]any); alt["used"].(float64) != 1 {
		t.Fatalf("paused corp reaction occupies the installer's slot: %v", alt)
	}
	if ns := byChar[2].(map[string]any); ns["note"] == nil {
		t.Fatalf("character without skills should say its maximums are unknown: %v", ns)
	}
	if w := out["warnings"].([]any); len(w) != 1 {
		t.Fatalf("warnings = %v", w)
	}

	in.IncludeCompleted = true
	if rows := toJSONMap(t, shapeIndustryJobs(in))["jobs"].([]any); len(rows) != 5 {
		t.Fatalf("include_completed should list the delivered job, got %d", len(rows))
	}
}

func TestShapePIColonies(t *testing.T) {
	rows := []piPlanetRow{
		{CharacterID: 1, CharacterName: "Selene", SolarSystemName: "Amamake", PlanetType: "barren", NetISKPerDay: 3e6, NextExpiry: testNow.Add(72 * time.Hour).Format(time.RFC3339), ExtractorPins: 2},
		{CharacterID: 1, CharacterName: "Selene", SolarSystemName: "Dodixie", PlanetType: "lava", NetISKPerDay: 2e6, ExtractorPins: 2, ExpiredExtractorPins: 2, ExtractorValueISKPerDay: 4e6, NextExpiry: testNow.Add(-5 * time.Hour).Format(time.RFC3339)},
		{CharacterID: 2, CharacterName: "Taisho", SolarSystemName: "Rens", PlanetType: "gas", NetISKPerDay: 1e6, NextExpiry: testNow.Add(10 * time.Hour).Format(time.RFC3339), ExtractorPins: 1},
		{CharacterID: 2, CharacterName: "Taisho", SolarSystemName: "Hek", PlanetType: "ice", IdleFactoryPins: 1},
	}
	out := toJSONMap(t, shapePIColonies(rows, []int64{1, 2, 3},
		map[int64]string{1: "Selene", 2: "Taisho", 3: "Broken"},
		map[int64]characterCapacity{1: {MaxColonies: 6}, 2: {MaxColonies: 2}},
		[]string{"Broken: login expired (re-authenticate the character)"}, testNow))

	sum := out["summary"].(map[string]any)
	if sum["colonies"].(float64) != 4 || sum["stalled"].(float64) != 2 || sum["lost_isk_per_day_stalled"] != "4.0M" {
		t.Fatalf("summary = %v", sum)
	}
	cols := out["colonies"].([]any)
	statuses := []string{}
	for _, c := range cols {
		statuses = append(statuses, c.(map[string]any)["status"].(string))
	}
	if strings.Join(statuses, ",") != "stalled,stalled,expiring_24h,running" {
		t.Fatalf("order = %v", statuses)
	}
	byChar := out["by_character"].([]any)
	selene := byChar[0].(map[string]any)
	if selene["max_colonies"].(float64) != 6 || selene["unused_colony_slots"].(float64) != 4 {
		t.Fatalf("selene = %v", selene)
	}
	if broken := byChar[2].(map[string]any); broken["colonies"].(float64) != 0 {
		t.Fatalf("broken character still listed with zero: %v", broken)
	}
	if w := out["warnings"].([]any); len(w) != 1 {
		t.Fatalf("warnings = %v", w)
	}
}

func TestShapeLPBalancesSumsAcrossCharacters(t *testing.T) {
	out := toJSONMap(t, shapeLPBalances([]characterLP{
		{Character: "spacegasm", Balances: []lpBalance{{CorporationID: 1000120, Name: "Federation Navy", LoyaltyPoints: 300000}}},
		{Character: "Ren Kiyoko", Balances: []lpBalance{
			{CorporationID: 1000120, Name: "Federation Navy", LoyaltyPoints: 112000},
			{CorporationID: 1000180, Name: "State Protectorate", LoyaltyPoints: 5000},
		}},
		{Character: "Taisho Hisoka", Reason: "missing_scope"},
	}, nil))
	rows := out["total_by_corporation"].([]any)
	fed := rows[0].(map[string]any)
	if fed["corporation"] != "Federation Navy" || fed["lp"].(float64) != 412000 {
		t.Fatalf("fed = %v", fed)
	}
	held := fed["held_by"].([]any)
	if len(held) != 2 || held[0].(map[string]any)["character"] != "spacegasm" {
		t.Fatalf("held_by = %v", held)
	}
	w := out["warnings"].([]any)
	if len(w) != 1 || !strings.Contains(w[0].(string), "Taisho Hisoka: missing esi-characters.read_loyalty.v1 (re-authenticate)") {
		t.Fatalf("warnings = %v", w)
	}
}

func TestCapacityFormulas(t *testing.T) {
	l := skillLevels{
		skillTrade: 5, skillRetail: 5, skillWholesale: 5, skillTycoon: 4,
		skillMassProduction: 5, skillAdvancedMassProduction: 5,
		skillLaboratoryOperation: 5, skillAdvancedLaboratoryOperation: 4,
		skillMassReactions: 0, skillAdvancedMassReactions: 0,
		skillInterplanetaryConsolidation: 5,
	}
	got := capacityFromLevels(l)
	want := characterCapacity{
		OrderSlots:         5 + 5*4 + 5*8 + 5*16 + 4*32, // 273
		ManufacturingSlots: 11,
		ScienceSlots:       10,
		ReactionSlots:      1,
		MaxColonies:        6,
	}
	if got != want {
		t.Fatalf("capacity = %+v, want %+v", got, want)
	}
	if empty := capacityFromLevels(skillLevels{}); empty != (characterCapacity{OrderSlots: 5, ManufacturingSlots: 1, ScienceSlots: 1, ReactionSlots: 1, MaxColonies: 1}) {
		t.Fatalf("no skills = %+v", empty)
	}
}

func TestResolveSkillIDsByName(t *testing.T) {
	data := &sde.Data{Types: map[int32]*sde.ItemType{}}
	for i, n := range capacitySkillNames {
		data.Types[int32(1000+i)] = &sde.ItemType{ID: int32(1000 + i), Name: n, CategoryID: sdeCategorySkill}
	}
	// A non-skill item with a skill's name must not be picked.
	data.Types[1] = &sde.ItemType{ID: 1, Name: "Trade", CategoryID: 4}
	ids, missing := resolveSkillIDs(data)
	if len(missing) != 0 {
		t.Fatalf("missing = %v", missing)
	}
	if ids[skillTrade] != 1000 {
		t.Fatalf("Trade resolved to %d", ids[skillTrade])
	}
	if _, missing := resolveSkillIDs(&sde.Data{Types: map[int32]*sde.ItemType{}}); len(missing) != len(capacitySkillNames) {
		t.Fatalf("empty SDE should miss every skill, got %v", missing)
	}
}

// TestResolveSkillIDsAgainstRealSDE checks every capacity skill name against
// the SDE on disk. It needs the downloaded data/sde (skipped in CI and -short).
func TestResolveSkillIDsAgainstRealSDE(t *testing.T) {
	if testing.Short() {
		t.Skip("loads the full SDE")
	}
	dataDir, _ := filepath.Abs(filepath.Join("..", "..", "data"))
	if _, err := os.Stat(filepath.Join(dataDir, "sde", "types.jsonl")); err != nil {
		t.Skip("no extracted SDE under data/sde")
	}
	data, err := sde.Load(dataDir)
	if err != nil {
		t.Fatalf("load SDE: %v", err)
	}
	ids, missing := resolveSkillIDs(data)
	if len(missing) != 0 {
		t.Fatalf("skills not found by name in the SDE: %v", missing)
	}
	for name, id := range ids {
		if data.Types[id].CategoryID != sdeCategorySkill {
			t.Errorf("%s resolved to %d, not a skill", name, id)
		}
	}
}

func TestShapeSkillQueue(t *testing.T) {
	name := func(id int32) string { return map[int32]string{1: "Advanced Broker Relations", 2: "Tycoon"}[id] }
	q := []esi.SkillQueueEntry{
		{SkillID: 2, FinishedLevel: 2, QueuePosition: 1, FinishDate: testNow.Add(12 * 24 * time.Hour).Format(time.RFC3339)},
		{SkillID: 1, FinishedLevel: 5, QueuePosition: 0, FinishDate: testNow.Add(3 * 24 * time.Hour).Format(time.RFC3339)},
	}
	got := shapeSkillQueue(q, "", name, testNow)
	if got.Training != "Advanced Broker Relations V" || got.QueueDaysLeft != 12 || got.Empty {
		t.Fatalf("training queue = %+v", got)
	}
	if e := shapeSkillQueue(nil, "", name, testNow); !e.Empty || !strings.Contains(e.Note, "EMPTY") {
		t.Fatalf("empty queue = %+v", e)
	}
	done := []esi.SkillQueueEntry{{SkillID: 1, FinishedLevel: 4, FinishDate: testNow.Add(-time.Hour).Format(time.RFC3339)}}
	if e := shapeSkillQueue(done, "", name, testNow); !e.Empty {
		t.Fatalf("queue whose entries all finished should be empty: %+v", e)
	}
	paused := []esi.SkillQueueEntry{{SkillID: 2, FinishedLevel: 3}}
	if p := shapeSkillQueue(paused, "", name, testNow); !p.Paused || p.Training != "Tycoon III" {
		t.Fatalf("paused queue = %+v", p)
	}
	if u := shapeSkillQueue(nil, "ESI 403", name, testNow); u.Empty || u.Note == "" {
		t.Fatalf("unreadable queue must not claim empty: %+v", u)
	}
}

func TestShapePLEXMarket(t *testing.T) {
	d := engine.PLEXDashboard{
		PLEXPrice:  engine.PLEXGlobalPrice{BuyPrice: 5.0e6, SellPrice: 5.2e6, Spread: 0.2e6, SpreadPct: 4, Volume24h: 120000, Percentile90d: 40},
		Signal:     engine.PLEXSignal{Action: "HOLD", Confidence: 55},
		Indicators: &engine.PLEXIndicators{Change30d: -3.456, RSI: 48.27},
	}
	for i := 0; i < 40; i++ {
		avg := 5.0e6
		if i >= 30 {
			avg = 5.3e6 // last 10 days above today's price
		}
		d.History = append(d.History, engine.PricePoint{Average: avg})
	}
	out := toJSONMap(t, shapePLEXMarket(d, 500))
	if out["price"].(map[string]any)["sell"] != "5.2M" {
		t.Fatalf("price = %v", out["price"])
	}
	if p := out["percentile_30d"].(float64); p != 66.7 {
		t.Fatalf("percentile_30d = %v", p)
	}
	if o := out["omega"].(map[string]any); o["isk_per_month_per_account"] != "2.60B" {
		t.Fatalf("omega = %v", o)
	}
	if tr := out["trend"].(map[string]any); tr["change_30d_pct"].(float64) != -3.46 {
		t.Fatalf("trend = %v", tr)
	}
	if !strings.Contains(out["vault_note"].(string), "not readable") {
		t.Fatal("vault note missing")
	}
}

func TestCharacterWarningNamesTheFix(t *testing.T) {
	if w := characterWarning("Ren", errors.New("skills: ESI 403: forbidden")); !strings.Contains(w, "re-authenticate") {
		t.Fatalf("403 = %q", w)
	}
	if w := characterWarning("Ren", errors.New("token refresh failed: invalid_grant")); !strings.Contains(w, "re-authenticate") {
		t.Fatalf("token = %q", w)
	}
	if w := characterWarning("Ren", errors.New("ESI 502")); strings.Contains(w, "re-authenticate") {
		t.Fatalf("a server error is not a login problem: %q", w)
	}
}

func TestMCPListsAllToolsReadOnly(t *testing.T) {
	tools := mcpTools()
	if want := len(advisorToolDefinitions()); len(tools) != want || want == 0 {
		t.Fatalf("tools = %d, want %d", len(tools), want)
	}
	for _, tool := range tools {
		ann, _ := tool["annotations"].(map[string]any)
		if ann["readOnlyHint"] != true {
			t.Errorf("%v is not marked read-only", tool["name"])
		}
		if !mcpKnownTool(tool["name"].(string)) {
			t.Errorf("%v not dispatchable", tool["name"])
		}
	}
}

func TestShapeLPBalancesAddsHandEnteredCorpLP(t *testing.T) {
	out := toJSONMap(t, shapeLPBalances(
		[]characterLP{{Character: "spacegasm", Balances: []lpBalance{{CorporationID: 1000120, Name: "Federation Navy", LoyaltyPoints: 100000}}}},
		[]db.CorpLPEntry{
			{HolderCorporationID: 98850211, HolderName: "Infinite Loop Technologies", CorporationID: 1000120, CorporationName: "Federation Navy", LoyaltyPoints: 400000, UpdatedAt: "2026-12-13T12:00:00Z"},
			{HolderCorporationID: 98850211, HolderName: "Infinite Loop Technologies", CorporationID: 1000035, CorporationName: "Caldari Navy", LoyaltyPoints: 7000, UpdatedAt: "2026-12-01T12:00:00Z"},
		}))
	rows := out["total_by_corporation"].([]any)
	if len(rows) != 2 {
		t.Fatalf("rows = %v", rows)
	}
	fed := rows[0].(map[string]any)
	if fed["lp"].(float64) != 500000 || fed["corp_lp"].(float64) != 400000 {
		t.Fatalf("fed = %v", fed)
	}
	held := fed["held_by"].([]any)
	top := held[0].(map[string]any)
	if top["corporation"] != "Infinite Loop Technologies" || top["source"] != "entered by hand" || top["as_of"] != "2026-12-13T12:00:00Z" || top["character"] != nil {
		t.Fatalf("corp holder = %v", top)
	}
	if cn := rows[1].(map[string]any); cn["corporation"] != "Caldari Navy" || cn["lp"].(float64) != 7000 {
		t.Fatalf("corp-only LP corporation still listed: %v", cn)
	}
	if out["corp_lp_note"] == nil {
		t.Fatal("corp LP note missing")
	}
}
