package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"eve-flipper/internal/db"
)

// lp_corp.go -- corporation LP entered by hand.
//
// ESI can read a character's LP but has no endpoint for a corporation's LP
// wallet, so the LP Store tab lets the user type it: which of their player
// corporations holds how much LP with which NPC corporation. get_lp_balances
// reports these beside character LP, labelled as hand-entered and dated.

type lpCorpHolder struct {
	CorporationID int64  `json:"corporation_id"`
	Name          string `json:"name"`
}

type lpCorpBalancesResponse struct {
	Entries        []db.CorpLPEntry `json:"entries"`
	Holders        []lpCorpHolder   `json:"holders"`
	LPCorporations []lpCorporation  `json:"lp_corporations"`
}

// playerCorporations lists the non-NPC corporations of the user's
// characters, the only ones that can hold corp LP the user manages.
func (s *Server) playerCorporations(userID string) []lpCorpHolder {
	if s.sessions == nil || s.esi == nil {
		return nil
	}
	seen := map[int64]bool{}
	var ids []int64
	for _, sess := range s.sessions.ListForUser(userID) {
		corpID, err := s.esi.GetCharacterCorporationID(sess.CharacterID)
		if err != nil || corpID <= 0 || isNPCCorporation(int64(corpID)) || seen[int64(corpID)] {
			continue
		}
		seen[int64(corpID)] = true
		ids = append(ids, int64(corpID))
	}
	names, _ := s.esi.ResolveNames(ids)
	out := make([]lpCorpHolder, 0, len(ids))
	for _, id := range ids {
		name := names[id]
		if name == "" {
			name = fmt.Sprintf("Corporation %d", id)
		}
		out = append(out, lpCorpHolder{CorporationID: id, Name: name})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

var (
	npcCorpCacheMu sync.Mutex
	npcCorpCache   []lpCorporation
	npcCorpCacheAt time.Time
)

// npcCorporations lists every NPC corporation by name, cached for a day
// (the list changes only with new content). Militia corporations are
// flagged as the tab's store list does.
func (s *Server) npcCorporations() []lpCorporation {
	npcCorpCacheMu.Lock()
	defer npcCorpCacheMu.Unlock()
	if npcCorpCache != nil && time.Since(npcCorpCacheAt) < 24*time.Hour {
		return npcCorpCache
	}
	militia := map[int32]bool{}
	for _, c := range lpMilitiaCorporations {
		militia[c.ID] = true
	}
	var out []lpCorporation
	if s.esi != nil {
		if ids, err := s.esi.GetNPCCorporationIDs(); err == nil {
			names, _ := s.esi.ResolveNames(ids)
			for _, id := range ids {
				if name := names[id]; name != "" {
					out = append(out, lpCorporation{CorporationID: int32(id), Name: name, Militia: militia[int32(id)]})
				}
			}
		}
	}
	if len(out) == 0 {
		// ESI unreachable: the militias are still a usable list, and are not
		// cached so the next call retries.
		for _, c := range lpMilitiaCorporations {
			out = append(out, lpCorporation{CorporationID: c.ID, Name: c.Name, Militia: true})
		}
		return out
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	npcCorpCache, npcCorpCacheAt = out, time.Now()
	return out
}

// GET /api/auth/lp/corp-balances
func (s *Server) handleLPCorpBalancesGet(w http.ResponseWriter, r *http.Request) {
	userID, ok := s.requireIndustryAuthUser(w, r)
	if !ok {
		return
	}
	entries, err := s.db.ListCorpLP(userID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "corp lp: "+err.Error())
		return
	}
	writeJSON(w, lpCorpBalancesResponse{
		Entries:        entries,
		Holders:        nonNilHolders(s.playerCorporations(userID)),
		LPCorporations: s.npcCorporations(),
	})
}

func nonNilHolders(h []lpCorpHolder) []lpCorpHolder {
	if h == nil {
		return []lpCorpHolder{}
	}
	return h
}

// PUT /api/auth/lp/corp-balances
// {"holder_corporation_id": 98850211, "corporation_id": 1000120, "loyalty_points": 50000}
// loyalty_points 0 removes the entry. Answers with the full list.
func (s *Server) handleLPCorpBalancesPut(w http.ResponseWriter, r *http.Request) {
	userID, ok := s.requireIndustryAuthUser(w, r)
	if !ok {
		return
	}
	var req struct {
		HolderCorporationID int64 `json:"holder_corporation_id"`
		CorporationID       int32 `json:"corporation_id"`
		LoyaltyPoints       int64 `json:"loyalty_points"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	if req.LoyaltyPoints < 0 || req.LoyaltyPoints > 1_000_000_000_000 {
		writeError(w, http.StatusBadRequest, "loyalty_points out of range")
		return
	}
	var holder *lpCorpHolder
	for _, h := range s.playerCorporations(userID) {
		if h.CorporationID == req.HolderCorporationID {
			hh := h
			holder = &hh
			break
		}
	}
	if holder == nil {
		writeError(w, http.StatusBadRequest, "holder must be a player corporation of one of your characters")
		return
	}
	if !isNPCCorporation(int64(req.CorporationID)) {
		writeError(w, http.StatusBadRequest, "corporation_id must be an NPC corporation (the LP store)")
		return
	}
	corpName := ""
	if names, _ := s.esi.ResolveNames([]int64{int64(req.CorporationID)}); names != nil {
		corpName = strings.TrimSpace(names[int64(req.CorporationID)])
	}
	if corpName == "" {
		corpName = fmt.Sprintf("Corporation %d", req.CorporationID)
	}
	if err := s.db.SetCorpLP(userID, db.CorpLPEntry{
		HolderCorporationID: holder.CorporationID, HolderName: holder.Name,
		CorporationID: req.CorporationID, CorporationName: corpName,
		LoyaltyPoints: req.LoyaltyPoints,
	}); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	entries, err := s.db.ListCorpLP(userID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "corp lp: "+err.Error())
		return
	}
	writeJSON(w, map[string]any{"entries": entries})
}
