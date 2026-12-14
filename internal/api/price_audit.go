package api

import (
	"encoding/json"
	"log"
	"math"
	"net/http"
	"strings"
	"sync"

	"eve-flipper/internal/engine"
	"eve-flipper/internal/esi"
)

// priceAuditItem is one entry in the request payload. Name and TypeID are
// both accepted — TypeID wins when set (lets programmatic callers skip the
// SDE name-lookup roundtrip). Qty is preserved verbatim in the response.
type priceAuditItem struct {
	Name   string `json:"name"`
	TypeID int32  `json:"type_id,omitempty"`
	Qty    int64  `json:"qty"`
}

// priceAuditResult mirrors one input item after ESI lookup.
// Source values: "station" | "region" | "avg" | "none".
// Unresolved rows (name not in SDE) return with unresolved=true and no prices.
type priceAuditResult struct {
	Name           string   `json:"name"`
	Qty            int64    `json:"qty"`
	TypeID         int32    `json:"type_id,omitempty"`
	TypeName       string   `json:"type_name,omitempty"`
	TopBuy         *float64 `json:"top_buy,omitempty"`
	LowSell        *float64 `json:"low_sell,omitempty"`
	SuggestedPrice *float64 `json:"suggested_price,omitempty"`
	Source         string   `json:"source"`
	Unresolved     bool     `json:"unresolved,omitempty"`
}

type priceAuditResponse struct {
	Results     []priceAuditResult `json:"results"`
	RegionID    int32              `json:"region_id"`
	StationID   int64              `json:"station_id"`
	StationName string             `json:"station_name"`
}

// The nextSellUndercut / snapToGrid helpers now live in
// internal/engine/pricing.go as engine.NextSellUndercut / engine.SnapToGrid
// so the same 4-sig-fig rule is used by the Order Desk + Command Center
// reprice recommendations. Callers in this file use them via the engine
// package.

func (s *Server) handlePriceAudit(w http.ResponseWriter, r *http.Request) {
	var req struct {
		StationID int64            `json:"station_id"`
		Items     []priceAuditItem `json:"items"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	if !s.isReady() {
		writeError(w, http.StatusServiceUnavailable, "SDE not loaded yet")
		return
	}
	if req.StationID <= 0 {
		writeError(w, http.StatusBadRequest, "station_id required")
		return
	}
	if len(req.Items) == 0 {
		writeError(w, http.StatusBadRequest, "items array required")
		return
	}

	s.mu.RLock()
	sdeData := s.sdeData.Load()
	scanner := s.scanner.Load()
	s.mu.RUnlock()
	_ = scanner // reserved for future depth-aware pricing

	var (
		stationName string
		systemID    int32
		// structureOrders is the structure's own book, read with the
		// character's token. Nil for NPC stations, or when no token works —
		// public structures still show up in the region book below.
		structureOrders []esi.MarketOrder
	)
	if isPlayerStructure(req.StationID) {
		token := s.priceAuditStructureToken(r)
		sid, ok := s.esi.StructureSystemID(req.StationID)
		if !ok && token != "" {
			if _, resolved, err := s.esi.StructureDetails(req.StationID, token); err == nil && resolved > 0 {
				sid, ok = resolved, true
			}
		}
		if !ok {
			writeError(w, http.StatusBadRequest, "unknown structure location — log in with a character that can see it")
			return
		}
		systemID = sid
		stationName = s.resolveStationLabel(req.StationID, token)
		if token != "" {
			orders, err := s.esi.FetchStructureOrdersContext(r.Context(), req.StationID, token)
			if err != nil {
				log.Printf("[API] price-audit structure %d market: %v", req.StationID, err)
			} else {
				structureOrders = orders
			}
		}
	} else {
		station, ok := sdeData.Stations[req.StationID]
		if !ok {
			writeError(w, http.StatusBadRequest, "unknown station")
			return
		}
		systemID = station.SystemID
		stationName = station.Name
	}
	system, ok := sdeData.Systems[systemID]
	if !ok {
		writeError(w, http.StatusInternalServerError, "station has no system")
		return
	}
	regionID := system.RegionID
	structureByType := map[int32][]esi.MarketOrder{}
	for _, o := range structureOrders {
		structureByType[o.TypeID] = append(structureByType[o.TypeID], o)
	}

	// Fetch global market prices once (cached, 10-min TTL) for the last-resort
	// "avg" fallback. Failure here is non-fatal — we just won't have averages.
	avgByType := map[int32]float64{}
	if prices, err := s.esi.FetchMarketPrices(); err == nil {
		for _, p := range prices {
			if p.AveragePrice > 0 {
				avgByType[p.TypeID] = p.AveragePrice
			}
		}
	}

	// Build the initial results skeleton in input order.
	results := make([]priceAuditResult, len(req.Items))
	type resolvedJob struct {
		idx    int
		typeID int32
	}
	jobs := make([]resolvedJob, 0, len(req.Items))
	for i, in := range req.Items {
		results[i] = priceAuditResult{
			Name:   in.Name,
			Qty:    in.Qty,
			Source: "none",
		}
		var typeID int32
		if in.TypeID > 0 {
			typeID = in.TypeID
		} else {
			key := strings.ToLower(strings.TrimSpace(in.Name))
			if key == "" {
				results[i].Unresolved = true
				continue
			}
			var ok bool
			typeID, ok = sdeData.TypeByName[key]
			if !ok {
				results[i].Unresolved = true
				continue
			}
		}
		itemType, ok := sdeData.Types[typeID]
		if !ok {
			results[i].Unresolved = true
			continue
		}
		results[i].TypeID = typeID
		results[i].TypeName = itemType.Name
		jobs = append(jobs, resolvedJob{idx: i, typeID: typeID})
	}

	// Fan out per-type order fetches. ESI's per-type endpoint is cheaper than
	// pulling the whole region's book, and the client-level rate-limit
	// semaphore inside FetchRegionOrdersByType keeps us safe under burst.
	const workers = 8
	jobCh := make(chan resolvedJob)
	var wg sync.WaitGroup
	var mu sync.Mutex
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for job := range jobCh {
				orders, err := s.esi.FetchRegionOrdersByType(regionID, job.typeID)
				if err != nil {
					mu.Lock()
					results[job.idx].Source = "none"
					mu.Unlock()
					continue
				}
				stationTopBuy, stationLowSell := aggregateStationBook(orders, req.StationID)
				if book := structureByType[job.typeID]; len(book) > 0 {
					stationTopBuy, stationLowSell = aggregateStationBook(book, req.StationID)
				}
				regionLowSell := aggregateRegionLowSell(orders)

				mu.Lock()
				if stationTopBuy > 0 {
					v := stationTopBuy
					results[job.idx].TopBuy = &v
				}
				switch {
				case stationLowSell > 0:
					v := stationLowSell
					results[job.idx].LowSell = &v
					suggested := engine.NextSellUndercut(stationLowSell)
					if suggested > 0 {
						results[job.idx].SuggestedPrice = &suggested
					}
					results[job.idx].Source = "station"
				case regionLowSell > 0:
					v := regionLowSell
					results[job.idx].LowSell = &v
					suggested := engine.NextSellUndercut(regionLowSell)
					if suggested > 0 {
						results[job.idx].SuggestedPrice = &suggested
					}
					results[job.idx].Source = "region"
				default:
					if avg, ok := avgByType[job.typeID]; ok && avg > 0 {
						v := avg
						results[job.idx].LowSell = &v
						results[job.idx].SuggestedPrice = &v
						results[job.idx].Source = "avg"
					}
				}
				mu.Unlock()
			}
		}()
	}
	for _, job := range jobs {
		jobCh <- job
	}
	close(jobCh)
	wg.Wait()

	writeJSON(w, priceAuditResponse{
		Results:     results,
		RegionID:    regionID,
		StationID:   req.StationID,
		StationName: stationName,
	})
}

// priceAuditStructureToken returns an access token for the request's
// character, or "" when nobody is logged in or the refresh fails. The audit
// is not an auth route, so a missing token just means region data only.
func (s *Server) priceAuditStructureToken(r *http.Request) string {
	userID := userIDFromRequest(r)
	if userID == "" || s.sessions == nil || s.sso == nil {
		return ""
	}
	characterID, allScope, err := parseAuthScope(r)
	if err != nil {
		return ""
	}
	sessions, err := s.authSessionsForScope(parseCharacterIDsFilter(r), userID, characterID, allScope, false)
	if err != nil || len(sessions) == 0 {
		return ""
	}
	token, err := s.sessions.EnsureValidTokenForUserCharacter(s.sso, userID, sessions[0].CharacterID)
	if err != nil {
		log.Printf("[API] price-audit token refresh: %v", err)
		return ""
	}
	return token
}

// aggregateStationBook scans a per-type region order slice and returns the
// station-scoped top buy and lowest sell (0 when absent).
func aggregateStationBook(orders []esi.MarketOrder, stationID int64) (topBuy, lowSell float64) {
	lowSell = math.MaxFloat64
	for _, o := range orders {
		if o.LocationID != stationID || o.VolumeRemain <= 0 {
			continue
		}
		if o.IsBuyOrder {
			if o.Price > topBuy {
				topBuy = o.Price
			}
		} else {
			if o.Price < lowSell {
				lowSell = o.Price
			}
		}
	}
	if lowSell == math.MaxFloat64 {
		lowSell = 0
	}
	return topBuy, lowSell
}

// aggregateRegionLowSell returns the lowest sell price across the whole
// per-type slice (i.e. the region's cheapest ask for this type).
func aggregateRegionLowSell(orders []esi.MarketOrder) float64 {
	lowSell := math.MaxFloat64
	for _, o := range orders {
		if o.IsBuyOrder || o.VolumeRemain <= 0 {
			continue
		}
		if o.Price < lowSell {
			lowSell = o.Price
		}
	}
	if lowSell == math.MaxFloat64 {
		return 0
	}
	return lowSell
}
