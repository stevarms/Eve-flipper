package db

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
)

// CharacterGroup is a named set of the user's characters, such as "Main trio".
type CharacterGroup struct {
	ID           string  `json:"id"`
	Name         string  `json:"name"`
	CharacterIDs []int64 `json:"character_ids"`
}

// GetCharacterGroups returns the user's groups in the order they were saved.
func (d *DB) GetCharacterGroups(userID string) ([]CharacterGroup, error) {
	if d == nil || d.sql == nil {
		return nil, fmt.Errorf("no database")
	}
	userID = normalizeUserID(userID)
	var raw string
	err := d.sql.QueryRow(`SELECT groups_json FROM character_groups WHERE user_id = ?`, userID).Scan(&raw)
	if err == sql.ErrNoRows {
		return []CharacterGroup{}, nil
	}
	if err != nil {
		return nil, err
	}
	groups := []CharacterGroup{}
	if err := json.Unmarshal([]byte(raw), &groups); err != nil {
		return []CharacterGroup{}, nil
	}
	return groups, nil
}

// SetCharacterGroups replaces the user's groups. Groups without a name or
// without characters are dropped; duplicate ids within a group are removed.
func (d *DB) SetCharacterGroups(userID string, groups []CharacterGroup) ([]CharacterGroup, error) {
	if d == nil || d.sql == nil {
		return nil, fmt.Errorf("no database")
	}
	userID = normalizeUserID(userID)
	clean := make([]CharacterGroup, 0, len(groups))
	seenIDs := map[string]bool{}
	for _, g := range groups {
		name := strings.TrimSpace(g.Name)
		if len(name) > 64 {
			name = name[:64]
		}
		id := strings.TrimSpace(g.ID)
		if name == "" || id == "" || seenIDs[id] {
			continue
		}
		seen := map[int64]bool{}
		chars := []int64{}
		for _, c := range g.CharacterIDs {
			if c > 0 && !seen[c] {
				seen[c] = true
				chars = append(chars, c)
			}
		}
		if len(chars) == 0 {
			continue
		}
		sort.Slice(chars, func(i, j int) bool { return chars[i] < chars[j] })
		seenIDs[id] = true
		clean = append(clean, CharacterGroup{ID: id, Name: name, CharacterIDs: chars})
	}
	raw, err := json.Marshal(clean)
	if err != nil {
		return nil, err
	}
	_, err = d.sql.Exec(`
		INSERT INTO character_groups (user_id, groups_json) VALUES (?, ?)
		ON CONFLICT(user_id) DO UPDATE SET groups_json = excluded.groups_json`,
		userID, string(raw))
	if err != nil {
		return nil, err
	}
	return clean, nil
}
