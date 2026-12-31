package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"mcpanel/internal/config"
	"mcpanel/internal/store"
)

// Panel-created server metadata is now stored in SQLite. Existing instances.json is
// imported once and retained as a recovery copy; config-file servers stay read-only.
func (s *Server) LoadManaged() error {
	b, found, err := s.Store.GetSetting("managed_instances")
	if err != nil {
		return err
	}
	if !found {
		legacyPath := filepath.Join(s.Cfg.DataDir, "instances.json")
		legacy, readErr := os.ReadFile(legacyPath)
		if readErr == nil {
			b = legacy
		} else if !os.IsNotExist(readErr) {
			return readErr
		}
		if len(b) == 0 {
			b = []byte("[]")
		}
	}
	var list []config.Instance
	if err := json.Unmarshal(b, &list); err != nil {
		return err // do not silently discard malformed legacy or database entries
	}
	for n := range list {
		list[n].Managed = true
		if err := config.ValidateInstance(list[n]); err != nil {
			return err // retain the source data and require an operator to resolve it
		}
	}
	if err := validateServerUniqueness(s.Cfg.Instances, list); err != nil {
		return err
	}
	records, err := s.serverRecords(list)
	if err != nil {
		return err
	}
	if err := s.Store.SaveManagedInstances(list, records); err != nil {
		return err
	}
	s.imu.Lock()
	s.managed = list
	s.imu.Unlock()
	return nil
}

func (s *Server) serverRecords(managed []config.Instance) ([]store.ServerRecord, error) {
	records := make([]store.ServerRecord, 0, len(s.Cfg.Instances)+len(managed))
	for _, i := range s.Cfg.Instances {
		b, err := json.Marshal(i)
		if err != nil {
			return nil, err
		}
		records = append(records, store.ServerRecord{ID: i.ID, Name: i.Name, Unit: i.Unit, Directory: i.Dir, Source: "config", Metadata: json.RawMessage(b)})
	}
	for _, i := range managed {
		b, err := json.Marshal(i)
		if err != nil {
			return nil, err
		}
		records = append(records, store.ServerRecord{ID: i.ID, Name: i.Name, Unit: i.Unit, Directory: i.Dir, Source: "managed", Metadata: json.RawMessage(b)})
	}
	return records, nil
}

func (s *Server) saveManaged(list []config.Instance) error {
	for n := range list {
		list[n].Managed = true
	}
	records, err := s.serverRecords(list)
	if err != nil {
		return err
	}
	return s.Store.SaveManagedInstances(list, records)
}

// validateServerUniqueness checks the combined config-file and SQLite-managed
// inventory before any database rows or in-memory state are changed. SQLite has
// unique indexes too, but detecting collisions here gives operators a useful,
// stable configuration error instead of a partial startup failure.
func validateServerUniqueness(configured, managed []config.Instance) error {
	ids := make(map[string]bool, len(configured)+len(managed))
	units := make(map[string]bool, len(configured)+len(managed))
	dirs := make(map[string]bool, len(configured)+len(managed))
	for _, instance := range append(append([]config.Instance{}, configured...), managed...) {
		dir := filepath.Clean(instance.Dir)
		if ids[instance.ID] || units[instance.Unit] || dirs[dir] {
			return fmt.Errorf("server inventory contains a duplicate id, systemd unit, or directory (server %q)", instance.ID)
		}
		ids[instance.ID] = true
		units[instance.Unit] = true
		dirs[dir] = true
	}
	return nil
}

// instances returns a copy of every server: config-file ones first, then SQLite-managed ones.
func (s *Server) instances() []config.Instance {
	s.imu.RLock()
	defer s.imu.RUnlock()
	out := make([]config.Instance, 0, len(s.Cfg.Instances)+len(s.managed))
	out = append(out, s.Cfg.Instances...)
	return append(out, s.managed...)
}

// mkdirAllNoSymlink creates a configured directory hierarchy one component at a time.
// It rejects symlinked or non-directory components rather than following them.
func mkdirAllNoSymlink(path string, mode os.FileMode) error {
	if !filepath.IsAbs(path) || filepath.Clean(path) != path {
		return errors.New("directory path must be a clean absolute path")
	}
	current := string(filepath.Separator)
	parts := strings.Split(strings.TrimPrefix(path, current), current)
	for _, part := range parts {
		if part == "" {
			continue
		}
		current = filepath.Join(current, part)
		st, err := os.Lstat(current)
		if os.IsNotExist(err) {
			if err = os.Mkdir(current, mode); err != nil && !os.IsExist(err) {
				return err
			}
			st, err = os.Lstat(current)
		}
		if err != nil {
			return err
		}
		if st.Mode()&os.ModeSymlink != 0 || !st.IsDir() {
			return fmt.Errorf("directory path component %q is not a real directory", current)
		}
	}
	return nil
}

var nameRe = regexp.MustCompile(`^[^\x00-\x1f]{1,60}$`)

func (s *Server) instCreate(w http.ResponseWriter, r *http.Request, c ctx) {
	if s.Cfg.InstancesRoot == "" {
		writeErr(w, 409, "creating servers is off. Set instancesRoot in the config file to enable it.")
		return
	}
	var req struct {
		ID, Name, MCVersion, Unit string
		Install                   *installReq
	}
	if !decode(w, r, &req) {
		return
	}
	if req.Unit == "" {
		req.Unit = "minecraft-" + req.ID + ".service"
	}
	i := config.Instance{ID: req.ID, Name: strings.TrimSpace(req.Name), Unit: req.Unit, Dir: filepath.Join(s.Cfg.InstancesRoot, req.ID),
		LogFile: "logs/latest.log", MCVersion: req.MCVersion, Loader: "", Managed: true}
	if err := config.ValidateInstance(i); err != nil || !nameRe.MatchString(i.Name) {
		writeErr(w, 422, "check the server details: id (a-z, 0-9, dashes), name, and optional Minecraft version override")
		return
	}
	var got serverFile
	if req.Install != nil {
		if req.Install.Type == "" {
			req.Install.Type = "fabric"
		}
		i.Unit, i.Loader, i.CommandFifo = "mcserver@"+i.ID+".service", req.Install.Type, "/run/mcserver-"+i.ID+".stdin"
		if err := s.checkInstall(i.MCVersion, *req.Install, ""); err != nil {
			writeErr(w, 422, err.Error())
			return
		}
		var err error
		if got, err = s.prepare(r.Context(), req.Install.Type, i.MCVersion); err == nil {
			got, err = chooseJava(got, req.Install.Java)
		}
		if err != nil {
			got.cleanup()
			writeErr(w, 502, err.Error())
			return
		}
		defer got.cleanup()
	}
	s.imu.Lock()
	defer s.imu.Unlock()
	for _, x := range append(append([]config.Instance{}, s.Cfg.Instances...), s.managed...) {
		if x.ID == i.ID || x.Unit == i.Unit || x.Dir == i.Dir {
			writeErr(w, 409, "a server with that id, service or folder already exists")
			return
		}
	}
	if err := mkdirAllNoSymlink(s.Cfg.InstancesRoot, 0o750); err != nil {
		writeErr(w, 500, "configured server root is unavailable or contains a symlink")
		return
	}
	// A removed server leaves its folder behind. When installing again under the same id,
	// keep the old files under another name. Ids cannot contain dots, so it never clashes.
	if req.Install != nil {
		if st, err := os.Lstat(i.Dir); err == nil && st.IsDir() {
			if err := os.Rename(i.Dir, i.Dir+".old-"+time.Now().Format("20060102-150405.000")); err != nil {
				writeErr(w, 500, "could not set the old server folder aside")
				return
			}
		}
	}
	if err := os.Mkdir(i.Dir, 0o750); err != nil {
		if os.IsExist(err) {
			writeErr(w, 409, "server directory already exists; it was not modified")
		} else {
			writeErr(w, 500, "could not create the server folder")
		}
		return
	}
	for _, d := range []string{"logs"} {
		if err := os.Mkdir(filepath.Join(i.Dir, d), 0o750); err != nil {
			writeErr(w, 500, "could not create the server folder")
			return
		}
	}
	if req.Install != nil {
		if err := s.writeServerFiles(i, *req.Install, got); err != nil {
			_ = os.RemoveAll(i.Dir) // created by this request
			writeErr(w, 500, "could not write the server files")
			return
		}
	}
	next := append(append([]config.Instance{}, s.managed...), i)
	if err := s.saveManaged(next); err != nil {
		writeErr(w, 500, "could not save the server list")
		return
	}
	s.managed = next
	s.Audit.Log(c.User, "instance.create", i.ID, "ok", i.Unit)
	writeJSON(w, 201, map[string]string{"id": i.ID})
}

func (s *Server) instUpdate(w http.ResponseWriter, r *http.Request, c ctx) {
	var req struct {
		Name        *string `json:"name"`
		MCVersion   *string `json:"mcVersion"`
		LogFile     *string `json:"logFile"`
		CommandFifo *string `json:"commandFifo"`
		BackupKeep  *int    `json:"backupKeep"`
	}
	if !decode(w, r, &req) {
		return
	}
	id := r.PathValue("id")
	s.imu.Lock()
	defer s.imu.Unlock()
	for k := range s.managed {
		if s.managed[k].ID != id {
			continue
		}
		n := s.managed[k]
		if req.Name != nil {
			n.Name = strings.TrimSpace(*req.Name)
		}
		if req.MCVersion != nil {
			n.MCVersion = *req.MCVersion
		}
		if req.LogFile != nil {
			n.LogFile = *req.LogFile
		}
		if req.CommandFifo != nil {
			n.CommandFifo = *req.CommandFifo
		}
		if req.BackupKeep != nil {
			n.BackupKeep = *req.BackupKeep
		}
		if err := config.ValidateInstance(n); err != nil || !nameRe.MatchString(n.Name) {
			writeErr(w, 422, "invalid settings: "+strings.TrimPrefix(errString(err), "config: "))
			return
		}
		next := append([]config.Instance{}, s.managed...)
		next[k] = n
		if err := s.saveManaged(next); err != nil {
			writeErr(w, 500, "could not save the server list")
			return
		}
		s.managed = next
		s.Audit.Log(c.User, "instance.update", id, "ok", "")
		writeJSON(w, 200, map[string]bool{"ok": true})
		return
	}
	for _, x := range s.Cfg.Instances {
		if x.ID == id {
			writeErr(w, 403, "this server is defined in the config file and can only be changed there")
			return
		}
	}
	writeErr(w, 404, "unknown server instance")
}

func errString(err error) string {
	if err == nil {
		return "name must be 1-60 characters"
	}
	return err.Error()
}

// instDelete only removes the server from the panel. Its files, worlds and backups stay on disk.
func (s *Server) instDelete(w http.ResponseWriter, r *http.Request, c ctx) {
	var req struct {
		Confirm     bool `json:"confirm"`
		DeleteFiles bool `json:"deleteFiles"`
	}
	if !decode(w, r, &req) {
		return
	}
	id := r.PathValue("id")
	i := s.inst(w, r)
	if i == nil {
		return
	}
	if !i.Managed {
		writeErr(w, 403, "this server is defined in the config file and can only be removed there")
		return
	}
	if !req.Confirm {
		confirmNeeded(w, "instance.delete")
		return
	}
	unlock := s.busy(w, i.ID)
	if unlock == nil {
		return
	}
	defer unlock()
	if st := s.statusOf(r, *i); st.State == "active" || st.State == "activating" {
		writeErr(w, 409, "stop the server before removing it")
		return
	}
	s.imu.Lock()
	defer s.imu.Unlock()
	next := []config.Instance{}
	var record config.Instance
	for _, x := range s.managed {
		if x.ID != id {
			next = append(next, x)
		} else {
			record = x
		}
	}
	// Trash only a folder the panel made: exactly <instancesRoot>/<id>. It is moved
	// first, so a failure leaves the server listed.
	trashID := ""
	if req.DeleteFiles && s.Cfg.InstancesRoot != "" && filepath.Clean(i.Dir) == filepath.Join(s.Cfg.InstancesRoot, id) {
		got, err := s.trashMove(i.Dir, trashItem{Kind: "server", Server: id, Name: i.Name, By: c.User, Record: &record})
		if err != nil {
			s.Audit.Log(c.User, "instance.delete", id, "failed", "could not move files to the trash")
			writeErr(w, 409, trashFailed)
			return
		}
		trashID = got
	}
	if err := s.saveManaged(next); err != nil {
		if trashID != "" {
			s.trashUndo(trashID)
		}
		writeErr(w, 500, "could not save the server list")
		return
	}
	s.managed = next
	if trashID != "" {
		s.Audit.Log(c.User, "instance.delete", id, "ok", "files trash="+trashID)
		writeJSON(w, 200, map[string]any{"note": "Server removed. Its files are in the trash for 7 days.", "trashId": trashID})
		return
	}
	s.Audit.Log(c.User, "instance.delete", id, "ok", "files kept on disk")
	writeJSON(w, 200, map[string]string{"note": "Removed from the panel. The server's files, worlds and backups were kept on disk."})
}

// ---- custom item textures (drop 16x16 PNGs in <dataDir>/items) ----

var itemRe = regexp.MustCompile(`^([a-z0-9_-]{1,64}\.)?[a-z0-9_]{1,64}\.png$`)

func (s *Server) itemAssets(w http.ResponseWriter, r *http.Request, _ ctx) {
	s.buildPictures()
	out, seen := []string{}, map[string]bool{}
	for _, sub := range []string{"rendered", "items"} {
		es, _ := os.ReadDir(filepath.Join(s.Cfg.DataDir, sub))
		for _, e := range es {
			if e.Type().IsRegular() && itemRe.MatchString(e.Name()) && !seen[e.Name()] {
				seen[e.Name()] = true
				out = append(out, strings.TrimSuffix(e.Name(), ".png"))
			}
		}
	}
	for _, k := range s.fallbackNames() {
		if !seen[k+".png"] {
			seen[k+".png"] = true
			out = append(out, k)
		}
	}
	if i, ok := s.artServer(r); ok {
		for _, k := range s.art(r.Context(), i).set.Keys() {
			if itemRe.MatchString(k+".png") && !seen[k+".png"] {
				out = append(out, k)
			}
		}
	}
	writeJSON(w, 200, out)
}

// itemParts splits "namespace.name.png"; vanilla items have no namespace in the file name.
func itemParts(file string) (string, string) {
	id := strings.TrimSuffix(file, ".png")
	if ns, name, mod := strings.Cut(id, "."); mod {
		return ns, name
	}
	return "minecraft", id
}

// artServer is the server named by ?server=, whose game and mod pictures may be used.
func (s *Server) artServer(r *http.Request) (config.Instance, bool) {
	for _, i := range s.instances() {
		if i.ID == r.URL.Query().Get("server") {
			return i, true
		}
	}
	return config.Instance{}, false
}

func (s *Server) itemAsset(w http.ResponseWriter, r *http.Request, _ ctx) {
	n := r.PathValue("name")
	if !itemRe.MatchString(n) {
		writeErr(w, 404, "not found")
		return
	}
	// Older games colour one white egg in code; the latest release has a picture per egg.
	if strings.HasSuffix(n, "_spawn_egg.png") {
		if f, err := s.fallbackPicture(n); err == nil {
			defer f.Close()
			if fi, err := f.Stat(); err == nil && fi.Mode().IsRegular() && fi.Size() <= 256<<10 {
				w.Header().Set("Content-Type", "image/png")
				http.ServeContent(w, r, n, fi.ModTime(), f)
				return
			}
		}
	}
	f, err := os.Open(filepath.Join(s.Cfg.DataDir, "rendered", n))
	if err != nil {
		// Not drawn from a model: a cube made from the block's textures beats a flat face.
		if i, ok := s.artServer(r); ok {
			ns, name := itemParts(n)
			if b, ok := s.art(r.Context(), i).set.Cube(ns, name); ok {
				w.Header().Set("Content-Type", "image/png")
				w.Header().Set("Cache-Control", "private, max-age=300")
				_, _ = w.Write(b)
				return
			}
		}
		f, err = os.Open(filepath.Join(s.Cfg.DataDir, "items", n))
	}
	if err != nil {
		// No uploaded or drawn picture: use the server's own texture.
		if i, ok := s.artServer(r); ok {
			ns, name := itemParts(n)
			if b, ok := s.art(r.Context(), i).set.Icon(ns, name); ok {
				w.Header().Set("Content-Type", "image/png")
				w.Header().Set("Cache-Control", "private, max-age=300")
				_, _ = w.Write(b)
				return
			}
		}
		if f, err = s.fallbackPicture(n); err != nil {
			writeErr(w, 404, "not found")
			return
		}
	}
	defer f.Close()
	if fi, err := f.Stat(); err != nil || !fi.Mode().IsRegular() || fi.Size() > 256<<10 {
		writeErr(w, 404, "not found")
		return
	}
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "private, max-age=3600")
	http.ServeContent(w, r, n, mtime(f), f)
}
