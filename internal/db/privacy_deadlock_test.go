package db

import (
	"testing"
	"time"

	"eve-flipper/internal/esi"
)

// queryingPrivacyCodec behaves like the real security vault on a cold key
// cache: opening a value runs a query of its own (the vault reads
// vault_state). The DB allows a single connection, so any caller that
// decrypts while it still holds an open *sql.Rows deadlocks.
type queryingPrivacyCodec struct {
	d *DB
	fakePrivacyCodec
}

func (c queryingPrivacyCodec) OpenStringFromStorage(userID, purpose, value string) (string, error) {
	var one int
	if err := c.d.sql.QueryRow(`SELECT 1`).Scan(&one); err != nil {
		return "", err
	}
	return c.fakePrivacyCodec.OpenStringFromStorage(userID, purpose, value)
}

// withinDeadline fails the test instead of hanging the suite when fn
// deadlocks.
func withinDeadline(t *testing.T, name string, fn func()) {
	t.Helper()
	done := make(chan struct{})
	go func() {
		defer close(done)
		fn()
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatalf("%s deadlocked: it decrypts while holding the only DB connection", name)
	}
}

func TestJournalActivityReadDoesNotDeadlockOnDecrypt(t *testing.T) {
	d := openTestDB(t)
	defer d.Close()
	d.SetPrivacyCodec(fakePrivacyCodec{})

	const userID = "deadlock-journal"
	const characterID int64 = 9101
	if _, err := d.UpsertWalletJournalForUser(userID, characterID, []esi.WalletJournalEntry{
		{ID: 1, Date: "2026-06-01T12:00:00Z", RefType: "market_transaction", Amount: 10, ContextIDType: "market_transaction_id"},
		{ID: 2, Date: "2026-06-02T12:00:00Z", RefType: "market_transaction", Amount: 20, ContextIDType: "market_transaction_id"},
	}); err != nil {
		t.Fatalf("upsert journal: %v", err)
	}

	d.SetPrivacyCodec(queryingPrivacyCodec{d: d})
	var journal []ArchivedJournalEntry
	var listErr error
	withinDeadline(t, "ListArchivedWalletActivityForUser", func() {
		_, journal, listErr = d.ListArchivedWalletActivityForUser(userID, WalletScopeFilter{IncludeAll: true}, time.Time{})
	})
	if listErr != nil {
		t.Fatalf("list activity: %v", listErr)
	}
	if len(journal) != 2 {
		t.Fatalf("journal len=%d, want 2", len(journal))
	}
	for _, e := range journal {
		if e.ContextIDType != "market_transaction_id" {
			t.Fatalf("context_id_type not decrypted: %q", e.ContextIDType)
		}
	}
}

func TestIncomeSessionListDoesNotDeadlockOnDecrypt(t *testing.T) {
	d := openTestDB(t)
	defer d.Close()
	d.SetPrivacyCodec(fakePrivacyCodec{})

	start := time.Date(2026, 12, 7, 1, 0, 0, 0, time.UTC)
	for i := 0; i < 2; i++ {
		s, err := d.StartIncomeSession("alice", "all", []int64{90}, start.Add(time.Duration(i)*2*time.Hour), IncomeSessionBaseline{})
		if err != nil {
			t.Fatal(err)
		}
		if err := d.EndIncomeSession("alice", s.ID, start.Add(time.Duration(i)*2*time.Hour+time.Hour),
			&IncomeSessionSummary{ElapsedHours: 1, NetISK: 1e6, ISKPerHour: 1e6}); err != nil {
			t.Fatal(err)
		}
	}

	d.SetPrivacyCodec(queryingPrivacyCodec{d: d})
	var list []IncomeSession
	var listErr error
	withinDeadline(t, "ListIncomeSessions", func() {
		list, listErr = d.ListIncomeSessions("alice", 10)
	})
	if listErr != nil {
		t.Fatalf("list sessions: %v", listErr)
	}
	if len(list) != 2 || list[0].Summary == nil || list[0].Summary.NetISK != 1e6 {
		t.Fatalf("sessions not read back: %+v", list)
	}
}

// sealingQueryCodec is the real vault on a cold key cache, for writes: every
// encrypt reads the database, except through the sealer, which reads once
// when it is created.
type sealingQueryCodec struct {
	d *DB
	fakePrivacyCodec
}

func (c sealingQueryCodec) ProtectStringForStorage(userID, purpose, value string) (string, error) {
	var one int
	if err := c.d.sql.QueryRow(`SELECT 1`).Scan(&one); err != nil {
		return "", err
	}
	return c.fakePrivacyCodec.ProtectStringForStorage(userID, purpose, value)
}

func (c sealingQueryCodec) SealerForUser(string) (func(purpose, value string) (string, error), error) {
	var one int
	if err := c.d.sql.QueryRow(`SELECT 1`).Scan(&one); err != nil {
		return nil, err
	}
	return func(purpose, value string) (string, error) {
		return c.fakePrivacyCodec.ProtectStringForStorage("", purpose, value)
	}, nil
}

func TestPlanApplyWithJobNotesDoesNotDeadlockOnEncrypt(t *testing.T) {
	d := openTestDB(t)
	defer d.Close()
	project, err := d.CreateIndustryProjectForUser("deadlock-plan", IndustryProjectCreateInput{Name: "P"})
	if err != nil {
		t.Fatal(err)
	}
	d.SetPrivacyCodec(sealingQueryCodec{d: d})
	var applyErr error
	withinDeadline(t, "ApplyIndustryPlanForUser", func() {
		_, applyErr = d.ApplyIndustryPlanForUser("deadlock-plan", project.ID, IndustryPlanPatch{
			Replace: true,
			Jobs: []IndustryJobPlanInput{{
				Activity: "manufacturing", Runs: 1, DurationSeconds: 60,
				Status: IndustryJobStatusPlanned, Notes: "private note",
			}},
		})
	})
	if applyErr != nil {
		t.Fatalf("apply: %v", applyErr)
	}
	var stored string
	if err := d.sql.QueryRow(`SELECT notes FROM industry_jobs LIMIT 1`).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if stored != "testenc:industry_jobs.notes:private note" {
		t.Fatalf("stored notes = %q, want them sealed", stored)
	}
}
