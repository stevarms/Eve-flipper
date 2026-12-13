package sde

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func sdeZip(t *testing.T, build int64, complete bool) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	files := append([]string{}, requiredSDEJSONLFiles...)
	if !complete {
		files = files[1:]
	}
	for _, name := range files {
		w, _ := zw.Create(name + ".jsonl")
		_, _ = w.Write([]byte("{}\n"))
	}
	w, _ := zw.Create("_sde.jsonl")
	fmt.Fprintf(w, `{"_key": "sde", "buildNumber": %d, "releaseDate": "2026-12-11T11:07:25Z"}`+"\n", build)
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func writeExtract(t *testing.T, dataDir string, build int64) {
	t.Helper()
	dir := filepath.Join(dataDir, "sde")
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	for _, name := range requiredSDEJSONLFiles {
		_ = os.WriteFile(filepath.Join(dir, name+".jsonl"), []byte("{}\n"), 0644)
	}
	_ = os.WriteFile(filepath.Join(dir, "_sde.jsonl"),
		[]byte(fmt.Sprintf(`{"_key": "sde", "buildNumber": %d, "releaseDate": "2026-07-23T11:06:22Z"}`+"\n", build)), 0644)
	_ = os.WriteFile(filepath.Join(dir, "marker.txt"), []byte("old"), 0644)
}

type fakeCCP struct {
	latest    int64
	zip       []byte
	zipStatus int
	zipHits   atomic.Int32
}

func (f *fakeCCP) server(t *testing.T) (*httptest.Server, updater) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/latest.jsonl":
			fmt.Fprintf(w, `{"_key": "sde", "buildNumber": %d, "releaseDate": "2026-12-11T11:07:25Z"}`+"\n", f.latest)
		case strings.HasPrefix(r.URL.Path, "/zip/"):
			f.zipHits.Add(1)
			if f.zipStatus != 0 {
				w.WriteHeader(f.zipStatus)
				return
			}
			_, _ = w.Write(f.zip)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv, updater{
		latestURL: srv.URL + "/latest.jsonl",
		zipURL:    func(b int64) string { return fmt.Sprintf("%s/zip/%d.zip", srv.URL, b) },
		client:    srv.Client(),
	}
}

func TestSDEUpdateSkipsWhenCurrent(t *testing.T) {
	dataDir := t.TempDir()
	writeExtract(t, dataDir, 100)
	ccp := &fakeCCP{latest: 100}
	_, u := ccp.server(t)

	res, err := u.checkAndUpdate(context.Background(), dataDir, time.Now())
	if err != nil || res.Updated {
		t.Fatalf("res=%+v err=%v", res, err)
	}
	if ccp.zipHits.Load() != 0 {
		t.Fatal("downloaded a zip although the build is current")
	}
	if st := LoadUpdateState(dataDir); st.LatestBuild != 100 || st.LastCheck.IsZero() {
		t.Fatalf("state not recorded: %+v", st)
	}
}

func TestSDEUpdateInstallsNewerBuild(t *testing.T) {
	dataDir := t.TempDir()
	writeExtract(t, dataDir, 100)
	ccp := &fakeCCP{latest: 200, zip: sdeZip(t, 200, true)}
	_, u := ccp.server(t)

	res, err := u.checkAndUpdate(context.Background(), dataDir, time.Now())
	if err != nil || !res.Updated || res.Local.Build != 200 {
		t.Fatalf("res=%+v err=%v", res, err)
	}
	if v, _ := LocalVersion(dataDir); v.Build != 200 {
		t.Fatalf("local build = %d", v.Build)
	}
	if _, err := os.Stat(filepath.Join(dataDir, "sde", "marker.txt")); !os.IsNotExist(err) {
		t.Fatal("old extract content survived the swap")
	}
	if _, err := os.Stat(filepath.Join(dataDir, "sde.zip")); err != nil {
		t.Fatalf("sde.zip not replaced: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dataDir, "sde.previous")); !os.IsNotExist(err) {
		t.Fatal("previous extract left behind")
	}
}

func TestSDEUpdateKeepsOldCopyOnFailure(t *testing.T) {
	cases := map[string]*fakeCCP{
		"download fails": {latest: 200, zipStatus: http.StatusInternalServerError},
		"incomplete zip": {latest: 200, zip: sdeZip(t, 200, false)},
		"not a zip":      {latest: 200, zip: []byte("<html>oops</html>")},
	}
	for name, ccp := range cases {
		t.Run(name, func(t *testing.T) {
			dataDir := t.TempDir()
			writeExtract(t, dataDir, 100)
			_, u := ccp.server(t)

			res, err := u.checkAndUpdate(context.Background(), dataDir, time.Now())
			if err == nil || res.Updated {
				t.Fatalf("expected failure, got res=%+v", res)
			}
			if v, _ := LocalVersion(dataDir); v.Build != 100 {
				t.Fatalf("old build replaced: %d", v.Build)
			}
			if b, _ := os.ReadFile(filepath.Join(dataDir, "sde", "marker.txt")); string(b) != "old" {
				t.Fatal("old extract was disturbed")
			}
			if st := LoadUpdateState(dataDir); st.LastError == "" {
				t.Fatal("failure not recorded")
			}
			matches, _ := filepath.Glob(filepath.Join(dataDir, "sde-*.zip*"))
			if len(matches) != 0 {
				t.Fatalf("partial download left behind: %v", matches)
			}
		})
	}
}

func TestSDEUpdateDecision(t *testing.T) {
	if needsUpdate(Version{Build: 5}, nil, Version{Build: 5}) {
		t.Error("same build should not update")
	}
	if needsUpdate(Version{Build: 6}, nil, Version{Build: 5}) {
		t.Error("older remote build should not update")
	}
	if !needsUpdate(Version{Build: 5}, nil, Version{Build: 6}) {
		t.Error("newer build should update")
	}
	if !needsUpdate(Version{}, errors.New("no _sde.jsonl"), Version{Build: 6}) {
		t.Error("unknown local version should update")
	}
	if needsUpdate(Version{Build: 5}, nil, Version{}) {
		t.Error("an empty remote answer must never trigger a download")
	}

	now := time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)
	if !CheckDue(UpdateState{}, now) {
		t.Error("never checked should be due")
	}
	if CheckDue(UpdateState{LastCheck: now.Add(-23 * time.Hour)}, now) {
		t.Error("checked 23h ago should not be due")
	}
	if !CheckDue(UpdateState{LastCheck: now.Add(-25 * time.Hour)}, now) {
		t.Error("checked 25h ago should be due")
	}
}

func TestParseVersionLine(t *testing.T) {
	v, err := parseVersionLine(strings.NewReader(`{"_key": "sde", "buildNumber": 3820848, "releaseDate": "2026-12-11T11:07:25Z"}`))
	if err != nil || v.Build != 3820848 || v.ReleaseDate != "2026-12-11T11:07:25Z" {
		t.Fatalf("v=%+v err=%v", v, err)
	}
	if _, err := parseVersionLine(strings.NewReader("<!DOCTYPE html>")); err == nil {
		t.Fatal("HTML must not parse as a version")
	}
}
