package api

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode"

	"mcpanel/internal/bridge"
	"mcpanel/internal/config"
	"mcpanel/internal/mc"
	"mcpanel/internal/mcversion"
	"mcpanel/internal/modrinth"
	"mcpanel/internal/profiles"
	"mcpanel/internal/restic"
)

func (s *Server) resticClient() (*restic.Client, error) {
	return restic.New(restic.Config{Binary: s.Cfg.ResticBinary, Repository: s.Cfg.ResticRepository, PasswordFile: s.Cfg.ResticPasswordFile, CacheDir: s.Cfg.ResticCacheDir})
}

// A single unique server tag avoids ambiguous multi-tag OR/AND semantics in Restic.
func serverTags(i config.Instance) []string { return []string{"server:" + i.ID} }

type backupOut struct {
	Name string    `json:"name"`
	Size int64     `json:"size"`
	Time time.Time `json:"time"`
	ID   string    `json:"id"`
}

func (s *Server) keep(i config.Instance) int {
	if i.BackupKeep >= 1 {
		return i.BackupKeep
	}
	if s.Cfg.ResticKeepDaily >= 1 {
		return s.Cfg.ResticKeepDaily
	}
	return 7
}
func confirmNeeded(w http.ResponseWriter, action string) {
	writeJSON(w, 409, map[string]string{"error": "confirmation required", "code": "confirmation_required", "risk": risk[action]})
}
func (s *Server) backupList(w http.ResponseWriter, r *http.Request, _ ctx) {
	i := s.inst(w, r)
	if i == nil {
		return
	}
	client, err := s.resticClient()
	if err != nil {
		writeErr(w, 503, "Restic backups are not configured; configure a repository and protected password file")
		return
	}
	l, err := client.Snapshots(r.Context(), serverTags(*i)...)
	if err != nil {
		writeErr(w, 502, "could not list Restic snapshots; verify repository access and initialization")
		return
	}
	sort.Slice(l, func(a, b int) bool { return l[a].Time.After(l[b].Time) })
	out := make([]backupOut, 0, len(l))
	for _, x := range l {
		size := x.Summary.TotalBytesProcessed
		if size == 0 {
			size = x.Summary.DataAdded
		}
		out = append(out, backupOut{Name: x.ShortID, ID: x.ID, Size: size, Time: x.Time})
	}
	writeJSON(w, 200, map[string]any{"backups": out, "keep": s.keep(*i), "limit": s.limit(*i), "backend": "restic", "simulated": s.Cfg.Dev})
}
func (s *Server) backupCreate(w http.ResponseWriter, r *http.Request, c ctx) {
	i := s.inst(w, r)
	if i == nil {
		return
	}
	unlock := s.busy(w, i.ID)
	if unlock == nil {
		return
	}
	defer unlock()
	if st := s.statusOf(r, *i); !stopped(st.State) {
		writeErr(w, 409, "stop the server before creating a consistent world backup")
		return
	}
	client, err := s.resticClient()
	if err != nil {
		writeErr(w, 503, "Restic backups are not configured; configure a repository and protected password file")
		return
	}
	release, err := s.repoLock(r.Context(), false, false)
	if err != nil {
		writeErr(w, 409, errRepoBusy.Error())
		return
	}
	defer release()
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 2*time.Hour)
	defer cancel()
	b, err := client.Backup(ctx, i.Dir, serverTags(*i)...)
	if err != nil {
		log.Printf("backup of %s: %v", i.ID, err)
		s.Audit.Log(c.User, "backup.create", i.ID, "failed", "Restic backup failed")
		writeErr(w, 502, backupFailureMessage(err))
		return
	}
	if err := s.retain(ctx, client, *i); err != nil {
		log.Printf("restic operation failed: %v", err)
		s.Audit.Log(c.User, "backup.retention", i.ID, "failed", "Restic retention/prune failed")
		writeErr(w, 502, "backup created, but retention pruning failed; inspect the repository before retrying")
		return
	}
	if err := s.Store.RecordBackup(i.ID, b.Snapshot.ID, b.Snapshot, b.Snapshot.Time); err != nil {
		s.Audit.Log(c.User, "backup.index", i.ID, "failed", "Restic snapshot exists but panel metadata index failed")
	}
	s.Audit.Log(c.User, "backup.create", i.ID, "ok", b.Snapshot.ShortID)
	writeJSON(w, 201, map[string]any{"backup": backupOut{Name: b.Snapshot.ShortID, ID: b.Snapshot.ID, Size: b.Bytes, Time: b.Snapshot.Time}, "backend": "restic", "serverWasRunning": false})
}

type nameReq struct {
	Name    string `json:"name"`
	Confirm bool   `json:"confirm"`
}

func (s *Server) backupRestore(w http.ResponseWriter, r *http.Request, c ctx) {
	i := s.inst(w, r)
	if i == nil {
		return
	}
	var req nameReq
	if !decode(w, r, &req) {
		return
	}
	if !req.Confirm {
		confirmNeeded(w, "backup.restore")
		return
	}
	unlock := s.busy(w, i.ID)
	if unlock == nil {
		return
	}
	defer unlock()
	if st := s.statusOf(r, *i); !stopped(st.State) {
		writeErr(w, 409, "stop the server before restoring a backup")
		return
	}
	client, err := s.resticClient()
	if err != nil {
		writeErr(w, 503, "Restic backups are not configured")
		return
	}
	id := req.Name
	if len(id) < 8 {
		writeErr(w, 400, "invalid Restic snapshot ID")
		return
	}
	release, err := s.repoLock(r.Context(), false, false)
	if err != nil {
		writeErr(w, 409, errRepoBusy.Error())
		return
	}
	defer release()
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 2*time.Hour)
	defer cancel()
	owned, err := client.Snapshots(ctx, serverTags(*i)...)
	if err != nil {
		writeErr(w, 502, "could not verify snapshot ownership")
		return
	}
	found := false
	for _, snap := range owned {
		if snap.ID == id || snap.ShortID == id {
			id = snap.ID
			found = true
			break
		}
	}
	if !found {
		writeErr(w, 404, "snapshot not found for this server")
		return
	}
	pre, err := client.Backup(ctx, i.Dir, append(serverTags(*i), "pre-restore")...)
	if err != nil {
		log.Printf("restore safety backup for %s: %v", i.ID, err)
		s.Audit.Log(c.User, "backup.restore", i.ID, "failed", "safety snapshot failed; nothing was changed")
		writeErr(w, 502, safetyBackupMessage(err))
		return
	}
	if err := s.Store.RecordBackup(i.ID, pre.Snapshot.ID, pre.Snapshot, pre.Snapshot.Time); err != nil {
		s.Audit.Log(c.User, "backup.index", i.ID, "failed", "pre-restore snapshot exists but panel metadata index failed")
	}
	leftOut, err := client.RestoreReport(ctx, id, i.Dir)
	if err != nil {
		log.Printf("restic operation failed: %v", err)
		s.Audit.Log(c.User, "backup.restore", i.ID, "failed", "Restic restore failed")
		writeErr(w, 502, "restore failed; the previous server directory was retained where possible; verify it before retrying")
		return
	}
	s.Audit.Log(c.User, "backup.restore", i.ID, "ok", id+" safety="+pre.Snapshot.ShortID+leftOutNote(i.ID, leftOut))
	writeJSON(w, 200, map[string]any{"ok": true, "safetyBackup": pre.Snapshot.ShortID, "leftOut": leftOut})
}
func (s *Server) backupDelete(w http.ResponseWriter, r *http.Request, c ctx) {
	i := s.inst(w, r)
	if i == nil {
		return
	}
	var req nameReq
	if !decode(w, r, &req) {
		return
	}
	if !req.Confirm {
		confirmNeeded(w, "backup.delete")
		return
	}
	if len(req.Name) < 8 {
		writeErr(w, 400, "invalid snapshot ID")
		return
	}
	unlock := s.busy(w, i.ID)
	if unlock == nil {
		return
	}
	defer unlock()
	client, err := s.resticClient()
	if err != nil {
		writeErr(w, 503, "Restic backups are not configured")
		return
	}
	release, err := s.repoLock(r.Context(), false, false)
	if err != nil {
		writeErr(w, 409, errRepoBusy.Error())
		return
	}
	defer release()
	// Confirm ownership before deletion: never permit a snapshot id from another server.
	l, err := client.Snapshots(r.Context(), serverTags(*i)...)
	if err != nil {
		writeErr(w, 502, "could not verify snapshot ownership")
		return
	}
	found := false
	for _, x := range l {
		if x.ID == req.Name || x.ShortID == req.Name {
			req.Name = x.ID
			found = true
			break
		}
	}
	if !found {
		writeErr(w, 404, "snapshot not found for this server")
		return
	}
	if err := client.Forget(r.Context(), req.Name); err != nil {
		log.Printf("restic operation failed: %v", err)
		s.Audit.Log(c.User, "backup.delete", i.ID, "failed", "Restic snapshot removal failed")
		writeErr(w, 502, "could not remove snapshot")
		return
	}
	if err := s.Store.DeleteBackupRecord(req.Name); err != nil {
		s.Audit.Log(c.User, "backup.index", i.ID, "failed", "snapshot removed from Restic but panel metadata index cleanup failed")
	}
	s.Audit.Log(c.User, "backup.delete", i.ID, "ok", req.Name)
	writeJSON(w, 200, map[string]bool{"ok": true})
}

// ---- mods ----

func (s *Server) modsInstalled(w http.ResponseWriter, r *http.Request, _ ctx) {
	i := s.inst(w, r)
	if i == nil {
		return
	}
	d, detectErr := s.detection(*i)
	if detectErr != nil {
		writeErr(w, 500, "could not safely detect server profile")
		return
	}
	subdir := d.Profile.ModDirectory
	if subdir == "" {
		subdir = d.Profile.PluginDirectory
	}
	if subdir == "" {
		writeErr(w, 422, "this server profile has no recognized mod or plugin directory")
		return
	}
	l, err := mc.ListJars(i.Dir, subdir)
	if err != nil {
		writeErr(w, 500, "could not read the profile mod or plugin folder")
		return
	}
	writeJSON(w, 200, map[string]any{"mods": l, "directory": subdir, "profileId": d.Profile.ID})
}

func (s *Server) modInstall(w http.ResponseWriter, r *http.Request, c ctx) {
	i := s.inst(w, r)
	if i == nil {
		return
	}
	if c.Role != "owner" {
		writeErr(w, 403, "mod installation is restricted to the owner")
		return
	}
	var req struct {
		Project string `json:"project"`
		Replace string `json:"replace"` // the old file of an update; it is kept, turned off
		Confirm bool   `json:"confirm"`
		Kind    string `json:"type"`    // "datapack", otherwise the server's mods or plugins
		Version string `json:"version"` // a version id; empty means newest
	}
	if !decode(w, r, &req) {
		return
	}
	if !req.Confirm {
		confirmNeeded(w, "mods.install")
		return
	}
	if req.Replace != "" && (req.Kind == "datapack" || !mc.ValidJarName(req.Replace)) {
		writeErr(w, 422, "invalid mod file name")
		return
	}
	unlock := s.busy(w, i.ID)
	if unlock == nil {
		return
	}
	defer unlock()
	if st := s.statusOf(r, *i); !stopped(st.State) {
		writeErr(w, 409, "stop the server before installing a mod")
		return
	}
	mcVersion, loader, targetDir, ok := s.catalogTarget(*i, req.Kind)
	if !ok {
		writeErr(w, 422, "install requires a detected compatible loader and Minecraft version; Core-only servers are not install targets")
		return
	}
	vs, err := s.Modr.Versions(r.Context(), req.Project, mcVersion, loader)
	if err != nil {
		writeErr(w, 422, err.Error())
		return
	}
	var v *modrinth.Version
	if req.Version == "" {
		v, err = s.Modr.LatestVersion(r.Context(), req.Project, mcVersion, loader)
		if err != nil {
			writeErr(w, 422, err.Error())
			return
		}
	} else {
		for n := range vs {
			if vs[n].ID == req.Version {
				v = &vs[n]
			}
		}
		if v == nil {
			writeErr(w, 422, "that version does not fit this server")
			return
		}
	}
	ext := ".jar"
	if req.Kind == "datapack" {
		ext = ".zip"
	}
	if file, ok := primaryJarName(v); !ok || !strings.HasSuffix(file, ext) {
		writeErr(w, 422, "this version has no usable "+ext+" file")
		return
	}
	dir, err := mc.ModsDirAt(i.Dir, targetDir)
	if err != nil {
		writeErr(w, 500, "mods folder unavailable")
		return
	}
	// Download into the panel's private data directory first. Modrinth.Download
	// verifies HTTPS hosts, redirects, size and SHA-512 before producing a file.
	stageDir, err := os.MkdirTemp(s.Cfg.DataDir, ".mod-stage-")
	if err != nil {
		writeErr(w, 500, "could not create private mod staging area")
		return
	}
	defer os.RemoveAll(stageDir)
	present := map[string]bool{}
	if list, err := mc.ListJars(i.Dir, targetDir); err == nil && req.Kind != "datapack" {
		for _, m := range list {
			if !strings.HasSuffix(m.Name, ".disabled") {
				present[m.Name] = true
			}
		}
	}
	deps, err := s.resolveModDependencies(r.Context(), v, mcVersion, loader, present)
	if err != nil {
		s.Audit.Log(c.User, "mods.install", i.ID, "failed", req.Project+": "+err.Error())
		writeErr(w, 422, err.Error())
		return
	}
	name, required, err := s.Modr.Download(r.Context(), v, stageDir)
	if err != nil {
		s.Audit.Log(c.User, "mods.install", i.ID, "failed", req.Project+": "+err.Error())
		writeErr(w, 422, err.Error())
		return
	}
	for _, dep := range deps {
		if dep.installed {
			continue
		}
		if dep.file == name {
			writeErr(w, 422, fmt.Sprintf("required dependency %s uses the same file name as this mod (%s)", dep.project, name))
			return
		}
		got, _, err := s.Modr.Download(r.Context(), dep.version, stageDir)
		if err != nil {
			s.Audit.Log(c.User, "mods.install", i.ID, "failed", req.Project+": dependency "+dep.project+": "+err.Error())
			writeErr(w, 422, fmt.Sprintf("required dependency %s: %v", dep.project, err))
			return
		}
		if got != dep.file {
			writeErr(w, 422, fmt.Sprintf("required dependency %s downloaded an unexpected file name", dep.project))
			return
		}
	}
	// A failed or unavailable safety backup aborts the installation. Keep this
	// snapshot outside normal retention so it cannot be immediately pruned.
	if st := s.statusOf(r, *i); !stopped(st.State) {
		writeErr(w, 409, "server state changed during download; stop it before installing the mod")
		return
	}
	client, err := s.resticClient()
	if err != nil {
		s.Audit.Log(c.User, "mods.install", i.ID, "failed", "Restic safety backup is not configured")
		writeErr(w, 503, "mod installation requires a configured Restic repository and protected password file")
		return
	}
	release, err := s.repoLock(r.Context(), false, false)
	if err != nil {
		writeErr(w, 409, errRepoBusy.Error())
		return
	}
	defer release()
	backupCtx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 2*time.Hour)
	defer cancel()
	pre, err := client.Backup(backupCtx, i.Dir, append(serverTags(*i), "pre-mod-install")...)
	if err != nil {
		log.Printf("restic operation failed: %v", err)
		s.Audit.Log(c.User, "mods.install", i.ID, "failed", "safety backup failed; no mod was installed")
		writeErr(w, 502, "could not create pre-install safety backup; no mod was installed")
		return
	}
	if err := s.Store.RecordBackup(i.ID, pre.Snapshot.ID, pre.Snapshot, pre.Snapshot.Time); err != nil {
		s.Audit.Log(c.User, "backup.index", i.ID, "failed", "pre-mod-install snapshot exists but metadata index failed")
	}
	if st := s.statusOf(r, *i); !stopped(st.State) {
		s.Audit.Log(c.User, "mods.install", i.ID, "failed", "server state changed after safety backup "+pre.Snapshot.ShortID)
		writeErr(w, 409, "server state changed after the safety backup; no mod was installed")
		return
	}
	mainInstalled := false
	installedDeps := []resolvedMod{}
	applyErr := error(nil)
	if req.Replace != "" {
		if err := mc.ToggleJar(i.Dir, targetDir, req.Replace); err != nil {
			writeErr(w, 409, plainFileError(err, "could not set the old mod file aside; nothing was changed"))
			return
		}
	}
	if err := installStagedJar(stageDir, name, dir); err != nil {
		applyErr = err
	} else {
		mainInstalled = true
		for _, dep := range deps {
			if dep.installed {
				continue
			}
			if err := installStagedJar(stageDir, dep.file, dir); err != nil {
				applyErr = fmt.Errorf("dependency %s: %w", dep.file, err)
				break
			}
			installedDeps = append(installedDeps, dep)
		}
	}
	if applyErr != nil {
		for _, dep := range installedDeps {
			_ = os.Remove(filepath.Join(dir, dep.file))
		}
		if mainInstalled {
			_ = os.Remove(filepath.Join(dir, name))
		}
		if req.Replace != "" {
			_ = mc.ToggleJar(i.Dir, targetDir, req.Replace+".disabled")
		}
		s.Audit.Log(c.User, "mods.install", i.ID, "failed", "safety snapshot="+pre.Snapshot.ShortID+"; staged apply failed: "+applyErr.Error())
		writeErr(w, 500, "safety backup was created but the staged mod could not be applied")
		return
	}
	extra := ""
	if len(installedDeps) > 0 {
		extra = fmt.Sprintf("; installed %d required dependencies", len(installedDeps))
	}
	s.Audit.Log(c.User, "mods.install", i.ID, "ok", name+" (project "+req.Project+", safety backup "+pre.Snapshot.ShortID+extra+")")
	st := s.statusOf(r, *i)
	writeJSON(w, 201, map[string]any{"file": name, "version": v.Number, "requiredDependencies": required, "dependencies": dependencyList(deps), "preInstallBackup": pre.Snapshot.ShortID, "restartNeeded": st.State == "active"})
}

func (s *Server) modRemove(w http.ResponseWriter, r *http.Request, c ctx) {
	i := s.inst(w, r)
	if i == nil {
		return
	}
	var req nameReq
	if !decode(w, r, &req) {
		return
	}
	if !req.Confirm {
		confirmNeeded(w, "mods.remove")
		return
	}
	if !mc.ValidJarName(strings.TrimSuffix(req.Name, ".disabled")) {
		writeErr(w, 422, "invalid mod file name")
		return
	}
	unlock := s.busy(w, i.ID)
	if unlock == nil {
		return
	}
	defer unlock()
	if st := s.statusOf(r, *i); !stopped(st.State) {
		writeErr(w, 409, "stop the server before removing a mod")
		return
	}
	d, detectErr := s.detection(*i)
	if detectErr != nil {
		writeErr(w, 500, "could not safely detect server profile")
		return
	}
	targetDir := d.Profile.ModDirectory
	if targetDir == "" {
		targetDir = d.Profile.PluginDirectory
	}
	if targetDir == "" {
		writeErr(w, 422, "this server profile has no recognized mod or plugin directory")
		return
	}
	if err := mc.RemoveJarFrom(i.Dir, targetDir, req.Name); err != nil {
		writeErr(w, 422, plainFileError(err, "could not remove the mod file; check that the panel can write to the mods folder"))
		return
	}
	s.Audit.Log(c.User, "mods.remove", i.ID, "ok", req.Name)
	st := s.statusOf(r, *i)
	writeJSON(w, 200, map[string]any{"ok": true, "restartNeeded": st.State == "active"})
}

// ---- players ----

func (s *Server) playersOf(r *http.Request, i config.Instance) map[string]any {
	return s.playersCtx(r.Context(), i)
}

func (s *Server) playersCtx(c context.Context, i config.Instance) map[string]any {
	d, detectErr := s.detection(i)
	logPlayers := []string{}
	mcVersion := ""
	if detectErr == nil {
		mcVersion = d.MinecraftVersion
		if lines, err := mc.TailLog(i.Dir, i.LogFile, 1000); err == nil {
			logPlayers = profiles.ParseRecentPlayers(lines, d.Profile)
		}
	}
	out := map[string]any{"online": nil, "reachable": false, "livePlayers": []bridge.Player{}, "bridgeFresh": false, "logPlayers": logPlayers, "profileId": d.Profile.ID, "tier": d.Tier, "mcVersion": mcVersion}
	if st := s.statusCtx(c, i); st.State == "active" {
		s.bridgeMu.RLock()
		hb, ok := s.bridgeData[i.ID]
		s.bridgeMu.RUnlock()
		if ok && time.Since(hb.SentAt) <= 20*time.Second {
			names := make([]string, 0, len(hb.Players))
			for _, p := range hb.Players {
				names = append(names, p.Name)
			}
			out["online"] = map[string]any{"online": hb.Online, "max": hb.MaxPlayers, "sample": names}
			out["livePlayers"] = hb.Players
			out["reachable"] = true
			out["bridgeFresh"] = true
			return out
		}
		ping := s.Ping
		if ping == nil {
			ping = mc.PingServer
		}
		ctx, cancel := context.WithTimeout(c, 5*time.Second)
		defer cancel()
		if p, err := ping(ctx, "127.0.0.1", mc.ServerPort(i.Dir)); err == nil {
			out["online"], out["reachable"] = p, true
		}
	}
	return out
}

func (s *Server) players(w http.ResponseWriter, r *http.Request, _ ctx) {
	i := s.inst(w, r)
	if i == nil {
		return
	}
	o := s.playersOf(r, *i)
	o["whitelist"] = mc.NamedList(i.Dir, "whitelist.json")
	o["ops"] = mc.NamedList(i.Dir, "ops.json")
	o["known"] = mc.NamedList(i.Dir, "usercache.json")
	o["simulated"] = s.Cfg.Dev
	if live, ok := mc.LivePositions(i.Dir); ok && o["bridgeFresh"] != true {
		o["bridgeFresh"], o["livePlayers"] = true, live
	}
	writeJSON(w, 200, o)
}

// ---- live log (read-only SSE; polls the file only while a viewer is connected) ----

func (s *Server) logStream(w http.ResponseWriter, r *http.Request, _ ctx) {
	i := s.inst(w, r)
	if i == nil {
		return
	}
	fl, ok := w.(http.Flusher)
	if !ok {
		writeErr(w, 500, "streaming unsupported")
		return
	}
	if s.streams.Add(1) > 5 {
		s.streams.Add(-1)
		writeErr(w, 429, "too many live log viewers")
		return
	}
	defer s.streams.Add(-1)
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("X-Accel-Buffering", "no")
	fmt.Fprint(w, ": ok\n\n")
	fl.Flush()
	ctx2, cancel := context.WithTimeout(r.Context(), 30*time.Minute)
	defer cancel()
	done := make(chan struct{})
	defer func() { cancel(); <-done }()
	go func() {
		defer close(done)
		t := time.NewTicker(streamCheck)
		defer t.Stop()
		for {
			select {
			case <-s.shutdownChan():
				cancel()
				return
			case <-ctx2.Done():
				return
			case <-t.C:
				if !s.stillAllowed(r, "operate") {
					cancel()
					return
				}
			}
		}
	}()
	mc.Follow(ctx2, i.Dir, i.LogFile, func(ls []string) bool {
		if !s.stillAllowed(r, "operate") {
			return false
		}
		for _, l := range ls {
			if len(l) > 2000 {
				l = l[:2000]
			}
			fmt.Fprintf(w, "data: %s\n\n", strings.ReplaceAll(l, "\n", " "))
		}
		fl.Flush()
		return ctx2.Err() == nil
	})
}

// ---- inventory & console ----

func (s *Server) inventory(w http.ResponseWriter, r *http.Request, c ctx) {
	i := s.inst(w, r)
	if i == nil {
		return
	}
	if !mc.ValidUUID(r.PathValue("uuid")) {
		writeErr(w, 404, "invalid player id")
		return
	}
	d, detectErr := s.detection(*i)
	if detectErr != nil {
		writeErr(w, 500, "could not safely detect server profile")
		return
	}
	if !readableInventory(d.MinecraftVersion) {
		writeErr(w, 422, "read-only inventory is not supported for this Minecraft version")
		return
	}
	var err error
	iv, live := mc.LiveInventory(i.Dir, r.PathValue("uuid"))
	if !live {
		iv, err = mc.ReadInventory(i.Dir, r.PathValue("uuid"))
	}
	if err != nil {
		writeErr(w, 404, plainFileError(err, "could not read this player's saved data"))
		return
	}
	s.Audit.Log(c.User, "inventory.view", i.ID, "ok", r.PathValue("uuid"))
	writeJSON(w, 200, iv)
}

// slotCommand picks the slot command a release understands. It reports false for
// an unrecognised version, so the caller does not guess.
func slotCommand(name string) (mc.OldCommand, bool) {
	v := mcversion.Parse(name)
	switch {
	case !v.Known:
		return mc.ItemReplace, false
	case v.AtLeast(17, 0):
		return mc.ItemReplace, true
	case v.AtLeast(13, 0):
		return mc.ReplaceItem, true
	}
	return mc.ReplaceItemSlot, true
}

// readableInventory checks for 1.8 or newer (including year versions such as
// 26.1), where items carry text ids. 1.7 and older use numeric item ids and are
// not supported.
func readableInventory(v string) bool { return mcversion.Parse(v).AtLeast(8, 0) }

func (s *Server) console(w http.ResponseWriter, r *http.Request, c ctx) {
	i := s.inst(w, r)
	if i == nil {
		return
	}
	var req struct {
		Command string `json:"command"`
		Confirm bool   `json:"confirm"`
	}
	if !decode(w, r, &req) {
		return
	}
	line := strings.TrimPrefix(strings.TrimSpace(req.Command), "/")
	d, detectErr := s.detection(*i)
	if detectErr != nil {
		writeErr(w, 500, "could not safely detect server profile")
		return
	}
	ok, high := profiles.CheckCommand(d.Profile, line)
	logged := line
	// The owner may run any single-line Minecraft command, after confirming it.
	if !ok && c.Role == "owner" && line != "" && len(line) <= 1000 && strings.IndexFunc(line, unicode.IsControl) < 0 {
		ok, high = true, true
		// Free-form commands can carry passwords: log only the command name,
		// except player management where who was banned or opped matters.
		name, _, _ := strings.Cut(line, " ")
		logged = name + " [rest not logged]"
		switch strings.ToLower(name) {
		case "ban", "ban-ip", "pardon", "pardon-ip", "op", "deop", "kick", "whitelist":
			logged = line
		}
	}
	if !ok {
		s.Audit.Log(c.User, "console", i.ID, "denied", "not allow-listed")
		writeErr(w, 422, "that command is not allowed. Allowed: list, say, save-all, whitelist, kick, time set, weather, difficulty")
		return
	}
	if high && !req.Confirm {
		confirmNeeded(w, "console.high_risk")
		return
	}
	if st := s.statusOf(r, *i); st.State != "active" {
		writeErr(w, 409, "the server is not running")
		return
	}
	send := s.Send
	if send == nil {
		send = func(i config.Instance, l string) error {
			if i.CommandFifo == "" {
				return errors.New("console input is not configured for this server (commandFifo)")
			}
			return mc.SendFIFO(i.CommandFifo, l)
		}
	}
	if err := send(*i, line); err != nil {
		s.Audit.Log(c.User, "console", i.ID, "failed", logged)
		writeErr(w, 502, plainFileError(err, "could not send the command to the server"))
		return
	}
	s.Audit.Log(c.User, "console", i.ID, "ok", logged)
	writeJSON(w, 200, map[string]bool{"ok": true})
}

// backupLockWait is how long a timer backup waits for a busy server.
var backupLockWait = time.Minute

// BackupServer runs one Restic backup plus retention for a configured server without an HTTP
// request. It is used by the `mcpanel backup` command (for a systemd timer). It refuses to run
// unless the service is confirmed inactive, exactly like the API route.
func (s *Server) BackupServer(ctx context.Context, id, actor string) (string, error) {
	var inst *config.Instance
	for _, i := range s.instances() {
		if i.ID == id {
			c := i
			inst = &c
			break
		}
	}
	if inst == nil {
		return "", errors.New("unknown server id")
	}
	// Held until the backup is done, so the panel cannot start the server meanwhile.
	// Short jobs get a moment to finish, so a timer backup is not lost to them.
	unlock, err := s.tryLockServer(inst.ID)
	for deadline := time.Now().Add(backupLockWait); errors.Is(err, errServerBusy) && time.Now().Before(deadline) && ctx.Err() == nil; {
		time.Sleep(250 * time.Millisecond)
		unlock, err = s.tryLockServer(inst.ID)
	}
	if err != nil {
		return "", fmt.Errorf("backup not started: %w", err)
	}
	defer unlock()
	if st := s.statusCtx(ctx, *inst); !stopped(st.State) {
		return "", errors.New("server must be confirmed stopped before a consistent backup (state: " + st.State + ")")
	}
	client, err := s.resticClient()
	if err != nil {
		return "", errors.New("restic is not configured")
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Hour)
	defer cancel()
	release, err := s.repoLock(ctx, false, false)
	if err != nil {
		return "", err
	}
	defer release()
	b, err := client.Backup(ctx, inst.Dir, serverTags(*inst)...)
	if err != nil {
		log.Printf("backup of %s: %v", inst.ID, err)
		s.Audit.Log(actor, "backup.create", inst.ID, "failed", "Restic backup failed")
		return "", errors.New(backupFailureMessage(err))
	}
	if err := s.retain(ctx, client, *inst); err != nil {
		log.Printf("restic operation failed: %v", err)
		s.Audit.Log(actor, "backup.retention", inst.ID, "failed", "Restic retention/prune failed")
		return b.Snapshot.ShortID, errors.New("backup created but retention failed")
	}
	if err := s.Store.RecordBackup(inst.ID, b.Snapshot.ID, b.Snapshot, b.Snapshot.Time); err != nil {
		s.Audit.Log(actor, "backup.index", inst.ID, "failed", "metadata index failed")
	}
	s.Audit.Log(actor, "backup.create", inst.ID, "ok", b.Snapshot.ShortID)
	return b.Snapshot.ShortID, nil
}

func backupFailureMessage(err error) string {
	if strings.Contains(err.Error(), "permission denied") {
		return "Backup failed: the panel cannot read some server files (permission denied). The service log names them."
	}
	return "Restic backup failed; check the service logs and repository configuration"
}

// safetyBackupMessage explains why a restore stopped before changing anything.
func safetyBackupMessage(err error) string {
	if strings.Contains(err.Error(), "permission denied") {
		return "could not save a safety backup: the panel cannot read some server files (permission denied); nothing was changed"
	}
	return "could not save a safety backup; nothing was changed"
}

func (s *Server) setSlot(w http.ResponseWriter, r *http.Request, c ctx) {
	i := s.inst(w, r)
	if i == nil {
		return
	}
	var req struct {
		Slot  int      `json:"slot"`
		Ender bool     `json:"ender"`
		ID    string   `json:"id"`
		Count int      `json:"count"`
		Path  []int    `json:"path"`    // slot, then positions inside boxes and bundles
		From  *mc.Loc  `json:"from"`    // set for a move
		To    []mc.Loc `json:"to"`      // targets of a move; count is the amount for each
		All   bool     `json:"collect"` // gather identical items onto From
	}
	if !decode(w, r, &req) {
		return
	}
	if !mc.ValidUUID(r.PathValue("uuid")) {
		writeErr(w, 404, "invalid player id")
		return
	}
	uuid := r.PathValue("uuid")
	// Held until the edit is done, so no start, backup or restore can overlap it.
	unlock := s.busy(w, i.ID)
	if unlock == nil {
		return
	}
	defer unlock()
	if len(req.Path) == 0 {
		req.Path = []int{req.Slot}
	}
	online, answered := mc.PlayerOnline(i.Dir, uuid)
	var err error
	to := mc.Loc{Ender: req.Ender, Path: req.Path}
	backups := filepath.Join(s.Cfg.DataDir, "playerdata-backups", i.ID)
	if req.From != nil && len(req.To) == 0 && !req.All {
		req.To = []mc.Loc{to}
	}
	how := mc.ItemReplace
	if online {
		d, derr := s.detection(*i)
		var known bool
		if derr == nil {
			how, known = slotCommand(d.MinecraftVersion)
		}
		if !known {
			writeErr(w, 409, mcversion.ErrUnknown.Error())
			return
		}
	}
	// Moving, splitting and collecting work on 1.13+ while online (plain items only
	// before 1.17); on 1.12 the player must disconnect. One slot can be set on any.
	if !s.anyArmor() && !req.All {
		if req.From == nil {
			if req.Count > 0 && armorSlot(to) && !fits(to.Path[0], req.ID) {
				writeErr(w, 409, errArmor.Error())
				return
			}
		} else if armorSlot(*req.From) || slices.ContainsFunc(req.To, armorSlot) {
			iv, live := mc.LiveInventory(i.Dir, uuid)
			if !online || !live {
				iv, err = mc.ReadInventory(i.Dir, uuid)
			}
			if err == nil {
				err = checkArmorMove(iv, *req.From, req.To)
			}
			if err != nil {
				writeErr(w, 409, plainFileError(err, "could not read this player's inventory; nothing was changed"))
				return
			}
		}
	}
	switch {
	case online && req.All && req.From != nil:
		err = mc.CollectLive(i.Dir, uuid, *req.From, how)
	case online && req.From != nil:
		// the server can only move a whole stack to one empty slot
		if len(req.To) == 1 && req.Count == 0 {
			err = mc.MoveSlot(i.Dir, uuid, *req.From, req.To[0], how)
		} else {
			err = mc.SpreadLive(i.Dir, uuid, *req.From, req.To, req.Count, how)
		}
	case online && len(req.Path) > 1:
		err = errors.New("disconnect from the game to edit inside boxes and bundles")
	case online:
		err = mc.SetSlot(i.Dir, uuid, req.Path[0], req.Ender, req.ID, req.Count, how)
	case !answered && !stopped(s.statusOf(r, *i).State):
		err = errors.New("cannot tell whether the player is online (RCON did not answer; is the server stopped?)")
	case req.From != nil && req.All:
		err = mc.CollectFile(i.Dir, uuid, *req.From, backups)
	case req.From != nil:
		if req.Count == 0 {
			err = mc.MoveFile(i.Dir, uuid, *req.From, req.To[0], backups)
		} else {
			err = mc.SpreadFile(i.Dir, uuid, *req.From, req.To, req.Count, backups)
		}
	default:
		err = mc.EditFile(i.Dir, uuid, mc.Edit{Ender: req.Ender, Path: req.Path, ID: req.ID, Count: req.Count}, backups)
	}
	if err != nil {
		s.Audit.Log(c.User, "inventory.edit", i.ID, "error", uuid)
		writeErr(w, 409, plainFileError(err, "could not save the player's inventory; nothing was changed"))
		return
	}
	s.Audit.Log(c.User, "inventory.edit", i.ID, "ok", uuid)
	w.WriteHeader(204)
}

func (s *Server) modToggle(w http.ResponseWriter, r *http.Request, c ctx) {
	i := s.inst(w, r)
	if i == nil {
		return
	}
	var req nameReq
	if !decode(w, r, &req) {
		return
	}
	if !mc.ValidJarName(strings.TrimSuffix(req.Name, ".disabled")) {
		writeErr(w, 422, "invalid mod file name")
		return
	}
	unlock := s.busy(w, i.ID)
	if unlock == nil {
		return
	}
	defer unlock()
	if st := s.statusOf(r, *i); !stopped(st.State) {
		writeErr(w, 409, "stop the server before turning a mod on or off")
		return
	}
	d, detectErr := s.detection(*i)
	if detectErr != nil {
		writeErr(w, 500, "could not safely detect server profile")
		return
	}
	targetDir := d.Profile.ModDirectory
	if targetDir == "" {
		targetDir = d.Profile.PluginDirectory
	}
	if targetDir == "" {
		writeErr(w, 422, "this server profile has no recognized mod or plugin directory")
		return
	}
	if err := mc.ToggleJar(i.Dir, targetDir, req.Name); err != nil {
		writeErr(w, 422, plainFileError(err, "could not rename the mod file; check that the panel can write to the mods folder"))
		return
	}
	s.Audit.Log(c.User, "mods.toggle", i.ID, "ok", req.Name)
	st := s.statusOf(r, *i)
	writeJSON(w, 200, map[string]any{"ok": true, "restartNeeded": st.State == "active"})
}

// leftOutNote records which outside shortcuts a restore did not bring back.
func leftOutNote(id string, leftOut []string) string {
	if len(leftOut) == 0 {
		return ""
	}
	log.Printf("restore of %s left out shortcuts that point outside the server folder: %q", id, leftOut)
	shown := leftOut[:min(len(leftOut), 5)]
	return fmt.Sprintf(" left out %d outside shortcut(s): %q", len(leftOut), shown)
}
