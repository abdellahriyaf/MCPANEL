package api

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"unicode/utf8"

	"mcpanel/internal/config"
	"mcpanel/internal/mc"
)

const maxView = 20 << 20

// files lists a folder, shows a text file, or (PUT) saves one inside the server folder.
func (s *Server) files(w http.ResponseWriter, r *http.Request, c ctx) {
	i := s.inst(w, r)
	if i == nil {
		return
	}
	rel := strings.TrimPrefix(filepath.Clean("/"+r.URL.Query().Get("path")), "/")
	// The handle stays on this file or folder even if the path is changed meanwhile.
	f, st, err := mc.OpenInside(i.Dir, "./"+rel, os.O_RDONLY)
	if err != nil {
		writeErr(w, 404, "not found")
		return
	}
	defer f.Close()
	if !st.IsDir() && !st.Mode().IsRegular() {
		writeErr(w, 404, "not found")
		return
	}
	if st.IsDir() && r.Method == http.MethodPut {
		writeErr(w, 400, "not a file")
		return
	}
	if st.IsDir() {
		list, err := f.ReadDir(-1)
		if err != nil {
			writeErr(w, 403, "the panel cannot read this folder")
			return
		}
		slices.SortFunc(list, func(a, b os.DirEntry) int { return strings.Compare(a.Name(), b.Name()) })
		out := []map[string]any{}
		for _, e := range list {
			info, err := e.Info()
			if err == nil {
				out = append(out, map[string]any{"name": e.Name(), "dir": e.IsDir(), "size": info.Size()})
			}
		}
		writeJSON(w, 200, map[string]any{"path": rel, "entries": out})
		return
	}
	// Files can hold passwords, so only the owner reads contents.
	if !perms[c.Role]["config"] {
		writeErr(w, 403, "only the owner can open files")
		return
	}
	if st.Size() > maxView {
		writeErr(w, 413, "file is too large to view (limit 20 MB; download it instead)")
		return
	}
	b, err := io.ReadAll(io.LimitReader(f, maxView))
	if err != nil || !utf8.Valid(b) || strings.ContainsRune(string(b), 0) {
		writeErr(w, 415, "not a text file")
		return
	}
	if r.Method == http.MethodPut {
		resolved, err := os.Readlink(f.Name())
		if err != nil {
			writeErr(w, 404, "not found")
			return
		}
		s.saveFile(w, r, c, i, resolved, rel, b)
		return
	}
	writeJSON(w, 200, map[string]any{"path": rel, "editable": true, "text": string(b)})
}

// replaceFile swaps in new contents in one step, so a crash leaves the old file or the
// new one, never half of either. Mode and group are kept, so the game can still write it.
func replaceFile(p string, b []byte) error {
	// Only replace what could have been written directly.
	old, err := os.OpenFile(p, os.O_WRONLY|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return err
	}
	st, err := old.Stat()
	_ = old.Close()
	if err != nil {
		return err
	}
	sys, ok := st.Sys().(*syscall.Stat_t)
	if !ok || (int(sys.Uid) != os.Geteuid() && st.Mode().Perm()&0o020 == 0) {
		// The new file belongs to the panel; its owner before could no longer write it.
		return os.ErrPermission
	}
	tmp, err := os.CreateTemp(filepath.Dir(p), ".mcpanel-save-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.Write(b)
	if err == nil {
		err = tmp.Chown(-1, int(sys.Gid))
	}
	if err == nil {
		err = tmp.Chmod(st.Mode() & (os.ModePerm | os.ModeSetgid))
	}
	if err == nil {
		err = tmp.Sync()
	}
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	if err := os.Rename(tmp.Name(), p); err != nil {
		return err
	}
	if d, err := os.Open(filepath.Dir(p)); err == nil {
		_ = d.Sync()
		_ = d.Close()
	}
	return nil
}

// saveFile replaces an existing file after copying it to .bak.
func (s *Server) saveFile(w http.ResponseWriter, r *http.Request, c ctx, i *config.Instance, p, rel string, old []byte) {
	var in struct {
		Text string
		Base *string
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4*maxView)).Decode(&in) != nil || len(in.Text) > maxView {
		writeErr(w, 400, "invalid or too large")
		return
	}
	unlock := s.busy(w, i.ID)
	if unlock == nil {
		return
	}
	defer unlock()
	// Read again under the lock: the file may have changed while the request arrived.
	now, err := os.OpenFile(p, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		writeErr(w, 409, "the file changed since you opened it; open it again")
		return
	}
	old, err = io.ReadAll(io.LimitReader(now, maxView))
	now.Close()
	if err != nil {
		writeErr(w, 409, "the file could not be read; open it again")
		return
	}
	if in.Base != nil && *in.Base != string(old) {
		writeErr(w, 409, "the file changed since you opened it; open it again")
		return
	}
	if st := s.statusOf(r, *i); !stopped(st.State) {
		writeErr(w, 409, "stop the server before editing files (the panel sees it as "+st.State+")")
		return
	}
	dir, err := mc.OpenDir(filepath.Dir(p))
	if err != nil {
		writeErr(w, 409, "the folder changed; open the file again")
		return
	}
	defer dir.Close()
	p = dir.Name() + "/" + filepath.Base(p)
	os.Remove(p + ".bak")
	bak, err := os.OpenFile(p+".bak", os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o640)
	if err == nil {
		_, err = bak.Write(old)
		if err == nil {
			err = bak.Sync()
		}
		if cerr := bak.Close(); err == nil {
			err = cerr
		}
	}
	if err == nil {
		err = replaceFile(p, []byte(in.Text))
	}
	if err != nil {
		s.Audit.Log(c.User, "file.save", i.ID, "failed", rel)
		writeErr(w, 403, "could not save: the panel may not have permission to write here")
		return
	}
	s.Audit.Log(c.User, "file.save", i.ID, "ok", rel)
	writeJSON(w, 200, map[string]any{"saved": true})
}

// deleteFiles moves the named entries of one folder inside the server folder to the trash.
func (s *Server) deleteFiles(w http.ResponseWriter, r *http.Request, c ctx) {
	i := s.inst(w, r)
	if i == nil {
		return
	}
	rel := strings.TrimPrefix(filepath.Clean("/"+r.URL.Query().Get("path")), "/")
	names := r.URL.Query()["name"]
	if len(names) == 0 {
		writeErr(w, 400, "nothing selected")
		return
	}
	// Every name is checked before anything is removed.
	for _, n := range names {
		if n == "" || n == "." || n == ".." || strings.ContainsAny(n, "/\x00") {
			writeErr(w, 400, "invalid name")
			return
		}
		if rel == "" && n == "server.properties" {
			writeErr(w, 409, "server.properties cannot be deleted; the panel needs it")
			return
		}
	}
	unlock := s.busy(w, i.ID)
	if unlock == nil {
		return
	}
	defer unlock()
	if st := s.statusOf(r, *i); !stopped(st.State) {
		writeErr(w, 409, "stop the server before deleting files (the panel sees it as "+st.State+")")
		return
	}
	dir, st, err := mc.OpenInside(i.Dir, "./"+rel, os.O_RDONLY)
	if err != nil {
		writeErr(w, 404, "not found")
		return
	}
	defer dir.Close()
	if !st.IsDir() {
		writeErr(w, 400, "not a folder")
		return
	}
	ids := []string{}
	for n, name := range names {
		p := dir.Name() + "/" + name
		target := filepath.Join(rel, name)
		// A link is moved itself and never followed.
		id, err := s.trashMove(p, trashItem{Kind: "files", Server: i.ID, Name: name, Path: target, By: c.User, dir: i.Dir})
		if err != nil {
			s.Audit.Log(c.User, "file.delete", i.ID, "failed", target)
			writeErr(w, 403, fmt.Sprintf("deleted %d of %d; could not move %s to the trash (missing, or the panel may not have permission)", n, len(names), name))
			return
		}
		s.Audit.Log(c.User, "file.delete", i.ID, "ok", target+" trash="+id)
		ids = append(ids, id)
	}
	writeJSON(w, 200, map[string]any{"deleted": len(names), "trashIds": ids})
}
