package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"eve-flipper/internal/auth"
	"eve-flipper/internal/db"
)

// Creating a token from the page only starts an EVE confirmation; nothing is
// made until a character of this user's authorizes it.
func TestAccessTokenCreationNeedsEVEConfirmation(t *testing.T) {
	database := openAPITestDB(t)
	s := newAuthedIndustryTestServer(t, database, db.DefaultUserID)
	s.sso = &auth.SSOConfig{ClientID: "id", CallbackURL: "http://localhost/callback"}
	s.ssoStates = map[string]ssoStateEntry{}

	req := httptest.NewRequest(http.MethodPost, "/api/auth/access-tokens", strings.NewReader(`{"name":"agent"}`))
	rec := httptest.NewRecorder()
	s.handleAuthAccessTokensCreate(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("create: status %d %s", rec.Code, rec.Body.String())
	}
	var started struct {
		ConfirmURL string `json:"confirm_url"`
		Secret     string `json:"secret"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &started)
	if started.ConfirmURL == "" || started.Secret != "" {
		t.Fatalf("create returned %s; want a confirm_url and no secret", rec.Body.String())
	}
	if toks, _ := database.ListAccessTokens(db.DefaultUserID); len(toks) != 0 {
		t.Fatalf("a token exists before confirmation: %d", len(toks))
	}
	if len(s.ssoStates) != 1 {
		t.Fatalf("want one pending confirmation, have %d", len(s.ssoStates))
	}
	var entry ssoStateEntry
	for _, e := range s.ssoStates {
		entry = e
	}

	// Someone else's character proves nothing.
	rec = httptest.NewRecorder()
	s.finishMintTokenConfirmation(rec, entry, 12345, "Stranger")
	if rec.Code != http.StatusForbidden {
		t.Fatalf("foreign character: status %d", rec.Code)
	}
	if toks, _ := database.ListAccessTokens(db.DefaultUserID); len(toks) != 0 {
		t.Fatal("a foreign character's confirmation created a token")
	}

	rec = httptest.NewRecorder()
	s.finishMintTokenConfirmation(rec, entry, 90000001, "Test Pilot")
	if rec.Code != http.StatusOK {
		t.Fatalf("own character: status %d", rec.Code)
	}

	pending := func() map[string]any {
		rec := httptest.NewRecorder()
		s.handleAuthAccessTokensPending(rec, httptest.NewRequest(http.MethodGet, "/api/auth/access-tokens/pending", nil))
		var out map[string]any
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		return out
	}
	first := pending()
	secret, _ := first["secret"].(string)
	if first["ready"] != true || !strings.HasPrefix(secret, "efp_") {
		t.Fatalf("pickup = %v", first)
	}
	if again := pending(); again["ready"] != false {
		t.Fatalf("the secret was handed out twice: %v", again)
	}
	if toks, _ := database.ListAccessTokens(db.DefaultUserID); len(toks) != 1 || toks[0].Name != "agent" {
		t.Fatalf("tokens after confirmation = %+v", toks)
	}
}
