package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"eve-flipper/internal/engine"
	"eve-flipper/internal/esi"
)

func TestFetchNewsFeed(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`[
			{"id":"a","title":"Patch Notes - Version 24.02","link":"https://x/news/view/patch-notes-version-24-02","description":"<p>hi</p>","tags":["patch-notes"],"publishingDate":"2026-12-17T11:00:00"},
			{"id":"b","title":"Bad link","link":"javascript:alert(1)","description":"<p>hi</p>","publishingDate":"2026-12-16T11:00:00"},
			{"id":"c","title":"No date","link":"https://x/c","description":"<p>hi</p>"}]`))
	}))
	defer srv.Close()
	items, err := fetchNewsFeed(context.Background(), srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	posts := newsPosts(items, "news")
	if len(posts) != 2 || posts[0].Kind != "patch-notes" || posts[0].Published.Day() != 17 {
		t.Fatalf("got %+v", posts)
	}
	if posts[1].Link != "" {
		t.Errorf("kept an unsafe link: %q", posts[1].Link)
	}
}

func TestHistoryBefore(t *testing.T) {
	day := time.Date(2026, 12, 17, 11, 0, 0, 0, time.UTC)
	got := historyBefore([]esi.HistoryEntry{{Date: "2026-12-16"}, {Date: "2026-12-17"}, {Date: "2026-12-18"}}, day)
	if len(got) != 1 || got[0].Date != "2026-12-16" {
		t.Errorf("got %+v", got)
	}
}

func TestNewsGuessCoversEveryEffect(t *testing.T) {
	for _, e := range []string{engine.NewsStronger, engine.NewsWeaker, engine.NewsSupply, engine.NewsNew, engine.NewsChanged} {
		if newsGuess(e, true) == "" {
			t.Errorf("no guess for %s", e)
		}
	}
}
