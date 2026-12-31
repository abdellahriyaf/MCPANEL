package api

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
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

// Safety snapshots are taken before a restore or a mod install. The backup limits
// never count or remove them; they are cleared once they are this old.
const safetyKeep = 30 * 24 * time.Hour

func isSafety(x restic.Snapshot) bool {
	return slices.Contains(x.Tags, "pre-restore") || slices.Contains(x.Tags, "pre-mod-install")
}

// expired returns the snapshots to remove. With limit >= 1 the newest limit normal
// backups stay. Otherwise the newest backup of each of the last daily days, weekly
// weeks and monthly months stays, as restic counts them. Snapshots are grouped by
// host and folder, also as restic does.
func expired(list []restic.Snapshot, limit, daily, weekly, monthly int, now time.Time) []string {
	list = slices.Clone(list)
	slices.SortStableFunc(list, func(a, b restic.Snapshot) int { return b.Time.Compare(a.Time) })
	groups := map[string][]restic.Snapshot{}
	var out []string
	for _, x := range list {
		if isSafety(x) {
			if now.Sub(x.Time) > safetyKeep {
				out = append(out, x.ID)
			}
			continue
		}
		k := x.Hostname + "\x00" + strings.Join(x.Paths, "\x00")
		groups[k] = append(groups[k], x)
	}
	periods := []func(time.Time) int{
		func(t time.Time) int { return t.Year()*1000 + t.YearDay() },
		func(t time.Time) int { y, w := t.ISOWeek(); return y*100 + w },
		func(t time.Time) int { return t.Year()*100 + int(t.Month()) },
	}
	for _, g := range groups {
		left := []int{daily, weekly, monthly}
		last := []int{-1, -1, -1}
		for n, x := range g {
			keep := n < limit
			if limit < 1 {
				for p, period := range periods {
					if v := period(x.Time); left[p] > 0 && (v != last[p] || n == len(g)-1) {
						keep, last[p] = true, v
						left[p]--
					}
				}
			}
			if !keep {
				out = append(out, x.ID)
			}
		}
	}
	return out
}

func (s *Server) retain(ctx context.Context, client *restic.Client, i config.Instance) error {
	limit, daily, weekly, monthly := s.limit(i), s.keep(i), s.Cfg.ResticKeepWeekly, s.Cfg.ResticKeepMonthly
	if limit < 1 && (daily < 0 || weekly < 0 || monthly < 0 || daily+weekly+monthly == 0) {
		return errors.New("retention must keep at least one snapshot")
	}
	list, err := client.Snapshots(ctx, serverTags(i)...)
	if err != nil {
		return err
	}
	return client.ForgetMany(ctx, expired(list, limit, daily, weekly, monthly, time.Now()))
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
