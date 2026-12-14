package db

import "testing"

func TestAIProviderKeysRoundTrip(t *testing.T) {
	d := openTestDB(t)
	if err := d.SetAIProviderKey("u1", "OpenRouter", "  sk-or-123 "); err != nil {
		t.Fatal(err)
	}
	if got, _ := d.GetAIProviderKey("u1", "openrouter"); got != "sk-or-123" {
		t.Fatalf("stored key = %q", got)
	}
	if got, _ := d.GetAIProviderKey("u2", "openrouter"); got != "" {
		t.Fatalf("another user's key leaked: %q", got)
	}
	if list, _ := d.ListAIProviderKeyProviders("u1"); len(list) != 1 || list[0] != "openrouter" {
		t.Fatalf("providers = %v", list)
	}
	if err := d.SetAIProviderKey("u1", "openrouter", ""); err != nil {
		t.Fatal(err)
	}
	if got, _ := d.GetAIProviderKey("u1", "openrouter"); got != "" {
		t.Fatalf("key survived removal: %q", got)
	}
}
