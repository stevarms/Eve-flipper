package db

import (
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"strings"
	"time"
)

// access_tokens.go — personal access tokens for agents that read this
// user's data outside the browser (Claude Code over MCP). The token is
// returned once at creation; only its SHA-256 is kept, so a copied database
// does not hand out working tokens.

// AccessTokenPrefix marks a string as an EVE Flipper token, so it is easy to
// spot in a config file and for secret scanners to match.
const AccessTokenPrefix = "efp_"

// AccessToken is one token's listing; the secret is never part of it.
type AccessToken struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Prefix     string `json:"prefix"`
	CreatedAt  string `json:"created_at"`
	LastUsedAt string `json:"last_used_at"`
}

func hashAccessToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func randomToken(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// CreateAccessToken mints a token for userID and returns its listing and the
// secret. The secret cannot be recovered later.
func (d *DB) CreateAccessToken(userID, name string) (AccessToken, string, error) {
	userID = strings.TrimSpace(userID)
	if userID == "" {
		return AccessToken{}, "", errors.New("user id required")
	}
	name = strings.TrimSpace(name)
	if len(name) > 80 {
		name = name[:80]
	}
	secret, err := randomToken(32)
	if err != nil {
		return AccessToken{}, "", err
	}
	id, err := randomToken(9)
	if err != nil {
		return AccessToken{}, "", err
	}
	token := AccessTokenPrefix + secret
	t := AccessToken{
		ID:        id,
		Name:      name,
		Prefix:    token[:len(AccessTokenPrefix)+6],
		CreatedAt: time.Now().UTC().Format(time.RFC3339),
	}
	_, err = d.sql.Exec(
		`INSERT INTO access_tokens (id, user_id, name, token_hash, prefix, created_at) VALUES (?, ?, ?, ?, ?, ?)`,
		t.ID, userID, t.Name, hashAccessToken(token), t.Prefix, t.CreatedAt,
	)
	if err != nil {
		return AccessToken{}, "", err
	}
	return t, token, nil
}

// ListAccessTokens returns userID's tokens, newest first.
func (d *DB) ListAccessTokens(userID string) ([]AccessToken, error) {
	rows, err := d.sql.Query(
		`SELECT id, name, prefix, created_at, last_used_at FROM access_tokens WHERE user_id = ? ORDER BY created_at DESC`,
		userID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AccessToken{}
	for rows.Next() {
		var t AccessToken
		if err := rows.Scan(&t.ID, &t.Name, &t.Prefix, &t.CreatedAt, &t.LastUsedAt); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// DeleteAccessToken revokes one of userID's tokens. It reports whether a
// token was removed.
func (d *DB) DeleteAccessToken(userID, id string) (bool, error) {
	res, err := d.sql.Exec(`DELETE FROM access_tokens WHERE user_id = ? AND id = ?`, userID, id)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

// ResolveAccessToken returns the user a token belongs to, or "" when it is
// unknown, and records the use.
func (d *DB) ResolveAccessToken(token string) (string, error) {
	token = strings.TrimSpace(token)
	if !strings.HasPrefix(token, AccessTokenPrefix) || len(token) < len(AccessTokenPrefix)+20 {
		return "", nil
	}
	hash := hashAccessToken(token)
	var id, userID string
	err := d.sql.QueryRow(`SELECT id, user_id FROM access_tokens WHERE token_hash = ?`, hash).Scan(&id, &userID)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	_, _ = d.sql.Exec(`UPDATE access_tokens SET last_used_at = ? WHERE id = ?`, time.Now().UTC().Format(time.RFC3339), id)
	return userID, nil
}
