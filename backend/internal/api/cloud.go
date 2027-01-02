package api

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"mcpanel/internal/config"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"mcpanel/internal/restic"
)

// Cloud copies: the local encrypted Restic repository is mirrored with rclone.

type cloudKind struct {
	Type   string
	Fields []string // asked from the user, all required
}

var cloudKinds = map[string]cloudKind{
	"google":  {"drive", []string{"token"}},
	"dropbox": {"dropbox", []string{"token"}},
	"mega":    {"mega", []string{"user", "pass"}},
	"b2":      {"b2", []string{"account", "key"}},
}

var (
	cloudMu sync.Mutex
	// cloudSettingsMu serializes read-modify-write changes to rclone.conf and
	// oauth.json, so one save cannot overwrite another.
	cloudSettingsMu sync.Mutex
	cloudState      struct {
		Running         bool     `json:"running"`
		Result          string   `json:"result"`
		At              string   `json:"at"`
		Restoring       bool     `json:"restoring"`
		RestoreProvider string   `json:"restoreProvider"`
		RestoreResult   string   `json:"restoreResult"`
		RestoreAt       string   `json:"restoreAt"`
		RestoreSnapshot string   `json:"restoreSnapshot"`
		RestoreLeftOut  []string `json:"restoreLeftOut"`
	}
	percentRe = regexp.MustCompile(`(\d{1,3})%`)
)

func (s *Server) rcloneConf() string { return filepath.Join(s.Cfg.DataDir, "rclone.conf") }

// cloudReadLocked returns the saved sections of rclone.conf by name. A missing
// file means no service is connected; any other read problem is an error, never
// treated as "no settings". The caller holds cloudSettingsMu.
func (s *Server) cloudReadLocked() (map[string]string, error) {
	b, err := os.ReadFile(s.rcloneConf())
	if errors.Is(err, os.ErrNotExist) {
		return map[string]string{}, nil
	}
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	sawSection := false
	for _, part := range strings.Split(string(b), "\n[") {
		name, body, ok := strings.Cut(strings.TrimPrefix(part, "["), "]\n")
		if !ok {
			continue
		}
		sawSection = true
		if cloudKinds[name].Type != "" {
			out[name] = strings.TrimSpace(body)
		}
	}
	if len(out) == 0 && !sawSection && strings.TrimSpace(string(b)) != "" {
		return nil, errors.New("the saved cloud settings are damaged")
	}
	return out, nil
}

func (s *Server) cloudRead() (map[string]string, error) {
	cloudSettingsMu.Lock()
	defer cloudSettingsMu.Unlock()
	return s.cloudReadLocked()
}

// cloudWriteLocked replaces rclone.conf through a unique temporary file. The
// caller holds cloudSettingsMu.
func (s *Server) cloudWriteLocked(sections map[string]string) error {
	names := make([]string, 0, len(sections))
	for name := range sections {
		if cloudKinds[name].Type != "" {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	var b strings.Builder
	for _, name := range names {
		b.WriteString("[" + name + "]\n" + sections[name] + "\n\n")
	}
	return writePrivateFile(s.rcloneConf(), []byte(b.String()))
}

func (s *Server) cloudWrite(sections map[string]string) error {
	cloudSettingsMu.Lock()
	defer cloudSettingsMu.Unlock()
	return s.cloudWriteLocked(sections)
}

// cloudSection builds one rclone section. Values with line breaks are refused.
func cloudSection(name string, values map[string]string, obscure func(string) (string, error)) (string, error) {
	k, ok := cloudKinds[name]
	if !ok {
		return "", errors.New("unknown cloud service")
	}
	lines := []string{"type = " + k.Type}
	for _, field := range k.Fields {
		v := strings.TrimSpace(values[field])
		if v == "" || len(v) > 8192 || strings.ContainsAny(v, "\r\n\x00") {
			return "", errors.New("fill in every box with a single line")
		}
		if field == "pass" {
			var err error
			if v, err = obscure(v); err != nil {
				return "", errors.New("rclone is not installed on the server")
			}
		}
		lines = append(lines, field+" = "+v)
	}
	// Restic prune deletes old repository files. Without this, MEGA only moves
	// them to its trash. B2 is left to hide them, so they can be recovered.
	if name == "mega" {
		lines = append(lines, "hard_delete = true")
	}
	return strings.Join(lines, "\n"), nil
}

func (s *Server) cloudGet(w http.ResponseWriter, _ *http.Request, _ ctx) {
	sections, err := s.cloudRead()
	if err != nil {
		log.Printf("cloud settings: %v", err)
		writeErr(w, 500, "could not read the saved cloud settings")
		return
	}
	names := []string{}
	for n := range sections {
		names = append(names, n)
	}
	sort.Strings(names)
	services, err := s.cloudStatusFor(names)
	if err != nil {
		log.Printf("cloud upload history: %v", err)
		writeErr(w, 500, "could not read the cloud upload history")
		return
	}
	_, missing := exec.LookPath("rclone")
	off, offErr := s.cloudOff()
	cloudMu.Lock()
	defer cloudMu.Unlock()
	writeJSON(w, 200, map[string]any{"connected": names, "off": off, "switchError": offErr != nil, "installed": missing == nil, "status": cloudState, "services": services})
}

// cloudOpen creates the backup folder when needed (Backblaze B2 needs its bucket
// made explicitly) and then lists it, so missing read or write access is refused.
func (s *Server) cloudOpen(ctx context.Context, name string) error {
	for _, verb := range []string{"mkdir", "lsd"} {
		cmd := exec.CommandContext(ctx, "rclone", "--config", s.rcloneConf(), "--low-level-retries", "1", verb, name+":mcpanel-backup")
		out, err := cmd.CombinedOutput()
		if err != nil {
			// Ubuntu's rclone package is built without the MEGA backend.
			if strings.Contains(string(out), "find backend") {
				return fmt.Errorf("this rclone build cannot use %s; install the official rclone from rclone.org", name)
			}
			return err
		}
	}
	return nil
}

func (s *Server) cloudSave(w http.ResponseWriter, r *http.Request, c ctx) {
	var req struct {
		Provider string            `json:"provider"`
		Values   map[string]string `json:"values"`
		Remove   bool              `json:"remove"`
	}
	if !decode(w, r, &req) {
		return
	}
	if c.Role != "owner" || cloudKinds[req.Provider].Type == "" {
		writeErr(w, 403, "only the owner can connect cloud services")
		return
	}
	if !req.Remove {
		if _, err := exec.LookPath("rclone"); err != nil {
			writeErr(w, 503, "rclone is not installed on the server")
			return
		}
	}
	// One lock covers the read, the change, the write and any rollback, so two
	// saves cannot lose each other's changes.
	cloudSettingsMu.Lock()
	defer cloudSettingsMu.Unlock()
	sections, err := s.cloudReadLocked()
	if err != nil {
		log.Printf("cloud settings: %v", err)
		writeErr(w, 500, "could not read the saved cloud settings; nothing was changed")
		return
	}
	old, hadOld := sections[req.Provider]
	if req.Remove {
		delete(sections, req.Provider)
	} else {
		body, err := cloudSection(req.Provider, req.Values, func(v string) (string, error) {
			cmd := exec.CommandContext(r.Context(), "rclone", "obscure", "-")
			cmd.Stdin = strings.NewReader(v)
			out, err := cmd.Output()
			return strings.TrimSpace(string(out)), err
		})
		if err != nil {
			writeErr(w, 422, err.Error())
			return
		}
		sections[req.Provider] = body
	}
	if err := s.cloudWriteLocked(sections); err != nil {
		log.Printf("cloud settings: save: %v", err)
		writeErr(w, 500, "could not save the settings")
		return
	}
	if !req.Remove {
		check, cancel := context.WithTimeout(r.Context(), time.Minute)
		defer cancel()
		if err := s.cloudOpen(check, req.Provider); err != nil {
			if hadOld {
				sections[req.Provider] = old
			} else {
				delete(sections, req.Provider)
			}
			if rerr := s.cloudWriteLocked(sections); rerr != nil {
				log.Printf("cloud settings: rollback: %v", rerr)
				writeErr(w, 500, "could not undo the saved cloud settings; check the panel data folder")
				return
			}
			if strings.HasPrefix(err.Error(), "this rclone build") {
				writeErr(w, 422, err.Error())
			} else {
				writeErr(w, 422, "could not sign in or open the mcpanel-backup folder; check the details and permissions")
			}
			return
		}
	}
	s.Audit.Log(c.User, "cloud.save", req.Provider, "ok", strconv.FormatBool(req.Remove))
	writeJSON(w, 200, map[string]bool{"ok": true})
}

// Local repository checks protect the cloud copies: rclone sync mirrors the
// source exactly, so an empty or unmounted local folder would delete the backup.
func checkBackupRepo(repo string, needData bool) error {
	if !filepath.IsAbs(repo) {
		return errors.New("the backups folder must be an absolute path on this server")
	}
	st, err := os.Stat(repo)
	if err != nil || !st.IsDir() {
		return errors.New("the local backup folder is missing; nothing was uploaded and the cloud copy was not changed")
	}
	ci, err := os.Lstat(filepath.Join(repo, "config"))
	if err != nil || !ci.Mode().IsRegular() || ci.Size() == 0 {
		return errors.New("the local backup folder is not an initialized Restic repository; nothing was uploaded and the cloud copy was not changed")
	}
	keys, err := os.ReadDir(filepath.Join(repo, "keys"))
	if err != nil {
		return errors.New("the local backup repository has no keys folder; nothing was uploaded and the cloud copy was not changed")
	}
	keyFound := false
	for _, e := range keys {
		if e.Type().IsRegular() {
			if ki, err := e.Info(); err == nil && ki.Size() > 0 {
				keyFound = true
				break
			}
		}
	}
	if !keyFound {
		return errors.New("the local backup repository has no key file; nothing was uploaded and the cloud copy was not changed")
	}
	data, err := os.ReadDir(filepath.Join(repo, "data"))
	if err != nil || (needData && len(data) == 0) {
		return errors.New("the local backup repository has no backup data (is the disk mounted?); nothing was uploaded and the cloud copy was not changed")
	}
	if needData {
		list, err := os.ReadDir(filepath.Join(repo, "snapshots"))
		snapFound := false
		if err == nil {
			for _, e := range list {
				if e.Type().IsRegular() {
					if si, err := e.Info(); err == nil && si.Size() > 0 {
						snapFound = true
						break
					}
				}
			}
		}
		if !snapFound {
			return errors.New("the local backup repository has no snapshots; nothing was uploaded and the cloud copy was not changed")
		}
	}
	return nil
}

// claimCloudJob reserves the single cloud job slot and adds the job to the
// shutdown wait group before its goroutine starts. The caller must call
// s.cloudJobs.Done when the job ends. No job can be claimed once shutdown began,
// so WaitCloudJobs never races with a new job being added.
func (s *Server) claimCloudJob(restore bool, provider string) error {
	cloudMu.Lock()
	defer cloudMu.Unlock()
	if cloudState.Running || cloudState.Restoring {
		return errors.New("an upload or restore is already running; try again shortly")
	}
	if s.shuttingDown {
		return errors.New("the panel is shutting down; try again after it restarts")
	}
	if restore {
		cloudState.Restoring, cloudState.RestoreProvider = true, provider
		cloudState.RestoreResult, cloudState.RestoreAt, cloudState.RestoreSnapshot = "", "", ""
		cloudState.RestoreLeftOut = nil
	} else {
		cloudState.Running, cloudState.Result = true, ""
	}
	s.cloudJobs.Add(1)
	return nil
}

// BeginShutdown refuses new cloud jobs and lets open event streams finish.
func (s *Server) BeginShutdown() {
	cloudMu.Lock()
	s.shuttingDown = true
	cloudMu.Unlock()
	s.shutdownChan() // create it first if nobody has asked for it yet
	s.shutdownClose.Do(func() { close(s.shutdownCh) })
}

func (s *Server) shutdownChan() <-chan struct{} {
	s.shutdownOnce.Do(func() { s.shutdownCh = make(chan struct{}) })
	return s.shutdownCh
}

// CloudJobRunning reports whether an upload or restore is in progress.
func (s *Server) CloudJobRunning() bool {
	cloudMu.Lock()
	defer cloudMu.Unlock()
	return cloudState.Running || cloudState.Restoring
}

// WaitCloudJobs blocks until every cloud upload and restore has finished.
// Call BeginShutdown first so no new job can start while waiting.
func (s *Server) WaitCloudJobs() { s.cloudJobs.Wait() }

// cloudUploadResult turns the per-service outcomes of one upload into the
// overall message. It never says "ok" when no service actually received data,
// so a run skipped because every service was switched off is not reported done.
func cloudUploadResult(repoErr error, failed []string, sent, skipped int) string {
	if repoErr != nil {
		return "upload cancelled: " + repoErr.Error()
	}
	if len(failed) > 0 {
		return "upload failed: " + strings.Join(failed, ", ")
	}
	if sent == 0 {
		if skipped > 0 {
			return "nothing was uploaded: every service was switched off"
		}
		return "nothing was uploaded"
	}
	return "ok"
}

// cloudUpload mirrors the repository to every connected service that is switched
// on, in the background.
func (s *Server) cloudUpload() error {
	sections, err := s.cloudRead()
	if err != nil {
		log.Printf("cloud settings: %v", err)
		return errors.New("the saved cloud settings could not be read; nothing was uploaded")
	}
	names := []string{}
	for n := range sections {
		names = append(names, n)
	}
	slices.Sort(names)
	repo := s.Cfg.ResticRepository
	if len(names) == 0 {
		return errors.New("connect a service first; backups must be a folder on this server")
	}
	off, err := s.cloudOff()
	if err != nil {
		return err
	}
	names = slices.DeleteFunc(names, func(n string) bool { return slices.Contains(off, n) })
	if len(names) == 0 {
		return errors.New("every connected service is switched off; nothing was uploaded")
	}
	if err := checkBackupRepo(repo, true); err != nil {
		return err
	}
	if err := s.claimCloudJob(false, ""); err != nil {
		return err
	}
	go func() {
		defer s.cloudJobs.Done()
		result := "ok"
		var failed []string
		sent, skipped := 0, 0
		var repoErr error
		mark := func(name, outcome string) {
			if err := s.recordCloudStatus(name, outcome, time.Now().UTC()); err != nil {
				log.Printf("cloud upload history for %s: %v", name, err)
			}
			switch outcome {
			case cloudResultOK:
				sent++
			case cloudResultFailed:
				failed = append(failed, name)
			case cloudResultSkipped:
				skipped++
			}
		}
		release, err := s.lockAndCheckRepo()
		if err != nil {
			repoErr = err
		} else {
			defer release()
		}
		for at, name := range names {
			if repoErr != nil {
				for _, rest := range names[at:] {
					mark(rest, cloudResultFailed)
				}
				break
			}
			// Re-check before each sync: the local disk may have been unmounted
			// or emptied while an earlier service was uploading.
			if err := checkBackupRepo(repo, true); err != nil {
				repoErr = err
				for _, rest := range names[at:] {
					mark(rest, cloudResultFailed)
				}
				break
			}
			// The owner may have switched this service off during the upload.
			now, err := s.cloudOff()
			if err != nil {
				repoErr = errors.New("the upload switches could not be read; nothing more was uploaded")
				for _, rest := range names[at:] {
					mark(rest, cloudResultFailed)
				}
				break
			}
			if slices.Contains(now, name) {
				// A skipped service keeps its last successful upload time.
				mark(name, cloudResultSkipped)
				continue
			}
			c, cancel := context.WithTimeout(context.Background(), 12*time.Hour)
			// Make the folder or bucket first: B2 does not create a missing bucket on sync.
			err = exec.CommandContext(c, "rclone", "--config", s.rcloneConf(), "--low-level-retries", "1", "mkdir", name+":mcpanel-backup").Run()
			var cmd *exec.Cmd
			if err == nil {
				if err := checkBackupRepo(repo, true); err != nil {
					repoErr = err
					mark(name, cloudResultFailed)
					cancel()
					for _, rest := range names[at+1:] {
						mark(rest, cloudResultFailed)
					}
					break
				}
				cmd = exec.CommandContext(c, "rclone", s.syncArgs(repo, name)...)
			}
			if cmd != nil {
				pipe, perr := cmd.StderrPipe()
				err = perr
				if err == nil {
					err = cmd.Start()
				}
				if err == nil {
					for lines := bufio.NewScanner(pipe); lines.Scan(); {
						if m := percentRe.FindStringSubmatch(lines.Text()); m != nil {
							n, _ := strconv.Atoi(m[1])
							setProgress("Uploading to "+name, n, 100)
						}
					}
					err = cmd.Wait()
				}
			}
			cancel()
			if err != nil {
				if rerr := checkBackupRepo(repo, true); rerr != nil {
					repoErr = rerr
				}
				mark(name, cloudResultFailed)
			} else {
				mark(name, cloudResultOK)
			}
		}
		result = cloudUploadResult(repoErr, failed, sent, skipped)
		setProgress("", 0, 0)
		s.Audit.Log("system", "cloud.upload", "", result, strings.Join(names, ", "))
		if result == "ok" {
			_ = os.WriteFile(filepath.Join(s.Cfg.DataDir, "cloud.last"), nil, 0o600)
		}
		// Last, so "not running" means the upload is completely finished.
		cloudMu.Lock()
		cloudState.Running, cloudState.Result, cloudState.At = false, result, time.Now().UTC().Format(time.RFC3339)
		cloudMu.Unlock()
	}()
	return nil
}

// pickCloudSnapshot chooses the named snapshot in a cloud copy, or the newest one.
func pickCloudSnapshot(list []restic.Snapshot, name string) (restic.Snapshot, bool) {
	if name != "" {
		for _, snap := range list {
			if snap.ID == name || snap.ShortID == name {
				return snap, true
			}
		}
		return restic.Snapshot{}, false
	}
	if len(list) == 0 {
		return restic.Snapshot{}, false
	}
	best := list[0]
	for _, snap := range list[1:] {
		if snap.Time.After(best.Time) {
			best = snap
		}
	}
	return best, true
}

// cloudRestore downloads one connected cloud copy, verifies it, saves a safety
// backup in the local repository and restores the newest (or named) snapshot of
// this server from it. It runs in the background like an upload.
func (s *Server) cloudRestore(w http.ResponseWriter, r *http.Request, c ctx) {
	i := s.inst(w, r)
	if i == nil {
		return
	}
	var req struct {
		Provider string `json:"provider"`
		Name     string `json:"name"`
		Confirm  bool   `json:"confirm"`
	}
	if !decode(w, r, &req) {
		return
	}
	if !req.Confirm {
		confirmNeeded(w, "backup.restore")
		return
	}
	if cloudKinds[req.Provider].Type == "" {
		writeErr(w, 422, "unknown cloud service")
		return
	}
	sections, err := s.cloudRead()
	if err != nil {
		log.Printf("cloud settings: %v", err)
		writeErr(w, 500, "could not read the saved cloud settings")
		return
	}
	if _, ok := sections[req.Provider]; !ok {
		writeErr(w, 422, "connect this cloud service first")
		return
	}
	if _, err := exec.LookPath("rclone"); err != nil {
		writeErr(w, 503, "rclone is not installed on the server")
		return
	}
	if _, err := s.resticClient(); err != nil {
		writeErr(w, 503, "Restic backups are not configured; a local repository is needed for the safety backup")
		return
	}
	if err := checkBackupRepo(s.Cfg.ResticRepository, false); err != nil {
		writeErr(w, 503, err.Error())
		return
	}
	if st := s.statusOf(r, *i); !stopped(st.State) {
		writeErr(w, 409, "stop the server before restoring a backup")
		return
	}
	if err := s.claimCloudJob(true, req.Provider); err != nil {
		writeErr(w, 409, err.Error())
		return
	}
	inst, provider, name := *i, req.Provider, req.Name
	go func() {
		defer s.cloudJobs.Done()
		finish := func(result, snapshot string) {
			setProgress("", 0, 0)
			cloudMu.Lock()
			cloudState.Restoring, cloudState.RestoreResult = false, result
			cloudState.RestoreAt, cloudState.RestoreSnapshot = time.Now().UTC().Format(time.RFC3339), snapshot
			cloudMu.Unlock()
			s.Audit.Log("system", "backup.restore.cloud", inst.ID, result, provider+" "+snapshot)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 6*time.Hour)
		defer cancel()
		tmp, err := os.MkdirTemp(s.Cfg.DataDir, ".cloud-restore-")
		if err != nil {
			log.Printf("cloud restore from %s: %v", provider, err)
			finish("could not create a temporary folder", "")
			return
		}
		defer os.RemoveAll(tmp)
		var size struct{ Bytes int64 }
		out, err := exec.CommandContext(ctx, "rclone", "--config", s.rcloneConf(), "size", "--json", provider+":mcpanel-backup").Output()
		if err != nil || json.Unmarshal(out, &size) != nil {
			log.Printf("cloud restore from %s: rclone size: %v", provider, err)
			finish("could not read the size of the cloud copy", "")
			return
		}
		if !roomFor(tmp, size.Bytes) {
			finish("not enough free disk space to download the cloud copy", "")
			return
		}
		cmd := exec.CommandContext(ctx, "rclone", "--config", s.rcloneConf(), "copy", provider+":mcpanel-backup", tmp, "--exclude", "locks/**", "--stats", "3s", "--stats-one-line", "-v")
		pipe, err := cmd.StderrPipe()
		if err == nil {
			err = cmd.Start()
		}
		if err == nil {
			for lines := bufio.NewScanner(pipe); lines.Scan(); {
				if m := percentRe.FindStringSubmatch(lines.Text()); m != nil {
					n, _ := strconv.Atoi(m[1])
					setProgress("Downloading from "+provider, n, 100)
				}
			}
			err = cmd.Wait()
		}
		if err != nil {
			log.Printf("cloud restore from %s: rclone copy: %v", provider, err)
			finish("could not download the cloud copy", "")
			return
		}
		cloudClient, err := restic.New(restic.Config{Binary: s.Cfg.ResticBinary, Repository: tmp, PasswordFile: s.Cfg.ResticPasswordFile, CacheDir: s.Cfg.ResticCacheDir})
		var list []restic.Snapshot
		if err == nil {
			list, err = cloudClient.Snapshots(ctx, serverTags(inst)...)
		}
		if err != nil {
			log.Printf("cloud restore from %s: read cloud copy: %v", provider, err)
			finish("the cloud copy is not a readable backup for this server", "")
			return
		}
		snap, ok := pickCloudSnapshot(list, name)
		if !ok {
			finish("no matching backup was found in the cloud copy", "")
			return
		}
		short := snap.ShortID
		if short == "" {
			short = snap.ID[:min(8, len(snap.ID))]
		}
		// The download ran unlocked. From here the server folder is touched, so
		// wait for other operations and check the server again.
		setProgress("Waiting for other operations", 0, 0)
		unlock, err := s.lockServer(inst.ID)
		if err != nil {
			finish("the server could not be locked; nothing was restored", "")
			return
		}
		defer unlock()
		if !slices.ContainsFunc(s.instances(), func(x config.Instance) bool {
			return x.ID == inst.ID && x.Dir == inst.Dir && x.Unit == inst.Unit
		}) {
			finish("the server was removed or changed; nothing was restored", "")
			return
		}
		if st, err := s.Ctl.Status(ctx, inst.Unit); err != nil || !stopped(st.State) {
			finish("the server is not stopped; nothing was restored", "")
			return
		}
		// The safety backup and the restored copy both need room.
		if need := folderSize(inst.Dir); !roomFor(inst.Dir, need) || !roomFor(s.Cfg.ResticRepository, need) {
			finish("not enough free disk space to restore safely; nothing was changed", "")
			return
		}
		setProgress("Saving a safety backup of "+inst.ID, 0, 0)
		if err := checkBackupRepo(s.Cfg.ResticRepository, false); err != nil {
			finish("could not save a safety backup: "+err.Error(), "")
			return
		}
		local, err := s.resticClient()
		if err != nil {
			finish("could not save a safety backup; nothing was changed", "")
			return
		}
		release, err := s.repoLock(ctx, false, true)
		if err != nil {
			finish("could not save a safety backup; nothing was changed", "")
			return
		}
		defer release()
		pre, err := local.Backup(ctx, inst.Dir, append(serverTags(inst), "pre-restore")...)
		if err != nil {
			log.Printf("cloud restore safety backup for %s: %v", inst.ID, err)
			finish(safetyBackupMessage(err), "")
			return
		}
		if err := s.Store.RecordBackup(inst.ID, pre.Snapshot.ID, pre.Snapshot, pre.Snapshot.Time); err != nil {
			s.Audit.Log("system", "backup.index", inst.ID, "failed", "pre-restore snapshot exists but panel metadata index failed")
		}
		setProgress("Restoring from "+provider, 0, 0)
		leftOut, err := cloudClient.RestoreReport(ctx, snap.ID, inst.Dir)
		if err != nil {
			log.Printf("cloud restore from %s: restore %s: %v", provider, short, err)
			finish("restore failed; the previous server folder was kept where possible", "")
			return
		}
		if note := leftOutNote(inst.ID, leftOut); note != "" {
			s.Audit.Log("system", "backup.restore", inst.ID, "ok", short+note)
			cloudMu.Lock()
			cloudState.RestoreLeftOut = leftOut
			cloudMu.Unlock()
		}
		finish("ok", short)
	}()
	writeJSON(w, 202, map[string]any{"started": true})
}

func (s *Server) cloudStart(w http.ResponseWriter, _ *http.Request, _ ctx) {
	if err := s.cloudUpload(); err != nil {
		writeErr(w, 409, err.Error())
		return
	}
	writeJSON(w, 202, map[string]bool{"started": true})
}

// RunCloudDaily uploads once a day when a service is connected, until ctx ends.
func (s *Server) RunCloudDaily(ctx context.Context) {
	t := time.NewTicker(time.Hour)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			st, err := os.Stat(filepath.Join(s.Cfg.DataDir, "cloud.last"))
			if err != nil || time.Since(st.ModTime()) > 23*time.Hour {
				_ = s.cloudUpload()
			}
		}
	}
}

// lockAndCheckRepo waits for running backups, then checks the local backups so
// that a damaged set is never copied over a good cloud copy.
func (s *Server) lockAndCheckRepo() (func(), error) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Hour)
	defer cancel()
	go func() {
		select {
		case <-s.shutdownChan():
			// Only stops the waiting: an idle repository is still locked at once.
			cancel()
		case <-ctx.Done():
		}
	}()
	setProgress("Checking the backups", 0, 0)
	release, err := s.repoLock(ctx, true, true)
	if err != nil {
		return nil, errors.New("backups stayed busy")
	}
	client, err := s.resticClient()
	if err == nil {
		checkCtx, done := context.WithTimeout(context.Background(), 2*time.Hour)
		defer done()
		err = client.Check(checkCtx)
	}
	if err != nil {
		release()
		log.Printf("backup check before upload: %v", err)
		return nil, errors.New("the backup check found a problem; the cloud copy was not changed")
	}
	return release, nil
}

// syncArgs keeps files the upload would delete. Other services move them to a dated
// cloud folder. B2 hides them as old versions; a dated folder there would need a
// second bucket. The flag also overrides "hard_delete = true" saved by earlier
// updates.
func (s *Server) syncArgs(repo, name string) []string {
	args := []string{"--config", s.rcloneConf(), "sync", repo, name + ":mcpanel-backup", "--exclude", "locks/**", "--stats", "3s", "--stats-one-line", "-v"}
	if name == "b2" {
		args = append(args, "--b2-hard-delete=false")
	} else {
		args = append(args, "--backup-dir", name+":mcpanel-backup-removed/"+time.Now().UTC().Format("2006-01-02"))
	}
	return args
}
