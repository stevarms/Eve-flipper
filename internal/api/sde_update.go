package api

import (
	"context"
	"fmt"
	"net/http"
	"sync"
	"time"

	"eve-flipper/internal/logger"
	"eve-flipper/internal/sde"
)

// sde_update.go — keep the loaded SDE current while the server runs.
//
// Containers on a NAS can run for months without a restart, so checking only
// at startup would leave them as stale as never checking. A background loop
// asks CCP daily (the decision and the download live in internal/sde); when
// a new build lands it is loaded beside the current one and installed the
// same way startup installs the first, so in-flight requests finish on the
// data they started with.

const (
	sdeUpdateFirstDelay = 2 * time.Minute
	sdeUpdatePoll       = time.Hour
	sdeUpdateTimeout    = 30 * time.Minute
)

// sdeUpdateState values reported in /api/status.
const (
	sdeUpdateIdle     = "idle"
	sdeUpdateChecking = "checking"
	sdeUpdateLoading  = "loading"
)

type sdeUpdater struct {
	dataDir string
	prepare func(*sde.Data)

	run   sync.Mutex // one check at a time
	mu    sync.Mutex
	state string
	err   string
}

// StartSDEUpdater begins the daily SDE check for the extract under dataDir.
// prepare, when set, runs on freshly loaded data before it is installed (the
// entry points use it for the ship packaged-volume cache). Hosted deployments
// run it too: they suffer stale data the same way.
func (s *Server) StartSDEUpdater(dataDir string, prepare func(*sde.Data)) {
	s.mu.Lock()
	if s.sdeUpdater != nil {
		s.mu.Unlock()
		return
	}
	u := &sdeUpdater{dataDir: dataDir, prepare: prepare, state: sdeUpdateIdle}
	s.sdeUpdater = u
	s.mu.Unlock()

	go func() {
		time.Sleep(sdeUpdateFirstDelay)
		for {
			if sde.CheckDue(sde.LoadUpdateState(dataDir), time.Now()) {
				s.runSDEUpdate()
			}
			time.Sleep(sdeUpdatePoll)
		}
	}()
}

func (u *sdeUpdater) set(state, err string) {
	u.mu.Lock()
	u.state = state
	if err != "" || state == sdeUpdateChecking {
		u.err = err
	}
	u.mu.Unlock()
}

func (u *sdeUpdater) snapshot() (string, string) {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.state, u.err
}

// runSDEUpdate checks once and installs a newer build. It returns false
// without doing anything when a check is already running.
func (s *Server) runSDEUpdate() bool {
	s.mu.RLock()
	u := s.sdeUpdater
	s.mu.RUnlock()
	if u == nil || !u.run.TryLock() {
		return false
	}
	defer u.run.Unlock()

	u.set(sdeUpdateChecking, "")
	ctx, cancel := context.WithTimeout(context.Background(), sdeUpdateTimeout)
	defer cancel()
	res, err := sde.CheckAndUpdate(ctx, u.dataDir)
	if err != nil {
		logger.Warn("SDE", fmt.Sprintf("Update check failed: %v", err))
		u.set(sdeUpdateIdle, err.Error())
		return true
	}
	if !res.Updated {
		u.set(sdeUpdateIdle, "")
		return true
	}

	u.set(sdeUpdateLoading, "")
	data, err := sde.Load(u.dataDir)
	if err != nil {
		// The new extract is on disk but would not load: keep serving the
		// old data, and the next start will surface the same error.
		logger.Error("SDE", fmt.Sprintf("Loading updated SDE failed: %v", err))
		u.set(sdeUpdateIdle, "load new SDE: "+err.Error())
		return true
	}
	if u.prepare != nil {
		u.prepare(data)
	}
	s.installSDE(data)
	logger.Success("SDE", fmt.Sprintf("Now serving SDE build %d (%d types)", data.Version.Build, len(data.Types)))
	u.set(sdeUpdateIdle, "")
	return true
}

// sdeStatusFields adds the SDE version and update state to /api/status.
func (s *Server) sdeStatusFields(result map[string]interface{}) {
	s.mu.RLock()
	data := s.sdeData.Load()
	u := s.sdeUpdater
	s.mu.RUnlock()
	if data != nil && data.Version.Build > 0 {
		result["sde_build"] = data.Version.Build
		result["sde_release_date"] = data.Version.ReleaseDate
	}
	if u == nil {
		return
	}
	state, errText := u.snapshot()
	result["sde_update_state"] = state
	if errText != "" {
		result["sde_update_error"] = errText
	}
	st := sde.LoadUpdateState(u.dataDir)
	if !st.LastCheck.IsZero() {
		result["sde_last_check"] = st.LastCheck.Unix()
	}
	if st.LatestBuild > 0 {
		result["sde_latest_build"] = st.LatestBuild
	}
}

// handleSDEUpdate starts a check now (POST /api/sde/update). It answers at
// once; progress shows up in /api/status.
func (s *Server) handleSDEUpdate(w http.ResponseWriter, r *http.Request) {
	if s.isHostedDeployment() {
		writeError(w, http.StatusNotFound, "not available")
		return
	}
	s.mu.RLock()
	u := s.sdeUpdater
	s.mu.RUnlock()
	if u == nil {
		writeError(w, http.StatusServiceUnavailable, "SDE updater not running")
		return
	}
	if state, _ := u.snapshot(); state != sdeUpdateIdle {
		writeJSONStatus(w, http.StatusAccepted, map[string]any{"started": false, "state": state})
		return
	}
	go s.runSDEUpdate()
	writeJSONStatus(w, http.StatusAccepted, map[string]any{"started": true, "state": sdeUpdateChecking})
}
