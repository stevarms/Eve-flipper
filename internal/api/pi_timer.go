package api

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"time"
)

// pi_timer.go -- one shared extractor timer for the alpha accounts. They are
// not logged in to the app, so nothing here comes from ESI: the user restarts
// the extractors in game and presses Reset.

// piAlphaCycle is the extractor program length the alpha accounts run.
const piAlphaCycle = 7 * 24 * time.Hour

type piAlphaTimerResponse struct {
	// ResetAt is empty until the timer is first started.
	ResetAt   string `json:"reset_at"`
	CycleDays int    `json:"cycle_days"`
}

func (s *Server) piTimerUser(w http.ResponseWriter, r *http.Request) (string, bool) {
	userID := userIDFromRequest(r)
	if s.sessions == nil || len(s.sessions.ListForUser(userID)) == 0 {
		writeError(w, http.StatusUnauthorized, "not logged in")
		return "", false
	}
	if s.db == nil {
		writeError(w, http.StatusServiceUnavailable, "no database")
		return "", false
	}
	return userID, true
}

func (s *Server) writePIAlphaTimer(w http.ResponseWriter, userID string) {
	at, ok, err := s.db.GetPIAlphaReset(userID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	resp := piAlphaTimerResponse{CycleDays: int(piAlphaCycle / (24 * time.Hour))}
	if ok {
		resp.ResetAt = at.Format(time.RFC3339)
	}
	writeJSON(w, resp)
}

func (s *Server) handleAuthPIAlphaTimer(w http.ResponseWriter, r *http.Request) {
	if userID, ok := s.piTimerUser(w, r); ok {
		s.writePIAlphaTimer(w, userID)
	}
}

// handleAuthPIAlphaTimerSet restarts the timer now, or at reset_at when one is
// given, which is how an accidental Reset is undone.
func (s *Server) handleAuthPIAlphaTimerSet(w http.ResponseWriter, r *http.Request) {
	userID, ok := s.piTimerUser(w, r)
	if !ok {
		return
	}
	var req struct {
		ResetAt string `json:"reset_at"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil && !errors.Is(err, io.EOF) {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	at := time.Now().UTC()
	if req.ResetAt != "" {
		given, err := time.Parse(time.RFC3339, req.ResetAt)
		if err != nil || given.After(at) {
			writeError(w, http.StatusBadRequest, "reset_at must be a past RFC 3339 time")
			return
		}
		at = given
	}
	if err := s.db.SetPIAlphaReset(userID, at); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.writePIAlphaTimer(w, userID)
}

func (s *Server) handleAuthPIAlphaTimerClear(w http.ResponseWriter, r *http.Request) {
	userID, ok := s.piTimerUser(w, r)
	if !ok {
		return
	}
	if err := s.db.ClearPIAlphaReset(userID); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.writePIAlphaTimer(w, userID)
}

// advisorPIAlphaTimer is the timer as get_pi_colonies reports it, or nil when
// it has never been started.
func (s *Server) advisorPIAlphaTimer(userID string, now time.Time) map[string]any {
	at, ok, err := s.db.GetPIAlphaReset(userID)
	if err != nil || !ok {
		return nil
	}
	age := now.Sub(at)
	return map[string]any{
		"days_since_restart": round1(age.Hours() / 24),
		"cycle_days":         int(piAlphaCycle / (24 * time.Hour)),
		"restart_overdue":    age > piAlphaCycle,
	}
}
