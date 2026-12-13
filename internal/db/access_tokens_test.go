package db

import (
	"strings"
	"testing"
)

func TestAccessTokensLifecycle(t *testing.T) {
	d := openTestDB(t)

	tok, secret, err := d.CreateAccessToken("user-a", "Claude Code")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(secret, AccessTokenPrefix) || !strings.HasPrefix(secret, tok.Prefix) {
		t.Fatalf("secret %q / prefix %q", secret, tok.Prefix)
	}
	if got, _ := d.ResolveAccessToken(secret); got != "user-a" {
		t.Fatalf("resolve = %q", got)
	}
	if got, _ := d.ResolveAccessToken(secret + "x"); got != "" {
		t.Fatalf("wrong token resolved to %q", got)
	}
	list, _ := d.ListAccessTokens("user-a")
	if len(list) != 1 || list[0].LastUsedAt == "" {
		t.Fatalf("list = %+v", list)
	}
	if other, _ := d.ListAccessTokens("user-b"); len(other) != 0 {
		t.Fatalf("other user sees %d tokens", len(other))
	}
	if ok, _ := d.DeleteAccessToken("user-b", tok.ID); ok {
		t.Fatal("another user revoked the token")
	}
	if ok, _ := d.DeleteAccessToken("user-a", tok.ID); !ok {
		t.Fatal("revoke failed")
	}
	if got, _ := d.ResolveAccessToken(secret); got != "" {
		t.Fatalf("revoked token still resolves to %q", got)
	}
}
