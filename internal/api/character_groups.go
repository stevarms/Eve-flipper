package api

import (
	"encoding/json"
	"net/http"

	"eve-flipper/internal/db"
)

// character_groups.go: named sets of the user's characters ("Main trio").
// The active group is picked per browser; the frontend sends its members as
// `character_ids` on every all-characters request, and authSessionsForScope
// narrows "all characters" to them.
//
//   GET /api/auth/character-groups  the user's groups
//   PUT /api/auth/character-groups  replace them: {"groups": [...]}

type characterGroupsPayload struct {
	Groups []db.CharacterGroup `json:"groups"`
}

func (s *Server) handleAuthCharacterGroups(w http.ResponseWriter, r *http.Request) {
	userID := userIDFromRequest(r)
	if s.sessions == nil || len(s.sessions.ListForUser(userID)) == 0 {
		writeError(w, http.StatusUnauthorized, "not logged in")
		return
	}
	if s.db == nil {
		writeError(w, http.StatusServiceUnavailable, "no database")
		return
	}
	if r.Method == http.MethodPut {
		var req characterGroupsPayload
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeError(w, http.StatusBadRequest, "invalid json")
			return
		}
		saved, err := s.db.SetCharacterGroups(userID, req.Groups)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(w, characterGroupsPayload{Groups: saved})
		return
	}
	groups, err := s.db.GetCharacterGroups(userID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, characterGroupsPayload{Groups: groups})
}
