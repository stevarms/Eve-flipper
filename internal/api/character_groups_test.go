package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"eve-flipper/internal/auth"
)

func TestCharacterGroupsEndpointAndScopeFilter(t *testing.T) {
	database := openAPITestDB(t)
	userID := "u-groups"
	srv := newAuthedIndustryTestServer(t, database, userID)
	for _, id := range []int64{90000002, 90000003} {
		if err := srv.sessions.SaveForUser(userID, &auth.Session{
			CharacterID:   id,
			CharacterName: "Alt",
			AccessToken:   "a",
			RefreshToken:  "r",
			ExpiresAt:     time.Now().Add(time.Hour),
		}); err != nil {
			t.Fatal(err)
		}
	}

	rec := httptest.NewRecorder()
	srv.handleAuthCharacterGroups(rec, requestWithUserID(http.MethodPut, "/api/auth/character-groups",
		strings.NewReader(`{"groups":[{"id":"g1","name":"Main trio","character_ids":[90000003,90000001]}]}`), userID))
	if rec.Code != http.StatusOK {
		t.Fatalf("put: %d %s", rec.Code, rec.Body.String())
	}

	rec = httptest.NewRecorder()
	srv.handleAuthCharacterGroups(rec, requestWithUserID(http.MethodGet, "/api/auth/character-groups", nil, userID))
	var got characterGroupsPayload
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Groups) != 1 || got.Groups[0].Name != "Main trio" || len(got.Groups[0].CharacterIDs) != 2 {
		t.Fatalf("groups = %+v", got.Groups)
	}

	// "All characters" narrowed to the group.
	req := httptest.NewRequest(http.MethodGet, "/api/x?scope=all&character_ids=90000001,90000003,123", nil)
	sessions, err := srv.authSessionsForScope(parseCharacterIDsFilter(req), userID, 0, true, true)
	if err != nil || len(sessions) != 2 {
		t.Fatalf("group scope: %d sessions, err %v", len(sessions), err)
	}
	for _, s := range sessions {
		if s.CharacterID == 90000002 {
			t.Fatalf("character outside the group returned")
		}
	}
	// No group: everyone.
	if all, _ := srv.authSessionsForScope(nil, userID, 0, true, true); len(all) != 3 {
		t.Fatalf("no group: %d sessions", len(all))
	}
	// A group with nobody logged in is an error, not a silent "everyone".
	if _, err := srv.authSessionsForScope(map[int64]bool{5: true}, userID, 0, true, true); err == nil {
		t.Fatalf("empty group should fail")
	}
}
