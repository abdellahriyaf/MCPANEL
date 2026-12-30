package api

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"mcpanel/internal/config"
	"mcpanel/internal/curseforge"
	"mcpanel/internal/mc"
)

var cfKeyRe = regexp.MustCompile(`^[\x21-\x7e]{20,128}$`)

// The key is kept in the panel's private folder and is never sent back to the browser.
func (s *Server) cfKey() string {
	b, _ := os.ReadFile(filepath.Join(s.Cfg.DataDir, "curseforge.key"))
	return strings.TrimSpace(string(b))
}

func (s *Server) cfClient() *curseforge.Client {
	if s.CurseForge != nil {
		return s.CurseForge
	}
	return curseforge.New()
}

func (s *Server) cfStatus(w http.ResponseWriter, _ *http.Request, _ ctx) {
	writeJSON(w, 200, map[string]bool{"configured": s.cfKey() != ""})
}

func (s *Server) cfSetKey(w http.ResponseWriter, r *http.Request, c ctx) {
	var req struct {
		Key string `json:"key"`
	}
	if !decode(w, r, &req) {
		return
	}
	key := strings.TrimSpace(req.Key)
	if !cfKeyRe.MatchString(key) {
		writeErr(w, 422, "that does not look like an API key")
		return
	}
	p := filepath.Join(s.Cfg.DataDir, "curseforge.key")
	_ = os.Remove(p)
	if err := os.WriteFile(p, []byte(key), 0o600); err != nil {
		writeErr(w, 500, "could not save the key")
		return
	}
	s.Audit.Log(c.User, "curseforge.key", "", "ok", "")
	writeJSON(w, 200, map[string]bool{"configured": true})
}

// cfClasses are CurseForge's section ids for Minecraft.
var cfClasses = map[string]int{"mod": 6, "plugin": 5, "datapack": 6945, "modpack": 4471, "map": 17}

// cfTarget returns the server's detected version, loader and mod folder.
func (s *Server) cfTarget(w http.ResponseWriter, i *config.Instance, kind string) (version, loader, dir string, ok bool) {
	d, err := s.detection(*i)
	if err == nil && d.MinecraftVersion != "" {
		switch kind {
		case "mod":
			loader, dir, ok = d.Loader, d.Profile.ModDirectory, d.Profile.ModDirectory != ""
		case "modpack":
			loader, ok = d.Loader, d.Profile.ModDirectory != ""
		case "plugin":
			dir, ok = d.Profile.PluginDirectory, d.Profile.PluginDirectory != ""
		case "datapack":
			if datapacksAvailable(d.MinecraftVersion) {
				dir, ok = datapackDir(i.Dir), true
			}
		case "map":
			ok = true
		}
	}
	if !ok {
		writeErr(w, 422, "this server's loader and Minecraft version do not support this kind of content")
		return
	}
	return d.MinecraftVersion, loader, dir, true
}

func (s *Server) cfSearch(w http.ResponseWriter, r *http.Request, _ ctx) {
	i := s.inst(w, r)
	if i == nil {
		return
	}
	kind := r.URL.Query().Get("type")
	version, loader, _, ok := s.cfTarget(w, i, kind)
	if !ok {
		return
	}
	q := r.URL.Query().Get("q")
	key := s.cfKey()
	if key == "" || len(q) > 100 {
		writeErr(w, 422, "save your CurseForge API key first")
		return
	}
	sortField := map[string]string{"": "6", "downloads": "6", "popular": "2", "updated": "3", "newest": "11"}[r.URL.Query().Get("sort")]
	category, _ := strconv.Atoi(r.URL.Query().Get("category"))
	index, _ := strconv.Atoi(r.URL.Query().Get("offset"))
	if sortField == "" || category < 0 || index < 0 || index > 1000 {
		writeErr(w, 400, "invalid search filter")
		return
	}
	hits, err := s.cfClient().Search(r.Context(), key, q, version, loader, sortField, cfClasses[kind], category, index)
	if err != nil {
		writeErr(w, 502, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"hits": hits, "mcVersion": version, "loader": loader})
}

func (s *Server) cfInstall(w http.ResponseWriter, r *http.Request, c ctx) {
	i := s.inst(w, r)
	if i == nil {
		return
	}
	var req struct {
		Mod     int    `json:"mod"`
		File    int    `json:"file"` // 0 means newest
		Kind    string `json:"type"`
		Confirm bool   `json:"confirm"`
	}
	if !decode(w, r, &req) {
		return
	}
	if !req.Confirm {
		confirmNeeded(w, "mods.install")
		return
	}
	key := s.cfKey()
	if key == "" || req.Mod < 1 {
		writeErr(w, 422, "save your CurseForge API key first")
		return
	}
	unlock := s.busy(w, i.ID)
	if unlock == nil {
		return
	}
	defer unlock()
	isStopped := func() bool { return stopped(s.statusOf(r, *i).State) }
	if !isStopped() {
		writeErr(w, 409, "stop the server before installing a mod")
		return
	}
	if req.Kind != "mod" && req.Kind != "plugin" && req.Kind != "datapack" && req.Kind != "map" && req.Kind != "modpack" {
		writeErr(w, 422, "this kind of content cannot be installed from the panel")
		return
	}
	version, loader, modDir, ok := s.cfTarget(w, i, req.Kind)
	if !ok {
		return
	}
	stage, err := os.MkdirTemp(s.Cfg.DataDir, ".mod-stage-")
	if err != nil {
		writeErr(w, 500, "could not create private mod staging area")
		return
	}
	defer os.RemoveAll(stage)
	present := map[string]bool{}
	if list, err := mc.ListJars(i.Dir, modDir); err == nil {
		for _, m := range list {
			present[m.Name] = true
		}
	}
	// The chosen mod first, then everything it needs, each once.
	queue, seen, files := []int{req.Mod}, map[int]bool{req.Mod: true}, []string{}
	cf := s.cfClient()
	for n := 0; n < len(queue); n++ {
		var f *curseforge.File
		var err error
		if n == 0 && req.File > 0 {
			var list []curseforge.File
			if list, err = cf.Files(r.Context(), key, queue[n], version, loader); err == nil {
				for k := range list {
					if list[k].ID == req.File {
						f = &list[k]
					}
				}
				if f == nil {
					err = errors.New("that version does not fit this server")
				}
			}
		} else {
			f, err = cf.Latest(r.Context(), key, queue[n], version, loader)
		}
		if err != nil {
			writeErr(w, 422, err.Error())
			return
		}
		required := f.Required()
		if req.Kind == "modpack" {
			required = nil // the pack lists all its mods itself
		}
		for _, id := range required {
			if !seen[id] {
				seen[id] = true
				queue = append(queue, id)
			}
		}
		if len(queue) > 13 {
			writeErr(w, 422, "this mod needs too many other mods to install automatically")
			return
		}
		ext := ".jar"
		if req.Kind == "datapack" || req.Kind == "map" || req.Kind == "modpack" {
			ext = ".zip"
		}
		if !strings.HasSuffix(f.Name, ext) {
			writeErr(w, 422, "this file is not a "+ext+" file")
			return
		}
		if present[f.Name] {
			if n == 0 {
				writeErr(w, 409, "this mod file is already installed")
				return
			}
			continue
		}
		if err := cf.Download(r.Context(), f, stage); err != nil {
			writeErr(w, 422, err.Error())
			return
		}
		files = append(files, f.Name)
	}
	if req.Kind == "map" {
		if len(files) == 0 {
			writeErr(w, 409, "nothing to install")
			return
		}
		backup, ok := s.safetyBackup(w, r, *i)
		if !ok {
			return
		}
		world := "map-" + strconv.Itoa(req.Mod)
		dst, err := mc.SafeJoin(i.Dir, world)
		if err == nil {
			err = unpackWorld(filepath.Join(stage, files[0]), dst)
		}
		if err != nil {
			writeErr(w, 422, err.Error())
			return
		}
		s.Audit.Log(c.User, "mods.install", i.ID, "ok", "map "+world)
		writeJSON(w, 201, map[string]any{"files": []string{world}, "world": world, "preInstallBackup": backup})
		return
	}
	if req.Kind == "modpack" {
		if len(files) == 0 {
			writeErr(w, 409, "nothing to install")
			return
		}
		s.cfModpack(w, r, c, *i, key, version, filepath.Join(stage, files[0]), stage, req.Mod)
		return
	}
	dir, err := mc.ModsDirAt(i.Dir, modDir)
	if err != nil {
		writeErr(w, 500, "mods folder unavailable")
		return
	}
	client, err := s.resticClient()
	if err != nil {
		writeErr(w, 503, "mod installation requires configured Restic backups")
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
		writeErr(w, 502, "could not create pre-install safety backup; no mod was installed")
		return
	}
	if err := s.Store.RecordBackup(i.ID, pre.Snapshot.ID, pre.Snapshot, pre.Snapshot.Time); err != nil {
		log.Printf("backup index: %v", err)
	}
	if !isStopped() {
		writeErr(w, 409, "server state changed after the safety backup; no mod was installed")
		return
	}
	for n, name := range files {
		if err := installStagedJar(stage, name, dir); err != nil {
			for _, done := range files[:n] {
				_ = os.Remove(filepath.Join(dir, done))
			}
			s.Audit.Log(c.User, "mods.install", i.ID, "failed", name+": "+err.Error())
			writeErr(w, 500, "could not install "+name+": "+err.Error())
			return
		}
	}
	s.Audit.Log(c.User, "mods.install", i.ID, "ok", strings.Join(files, ", ")+" (CurseForge "+strconv.Itoa(req.Mod)+", safety backup "+pre.Snapshot.ShortID+")")
	writeJSON(w, 201, map[string]any{"files": files, "preInstallBackup": pre.Snapshot.ShortID})
}

func (s *Server) cfCategories(w http.ResponseWriter, r *http.Request, _ ctx) {
	class := cfClasses[r.URL.Query().Get("type")]
	if class == 0 {
		writeErr(w, 400, "invalid search filter")
		return
	}
	list, err := s.cfClient().Categories(r.Context(), s.cfKey(), class)
	if err != nil {
		writeErr(w, 502, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"categories": list})
}

func (s *Server) cfFiles(w http.ResponseWriter, r *http.Request, _ ctx) {
	i := s.inst(w, r)
	if i == nil {
		return
	}
	version, loader, _, ok := s.cfTarget(w, i, r.URL.Query().Get("type"))
	if !ok {
		return
	}
	mod, _ := strconv.Atoi(r.PathValue("mod"))
	key := s.cfKey()
	if key == "" || mod < 1 {
		writeErr(w, 422, "save your CurseForge API key first")
		return
	}
	cf := s.cfClient()
	list, err := cf.Files(r.Context(), key, mod, version, loader)
	if err != nil {
		writeErr(w, 502, err.Error())
		return
	}
	names := map[int]string{}
	out := []map[string]any{}
	for _, f := range list {
		deps := []map[string]any{}
		for _, d := range f.Deps {
			kind := map[int]string{2: "optional", 3: "required", 5: "incompatible"}[d.Relation]
			if kind == "" {
				continue
			}
			name, seen := names[d.ModID]
			if !seen && len(names) < 15 {
				name = cf.Name(r.Context(), key, d.ModID)
				names[d.ModID] = name
			}
			if name == "" {
				name = "mod " + strconv.Itoa(d.ModID)
			}
			deps = append(deps, map[string]any{"mod": d.ModID, "name": name, "type": kind})
		}
		out = append(out, map[string]any{"id": f.ID, "name": f.Name, "date": f.Date, "channel": map[int]string{1: "release", 2: "beta", 3: "alpha"}[f.ReleaseType], "dependencies": deps})
	}
	writeJSON(w, 200, map[string]any{"files": out})
}
