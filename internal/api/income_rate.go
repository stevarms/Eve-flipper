package api

import (
	"fmt"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	"eve-flipper/internal/auth"
	"eve-flipper/internal/db"
	"eve-flipper/internal/engine"
	"eve-flipper/internal/esi"
)

// income_rate.go -- the ISK/h tab.
//
//   GET  /api/auth/income          rate for the running session, or the journal
//                                  over window_minutes (default 60) when none runs
//   POST /api/auth/income/start    record a baseline for the scope and start a session
//   POST /api/auth/income/stop     freeze the running session's result and end it
//   GET  /api/auth/income/history  ended sessions, newest first
//   GET  /api/auth/income/online   whether each character is logged in to the game
//                                  (needs esi-location.read_online.v1)
//
// ESI caches character assets for up to an hour, so loot shows up in the item
// side of the rate with that delay; the wallet balance refreshes in minutes.

type incomeRateResponse struct {
	Session *db.IncomeSession  `json:"session"`
	Rate    *engine.IncomeRate `json:"rate"`
	// AssetsAsOf is when ESI last rebuilt the oldest asset list read, empty
	// when unknown. Loot picked up after it is not in the item side yet.
	AssetsAsOf string   `json:"assets_as_of,omitempty"`
	Warnings   []string `json:"warnings,omitempty"`
}

// incomeState is what one fetch of the characters in scope returns.
type incomeState struct {
	characterIDs []int64
	walletISK    float64
	walletOK     bool
	items        map[int32]int64
	itemsOK      bool
	assetsAsOf   time.Time // oldest Last-Modified across characters
	journal      []esi.WalletJournalEntry
	warnings     []string
}

// fetchIncomeState reads wallet balance, journal and assets for the sessions.
// A character whose data fails is reported in warnings; walletOK and itemsOK
// are false if any character's part is missing, since a partial total would
// read as a loss or gain.
func (s *Server) fetchIncomeState(userID string, sessions []*auth.Session, wantJournal, wantItems bool) incomeState {
	st := incomeState{walletOK: true, itemsOK: wantItems, items: map[int32]int64{}}
	for _, sess := range sessions {
		st.characterIDs = append(st.characterIDs, sess.CharacterID)
		token, err := s.sessions.EnsureValidTokenForUserCharacter(s.sso, userID, sess.CharacterID)
		if err != nil {
			log.Printf("[AUTH] Income token error (%s): %v", sess.CharacterName, err)
			st.warnings = append(st.warnings, fmt.Sprintf("%s: auth token unavailable", sess.CharacterName))
			st.walletOK, st.itemsOK = false, false
			continue
		}
		if bal, err := s.esi.GetWalletBalance(sess.CharacterID, token); err == nil {
			st.walletISK += bal
			if s.db != nil {
				_ = s.db.UpdateWalletArchiveBalance(userID, sess.CharacterID, bal)
			}
		} else {
			log.Printf("[AUTH] Income wallet error (%s): %v", sess.CharacterName, err)
			st.warnings = append(st.warnings, fmt.Sprintf("%s: wallet balance unavailable", sess.CharacterName))
			st.walletOK = false
		}
		if wantJournal {
			if part, err := s.esi.GetWalletJournal(sess.CharacterID, token); err == nil {
				st.journal = append(st.journal, part...)
				if s.db != nil {
					if _, err := s.db.UpsertWalletJournalForUser(userID, sess.CharacterID, part); err != nil {
						log.Printf("[AUTH] Income journal archive error (%s): %v", sess.CharacterName, err)
					}
				}
			} else {
				log.Printf("[AUTH] Income journal error (%s): %v", sess.CharacterName, err)
				st.warnings = append(st.warnings, fmt.Sprintf("%s: wallet journal unavailable", sess.CharacterName))
			}
		}
		if wantItems {
			if assets, asOf, err := s.esi.GetCharacterAssetsWithAge(sess.CharacterID, token); err == nil {
				addIncomeItemCounts(st.items, assets)
				if !asOf.IsZero() && (st.assetsAsOf.IsZero() || asOf.Before(st.assetsAsOf)) {
					st.assetsAsOf = asOf
				}
			} else {
				log.Printf("[AUTH] Income assets error (%s): %v", sess.CharacterName, err)
				st.warnings = append(st.warnings, fmt.Sprintf("%s: assets unavailable", sess.CharacterName))
				st.itemsOK = false
			}
		}
	}
	return st
}

// addIncomeItemCounts sums asset quantities by type. Blueprint copies are left
// out: they would be priced at the original's market value.
func addIncomeItemCounts(into map[int32]int64, assets []esi.CharacterAsset) {
	for _, a := range assets {
		if a.IsBlueprintCopy || a.TypeID <= 0 {
			continue
		}
		q := a.Quantity
		if q <= 0 {
			q = 1
		}
		into[a.TypeID] += q
	}
}

func (s *Server) incomeAuthSessions(w http.ResponseWriter, r *http.Request, userID string) ([]*auth.Session, string, bool) {
	characterID, allScope, err := parseAuthScope(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return nil, "", false
	}
	sessions, err := s.authSessionsForScope(parseCharacterIDsFilter(r), userID, characterID, allScope, true)
	if err != nil {
		code := http.StatusBadRequest
		if strings.Contains(err.Error(), "not logged in") {
			code = http.StatusUnauthorized
		}
		writeError(w, code, err.Error())
		return nil, "", false
	}
	scope := "all"
	if !allScope {
		scope = strconv.FormatInt(sessions[0].CharacterID, 10)
	}
	return sessions, scope, true
}

// sessionsForIncomeCharacters returns the logged-in sessions among ids, and
// warnings for characters that are no longer logged in.
func (s *Server) sessionsForIncomeCharacters(userID string, ids []int64) ([]*auth.Session, []string) {
	var out []*auth.Session
	var warnings []string
	for _, id := range ids {
		if sess := s.sessions.GetByCharacterIDForUser(userID, id); sess != nil {
			out = append(out, sess)
		} else {
			warnings = append(warnings, fmt.Sprintf("character %d is no longer logged in; its part of the session is missing", id))
		}
	}
	return out, warnings
}

func (s *Server) incomePrices() (map[int32]float64, error) {
	cache := esi.NewIndustryCache()
	if s.industryAnalyzer.Load() != nil && s.industryAnalyzer.Load().IndustryCache != nil {
		cache = s.industryAnalyzer.Load().IndustryCache
	}
	return s.esi.GetAllAveragePrices(cache)
}

func (s *Server) incomeTypeNames(ids map[int32]int64, more map[int32]int64) map[int32]string {
	s.mu.RLock()
	sdeData := s.sdeData.Load()
	s.mu.RUnlock()
	names := map[int32]string{}
	if sdeData == nil {
		return names
	}
	for _, m := range []map[int32]int64{ids, more} {
		for id := range m {
			if t, ok := sdeData.Types[id]; ok {
				names[id] = t.Name
			}
		}
	}
	return names
}

func formatOptionalTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339)
}

// computeActiveIncome measures the running session against its baseline.
// elapsedEnd, when non-zero, ends the timed part early (see IncomeRateInput).
func (s *Server) computeActiveIncome(userID string, active *db.IncomeSession, now, elapsedEnd time.Time) (engine.IncomeRate, time.Time, []string) {
	sessions, warnings := s.sessionsForIncomeCharacters(userID, active.CharacterIDs)
	st := s.fetchIncomeState(userID, sessions, true, true)
	warnings = append(warnings, st.warnings...)
	if len(sessions) < len(active.CharacterIDs) {
		st.walletOK, st.itemsOK = false, false
	}
	prices, err := s.incomePrices()
	if err != nil {
		log.Printf("[AUTH] Income price error: %v", err)
		warnings = append(warnings, "market prices unavailable; items are not valued")
	}
	started, _ := time.Parse(time.RFC3339, active.StartedAt)
	if !st.walletOK {
		warnings = append(warnings, "wallet balance incomplete; wallet change uses the journal instead")
	}
	if !st.itemsOK {
		warnings = append(warnings, "assets incomplete; item changes are left out")
	}
	rate := engine.ComputeIncomeRate(engine.IncomeRateInput{
		Baseline: &engine.IncomeBaseline{
			StartedAt: started,
			WalletISK: active.Baseline.WalletISK,
			Items:     active.Baseline.Items,
		},
		Now:              now,
		ElapsedEnd:       elapsedEnd,
		CurrentWalletISK: st.walletISK,
		HasCurrentWallet: st.walletOK,
		CurrentItems:     st.items,
		HasCurrentItems:  st.itemsOK,
		Journal:          st.journal,
		OwnCharacterIDs:  active.CharacterIDs,
		Prices:           prices,
		TypeNames:        s.incomeTypeNames(active.Baseline.Items, st.items),
	})
	return rate, st.assetsAsOf, warnings
}

func (s *Server) handleAuthIncome(w http.ResponseWriter, r *http.Request) {
	userID := userIDFromRequest(r)
	if s.sessions == nil {
		writeError(w, http.StatusUnauthorized, "not logged in")
		return
	}
	now := time.Now().UTC()
	if s.db != nil {
		active, err := s.db.GetActiveIncomeSession(userID)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		if active != nil {
			rate, asOf, warnings := s.computeActiveIncome(userID, active, now, time.Time{})
			writeJSON(w, incomeRateResponse{Session: active, Rate: &rate, AssetsAsOf: formatOptionalTime(asOf), Warnings: warnings})
			return
		}
	}

	sessions, _, ok := s.incomeAuthSessions(w, r, userID)
	if !ok {
		return
	}
	minutes := 60
	if v := r.URL.Query().Get("window_minutes"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n >= 5 && n <= 7*24*60 {
			minutes = n
		}
	}
	st := s.fetchIncomeState(userID, sessions, true, false)
	rate := engine.ComputeIncomeRate(engine.IncomeRateInput{
		WindowStart:     now.Add(-time.Duration(minutes) * time.Minute),
		Now:             now,
		Journal:         st.journal,
		OwnCharacterIDs: st.characterIDs,
	})
	writeJSON(w, incomeRateResponse{Rate: &rate, Warnings: st.warnings})
}

func (s *Server) handleAuthIncomeStart(w http.ResponseWriter, r *http.Request) {
	userID := userIDFromRequest(r)
	if s.sessions == nil {
		writeError(w, http.StatusUnauthorized, "not logged in")
		return
	}
	if s.db == nil {
		writeError(w, http.StatusServiceUnavailable, "database unavailable")
		return
	}
	sessions, scope, ok := s.incomeAuthSessions(w, r, userID)
	if !ok {
		return
	}
	st := s.fetchIncomeState(userID, sessions, false, true)
	if !st.walletOK || !st.itemsOK {
		writeError(w, http.StatusBadGateway, "could not read every character's wallet and assets: "+strings.Join(st.warnings, "; "))
		return
	}
	now := time.Now().UTC()
	session, err := s.db.StartIncomeSession(userID, scope, st.characterIDs, now,
		db.IncomeSessionBaseline{WalletISK: st.walletISK, Items: st.items})
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	rate := engine.ComputeIncomeRate(engine.IncomeRateInput{
		Baseline: &engine.IncomeBaseline{StartedAt: now, WalletISK: st.walletISK, Items: st.items},
		Now:      now, CurrentWalletISK: st.walletISK, HasCurrentWallet: true,
		CurrentItems: st.items, HasCurrentItems: true,
	})
	writeJSON(w, incomeRateResponse{Session: &session, Rate: &rate, AssetsAsOf: formatOptionalTime(st.assetsAsOf)})
}

func (s *Server) handleAuthIncomeStop(w http.ResponseWriter, r *http.Request) {
	userID := userIDFromRequest(r)
	if s.sessions == nil || s.sessions.GetForUser(userID) == nil {
		writeError(w, http.StatusUnauthorized, "not logged in")
		return
	}
	if s.db == nil {
		writeError(w, http.StatusServiceUnavailable, "database unavailable")
		return
	}
	active, err := s.db.GetActiveIncomeSession(userID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if active == nil {
		writeError(w, http.StatusConflict, "no income session is running")
		return
	}
	now := time.Now().UTC()
	// ended_at lets an automatic stop time the session to the logout, even
	// though it fires later, once ESI has caught up on assets.
	var elapsedEnd time.Time
	if v := strings.TrimSpace(r.URL.Query().Get("ended_at")); v != "" {
		t, err := time.Parse(time.RFC3339, v)
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid ended_at")
			return
		}
		started, _ := time.Parse(time.RFC3339, active.StartedAt)
		if t.Before(started) {
			t = started
		}
		if t.Before(now) {
			elapsedEnd = t.UTC()
		}
	}
	rate, asOf, warnings := s.computeActiveIncome(userID, active, now, elapsedEnd)
	summary := &db.IncomeSessionSummary{
		ElapsedHours: rate.ElapsedHours,
		WalletDelta:  rate.WalletDelta,
		ItemsNet:     rate.ItemsNet,
		NetISK:       rate.NetISK,
		ISKPerHour:   rate.ISKPerHour,
	}
	endedAt := now
	if !elapsedEnd.IsZero() {
		endedAt = elapsedEnd
	}
	if err := s.db.EndIncomeSession(userID, active.ID, endedAt, summary); err != nil {
		writeError(w, http.StatusConflict, err.Error())
		return
	}
	active.EndedAt = endedAt.Format(time.RFC3339)
	active.Summary = summary
	writeJSON(w, incomeRateResponse{Session: active, Rate: &rate, AssetsAsOf: formatOptionalTime(asOf), Warnings: warnings})
}

func (s *Server) handleAuthIncomeHistory(w http.ResponseWriter, r *http.Request) {
	userID := userIDFromRequest(r)
	if s.db == nil {
		writeJSON(w, []db.IncomeSession{})
		return
	}
	list, err := s.db.ListIncomeSessions(userID, 20)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, list)
}

// incomeOnlineCharacter is one row of GET /api/auth/income/online.
type incomeOnlineCharacter struct {
	CharacterID   int64  `json:"character_id"`
	CharacterName string `json:"character_name"`
	// Status is "online", "offline", "missing_scope" (logged in to the app
	// before the online scope was added: sign in again) or "unknown".
	Status     string `json:"status"`
	LastLogin  string `json:"last_login,omitempty"`
	LastLogout string `json:"last_logout,omitempty"`
}

// handleAuthIncomeOnline reports which characters are logged in to the game:
// the running session's characters, or the requested scope when none runs.
func (s *Server) handleAuthIncomeOnline(w http.ResponseWriter, r *http.Request) {
	userID := userIDFromRequest(r)
	if s.sessions == nil || s.sessions.GetForUser(userID) == nil {
		writeError(w, http.StatusUnauthorized, "not logged in")
		return
	}
	var sessions []*auth.Session
	if s.db != nil {
		if active, err := s.db.GetActiveIncomeSession(userID); err == nil && active != nil {
			sessions, _ = s.sessionsForIncomeCharacters(userID, active.CharacterIDs)
		}
	}
	if sessions == nil {
		var ok bool
		if sessions, _, ok = s.incomeAuthSessions(w, r, userID); !ok {
			return
		}
	}
	out := make([]incomeOnlineCharacter, 0, len(sessions))
	for _, sess := range sessions {
		row := incomeOnlineCharacter{CharacterID: sess.CharacterID, CharacterName: sess.CharacterName, Status: "unknown"}
		token, err := s.sessions.EnsureValidTokenForUserCharacter(s.sso, userID, sess.CharacterID)
		if err == nil {
			var on *esi.CharacterOnline
			on, err = s.esi.GetCharacterOnline(sess.CharacterID, token)
			if err == nil {
				row.Status = "offline"
				if on.Online {
					row.Status = "online"
				}
				row.LastLogin, row.LastLogout = on.LastLogin, on.LastLogout
			}
		}
		if err != nil {
			if strings.Contains(err.Error(), "ESI 403") {
				row.Status = "missing_scope"
			} else {
				log.Printf("[AUTH] Income online error (%s): %v", sess.CharacterName, err)
			}
		}
		out = append(out, row)
	}
	writeJSON(w, out)
}
