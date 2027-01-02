package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"mcpanel/internal/auth"
	"mcpanel/internal/config"
	"mcpanel/internal/mc"
	"mcpanel/internal/profiles"
)

// Job is one scheduled action, in the server's local time.
type Job struct {
	ID      string `json:"id"`
	Time    string `json:"time"`    // HH:MM
	Days    []int  `json:"days"`    // 0 = Sunday ... 6 = Saturday
	Action  string `json:"action"`  // restart, backup, command
	Command string `json:"command"` // only for the command action
	Enabled bool   `json:"enabled"`
	Last    string `json:"last"` // "YYYY-MM-DD HH:MM" of the last run
	// State tracks an unfinished run: pending, running, or stopped (a backup stopped the server).
	State string `json:"state,omitempty"`
}

const maxJobs = 20

var (
	warnDelay = time.Minute
	schedMu   sync.Mutex
	hhmm      = regexp.MustCompile(`^([01]\d|2[0-3]):[0-5]\d$`)
	tickRe    = regexp.MustCompile(`Average time per tick: ([0-9.]+) ?ms`)
)

// loadJobs reads jobs.json. Before it exists, the single daily job of older versions is
// read from schedules.json, which is left untouched so an older panel still works.
func (s *Server) loadJobs() (map[string][]Job, error) {
	m := map[string][]Job{}
	b, err := os.ReadFile(filepath.Join(s.Cfg.DataDir, "jobs.json"))
	if err == nil {
		return m, json.Unmarshal(b, &m)
	}
	if !errors.Is(err, os.ErrNotExist) {
		return m, err
	}
	b, err = os.ReadFile(filepath.Join(s.Cfg.DataDir, "schedules.json"))
	if errors.Is(err, os.ErrNotExist) {
		return m, nil
	}
	if err != nil {
		return m, err
	}
	old := map[string]struct{ Time, Action, Last string }{}
	if err := json.Unmarshal(b, &old); err != nil {
		return m, err
	}
	for id, v := range old {
		if v.Action != "restart" && v.Action != "backup" {
			continue
		}
		j := Job{ID: "daily", Time: v.Time, Days: []int{0, 1, 2, 3, 4, 5, 6}, Action: v.Action, Enabled: true}
		if v.Last != "" {
			j.Last = v.Last + " " + v.Time
		}
		m[id] = []Job{j}
	}
	return m, nil
}

// saveJobs replaces jobs.json in one step. The caller holds schedMu.
func (s *Server) saveJobs(m map[string][]Job) error {
	b, err := json.Marshal(m)
	if err != nil {
		return err
	}
	p := filepath.Join(s.Cfg.DataDir, "jobs.json")
	if err := os.WriteFile(p+".tmp", b, 0o600); err != nil {
		return err
	}
	return os.Rename(p+".tmp", p)
}

func (s *Server) schedule(w http.ResponseWriter, r *http.Request, c ctx) {
	i := s.inst(w, r)
	if i == nil {
		return
	}
	if r.Method == http.MethodPut && !s.putJobs(w, r, c, *i) {
		return
	}
	schedMu.Lock()
	m, err := s.loadJobs()
	schedMu.Unlock()
	if err != nil {
		writeErr(w, 500, "the saved schedules cannot be read")
		return
	}
	jobs := m[i.ID]
	if jobs == nil {
		jobs = []Job{}
	}
	writeJSON(w, 200, map[string]any{"jobs": jobs, "now": time.Now().Format("Mon 15:04 MST")})
}

// putJobs checks and saves the whole job list of one server.
func (s *Server) putJobs(w http.ResponseWriter, r *http.Request, c ctx, i config.Instance) bool {
	var req struct {
		Jobs    []Job `json:"jobs"`
		Confirm bool  `json:"confirm"`
	}
	if !decode(w, r, &req) {
		return false
	}
	if req.Jobs == nil || len(req.Jobs) > maxJobs {
		writeErr(w, 400, "send a list of at most 20 jobs")
		return false
	}
	schedMu.Lock()
	defer schedMu.Unlock()
	m, err := s.loadJobs()
	if err != nil {
		writeErr(w, 500, "the saved schedules cannot be read")
		return false
	}
	old := map[string]Job{}
	for _, j := range m[i.ID] {
		old[j.ID] = j
	}
	seen := map[string]bool{}
	risky := false
	for n := range req.Jobs {
		j := &req.Jobs[n]
		bad := func(msg string) bool {
			writeErr(w, 400, fmt.Sprintf("job %d: %s", n+1, msg))
			return false
		}
		if !hhmm.MatchString(j.Time) {
			return bad("choose a time")
		}
		slices.Sort(j.Days)
		j.Days = slices.Compact(j.Days)
		if len(j.Days) == 0 || j.Days[0] < 0 || j.Days[len(j.Days)-1] > 6 {
			return bad("choose at least one day")
		}
		// The ID is settled first: a second job reusing an ID is a new job.
		if j.ID == "" || len(j.ID) > 64 || seen[j.ID] {
			j.ID = auth.RandomToken(9)
		}
		seen[j.ID] = true
		switch j.Action {
		case "restart", "backup":
			j.Command = ""
		case "command":
			j.Command = strings.TrimPrefix(strings.TrimSpace(j.Command), "/")
			if j.Command == "" || len(j.Command) > 300 || strings.IndexFunc(j.Command, unicode.IsControl) >= 0 {
				return bad("type one command line")
			}
			d, err := s.detection(i)
			if err != nil {
				writeErr(w, 500, "could not safely detect server profile")
				return false
			}
			// Same rule as the console: anything outside the safe list is confirmed by the owner.
			if ok, high := profiles.CheckCommand(d.Profile, j.Command); !ok || high {
				if !ok && c.Role != "owner" {
					return bad("that command is not allowed")
				}
				prev, existed := old[j.ID]
				changed := !existed || prev.Command != j.Command
				// Running it more often, at another time or again after a pause also needs a yes.
				rescheduled := j.Enabled && (!prev.Enabled || prev.Time != j.Time || !slices.Equal(prev.Days, j.Days))
				risky = risky || changed || rescheduled
			}
		default:
			return bad("choose an action")
		}
		// The run marker belongs to the server, not the browser.
		j.Last, j.State = "", ""
		if o := old[j.ID]; o.Time == j.Time {
			j.Last, j.State = o.Last, o.State
		}
	}
	if risky && !req.Confirm {
		confirmNeeded(w, "console.high_risk")
		return false
	}
	m[i.ID] = req.Jobs
	if err := s.saveJobs(m); err != nil {
		writeErr(w, 500, "could not save the schedule")
		return false
	}
	s.Audit.Log(c.User, "schedule.set", i.ID, "ok", fmt.Sprintf("%d jobs", len(req.Jobs)))
	for _, j := range req.Jobs {
		if j.Command != "" && old[j.ID].Command != j.Command {
			s.Audit.Log(c.User, "schedule.command.set", i.ID, "ok", j.Command)
		}
	}
	return true
}

type dueJob struct {
	inst config.Instance
	job  Job
}

// due returns the jobs to start now and marks them, so each runs once per minute slot.
func (s *Server) due(now time.Time) []dueJob {
	instances := s.instances()
	schedMu.Lock()
	defer schedMu.Unlock()
	m, err := s.loadJobs()
	if err != nil {
		log.Printf("schedules: %v", err)
		return nil
	}
	mark := now.Format("2006-01-02 15:04")
	var out []dueJob
	for _, i := range instances {
		for n := range m[i.ID] {
			j := &m[i.ID][n]
			if !j.Enabled || j.Time != now.Format("15:04") || j.Last == mark || !slices.Contains(j.Days, int(now.Weekday())) {
				continue
			}
			j.Last, j.State = mark, "pending"
			out = append(out, dueJob{i, *j})
		}
	}
	if len(out) > 0 {
		if err := s.saveJobs(m); err != nil {
			log.Printf("schedules: %v", err)
			return nil
		}
	}
	return out
}

// RunSchedules checks twice a minute for due jobs until ctx ends.
func (s *Server) RunSchedules(c context.Context) {
	s.enqueue(c, s.recoverJobs(c, time.Now()))
	t := time.NewTicker(30 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-c.Done():
			return
		case now := <-t.C:
			s.enqueue(c, s.due(now))
		}
	}
}

func (s *Server) send(i config.Instance, line string) error {
	if s.Send != nil {
		return s.Send(i, line)
	}
	return mc.SendFIFO(i.CommandFifo, line)
}

func (s *Server) runCommand(c context.Context, i config.Instance, line string) {
	res, detail := "ok", line
	if st, err := s.Ctl.Status(c, i.Unit); err != nil || st.State != "active" {
		res, detail = "skipped", "server not running: "+line
	} else if err := s.send(i, line); err != nil {
		res, detail = "failed", "could not send: "+line
	}
	s.Audit.Log("scheduler", "schedule.command", i.ID, res, detail)
}

// How old an unfinished job may be and still be picked up after the panel restarts.
const (
	retryWithin   = 10 * time.Minute
	restartWithin = 6 * time.Hour
)

// enqueue runs each server's jobs one after another: commands, then backups, then restarts.
func (s *Server) enqueue(c context.Context, jobs []dueJob) {
	rank := map[string]int{"command": 0, "backup": 1, "restart": 2}
	slices.SortStableFunc(jobs, func(a, b dueJob) int { return rank[a.job.Action] - rank[b.job.Action] })
	s.qMu.Lock()
	defer s.qMu.Unlock()
	if s.queue == nil {
		s.queue = map[string][]dueJob{}
	}
	for _, d := range jobs {
		_, busy := s.queue[d.inst.ID]
		s.queue[d.inst.ID] = append(s.queue[d.inst.ID], d)
		if !busy {
			go s.drain(c, d.inst.ID)
		}
	}
}

func (s *Server) drain(c context.Context, id string) {
	done := map[string]bool{} // "action slot" already covered
	for {
		s.qMu.Lock()
		if len(s.queue[id]) == 0 || c.Err() != nil {
			delete(s.queue, id)
			s.qMu.Unlock()
			return
		}
		d := s.queue[id][0]
		s.queue[id] = s.queue[id][1:]
		s.qMu.Unlock()
		key := d.job.Action + " " + d.job.Last
		if done[key] {
			s.Audit.Log("scheduler", "schedule."+d.job.Action, id, "skipped", "already done at this time")
			s.mark(id, d.job, "")
			continue
		}
		restarted := s.runJob(c, d.inst, d.job)
		if d.job.Action != "command" {
			done[key] = true
		}
		if restarted {
			done["restart "+d.job.Last] = true
		}
	}
}

// mark saves how far a run got. It reports false if the job was removed or retimed.
func (s *Server) mark(server string, job Job, state string) bool {
	schedMu.Lock()
	defer schedMu.Unlock()
	m, err := s.loadJobs()
	if err != nil {
		log.Printf("schedules: %v", err)
		return false
	}
	for n := range m[server] {
		if j := &m[server][n]; j.ID == job.ID && j.Last == job.Last {
			j.State = state
			if err := s.saveJobs(m); err != nil {
				log.Printf("schedules: %v", err)
				return false
			}
			return true
		}
	}
	return false
}

// recoverJobs deals with runs that a crash or panel restart cut short. A job that had not
// started is run if it is recent. One that had started is not repeated, but a server that
// a backup stopped is started again.
func (s *Server) recoverJobs(c context.Context, now time.Time) []dueJob {
	instances := s.instances()
	schedMu.Lock()
	m, err := s.loadJobs()
	schedMu.Unlock()
	if err != nil {
		log.Printf("schedules: %v", err)
		return nil
	}
	var again []dueJob
	for _, i := range instances {
		for _, j := range m[i.ID] {
			if j.State == "" {
				continue
			}
			at, err := time.ParseInLocation("2006-01-02 15:04", j.Last, now.Location())
			age := now.Sub(at)
			if j.State == "pending" && err == nil && j.Enabled && age <= retryWithin {
				again = append(again, dueJob{i, j})
				continue
			}
			result, detail := "failed", "interrupted by a panel restart; not run again"
			if j.State == "pending" {
				result, detail = "skipped", "missed while the panel was off"
			}
			if j.State == "stopped" && err == nil && age <= restartWithin {
				unlock, lerr := s.lockServer(i.ID)
				if lerr != nil {
					unlock, detail = func() {}, "backup interrupted; the server could not be locked, so it was not started"
				} else if st, err := s.Ctl.Status(c, i.Unit); err == nil && st.State != "active" {
					detail = "backup interrupted; server started again"
					if err := s.Ctl.Do(c, i.Unit, "start"); err != nil {
						detail = "backup interrupted and the server did not start again"
					}
				}
				unlock()
			}
			s.Audit.Log("scheduler", "schedule."+j.Action, i.ID, result, detail)
			s.mark(i.ID, j, "")
		}
	}
	return again
}

// warn tells players about a restart or backup one minute ahead. If that cannot be done,
// the job goes ahead only when the server surely has nobody on it.
func (s *Server) warn(c context.Context, i config.Instance, action string) bool {
	if err := s.send(i, "say Scheduled "+action+" in 1 minute."); err != nil {
		log.Printf("schedule warning for %s: %v", i.ID, err)
		if n, known, _ := onlineSummary(s.playersCtx(c, i)); known && n == 0 {
			return true
		}
		s.Audit.Log("scheduler", "schedule."+action, i.ID, "skipped", "players could not be warned and may be online")
		return false
	}
	select {
	case <-c.Done():
		return false
	case <-time.After(warnDelay):
		return true
	}
}

// runJob carries out one due job. It reports whether the server was restarted.
func (s *Server) runJob(c context.Context, i config.Instance, job Job) (restarted bool) {
	// An interrupted wait leaves the job pending, to be picked up after a restart.
	parent := c // c gets its own cancel below, which must not count as an interruption
	finish := func() {
		if parent.Err() == nil {
			s.mark(i.ID, job, "")
		}
	}
	if job.Action == "command" {
		unlock, err := s.lockServer(i.ID)
		if err != nil {
			s.Audit.Log("scheduler", "schedule.command", i.ID, "failed", "the server could not be locked")
			finish()
			return
		}
		defer unlock()
		if s.mark(i.ID, job, "running") {
			s.runCommand(c, i, job.Command)
			finish()
		}
		return
	}
	action := job.Action
	if action != "restart" {
		// Wait for an online upload before warning players or stopping anything.
		waitCtx, stopWaiting := context.WithTimeout(c, 12*time.Hour)
		release, err := s.repoLock(waitCtx, false, true)
		stopWaiting()
		if err != nil {
			s.Audit.Log("scheduler", "schedule."+action, i.ID, "failed", "backups stayed busy")
			finish()
			return
		}
		defer release()
	}
	active := func() bool {
		st, err := s.Ctl.Status(c, i.Unit)
		return err == nil && st.State == "active"
	}
	// Warn before taking the operation lock, so the panel stays usable during the minute.
	var warned time.Time
	if active() {
		if !s.warn(c, i, action) {
			finish()
			return
		}
		warned = time.Now()
	}
	unlock, err := s.lockServer(i.ID)
	if err != nil {
		s.Audit.Log("scheduler", "schedule."+action, i.ID, "failed", "the server could not be locked")
		finish()
		return
	}
	defer unlock()
	// If another operation made us wait, or the server started meanwhile, warn again.
	if active() && (warned.IsZero() || time.Since(warned) > warnDelay+15*time.Second) && !s.warn(c, i, action) {
		finish()
		return
	}
	if c.Err() != nil || !s.mark(i.ID, job, "running") {
		return
	}
	defer finish()
	c, cancel := context.WithTimeout(c, 2*time.Hour)
	defer cancel()
	result := func(res, detail string) { s.Audit.Log("scheduler", "schedule."+action, i.ID, res, detail) }
	st, err := s.Ctl.Status(c, i.Unit)
	if err != nil {
		result("failed", "status unknown")
		return
	}
	running := st.State == "active"
	if action == "restart" {
		if !running {
			result("skipped", "server not running")
		} else if err := s.Ctl.Do(c, i.Unit, "restart"); err != nil {
			result("failed", "restart failed")
		} else {
			result("ok", "restarted")
			restarted = true
		}
		return
	}
	client, err := s.resticClient()
	if err != nil {
		result("failed", "backups not configured")
		return
	}
	if running {
		// Noted first, so the server is started again even if the panel dies mid-backup.
		s.mark(i.ID, job, "stopped")
		// Start again whatever happens next.
		defer func() {
			if err := s.Ctl.Do(context.Background(), i.Unit, "start"); err != nil {
				result("failed", "server did not start again")
			} else {
				restarted = true
			}
		}()
		if err := s.Ctl.Do(c, i.Unit, "stop"); err != nil {
			result("failed", "stop failed")
			return
		}
	}
	if st, err = s.Ctl.Status(c, i.Unit); err != nil || st.State != "inactive" {
		result("failed", "server not fully stopped")
		return
	}
	b, err := client.Backup(c, i.Dir, serverTags(i)...)
	if err != nil {
		log.Printf("scheduled backup of %s: %v", i.ID, err)
		result("failed", "backup failed")
		return
	}
	if err := s.Store.RecordBackup(i.ID, b.Snapshot.ID, b.Snapshot, b.Snapshot.Time); err != nil {
		log.Printf("backup index: %v", err)
	}
	if err := s.retain(c, client, i); err != nil {
		log.Printf("scheduled retention for %s: %v", i.ID, err)
		result("failed", "backup made, but old backups were not removed")
		return
	}
	result("ok", b.Snapshot.ShortID)
	return
}

var gametimeRe = regexp.MustCompile(`: The time is (\d+)`)

// perf measures TPS from how far the game clock moves. "time query gametime" is a
// vanilla command, so this works the same on every version and loader.
func (s *Server) perf(w http.ResponseWriter, r *http.Request, _ ctx) {
	i := s.inst(w, r)
	if i == nil {
		return
	}
	if s.statusOf(r, *i).State != "active" || (s.Send == nil && i.CommandFifo == "") {
		writeErr(w, 409, "start the server first (console input is needed)")
		return
	}
	// ask sends the command and waits for a new answer in the log.
	ask := func() (int64, time.Time, bool) {
		last := func() (line string, v int64) {
			lines, _ := mc.TailLog(i.Dir, i.LogFile, 200)
			for _, l := range lines {
				if m := gametimeRe.FindStringSubmatch(l); m != nil {
					line = l
					v, _ = strconv.ParseInt(m[1], 10, 64)
				}
			}
			return
		}
		before, _ := last()
		var err error
		sent := time.Now()
		if s.Send != nil {
			err = s.Send(*i, "time query gametime")
		} else {
			err = mc.SendFIFO(i.CommandFifo, "time query gametime")
		}
		if err != nil {
			return 0, sent, false
		}
		for n := 0; n < 30; n++ {
			time.Sleep(100 * time.Millisecond)
			if line, v := last(); line != "" && line != before {
				return v, sent, true
			}
		}
		return 0, sent, false
	}
	a, t1, ok := ask()
	if ok {
		time.Sleep(5 * time.Second)
		b, t2, ok2 := ask()
		if ok2 && b >= a {
			writeJSON(w, 200, map[string]any{"tps": min(20, float64(b-a)/t2.Sub(t1).Seconds())})
			return
		}
	}
	writeErr(w, 502, "the server did not answer the performance check")
}
