package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"eve-flipper/internal/auth"
)

func TestAuthStatusSetsUpStandardVaultAutomatically(t *testing.T) {
	database := openAPITestDB(t)
	sessions := auth.NewSessionStore(database.SqlDB())
	srv := &Server{db: database, sessions: sessions}
	userID := "u-auto-vault"

	if sessions.Vault().StatusForUser(userID).Configured {
		t.Fatal("fresh user should start without a vault")
	}
	payload := srv.authStatusPayload(userID)
	vault, ok := payload["security_vault"].(map[string]interface{})
	if !ok {
		t.Fatalf("security_vault missing: %#v", payload)
	}
	if vault["configured"] != true || vault["mode"] != "standard" || vault["security_migration_required"] != false {
		t.Fatalf("vault not auto-configured: %#v", vault)
	}
	// A second call must not set the vault up again (that would replace its key).
	before := sessions.Vault().StatusForUser(userID).CreatedAt
	srv.authStatusPayload(userID)
	if after := sessions.Vault().StatusForUser(userID).CreatedAt; after != before {
		t.Fatalf("vault was set up twice: created_at %q -> %q", before, after)
	}
}

func TestVaultSetupRefusesToReplaceAConfiguredVault(t *testing.T) {
	database := openAPITestDB(t)
	sessions := auth.NewSessionStore(database.SqlDB())
	srv := &Server{db: database, sessions: sessions}
	userID := "u-vault-overwrite"
	if err := sessions.Vault().SetupPrivateForUser(userID, "correct horse battery"); err != nil {
		t.Fatal(err)
	}
	sessions.Vault().LockForUser(userID)
	before := sessions.Vault().StatusForUser(userID).UpdatedAt

	req := httptest.NewRequest(http.MethodPost, "/api/security/vault/setup", strings.NewReader(`{"mode":"standard"}`))
	addSignedUserCookie(req, srv, userID)
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusConflict {
		t.Fatalf("setup over a locked private vault = %d, want 409; body=%s", rec.Code, rec.Body.String())
	}
	if after := sessions.Vault().StatusForUser(userID); after.Mode != auth.VaultModePrivate || after.UpdatedAt != before {
		t.Fatalf("vault was replaced: %+v", after)
	}
}
