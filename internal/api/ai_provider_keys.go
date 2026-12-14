package api

import (
	"encoding/json"
	"log"
	"net/http"
	"strings"
)

// AI provider API keys live server-side, sealed in the database, rather than
// in the browser's localStorage. The page sends a key once to save it, and
// afterwards sends none: storedAIKeyOr fills it in for each provider call.

// storedAIKeyOr returns given when the request carried a key, else the key
// stored for this user and provider.
func (s *Server) storedAIKeyOr(r *http.Request, provider, given string) string {
	if strings.TrimSpace(given) != "" || s.db == nil {
		return given
	}
	provider = strings.ToLower(strings.TrimSpace(provider))
	if provider == "" {
		provider = "openrouter"
	}
	key, err := s.db.GetAIProviderKey(userIDFromRequest(r), provider)
	if err != nil {
		log.Printf("[AI] read stored key for %s: %v", provider, err)
		return given
	}
	return key
}

func (s *Server) handleAIProviderKeysList(w http.ResponseWriter, r *http.Request) {
	providers, err := s.db.ListAIProviderKeyProviders(userIDFromRequest(r))
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, map[string]any{"providers": providers})
}

func (s *Server) handleAIProviderKeysSet(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Provider string `json:"provider"`
		APIKey   string `json:"api_key"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	provider := strings.ToLower(strings.TrimSpace(req.Provider))
	if _, ok := stationAIProviderSpecByID(provider); !ok {
		writeError(w, http.StatusBadRequest, "unsupported ai provider")
		return
	}
	if len(req.APIKey) > 4096 {
		writeError(w, http.StatusBadRequest, "api_key is too long")
		return
	}
	userID := userIDFromRequest(r)
	if err := s.db.SetAIProviderKey(userID, provider, req.APIKey); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	providers, err := s.db.ListAIProviderKeyProviders(userID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, map[string]any{"providers": providers})
}
