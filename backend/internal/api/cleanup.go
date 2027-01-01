package api

import (
	"io/fs"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"mcpanel/internal/config"
	"mcpanel/internal/mc"
)

// Cleanup and rebuild. Only direct child folders of instancesRoot that belong to no
// listed server can be deleted here, so config-file servers and Crafty are never touched.

type leftover struct {
	Name  string `json:"name"`
	Bytes int64  `json:"bytes"`
}

func (s *Server) used(dir string) bool {
	for _, i := range s.instances() {
		d := filepath.Clean(i.Dir)
		if d == dir || strings.HasPrefix(d, dir+string(os.PathSeparator)) {
			return true
		}
	}
	return false
}

func (s *Server) leftoverNames() []string {
	out := []string{}
	if s.Cfg.InstancesRoot == "" {
		return out
	}
	entries, _ := os.ReadDir(s.Cfg.InstancesRoot)
	for _, e := range entries {
		if e.IsDir() && e.Name() != trashDir && !s.used(filepath.Join(s.Cfg.InstancesRoot, e.Name())) {
			out = append(out, e.Name())
		}
	}
	return out
}

func (s *Server) leftovers(w http.ResponseWriter, _ *http.Request, _ ctx) {
	out := []leftover{}
	for _, n := range s.leftoverNames() {
		l := leftover{Name: n}
		_ = filepath.WalkDir(filepath.Join(s.Cfg.InstancesRoot, n), func(_ string, d fs.DirEntry, err error) error {
			if err == nil && d.Type().IsRegular() {
				if st, e := d.Info(); e == nil {
					l.Bytes += st.Size()
				}
			}
			return nil
		})
		out = append(out, l)
	}
	writeJSON(w, 200, out)
}

func (s *Server) deleteLeftover(w http.ResponseWriter, r *http.Request, c ctx) {
	var req struct {
		Name    string `json:"name"`
		Confirm bool   `json:"confirm"`
	}
	if !decode(w, r, &req) {
		return
	}
	if !req.Confirm {
		confirmNeeded(w, "instance.delete")
		return
	}
	unlock := s.busyData(w)
	if unlock == nil {
		return
	}
	defer unlock()
	s.imu.Lock()
	defer s.imu.Unlock()
	// The name must be one the server itself found, never a path from the request.
	entries, _ := os.ReadDir(s.Cfg.InstancesRoot)
	for _, e := range entries {
		dir := filepath.Join(s.Cfg.InstancesRoot, e.Name())
		if s.Cfg.InstancesRoot == "" || e.Name() != req.Name || e.Name() == trashDir || !e.IsDir() {
			continue
		}
		for _, i := range append(append(s.Cfg.Instances[:0:0], s.Cfg.Instances...), s.managed...) {
			d := filepath.Clean(i.Dir)
			if d == dir || strings.HasPrefix(d, dir+string(os.PathSeparator)) {
				writeErr(w, 409, "that folder belongs to a listed server")
				return
			}
		}
		id, err := s.trashMove(dir, trashItem{Kind: "leftover", Name: e.Name(), By: c.User})
		if err != nil {
			s.Audit.Log(c.User, "files.cleanup", e.Name(), "failed", "")
			writeErr(w, 409, trashFailed)
			return
		}
		s.Audit.Log(c.User, "files.cleanup", e.Name(), "ok", "trash="+id)
		writeJSON(w, 200, map[string]any{"ok": true, "trashId": id})
		return
	}
	writeErr(w, 404, "no such leftover folder")
}

func (s *Server) deleteWorld(w http.ResponseWriter, r *http.Request, c ctx) {
	i := s.inst(w, r)
	if i == nil {
		return
	}
	var req struct {
		World   string `json:"world"`
		Confirm bool   `json:"confirm"`
	}
	if !decode(w, r, &req) {
		return
	}
	if !req.Confirm {
		confirmNeeded(w, "world.switch")
		return
	}
	unlock := s.busy(w, i.ID)
	if unlock == nil {
		return
	}
	defer unlock()
	if st := s.statusOf(r, *i); st.State != "inactive" && st.State != "failed" {
		writeErr(w, 409, "stop the server before deleting a world")
		return
	}
	worlds, err := mc.ListWorlds(i.Dir)
	if err != nil {
		writeErr(w, 404, "worlds not available")
		return
	}
	for _, x := range worlds {
		if x.Name != req.World || x.Active || x.Name != filepath.Base(x.Name) || x.Name == "." || x.Name == ".." {
			continue
		}
		p := filepath.Join(i.Dir, x.Name)
		if st, err := os.Lstat(p); err != nil || !st.IsDir() {
			break
		}
		id, err := s.trashMove(p, trashItem{Kind: "world", Server: i.ID, Name: x.Name, Path: x.Name, By: c.User, dir: i.Dir})
		if err != nil {
			s.Audit.Log(c.User, "world.delete", i.ID+"/"+x.Name, "failed", "")
			writeErr(w, 409, trashFailed)
			return
		}
		s.Audit.Log(c.User, "world.delete", i.ID+"/"+x.Name, "ok", "trash="+id)
		writeJSON(w, 200, map[string]any{"ok": true, "trashId": id})
		return
	}
	writeErr(w, 409, "only a world that is not active can be deleted")
}

// rebuild installs a different server type, version or Java under the same id. The old
// folder is set aside and shows up in cleanup.
func (s *Server) rebuild(w http.ResponseWriter, r *http.Request, c ctx) {
	var req struct {
		MCVersion string     `json:"mcVersion"`
		Install   installReq `json:"install"`
		Confirm   bool       `json:"confirm"`
	}
	if !decode(w, r, &req) {
		return
	}
	id := r.PathValue("id")
	found := s.inst(w, r)
	if found == nil {
		return
	}
	root := s.Cfg.InstancesRoot
	if !found.Managed || root == "" || filepath.Clean(found.Dir) != filepath.Join(root, id) {
		writeErr(w, 403, "only servers added in the panel can be rebuilt")
		return
	}
	n := *found
	n.MCVersion, n.Loader, n.Unit, n.CommandFifo = req.MCVersion, req.Install.Type, "mcserver@"+id+".service", "/run/mcserver-"+id+".stdin"
	if n.MCVersion == "" || config.ValidateInstance(n) != nil {
		writeErr(w, 422, "choose a Minecraft version")
		return
	}
	if err := s.checkInstall(n.MCVersion, req.Install, id); err != nil {
		writeErr(w, 422, err.Error())
		return
	}
	if !req.Confirm {
		confirmNeeded(w, "instance.delete")
		return
	}
	got, err := s.prepare(r.Context(), req.Install.Type, n.MCVersion)
	if err == nil {
		got, err = chooseJava(got, req.Install.Java)
	}
	if err != nil {
		log.Printf("rebuild %s: prepare: %v", id, err)
		got.cleanup()
		writeErr(w, 502, plainFileError(err, "could not prepare the server download; nothing was changed"))
		return
	}
	defer got.cleanup()
	unlock := s.busy(w, id)
	if unlock == nil {
		return
	}
	defer unlock()
	if st := s.statusOf(r, *found); st.State != "inactive" && st.State != "failed" {
		writeErr(w, 409, "stop the server before rebuilding it")
		return
	}
	s.imu.Lock()
	defer s.imu.Unlock()
	k := -1
	for x := range s.managed {
		if s.managed[x].ID == id {
			k = x
		}
	}
	if k < 0 {
		writeErr(w, 404, "unknown server instance")
		return
	}
	old := n.Dir + ".old-" + time.Now().Format("20060102-150405.000")
	if err := os.Rename(n.Dir, old); err != nil {
		log.Printf("rebuild %s: move old folder: %v", id, err)
		writeErr(w, 500, "could not set the old server folder aside; nothing was changed")
		return
	}
	next := append(s.managed[:0:0], s.managed...)
	next[k] = n
	err = s.writeServerFiles(n, req.Install, got)
	if err == nil {
		err = s.saveManaged(next)
	}
	if err != nil {
		log.Printf("rebuild %s: write new files: %v", id, err)
		if rerr := os.RemoveAll(n.Dir); rerr != nil { // created by this request
			log.Printf("rebuild %s: remove new folder: %v", id, rerr)
		}
		if rerr := os.Rename(old, n.Dir); rerr != nil {
			log.Printf("rebuild %s: put old folder back: %v", id, rerr)
			writeErr(w, 500, "could not rebuild, and the old server folder could not be put back; check the server folder before starting it")
			return
		}
		writeErr(w, 500, "could not rebuild; the old server was put back")
		return
	}
	s.managed = next
	s.Audit.Log(c.User, "instance.rebuild", id, "ok", req.Install.Type+" "+n.MCVersion)
	writeJSON(w, 200, map[string]bool{"ok": true})
}
