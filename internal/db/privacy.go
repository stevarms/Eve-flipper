package db

import "strings"

// PrivacyCodec protects user-scoped private text fields at rest.
// Implementations must preserve plaintext compatibility for legacy values.
type PrivacyCodec interface {
	ProtectStringForStorage(userID, purpose, value string) (string, error)
	OpenStringFromStorage(userID, purpose, value string) (string, error)
}

// privacySealer is implemented by codecs that can hand out the user's key
// ahead of time. With one SQLite connection, a codec that has to read the
// vault table blocks forever when called inside an open transaction (the
// transaction holds the only connection), so writes inside a transaction
// take a sealer before Begin instead of calling protectPrivateString.
type privacySealer interface {
	SealerForUser(userID string) (func(purpose, value string) (string, error), error)
}

// privateSealer returns a function that encrypts a private field for userID
// without touching the database. Call it before d.sql.Begin().
func (d *DB) privateSealer(userID string) (func(purpose, value string) (string, error), error) {
	if d == nil || d.privacy == nil {
		return func(_, value string) (string, error) { return value, nil }, nil
	}
	userID = normalizeUserID(userID)
	if ps, ok := d.privacy.(privacySealer); ok {
		seal, err := ps.SealerForUser(userID)
		if err != nil {
			return nil, err
		}
		return func(purpose, value string) (string, error) {
			if strings.TrimSpace(value) == "" {
				return value, nil
			}
			return seal(purpose, value)
		}, nil
	}
	return func(purpose, value string) (string, error) { return d.protectPrivateString(userID, purpose, value) }, nil
}

func (d *DB) protectPrivateString(userID, purpose, value string) (string, error) {
	if d == nil || d.privacy == nil || strings.TrimSpace(value) == "" {
		return value, nil
	}
	return d.privacy.ProtectStringForStorage(normalizeUserID(userID), purpose, value)
}

func (d *DB) openPrivateString(userID, purpose, value string) (string, error) {
	if d == nil || d.privacy == nil || strings.TrimSpace(value) == "" {
		return value, nil
	}
	return d.privacy.OpenStringFromStorage(normalizeUserID(userID), purpose, value)
}

func (d *DB) warmPrivateString(userID, purpose string) error {
	if d == nil || d.privacy == nil {
		return nil
	}
	_, err := d.privacy.ProtectStringForStorage(normalizeUserID(userID), purpose, "warmup")
	return err
}
