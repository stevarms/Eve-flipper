package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"sort"
	"strconv"
	"sync"
	"time"

	"eve-flipper/internal/auth"
	"eve-flipper/internal/engine"
	"eve-flipper/internal/esi"
)

// networth.go -- GET /api/auth/networth and PUT /api/auth/networth/settings.
//
// Net worth always covers every logged-in character plus each of their player
// corporations, minus the corporations the user excluded. The GET answers from
// the latest stored snapshot at once; ?refresh=1 fetches everything from ESI,
// stores a new snapshot for today and answers with it. The Home page asks for
// both: the stored figure paints instantly, the fresh one replaces it.

type netWorthDetail struct {
	NetWorth engine.NetWorth `json:"networth"`
	Warnings []string        `json:"warnings,omitempty"`
}

type netWorthResponse struct {
	Status   string                 `json:"status"` // "fresh", "stored" or "empty"
	AsOf     string                 `json:"as_of,omitempty"`
	NetWorth *engine.NetWorth       `json:"networth,omitempty"`
	History  []netWorthHistoryPoint `json:"history"`
	Excluded []int64                `json:"excluded_corporation_ids"`
	Warnings []string               `json:"warnings,omitempty"`
}

type netWorthHistoryPoint struct {
	Date     string  `json:"date"`
	TotalISK float64 `json:"total_isk"`
}

// netWorthRefreshMu keeps two refreshes for the same user from running at
// once (the Home page and a second tab, say); the second waits and then
// reuses nothing, which is fine because ESI caches the calls.
var netWorthRefreshMu sync.Map // userID -> *sync.Mutex

func netWorthUserLock(userID string) *sync.Mutex {
	m, _ := netWorthRefreshMu.LoadOrStore(userID, &sync.Mutex{})
	return m.(*sync.Mutex)
}

// isNPCCorporation reports whether id is one of CCP's NPC corporations, which
// have no wallet or assets a player can read.
func isNPCCorporation(id int64) bool { return id >= 1_000_000 && id < 2_000_000 }

func (s *Server) handleAuthNetWorth(w http.ResponseWriter, r *http.Request) {
	userID := userIDFromRequest(r)
	if s.sessions == nil || len(s.sessions.ListForUser(userID)) == 0 {
		writeError(w, http.StatusUnauthorized, "not logged in")
		return
	}
	days := 90
	if v := r.URL.Query().Get("days"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 && n <= 730 {
			days = n
		}
	}
	excluded := s.netWorthExcluded(userID)
	resp := netWorthResponse{Status: "empty", Excluded: excluded, History: []netWorthHistoryPoint{}}

	if r.URL.Query().Get("refresh") == "1" {
		detail, now, err := s.refreshNetWorth(userID, excluded)
		if err != nil {
			writeError(w, http.StatusBadGateway, err.Error())
			return
		}
		nw := detail.NetWorth
		resp.Status, resp.AsOf, resp.NetWorth, resp.Warnings = "fresh", now.Format(time.RFC3339), &nw, detail.Warnings
	} else if s.db != nil {
		snap, err := s.db.GetLatestNetWorthSnapshot(userID)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		if snap != nil && snap.Detail != "" {
			var detail netWorthDetail
			if err := json.Unmarshal([]byte(snap.Detail), &detail); err == nil {
				nw := applyNetWorthExclusions(detail.NetWorth, excluded)
				resp.Status, resp.AsOf, resp.NetWorth, resp.Warnings = "stored", snap.UpdatedAt, &nw, detail.Warnings
			}
		}
	}

	if s.db != nil {
		if hist, err := s.db.ListNetWorthHistory(userID, time.Now().UTC().AddDate(0, 0, -(days-1))); err == nil {
			for _, p := range hist {
				resp.History = append(resp.History, netWorthHistoryPoint{Date: p.Date, TotalISK: p.TotalISK})
			}
		}
	}
	writeJSON(w, resp)
}

// refreshNetWorth computes net worth from ESI under the user's refresh lock
// and stores it as today's snapshot. The handler's ?refresh=1 and the
// advisor's get_net_worth both come through here.
func (s *Server) refreshNetWorth(userID string, excluded []int64) (netWorthDetail, time.Time, error) {
	lock := netWorthUserLock(userID)
	lock.Lock()
	detail, err := s.computeNetWorth(userID, excluded)
	lock.Unlock()
	if err != nil {
		return netWorthDetail{}, time.Time{}, err
	}
	now := time.Now().UTC()
	if s.db != nil {
		if raw, err := json.Marshal(detail); err == nil {
			if err := s.db.UpsertNetWorthSnapshot(userID, now, detail.NetWorth.TotalISK, string(raw)); err != nil {
				log.Printf("[NETWORTH] snapshot store failed: %v", err)
				detail.Warnings = append(detail.Warnings, "could not store today's snapshot")
			}
		}
	}
	return detail, now, nil
}

type netWorthSettingsRequest struct {
	ExcludedCorporationIDs []int64 `json:"excluded_corporation_ids"`
}

func (s *Server) handleAuthNetWorthSettings(w http.ResponseWriter, r *http.Request) {
	userID := userIDFromRequest(r)
	if s.sessions == nil || len(s.sessions.ListForUser(userID)) == 0 {
		writeError(w, http.StatusUnauthorized, "not logged in")
		return
	}
	if s.db == nil {
		writeError(w, http.StatusServiceUnavailable, "no database")
		return
	}
	var req netWorthSettingsRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	if err := s.db.SetNetWorthExcludedCorps(userID, req.ExcludedCorporationIDs); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, map[string]interface{}{"excluded_corporation_ids": s.netWorthExcluded(userID)})
}

func (s *Server) netWorthExcluded(userID string) []int64 {
	if s.db == nil {
		return []int64{}
	}
	ids, err := s.db.GetNetWorthExcludedCorps(userID)
	if err != nil {
		return []int64{}
	}
	return ids
}

// applyNetWorthExclusions re-derives the totals of a stored computation for
// the current exclusion list, so toggling a corporation needs no ESI round
// trip. Top assets keep the mix they were computed with until the next refresh.
func applyNetWorthExclusions(nw engine.NetWorth, excluded []int64) engine.NetWorth {
	skip := map[int64]bool{}
	for _, id := range excluded {
		skip[id] = true
	}
	nw.TotalISK = 0
	nw.Breakdown = engine.NetWorthBreakdown{}
	holders := make([]engine.NetWorthHolder, len(nw.Holders))
	copy(holders, nw.Holders)
	for i := range holders {
		h := &holders[i]
		if h.Kind == "corporation" {
			h.Included = !skip[h.ID]
		}
		if !h.Included {
			continue
		}
		nw.TotalISK += h.TotalISK
		nw.Breakdown.WalletsISK += h.WalletISK
		nw.Breakdown.AssetsISK += h.AssetsISK
		nw.Breakdown.SellOrdersISK += h.SellOrdersISK
		nw.Breakdown.BuyEscrowISK += h.BuyEscrowISK
	}
	nw.Holders = holders
	return nw
}

type netWorthCharacterFetch struct {
	input  engine.NetWorthHolderInput
	corpID int64
	token  string
}

// computeNetWorth fetches every character and corporation and values them.
func (s *Server) computeNetWorth(userID string, excluded []int64) (netWorthDetail, error) {
	sessions := s.sessions.ListForUser(userID)
	if len(sessions) == 0 {
		return netWorthDetail{}, errors.New("not logged in")
	}
	skip := map[int64]bool{}
	for _, id := range excluded {
		skip[id] = true
	}

	results := make([]netWorthCharacterFetch, len(sessions))
	var wg sync.WaitGroup
	sem := make(chan struct{}, 4)
	for i, sess := range sessions {
		wg.Add(1)
		go func(i int, sess *auth.Session) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			results[i] = s.fetchNetWorthCharacter(userID, sess)
		}(i, sess)
	}
	wg.Wait()

	var warnings []string
	inputs := make([]engine.NetWorthHolderInput, 0, len(results)+2)
	tokensByCorp := map[int64][]string{}
	var corpOrder []int64
	for _, res := range results {
		inputs = append(inputs, res.input)
		if res.input.Error != "" {
			warnings = append(warnings, res.input.Name+": "+res.input.Error)
		}
		if res.corpID > 0 && !isNPCCorporation(res.corpID) && res.token != "" {
			if _, seen := tokensByCorp[res.corpID]; !seen {
				corpOrder = append(corpOrder, res.corpID)
			}
			tokensByCorp[res.corpID] = append(tokensByCorp[res.corpID], res.token)
		}
	}
	sort.Slice(corpOrder, func(i, j int) bool { return corpOrder[i] < corpOrder[j] })
	for _, corpID := range corpOrder {
		in := s.fetchNetWorthCorporation(corpID, tokensByCorp[corpID])
		in.Included = !skip[corpID]
		if in.Error != "" && in.Included {
			warnings = append(warnings, in.Name+": "+in.Error)
		}
		inputs = append(inputs, in)
	}

	cache := esi.NewIndustryCache()
	if s.industryAnalyzer.Load() != nil && s.industryAnalyzer.Load().IndustryCache != nil {
		cache = s.industryAnalyzer.Load().IndustryCache
	}
	average, err := s.esi.GetAllAveragePrices(cache)
	if err != nil {
		warnings = append(warnings, "average prices unavailable; using adjusted prices")
		average = map[int32]float64{}
	}
	adjusted, err := s.esi.GetAllAdjustedPrices(cache)
	if err != nil {
		adjusted = map[int32]float64{}
	}
	typeNames := map[int32]string{}
	s.mu.RLock()
	sdeData := s.sdeData.Load()
	s.mu.RUnlock()
	if sdeData != nil {
		for _, in := range inputs {
			for _, a := range in.Assets {
				if t, ok := sdeData.Types[a.TypeID]; ok {
					typeNames[a.TypeID] = t.Name
				}
			}
		}
	}
	return netWorthDetail{NetWorth: engine.ComputeNetWorth(inputs, average, adjusted, typeNames, 12), Warnings: warnings}, nil
}

func (s *Server) fetchNetWorthCharacter(userID string, sess *auth.Session) netWorthCharacterFetch {
	out := netWorthCharacterFetch{input: engine.NetWorthHolderInput{
		Kind: "character", ID: sess.CharacterID, Name: sess.CharacterName, Included: true,
	}}
	token, err := s.sessions.EnsureValidTokenForUserCharacter(s.sso, userID, sess.CharacterID)
	if err != nil {
		out.input.Error = "login expired"
		return out
	}
	out.token = token
	var problems []string
	if bal, err := s.esi.GetWalletBalance(sess.CharacterID, token); err == nil {
		out.input.WalletISK = bal
	} else {
		problems = append(problems, "wallet")
	}
	if assets, err := s.esi.GetCharacterAssets(sess.CharacterID, token); err == nil {
		for _, a := range assets {
			out.input.Assets = append(out.input.Assets, engine.NetWorthAssetLine{
				TypeID: a.TypeID, Quantity: a.Quantity, IsSingleton: a.IsSingleton, IsBlueprintCopy: a.IsBlueprintCopy,
			})
		}
	} else {
		problems = append(problems, "assets")
	}
	if orders, err := s.esi.GetCharacterOrders(sess.CharacterID, token); err == nil {
		for _, o := range orders {
			out.input.Orders = append(out.input.Orders, engine.NetWorthOrderLine{
				TypeID: o.TypeID, Price: o.Price, VolumeRemain: int64(o.VolumeRemain), IsBuyOrder: o.IsBuyOrder, Escrow: o.Escrow,
			})
		}
	} else {
		problems = append(problems, "orders")
	}
	if corpID, err := s.esi.GetCharacterCorporationID(sess.CharacterID); err == nil {
		out.corpID = int64(corpID)
	}
	if len(problems) > 0 {
		out.input.Error = joinProblems(problems) + " unavailable"
	}
	return out
}

// fetchNetWorthCorporation reads a corporation's wallets, assets and orders,
// trying each member character's token until one has the role for each part
// (wallets and orders need Accountant or Trader, assets need Director).
func (s *Server) fetchNetWorthCorporation(corpID int64, tokens []string) engine.NetWorthHolderInput {
	in := engine.NetWorthHolderInput{Kind: "corporation", ID: corpID, Name: fmt.Sprintf("Corporation %d", corpID)}
	var info struct {
		Name string `json:"name"`
	}
	if err := s.esi.GetJSON(fmt.Sprintf("https://esi.evetech.net/latest/corporations/%d/?datasource=tranquility", corpID), &info); err == nil && info.Name != "" {
		in.Name = info.Name
	}

	var problems []string
	walletOK := false
	for _, token := range tokens {
		var raw []struct {
			Balance float64 `json:"balance"`
		}
		if err := s.esi.AuthGetJSON(fmt.Sprintf("https://esi.evetech.net/latest/corporations/%d/wallets/?datasource=tranquility", corpID), token, &raw); err == nil {
			for _, d := range raw {
				in.WalletISK += d.Balance
			}
			walletOK = true
			break
		}
	}
	if !walletOK {
		problems = append(problems, "wallet")
	}

	assetsOK := false
	for _, token := range tokens {
		if assets, err := s.esi.GetCorporationAssets(int32(corpID), token); err == nil {
			for _, a := range assets {
				in.Assets = append(in.Assets, engine.NetWorthAssetLine{
					TypeID: a.TypeID, Quantity: a.Quantity, IsSingleton: a.IsSingleton, IsBlueprintCopy: a.IsBlueprintCopy,
				})
			}
			assetsOK = true
			break
		}
	}
	if !assetsOK {
		problems = append(problems, "assets")
	}

	ordersOK := false
	for _, token := range tokens {
		pages, err := s.esi.AuthGetPaginated(fmt.Sprintf("https://esi.evetech.net/latest/corporations/%d/orders/?datasource=tranquility", corpID), token)
		if err != nil {
			continue
		}
		for _, page := range pages {
			var o struct {
				TypeID       int32   `json:"type_id"`
				Price        float64 `json:"price"`
				VolumeRemain int64   `json:"volume_remain"`
				IsBuyOrder   bool    `json:"is_buy_order"`
				Escrow       float64 `json:"escrow"`
			}
			if json.Unmarshal(page, &o) == nil {
				in.Orders = append(in.Orders, engine.NetWorthOrderLine{
					TypeID: o.TypeID, Price: o.Price, VolumeRemain: o.VolumeRemain, IsBuyOrder: o.IsBuyOrder, Escrow: o.Escrow,
				})
			}
		}
		ordersOK = true
		break
	}
	if !ordersOK {
		problems = append(problems, "orders")
	}
	if len(problems) > 0 {
		in.Error = joinProblems(problems) + " unavailable (needs a character with the corp role)"
	}
	return in
}

func joinProblems(parts []string) string {
	switch len(parts) {
	case 0:
		return ""
	case 1:
		return parts[0]
	}
	out := ""
	for i, p := range parts {
		switch {
		case i == 0:
			out = p
		case i == len(parts)-1:
			out += " and " + p
		default:
			out += ", " + p
		}
	}
	return out
}
