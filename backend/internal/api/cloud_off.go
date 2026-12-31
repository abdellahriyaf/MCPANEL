package api

import (
	"encoding/json"
	"errors"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"sync"
)

// Services the owner switched off for uploads are listed in cloud-off.json.
// No file means every connected service is on. A file that cannot be read stops
// uploads, so a switched-off service never receives data by mistake.

var cloudOffMu sync.Mutex

var errCloudOff = errors.New("the upload switches could not be read; nothing is uploaded")

func (s *Server) cloudOffFile() string { return filepath.Join(s.Cfg.DataDir, "cloud-off.json") }

func (s *Server) cloudOff() ([]string, error) {
	b, err := os.ReadFile(s.cloudOffFile())
	if errors.Is(err, fs.ErrNotExist) {
		return []string{}, nil
	}
	var off []string
	if err != nil || json.Unmarshal(b, &off) != nil || off == nil {
		return nil, errCloudOff
	}
	return off, nil
}

func (s *Server) setCloudOff(name string, off bool) error {
	cloudOffMu.Lock()
	defer cloudOffMu.Unlock()
	list, err := s.cloudOff()
	if err != nil {
		return err
	}
	list = slices.DeleteFunc(list, func(n string) bool { return n == name })
	if off {
		list = append(list, name)
	}
	slices.Sort(list)
	b, err := json.Marshal(list)
	if err != nil {
		return err
	}
	tmp := s.cloudOffFile() + ".new"
	_ = os.Remove(tmp)
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.cloudOffFile())
}

func (s *Server) cloudSwitch(w http.ResponseWriter, r *http.Request, c ctx) {
	var req struct {
		Provider string `json:"provider"`
		Enabled  *bool  `json:"enabled"`
	}
	if !decode(w, r, &req) {
		return
	}
	if c.Role != "owner" {
		writeErr(w, 403, "only the owner can change cloud uploads")
		return
	}
	if cloudKinds[req.Provider].Type == "" || req.Enabled == nil {
		writeErr(w, 422, "choose a cloud service and on or off")
		return
	}
	if err := s.setCloudOff(req.Provider, !*req.Enabled); err != nil {
		writeErr(w, 500, "could not save the upload switch")
		return
	}
	s.Audit.Log(c.User, "cloud.switch", req.Provider, "ok", strconv.FormatBool(*req.Enabled))
	writeJSON(w, 200, map[string]bool{"ok": true})
}
