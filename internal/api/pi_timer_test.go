package api

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestPIAlphaTimerResetUndoAndClear(t *testing.T) {
	database := openAPITestDB(t)
	userID := "u-pi-timer"
	srv := newAuthedIndustryTestServer(t, database, userID)

	call := func(h http.HandlerFunc, method, body string, want int) piAlphaTimerResponse {
		t.Helper()
		var rd io.Reader
		if body != "" {
			rd = strings.NewReader(body)
		}
		rec := httptest.NewRecorder()
		h(rec, requestWithUserID(method, "/api/auth/pi/alpha-timer", rd, userID))
		if rec.Code != want {
			t.Fatalf("%s %s: %d %s", method, body, rec.Code, rec.Body.String())
		}
		var resp piAlphaTimerResponse
		if want == http.StatusOK {
			if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
				t.Fatal(err)
			}
		}
		return resp
	}

	if got := call(srv.handleAuthPIAlphaTimer, http.MethodGet, "", 200); got.ResetAt != "" || got.CycleDays != 7 {
		t.Fatalf("fresh timer = %+v", got)
	}
	if srv.advisorPIAlphaTimer(userID, time.Now()) != nil {
		t.Fatal("the advisor should not hear about a timer that was never started")
	}

	got := call(srv.handleAuthPIAlphaTimerSet, http.MethodPut, `{}`, 200)
	at, err := time.Parse(time.RFC3339, got.ResetAt)
	if err != nil || time.Since(at) > time.Minute {
		t.Fatalf("reset = %+v (%v)", got, err)
	}

	// Undo puts an earlier time back.
	old := time.Now().UTC().Add(-8 * 24 * time.Hour).Format(time.RFC3339)
	if got := call(srv.handleAuthPIAlphaTimerSet, http.MethodPut, `{"reset_at":"`+old+`"}`, 200); got.ResetAt != old {
		t.Fatalf("undo = %+v, want %s", got, old)
	}
	if timer := srv.advisorPIAlphaTimer(userID, time.Now()); timer["restart_overdue"] != true {
		t.Fatalf("8 days should be overdue: %v", timer)
	}
	if timer := srv.advisorPIAlphaTimer(userID, time.Now().Add(-25*time.Hour)); timer["restart_overdue"] != false {
		t.Fatalf("under 7 days should not be overdue: %v", timer)
	}

	future := time.Now().UTC().Add(time.Hour).Format(time.RFC3339)
	call(srv.handleAuthPIAlphaTimerSet, http.MethodPut, `{"reset_at":"`+future+`"}`, 400)

	if got := call(srv.handleAuthPIAlphaTimerClear, http.MethodDelete, "", 200); got.ResetAt != "" {
		t.Fatalf("clear = %+v", got)
	}
}
