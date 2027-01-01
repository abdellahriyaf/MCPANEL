package api

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// Per-service upload history for GET /api/cloud. Only these safe values are
// stored: no tokens, no account names and no raw rclone errors.
const (
	cloudResultOK      = "ok"
	cloudResultFailed  = "failed"
	cloudResultSkipped = "skipped"
)

type cloudServiceStatus struct {
	LastSuccess string `json:"lastSuccess"`
	LastTry     string `json:"lastTry"`
	Result      string `json:"result"`
}

var cloudStatusMu sync.Mutex

func (s *Server) cloudStatusFile() string {
	return filepath.Join(s.Cfg.DataDir, "cloud-status.json")
}

// readCloudStatus reads the history file. A missing file means no upload has been
// recorded yet. Any other read or parse problem is an error, so the history is
// never silently replaced with an empty one.
func (s *Server) readCloudStatus() (map[string]cloudServiceStatus, error) {
	b, err := os.ReadFile(s.cloudStatusFile())
	if errors.Is(err, os.ErrNotExist) {
		return map[string]cloudServiceStatus{}, nil
	}
	if err != nil {
		return nil, err
	}
	var raw map[string]cloudServiceStatus
	if len(strings.TrimSpace(string(b))) == 0 || json.Unmarshal(b, &raw) != nil || raw == nil {
		return nil, errors.New("the cloud upload history file is damaged")
	}
	out := map[string]cloudServiceStatus{}
	for name, st := range raw {
		if cloudKinds[name].Type == "" {
			continue
		}
		if st.Result != cloudResultOK && st.Result != cloudResultFailed && st.Result != cloudResultSkipped {
			st.Result = ""
		}
		out[name] = st
	}
	return out, nil
}

// cloudStatusFor returns one entry for every connected service, so the screen
// always has a line for it (empty fields mean never tried or never succeeded).
func (s *Server) cloudStatusFor(names []string) (map[string]cloudServiceStatus, error) {
	cloudStatusMu.Lock()
	defer cloudStatusMu.Unlock()
	all, err := s.readCloudStatus()
	if err != nil {
		return nil, err
	}
	out := make(map[string]cloudServiceStatus, len(names))
	for _, name := range names {
		out[name] = all[name]
	}
	return out, nil
}

// recordCloudStatus saves the outcome of one service's upload try. A failed or
// skipped try never changes LastSuccess.
func (s *Server) recordCloudStatus(name, result string, at time.Time) error {
	if cloudKinds[name].Type == "" {
		return errors.New("unknown cloud service")
	}
	if result != cloudResultOK && result != cloudResultFailed && result != cloudResultSkipped {
		return errors.New("unknown cloud upload result")
	}
	stamp := at.UTC().Format(time.RFC3339)
	cloudStatusMu.Lock()
	defer cloudStatusMu.Unlock()
	all, err := s.readCloudStatus()
	if err != nil {
		return err
	}
	st := all[name]
	st.LastTry = stamp
	st.Result = result
	if result == cloudResultOK {
		st.LastSuccess = stamp
	}
	all[name] = st
	b, err := json.MarshalIndent(all, "", "  ")
	if err != nil {
		return err
	}
	return writePrivateFile(s.cloudStatusFile(), b)
}
