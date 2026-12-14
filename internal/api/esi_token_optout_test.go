package api

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"eve-flipper/internal/auth"
)

func TestESITokenEndpointHonoursServerSideOptOut(t *testing.T) {
	database := openAPITestDB(t)
	sessions := auth.NewSessionStore(database.SqlDB())
	srv := &Server{db: database, sessions: sessions, sso: &auth.SSOConfig{}}
	userID := "u-esi-optout"
	cfg := database.LoadConfigForUser(userID)
	cfg.BrowserESITokensDisabled = true
	if err := database.SaveConfigForUser(userID, cfg); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodGet, "/api/auth/esi-token", nil)
	addSignedUserCookie(req, srv, userID)
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403; body=%s", rec.Code, rec.Body.String())
	}
}
