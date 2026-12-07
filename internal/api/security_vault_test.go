package api

import (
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
