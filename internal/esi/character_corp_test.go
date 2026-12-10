package esi

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// The public character record can lag a corp move by days; affiliation is
// the source of truth for which corp a character is in now.
func TestGetCharacterCorporationIDPrefersAffiliation(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodPost && strings.HasPrefix(r.URL.Path, "/characters/affiliation/"):
			body, _ := io.ReadAll(r.Body)
			if strings.TrimSpace(string(body)) != "[2113056027]" {
				t.Errorf("affiliation body = %s", body)
			}
			_, _ = io.WriteString(w, `[{"character_id":2113056027,"corporation_id":98850211}]`)
		case strings.HasPrefix(r.URL.Path, "/characters/2113056027/"):
			_, _ = io.WriteString(w, `{"corporation_id":98525232}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	got, err := NewClient(nil).getCharacterCorporationIDFrom(srv.URL, 2113056027)
	if err != nil {
		t.Fatal(err)
	}
	if got != 98850211 {
		t.Fatalf("corporation = %d, want current corp 98850211 (not the stale 98525232)", got)
	}
}

func TestGetCharacterCorporationIDFallsBackToCharacterRecord(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = io.WriteString(w, `{"error":"bad request"}`)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"corporation_id":98525232}`)
	}))
	defer srv.Close()

	got, err := NewClient(nil).getCharacterCorporationIDFrom(srv.URL, 2113056027)
	if err != nil {
		t.Fatal(err)
	}
	if got != 98525232 {
		t.Fatalf("corporation = %d, want fallback 98525232", got)
	}
}
