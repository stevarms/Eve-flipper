package db

// advisor_runs.go — the last result of each suggestion sweep, one row per user
// and kind. The whole payload is stored: the screens and the advisor render the
// same ranked list, and nothing queries a single suggestion.

// Kinds of stored sweep.
const (
	AdvisorRunBuilds = "builds"
	AdvisorRunRoutes = "routes"
	AdvisorRunNews   = "news"
)

// SaveAdvisorRun replaces the stored result of one kind of sweep.
func (d *DB) SaveAdvisorRun(userID, kind, generatedAt, payloadJSON string) error {
	if d == nil || d.sql == nil || userID == "" || kind == "" {
		return nil
	}
	_, err := d.sql.Exec(`
		INSERT INTO advisor_runs (user_id, kind, generated_at, payload_json)
		VALUES (?, ?, ?, ?)
		ON CONFLICT(user_id, kind) DO UPDATE SET
			generated_at = excluded.generated_at,
			payload_json = excluded.payload_json`,
		userID, kind, generatedAt, payloadJSON)
	return err
}

// GetAdvisorRun returns the stored result of one kind of sweep and when it ran.
func (d *DB) GetAdvisorRun(userID, kind string) (payloadJSON, generatedAt string, ok bool) {
	if d == nil || d.sql == nil || userID == "" {
		return "", "", false
	}
	err := d.sql.QueryRow(
		`SELECT payload_json, generated_at FROM advisor_runs WHERE user_id = ? AND kind = ?`,
		userID, kind).Scan(&payloadJSON, &generatedAt)
	if err != nil {
		return "", "", false
	}
	return payloadJSON, generatedAt, true
}
