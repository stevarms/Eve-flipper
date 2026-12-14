package db

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

const aiProviderKeyPurpose = "ai_provider_keys.api_key"

// SetAIProviderKey stores userID's API key for provider, sealed by the
// privacy codec. An empty key removes it.
func (d *DB) SetAIProviderKey(userID, provider, apiKey string) error {
	if d == nil || d.sql == nil {
		return fmt.Errorf("no database")
	}
	userID = normalizeUserID(userID)
	provider = strings.ToLower(strings.TrimSpace(provider))
	apiKey = strings.TrimSpace(apiKey)
	if provider == "" {
		return fmt.Errorf("provider is required")
	}
	if apiKey == "" {
		_, err := d.sql.Exec(`DELETE FROM ai_provider_keys WHERE user_id = ? AND provider = ?`, userID, provider)
		return err
	}
	sealed, err := d.protectPrivateString(userID, aiProviderKeyPurpose, apiKey)
	if err != nil {
		return err
	}
	_, err = d.sql.Exec(`
		INSERT INTO ai_provider_keys (user_id, provider, api_key, updated_at) VALUES (?, ?, ?, ?)
		ON CONFLICT(user_id, provider) DO UPDATE SET api_key = excluded.api_key, updated_at = excluded.updated_at
	`, userID, provider, sealed, time.Now().UTC().Format(time.RFC3339))
	return err
}

// GetAIProviderKey returns userID's stored key for provider, or "" if none.
func (d *DB) GetAIProviderKey(userID, provider string) (string, error) {
	if d == nil || d.sql == nil {
		return "", nil
	}
	userID = normalizeUserID(userID)
	provider = strings.ToLower(strings.TrimSpace(provider))
	var sealed string
	err := d.sql.QueryRow(`SELECT api_key FROM ai_provider_keys WHERE user_id = ? AND provider = ?`, userID, provider).Scan(&sealed)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return d.openPrivateString(userID, aiProviderKeyPurpose, sealed)
}

// ListAIProviderKeyProviders names the providers userID has a key stored for.
// It never returns the keys.
func (d *DB) ListAIProviderKeyProviders(userID string) ([]string, error) {
	if d == nil || d.sql == nil {
		return nil, nil
	}
	rows, err := d.sql.Query(`SELECT provider FROM ai_provider_keys WHERE user_id = ? ORDER BY provider`, normalizeUserID(userID))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var p string
		if err := rows.Scan(&p); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}
