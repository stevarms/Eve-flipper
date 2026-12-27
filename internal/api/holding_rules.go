package api

import (
	"encoding/json"
	"log"
	"net/http"
	"strconv"
	"time"

	"eve-flipper/internal/db"
	"eve-flipper/internal/engine"
)

// holding_rules.go — "hold this until it is worth X" and "these ones are not
// stock".
//
// The primary surface is Assets -> Positions, which is the tab that already
// asks "should I sell this today?". Today only reflects the answer: it drops
// the list action for a holding below its target and nets the reserved units
// out of every sell-side figure. Nothing here is editable from Today, which is
// a summary of the other tabs rather than a place capability lives.

// The hub these targets are quoted against, matching how Positions prices a
// holding in the first place. A target compared against a different market
// than the one the row is priced in would be a silent unit mismatch.
const holdingRuleRegionID = stockpilePriceRegionID

func (s *Server) handleAuthHoldingRules(w http.ResponseWriter, r *http.Request) {
	userID := userIDFromRequest(r)
	rules := s.holdingRulesFor(userID)

	// A map keyed by a number is awkward to consume in TypeScript, and the
	// order of a Go map is deliberately unstable. Emit a sorted list.
	out := make([]db.HoldingRule, 0, len(rules))
	for _, rule := range rules {
		out = append(out, rule)
	}
	sortHoldingRules(out)
	writeJSON(w, map[string]any{"rules": out})
}

func (s *Server) handleAuthHoldingRuleSave(w http.ResponseWriter, r *http.Request) {
	userID := userIDFromRequest(r)
	typeID, ok := holdingRuleTypeIDFromPath(w, r)
	if !ok {
		return
	}

	// Pointers so an absent field means "leave it alone" and an explicit zero
	// still clears. Two editors now write these rules — Positions sets the
	// target and the reserve, the Orders drawer sets the bid ceiling and the
	// patient flag — and a full replace would have each silently wipe what the
	// other set, since neither sends fields it does not show.
	var body struct {
		TargetPrice      *float64 `json:"target_price"`
		TargetPercentile *float64 `json:"target_percentile"`
		TargetBasis      *string  `json:"target_basis"`
		MaxBidPrice      *float64 `json:"max_bid_price"`
		PatientBid       *bool    `json:"patient_bid"`
		ReservedQty      *int64   `json:"reserved_qty"`
		Note             *string  `json:"note"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}

	// Merged onto whatever is stored, so the fields this request does not
	// mention survive it.
	rule := s.holdingRulesFor(userID)[typeID]
	rule.TypeID = typeID
	rule.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
	if body.TargetPrice != nil {
		rule.TargetPrice = *body.TargetPrice
	}
	if body.TargetPercentile != nil {
		rule.TargetPercentile = *body.TargetPercentile
	}
	if body.TargetBasis != nil {
		rule.TargetBasis = *body.TargetBasis
	}
	if body.MaxBidPrice != nil {
		rule.MaxBidPrice = *body.MaxBidPrice
	}
	if body.PatientBid != nil {
		rule.PatientBid = *body.PatientBid
	}
	if body.ReservedQty != nil {
		rule.ReservedQty = *body.ReservedQty
	}
	if body.Note != nil {
		rule.Note = *body.Note
	}
	if s.db == nil {
		writeJSON(w, rule)
		return
	}
	if err := s.db.SetHoldingRule(userID, rule); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	// Read back rather than echo: SetHoldingRule sanitises, and deletes a rule
	// that constrains nothing. Echoing the request would tell the UI a target
	// was stored when it was cleared.
	writeJSON(w, s.holdingRulesFor(userID)[typeID])
}

func (s *Server) handleAuthHoldingRuleDelete(w http.ResponseWriter, r *http.Request) {
	userID := userIDFromRequest(r)
	typeID, ok := holdingRuleTypeIDFromPath(w, r)
	if !ok {
		return
	}
	if s.db != nil {
		if err := s.db.DeleteHoldingRule(userID, typeID); err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
	}
	writeJSON(w, map[string]bool{"ok": true})
}

// handleAuthHoldingRulePercentiles suggests targets from the item's own
// trailing year.
//
// The offer is a set of named percentiles rather than a continuous slider,
// because the distribution they are read from does not survive the response
// (see engine.PricePercentiles) and shipping a year of daily prices per item
// to make a slider smooth is not a trade worth making. Five choices spanning
// typical to near-peak is enough to express an intent.
func (s *Server) handleAuthHoldingRulePercentiles(w http.ResponseWriter, r *http.Request) {
	typeID, ok := holdingRuleTypeIDFromPath(w, r)
	if !ok {
		return
	}

	// The Orders drawer quotes suggestions against the region the order is
	// actually in, which is not always the hub Positions prices against. Absent
	// or unparseable falls back to the hub, so every existing caller is
	// unchanged and a bad parameter degrades rather than errors.
	regionID := int32(holdingRuleRegionID)
	if raw := r.URL.Query().Get("region_id"); raw != "" {
		if parsed, err := strconv.ParseInt(raw, 10, 32); err == nil && parsed > 0 {
			regionID = int32(parsed)
		}
	}

	derived := s.marketDerivedFor(regionID, typeID)
	pct := derived.Percentiles

	writeJSON(w, map[string]any{
		"type_id":     typeID,
		"region_id":   regionID,
		"percentiles": pct,
		// How often, and how fast, it has climbed to a price like the target.
		"climb": derived.Climb,
		// The choices the editor renders, in the order it renders them.
		"choices": []map[string]any{
			{"percentile": 25, "price": pct.P25, "label": "cheap"},
			{"percentile": 50, "price": pct.P50, "label": "typical"},
			{"percentile": 75, "price": pct.P75, "label": "strong"},
			{"percentile": 90, "price": pct.P90, "label": "rare"},
			{"percentile": 95, "price": pct.P95, "label": "peak"},
		},
	})
}

// marketDerivedFor answers both of the questions that need an item's full
// price series, from one lookup.
//
// The raw history cache deliberately holds only 90 days, because the blueprint
// scanner keeps every scanned type's series in memory at once and series length
// multiplies by type count. So this does not read that cache. It reads a
// summary cache of a few hundred bytes; on a miss it pulls the full ~390-day
// series straight from ESI, reduces it to percentiles plus a recovery fit,
// stores the reductions, and lets the series go out of scope.
//
// A refusal ("too little traded history") is cached like any other answer -- it
// costs the same round trip to rediscover and is just as true tomorrow. A
// transient ESI failure is not cached, because that is not a fact about the
// item and caching it would suppress the real answer for a day.
func (s *Server) marketDerivedFor(regionID, typeID int32) engine.MarketDerived {
	if s.db != nil {
		if payload, ok := s.db.GetMarketDerived(regionID, typeID); ok {
			var cached engine.MarketDerived
			if err := json.Unmarshal([]byte(payload), &cached); err == nil && marketDerivedComplete(cached) {
				return cached
			}
		}
	}
	if s.esi == nil {
		return engine.MarketDerived{
			Percentiles: engine.PricePercentiles{Basis: engine.PercentileBasisNone, Reason: "no market client"},
			Recovery:    engine.RecoveryOutlook{Basis: engine.RecoveryBasisNone, Reason: "no market client"},
		}
	}

	history, err := s.esi.FetchMarketHistory(regionID, typeID)
	if err != nil {
		return engine.MarketDerived{
			Percentiles: engine.PricePercentiles{Basis: engine.PercentileBasisNone, Reason: "price history unavailable"},
			Recovery:    engine.RecoveryOutlook{Basis: engine.RecoveryBasisNone, Reason: "price history unavailable"},
		}
	}

	derived := engine.CalcMarketDerived(history, time.Now().UTC())
	if s.db != nil {
		if payload, marshalErr := json.Marshal(derived); marshalErr == nil {
			if setErr := s.db.SetMarketDerived(regionID, typeID, string(payload)); setErr != nil {
				log.Printf("[DERIVED] cache write %d/%d: %v", regionID, typeID, setErr)
			}
		}
	}
	return derived
}

func holdingRuleTypeIDFromPath(w http.ResponseWriter, r *http.Request) (int32, bool) {
	raw := r.PathValue("typeID")
	parsed, err := strconv.ParseInt(raw, 10, 32)
	if err != nil || parsed <= 0 {
		writeError(w, http.StatusBadRequest, "invalid type id")
		return 0, false
	}
	return int32(parsed), true
}

func sortHoldingRules(rules []db.HoldingRule) {
	for i := 1; i < len(rules); i++ {
		for j := i; j > 0 && rules[j].TypeID < rules[j-1].TypeID; j-- {
			rules[j], rules[j-1] = rules[j-1], rules[j]
		}
	}
}

// marketDerivedComplete reports whether a cached reduction carries every member
// the current code reads.
//
// Cached rows outlive the code that wrote them. When Reversion was added, every
// existing row unmarshalled with an empty basis on that member, which the
// accumulate gate correctly reads as "no data" -- so a sweep would have got
// strictly worse until the day-long TTL rolled over. Treating an incomplete row
// as a miss recomputes it on first use instead.
//
// Extend this whenever a member is added to engine.MarketDerived.
func marketDerivedComplete(d engine.MarketDerived) bool {
	if d.Percentiles.Basis == "" || d.Recovery.Basis == "" || d.Reversion.Basis == "" || d.Climb.Basis == "" {
		return false
	}
	// Windows arrived with the multi-window accumulate sweep. A row written
	// before it unmarshals with none, and the sweep would read that as an item
	// that is cheap on no shorter span rather than one nobody has measured --
	// the exact failure the note above records.
	if len(d.Windows) != len(engine.DerivedWindowDays) {
		return false
	}
	for i, w := range d.Windows {
		if w.Basis == "" || w.WindowDays != engine.DerivedWindowDays[i] {
			return false
		}
	}
	return true
}
