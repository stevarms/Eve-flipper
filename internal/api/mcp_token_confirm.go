package api

import (
	"encoding/json"
	"fmt"
	"html"
	"log"
	"net/http"
	"strings"
	"sync"
	"time"

	"eve-flipper/internal/auth"
	"eve-flipper/internal/db"
)

// Creating an MCP access token is confirmed through EVE SSO.
//
// A token is a long-lived credential for this user's data, so the page alone
// must not be able to make one: a script that gets into the page can press
// any button the page has. It cannot press Authorize on login.eveonline.com,
// a different origin. So POST /api/auth/access-tokens only starts the
// confirmation and returns an SSO URL; the token is made in the SSO callback,
// once the user has authorized one of their own characters, and the secret
// waits here for the dialog that asked for it to collect, once.

const (
	mintConfirmTTL = 10 * time.Minute
	mintPickupTTL  = 10 * time.Minute
)

type mintPickup struct {
	Token     db.AccessToken
	Secret    string
	ExpiresAt time.Time
}

// mintPickups holds created tokens until the dialog collects them, keyed by
// user ID. One per user: a newer confirmation replaces an uncollected one,
// whose token stays listed and revocable.
var (
	mintPickupsMu sync.Mutex
	mintPickups   = map[string]mintPickup{}
)

// startMintTokenConfirmation registers an SSO state for minting a token named
// name for userID and returns the URL the user must authorize.
func (s *Server) startMintTokenConfirmation(userID, name string, desktop bool) string {
	state := auth.GenerateState()
	now := time.Now()
	s.ssoStatesMu.Lock()
	for k, v := range s.ssoStates {
		if now.After(v.ExpiresAt) {
			delete(s.ssoStates, k)
		}
	}
	s.ssoStates[state] = ssoStateEntry{
		ExpiresAt:     now.Add(mintConfirmTTL),
		Desktop:       desktop,
		UserID:        userID,
		MintTokenName: name,
	}
	s.ssoStatesMu.Unlock()
	return s.sso.BuildAuthURL(state)
}

// finishMintTokenConfirmation runs in the SSO callback. The character that
// authorized must already be one of this user's characters: confirming with
// someone else's character proves nothing about this user.
func (s *Server) finishMintTokenConfirmation(w http.ResponseWriter, entry ssoStateEntry, characterID int64, characterName string) {
	userID := strings.TrimSpace(entry.UserID)
	owned := false
	if s.sessions != nil && isValidUserID(userID) {
		for _, sess := range s.sessions.ListForUser(userID) {
			if sess != nil && sess.CharacterID == characterID {
				owned = true
				break
			}
		}
	}
	if !owned {
		writeMintConfirmPage(w, http.StatusForbidden, "Not confirmed",
			fmt.Sprintf("%s is not signed in to this EVE Flipper. Confirm with one of your own characters.", characterName))
		return
	}
	tok, secret, err := s.db.CreateAccessToken(userID, entry.MintTokenName)
	if err != nil {
		log.Printf("[MCP] create access token: %v", err)
		writeMintConfirmPage(w, http.StatusInternalServerError, "Token not created", "The token could not be saved. Try again.")
		return
	}
	mintPickupsMu.Lock()
	mintPickups[userID] = mintPickup{Token: tok, Secret: secret, ExpiresAt: time.Now().Add(mintPickupTTL)}
	mintPickupsMu.Unlock()
	log.Printf("[MCP] access token %q created, confirmed by %s", entry.MintTokenName, characterName)
	writeMintConfirmPage(w, http.StatusOK, "Token created",
		fmt.Sprintf("Confirmed as %s. Return to EVE Flipper to copy the token.", characterName))
}

// takeMintPickup returns and removes userID's uncollected token.
func takeMintPickup(userID string) (mintPickup, bool) {
	mintPickupsMu.Lock()
	defer mintPickupsMu.Unlock()
	now := time.Now()
	for k, p := range mintPickups {
		if now.After(p.ExpiresAt) {
			delete(mintPickups, k)
		}
	}
	p, ok := mintPickups[userID]
	if ok {
		delete(mintPickups, userID)
	}
	return p, ok
}

func (s *Server) handleAuthAccessTokensPending(w http.ResponseWriter, r *http.Request) {
	if s.isHostedDeployment() {
		writeError(w, http.StatusNotFound, "not available")
		return
	}
	p, ok := takeMintPickup(userIDFromRequest(r))
	if !ok {
		writeJSON(w, map[string]any{"ready": false})
		return
	}
	writeJSON(w, map[string]any{"ready": true, "token": p.Token, "secret": p.Secret})
}

func writeMintConfirmPage(w http.ResponseWriter, status int, title, message string) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	fmt.Fprintf(w, `<!DOCTYPE html>
<html lang="en">
<head><meta charset="utf-8"><title>EVE Flipper - %[1]s</title>
<style>
*{margin:0;padding:0;box-sizing:border-box}
body{background:#0d1117;color:#c9d1d9;font-family:-apple-system,BlinkMacSystemFont,"Segoe UI",Helvetica,Arial,sans-serif;
display:flex;align-items:center;justify-content:center;min-height:100vh}
.card{text-align:center;padding:3rem 4rem;border:1px solid #30363d;border-radius:12px;background:#161b22;max-width:36rem}
h1{font-size:1.5rem;color:#58a6ff;margin-bottom:.75rem}
p{color:#8b949e}
</style></head>
<body><div class="card"><h1>%[1]s</h1><p>%[2]s</p></div></body></html>`,
		html.EscapeString(title), html.EscapeString(message))
}

// mintTokenRequest is the body of POST /api/auth/access-tokens.
type mintTokenRequest struct {
	Name    string `json:"name"`
	Desktop bool   `json:"desktop"`
}

func decodeMintTokenRequest(r *http.Request) mintTokenRequest {
	var req mintTokenRequest
	_ = json.NewDecoder(r.Body).Decode(&req)
	req.Name = strings.TrimSpace(req.Name)
	if req.Name == "" {
		req.Name = "Claude Code"
	}
	if len(req.Name) > 80 {
		req.Name = req.Name[:80]
	}
	return req
}
