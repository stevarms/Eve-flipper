package api

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

// API replies must not be cached by default, but a handler may still opt in,
// and the SPA's static files are left alone.
func TestSecurityHeadersMarkAPIRepliesUncacheable(t *testing.T) {
	h := SecurityHeaders(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/cacheable" {
			w.Header().Set("Cache-Control", "public, max-age=3600")
		}
	}))
	for path, want := range map[string]string{
		"/api/status":    "no-store",
		"/api/cacheable": "public, max-age=3600",
		"/assets/app.js": "",
	} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if got := rec.Header().Get("Cache-Control"); got != want {
			t.Errorf("%s: Cache-Control = %q, want %q", path, got, want)
		}
	}
}
