package api

import (
	"context"
	"encoding/json"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"time"

	"mcpanel/internal/config"
	"mcpanel/internal/restic"
)

var keepMu sync.Mutex

// The limits chosen on the Backups page are kept apart from the config file, so they
// also work for servers defined there.
func (s *Server) keepLimits() map[string]int {
	out := map[string]int{}
	b, err := os.ReadFile(filepath.Join(s.Cfg.DataDir, "backup-keep.json"))
	if err == nil {
		_ = json.Unmarshal(b, &out)
	}
	return out
}

// limit is the exact number of backups chosen for a server, or 0 for the default rules.
func (s *Server) limit(i config.Instance) int {
	if n := s.keepLimits()[i.ID]; n >= 1 {
		return n
	}
	return i.BackupKeep
}

func (s *Server) retain(ctx context.Context, client *restic.Client, i config.Instance) error {
	if n := s.limit(i); n >= 1 {
		return client.KeepLast(ctx, n, serverTags(i)...)
	}
	return client.ApplyRetention(ctx, s.keep(i), s.Cfg.ResticKeepWeekly, s.Cfg.ResticKeepMonthly, serverTags(i)...)
}

// backupKeep saves the limit. Old backups are removed after the next backup, not now.
func (s *Server) backupKeep(w http.ResponseWriter, r *http.Request, c ctx) {
	i := s.inst(w, r)
	if i == nil {
		return
	}
	var req struct {
		Keep int `json:"keep"`
	}
	if !decode(w, r, &req) {
		return
	}
	if req.Keep < 1 || req.Keep > 200 {
		writeErr(w, 422, "choose a number from 1 to 200")
		return
	}
	keepMu.Lock()
	defer keepMu.Unlock()
	m := s.keepLimits()
	m[i.ID] = req.Keep
	b, err := json.Marshal(m)
	p := filepath.Join(s.Cfg.DataDir, "backup-keep.json")
	if err == nil {
		err = os.WriteFile(p+".new", b, 0o600)
	}
	if err == nil {
		err = os.Rename(p+".new", p)
	}
	if err != nil {
		writeErr(w, 500, "could not save the limit")
		return
	}
	s.Audit.Log(c.User, "backup.keep", i.ID, "ok", strconv.Itoa(req.Keep))
	writeJSON(w, 200, map[string]int{"keep": req.Keep})
}

// lazyZip sends the download headers with the first byte, so earlier failures can still
// be reported as an error.
type lazyZip struct {
	w       http.ResponseWriter
	name    string
	started bool
}

func (z *lazyZip) Write(b []byte) (int, error) {
	if !z.started {
		z.started = true
		z.w.Header().Set("Content-Type", "application/zip")
		z.w.Header().Set("Content-Disposition", `attachment; filename="`+z.name+`"`)
	}
	return z.w.Write(b)
}

func (s *Server) backupDownload(w http.ResponseWriter, r *http.Request, c ctx) {
	i := s.inst(w, r)
	if i == nil {
		return
	}
	client, err := s.resticClient()
	if err != nil {
		writeErr(w, 503, "Restic backups are not configured")
		return
	}
	list, err := client.Snapshots(r.Context(), serverTags(*i)...)
	if err != nil {
		writeErr(w, 502, "could not list Restic snapshots")
		return
	}
	// Only a snapshot of this server can be downloaded.
	for _, x := range list {
		name := r.PathValue("name")
		if x.ID != name && x.ShortID != name {
			continue
		}
		if len(x.Paths) != 1 {
			break
		}
		_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(2 * time.Hour))
		out := &lazyZip{w: w, name: i.ID + "-backup-" + x.Time.Format("20060102-150405") + ".zip"}
		if err := client.Dump(r.Context(), x.ID, x.Paths[0], out); err != nil {
			log.Printf("download of backup %s: %v", x.ShortID, err)
			s.Audit.Log(c.User, "backup.download", i.ID, "failed", x.ShortID)
			if out.started {
				// Break the connection so a cut-off file is not mistaken for a whole one.
				panic(http.ErrAbortHandler)
			}
			writeErr(w, 502, "could not read this backup")
			return
		}
		s.Audit.Log(c.User, "backup.download", i.ID, "ok", x.ShortID)
		return
	}
	writeErr(w, 404, "backup not found")
}

func stopped(state string) bool { return state == "inactive" || state == "failed" }
