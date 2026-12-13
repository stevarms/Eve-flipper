package sde

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"eve-flipper/internal/logger"
)

// update.go — keeping the SDE current.
//
// The first launch downloads CCP's "latest" SDE; until this file existed it
// was never fetched again, so an install months old knew nothing about the
// ships and modules released since (they read as "Type #95741" everywhere).
//
// CCP publishes the current build number as a one-line JSONL document, and
// every extracted SDE carries its own build in _sde.jsonl. Comparing the two
// costs one small request, so the check runs daily and the 100 MB download
// only happens when CCP has actually shipped something new.
//
// A refresh never risks the working copy: the new zip is downloaded to its
// own file, extracted and validated in a temp directory, and only then
// swapped in. Any failure leaves the previous SDE exactly where it was.

const (
	sdeLatestURL        = "https://developers.eveonline.com/static-data/tranquility/latest.jsonl"
	sdeBuildZipURLFmt   = "https://developers.eveonline.com/static-data/tranquility/eve-online-static-data-%d-jsonl.zip"
	sdeUpdateStateFile  = "sde_update.json"
	sdeVersionCheckTime = 30 * time.Second
	// SDEUpdateCheckInterval is how often CCP is asked for a new build.
	SDEUpdateCheckInterval = 24 * time.Hour
)

// Version identifies one SDE build.
type Version struct {
	Build       int64  `json:"buildNumber"`
	ReleaseDate string `json:"releaseDate"`
}

// UpdateState is what the updater remembers between runs, persisted beside
// the SDE so a restart does not re-check immediately.
type UpdateState struct {
	LastCheck   time.Time `json:"last_check"`
	LatestBuild int64     `json:"latest_build"`
	LatestDate  string    `json:"latest_release_date"`
	LastError   string    `json:"last_error,omitempty"`
}

// UpdateResult reports one check.
type UpdateResult struct {
	Local   Version
	Latest  Version
	Updated bool
}

// updater holds the endpoints so tests can point them at a local server.
type updater struct {
	latestURL string
	zipURL    func(build int64) string
	client    *http.Client
}

func defaultUpdater() updater {
	return updater{
		latestURL: sdeLatestURL,
		zipURL:    func(build int64) string { return fmt.Sprintf(sdeBuildZipURLFmt, build) },
	}
}

// parseVersionLine reads the {"_key":"sde","buildNumber":...} record.
func parseVersionLine(r io.Reader) (Version, error) {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var rec struct {
			Key string `json:"_key"`
			Version
		}
		if err := json.Unmarshal([]byte(line), &rec); err != nil {
			return Version{}, fmt.Errorf("parse SDE version: %w", err)
		}
		if rec.Key != "" && rec.Key != "sde" {
			continue
		}
		if rec.Build <= 0 {
			return Version{}, errors.New("SDE version has no build number")
		}
		return rec.Version, nil
	}
	if err := sc.Err(); err != nil {
		return Version{}, err
	}
	return Version{}, errors.New("SDE version record not found")
}

// LocalVersion returns the build of the extracted SDE under dataDir.
func LocalVersion(dataDir string) (Version, error) {
	return readExtractVersion(filepath.Join(dataDir, "sde"))
}

func readExtractVersion(extractDir string) (Version, error) {
	path, err := findJSONLPath(extractDir, "_sde")
	if err != nil {
		return Version{}, err
	}
	if path == "" {
		return Version{}, errors.New("_sde.jsonl not found")
	}
	f, err := os.Open(path)
	if err != nil {
		return Version{}, err
	}
	defer f.Close()
	return parseVersionLine(f)
}

func (u updater) latest(ctx context.Context) (Version, error) {
	client := u.client
	if client == nil {
		client = &http.Client{Timeout: sdeVersionCheckTime}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.latestURL, nil)
	if err != nil {
		return Version{}, err
	}
	req.Header.Set("User-Agent", "eve-flipper/1.0 (github.com)")
	resp, err := client.Do(req)
	if err != nil {
		return Version{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return Version{}, fmt.Errorf("SDE version check: HTTP %d", resp.StatusCode)
	}
	return parseVersionLine(io.LimitReader(resp.Body, 64*1024))
}

// LoadUpdateState reads the persisted state; a missing or unreadable file is
// an empty state.
func LoadUpdateState(dataDir string) UpdateState {
	var st UpdateState
	b, err := os.ReadFile(filepath.Join(dataDir, sdeUpdateStateFile))
	if err == nil {
		_ = json.Unmarshal(b, &st)
	}
	return st
}

func saveUpdateState(dataDir string, st UpdateState) {
	b, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return
	}
	tmp := filepath.Join(dataDir, sdeUpdateStateFile+".tmp")
	if err := os.WriteFile(tmp, b, 0644); err != nil {
		return
	}
	_ = os.Rename(tmp, filepath.Join(dataDir, sdeUpdateStateFile))
}

// CheckDue reports whether the daily check should run now.
func CheckDue(st UpdateState, now time.Time) bool {
	return st.LastCheck.IsZero() || now.Sub(st.LastCheck) >= SDEUpdateCheckInterval
}

// needsUpdate is the whole decision: a strictly newer build than the one on
// disk. An unreadable local version counts as stale so a damaged copy heals.
func needsUpdate(local Version, localErr error, latest Version) bool {
	if latest.Build <= 0 {
		return false
	}
	if localErr != nil {
		return true
	}
	return latest.Build > local.Build
}

// CheckAndUpdate asks CCP for the current build and, when it is newer than
// the extracted SDE under dataDir, downloads and installs it. The caller
// loads the new data (Load) when Updated is true.
func CheckAndUpdate(ctx context.Context, dataDir string) (UpdateResult, error) {
	return defaultUpdater().checkAndUpdate(ctx, dataDir, time.Now())
}

func (u updater) checkAndUpdate(ctx context.Context, dataDir string, now time.Time) (UpdateResult, error) {
	st := LoadUpdateState(dataDir)
	local, localErr := LocalVersion(dataDir)
	res := UpdateResult{Local: local}

	latest, err := u.latest(ctx)
	st.LastCheck = now.UTC()
	if err != nil {
		st.LastError = err.Error()
		saveUpdateState(dataDir, st)
		return res, err
	}
	res.Latest = latest
	st.LatestBuild = latest.Build
	st.LatestDate = latest.ReleaseDate
	st.LastError = ""

	if !needsUpdate(local, localErr, latest) {
		saveUpdateState(dataDir, st)
		return res, nil
	}

	logger.Info("SDE", fmt.Sprintf("New SDE build %d (%s); have %d. Downloading...", latest.Build, latest.ReleaseDate, local.Build))
	if err := u.install(dataDir, latest.Build); err != nil {
		st.LastError = err.Error()
		saveUpdateState(dataDir, st)
		return res, err
	}
	saveUpdateState(dataDir, st)
	res.Updated = true
	if v, err := LocalVersion(dataDir); err == nil {
		res.Local = v
	}
	logger.Success("SDE", fmt.Sprintf("Installed SDE build %d", res.Local.Build))
	return res, nil
}

// install downloads one build and swaps it in for the current extract.
func (u updater) install(dataDir string, build int64) error {
	zipPath := filepath.Join(dataDir, "sde.zip")
	newZip := filepath.Join(dataDir, fmt.Sprintf("sde-%d.zip", build))
	extractDir := filepath.Join(dataDir, "sde")

	var err error
	if u.client != nil {
		err = downloadFileOnce(u.client, newZip, u.zipURL(build))
	} else {
		err = downloadFile(newZip, u.zipURL(build))
	}
	if err != nil {
		_ = os.Remove(newZip)
		return fmt.Errorf("download SDE %d: %w", build, err)
	}
	if err := replaceSDEExtract(newZip, extractDir); err != nil {
		_ = os.Remove(newZip)
		return err
	}
	// The zip is only a re-extract source for a damaged directory; keep the
	// one matching the directory and drop the old.
	if err := os.Rename(newZip, zipPath); err != nil {
		logger.Warn("SDE", fmt.Sprintf("Keeping %s: could not replace sde.zip: %v", newZip, err))
	}
	return nil
}

// replaceSDEExtract extracts zipPath next to extractDir, validates it, and
// swaps it in. Until the final rename the old extract is untouched; if that
// rename fails the old one is put back.
func replaceSDEExtract(zipPath, extractDir string) error {
	parent := filepath.Dir(extractDir)
	if err := os.MkdirAll(parent, 0755); err != nil {
		return err
	}
	tempDir, err := os.MkdirTemp(parent, ".sde-update-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tempDir)

	if err := extractZip(zipPath, tempDir); err != nil {
		return fmt.Errorf("extract SDE: %w", err)
	}
	if err := validateSDEExtractDir(tempDir); err != nil {
		return fmt.Errorf("validate new SDE: %w", err)
	}
	if _, err := readExtractVersion(tempDir); err != nil {
		return fmt.Errorf("validate new SDE: %w", err)
	}

	previous := extractDir + ".previous"
	_ = os.RemoveAll(previous)
	hadOld := false
	if _, err := os.Stat(extractDir); err == nil {
		if err := os.Rename(extractDir, previous); err != nil {
			return fmt.Errorf("move old SDE aside: %w", err)
		}
		hadOld = true
	}
	if err := os.Rename(tempDir, extractDir); err != nil {
		if hadOld {
			_ = os.Rename(previous, extractDir)
		}
		return fmt.Errorf("activate new SDE: %w", err)
	}
	if hadOld {
		_ = os.RemoveAll(previous)
	}
	return nil
}
