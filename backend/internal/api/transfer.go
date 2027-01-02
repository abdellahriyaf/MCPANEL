package api

import (
	"archive/zip"
	"io"
	"io/fs"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"mcpanel/internal/mc"
)

const maxUpload = 4 << 30

// inside resolves rel (symlinks included) and refuses anything outside dir.
func inside(dir, rel string) (string, bool) {
	root, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return "", false
	}
	p, err := filepath.EvalSymlinks(filepath.Join(root, filepath.Clean("/"+rel)))
	return p, err == nil && (p == root || strings.HasPrefix(p, strings.TrimSuffix(root, "/")+"/"))
}

func (s *Server) download(w http.ResponseWriter, r *http.Request, c ctx) {
	i := s.inst(w, r)
	if i == nil {
		return
	}
	rel := filepath.Clean("/" + r.URL.Query().Get("path"))
	if names := r.URL.Query()["name"]; len(names) > 0 {
		s.downloadZip(w, r, c, i.ID, i.Dir, rel, names)
		return
	}
	f, st, err := mc.OpenInside(i.Dir, "."+rel, os.O_RDONLY)
	if err != nil {
		writeErr(w, 404, "not found")
		return
	}
	defer f.Close()
	if !st.Mode().IsRegular() {
		writeErr(w, 404, "not found")
		return
	}
	s.Audit.Log(c.User, "file.download", i.ID, "ok", r.URL.Query().Get("path"))
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": filepath.Base(rel)}))
	http.ServeContent(w, r, "", st.ModTime(), f)
}

// downloadZip streams the chosen files and folders of one folder as a zip. Links are left out.
func (s *Server) downloadZip(w http.ResponseWriter, r *http.Request, c ctx, id, dir, rel string, names []string) {
	base, ok := inside(dir, rel)
	root, ok2 := inside(dir, "")
	if !ok || !ok2 {
		writeErr(w, 404, "not found")
		return
	}
	for _, n := range names {
		if n == "" || n == "." || n == ".." || n != filepath.Base(n) {
			writeErr(w, 400, "invalid name")
			return
		}
		if _, err := os.Lstat(filepath.Join(base, n)); err != nil {
			writeErr(w, 404, "not found: "+n)
			return
		}
	}
	file := "files.zip"
	if len(names) == 1 {
		file = names[0] + ".zip"
	}
	s.Audit.Log(c.User, "file.download", id, "ok", rel+": "+strings.Join(names, ", "))
	_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(30 * time.Minute))
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": file}))
	z := zip.NewWriter(w)
	for _, n := range names {
		err := filepath.WalkDir(filepath.Join(base, n), func(p string, d fs.DirEntry, err error) error {
			if err != nil || !d.Type().IsRegular() {
				return r.Context().Err()
			}
			in, err := filepath.Rel(root, p)
			if err != nil {
				return err
			}
			f, st, err := mc.OpenInside(root, in, os.O_RDONLY)
			if err != nil || !st.Mode().IsRegular() {
				return nil
			}
			defer f.Close()
			name, err := filepath.Rel(base, p)
			if err != nil {
				return err
			}
			out, err := z.CreateHeader(&zip.FileHeader{Name: filepath.ToSlash(name), Method: zip.Deflate, Modified: st.ModTime()})
			if err != nil {
				return err
			}
			_, err = io.Copy(out, f)
			return err
		})
		if err != nil {
			// Abort so the browser reports a failed download, not a complete-looking zip.
			panic(http.ErrAbortHandler)
		}
	}
	if z.Close() != nil {
		panic(http.ErrAbortHandler)
	}
}

// upload adds a new file. It never replaces one and never leaves a partial file under the real name.
func (s *Server) upload(w http.ResponseWriter, r *http.Request, c ctx) {
	i := s.inst(w, r)
	if i == nil {
		return
	}
	name := r.URL.Query().Get("name")
	dir, ok := inside(i.Dir, r.URL.Query().Get("path"))
	if !ok || name == "" || name == "." || name == ".." || name != filepath.Base(name) {
		writeErr(w, 400, "invalid file name or folder")
		return
	}
	if !stopped(s.statusOf(r, *i).State) {
		writeErr(w, 409, "stop the server before uploading")
		return
	}
	// Large files need longer than the server's normal read limit; ignored where unsupported.
	_ = http.NewResponseController(w).SetReadDeadline(time.Now().Add(2 * time.Hour))
	// Pinned, so the folder cannot be swapped for a link while the file arrives.
	pin, err := mc.OpenDir(dir)
	if err != nil {
		writeErr(w, 400, "invalid file name or folder")
		return
	}
	defer pin.Close()
	dir = pin.Name()
	real, _ := inside(i.Dir, r.URL.Query().Get("path"))
	// Folder uploads: make each missing folder of "sub" and pin it before going deeper.
	if sub := r.URL.Query().Get("sub"); sub != "" {
		parts := strings.Split(sub, "/")
		if len(parts) > 32 {
			writeErr(w, 400, "folders are nested too deeply")
			return
		}
		for _, part := range parts {
			if part == "" || part == "." || part == ".." || part != filepath.Base(part) {
				writeErr(w, 400, "invalid file name or folder")
				return
			}
			next := filepath.Join(dir, part)
			made := os.Mkdir(next, 0o750) == nil
			real = filepath.Join(real, part)
			child, err := mc.OpenDir(real) // refuses links and files
			if err != nil {
				writeErr(w, 409, "could not use folder "+part)
				return
			}
			defer child.Close()
			if st, err := os.Stat(dir); made && err == nil {
				_ = child.Chmod(st.Mode().Perm() | (st.Mode() & os.ModeSetgid))
			}
			dir = child.Name()
		}
	}
	if !roomFor(dir, max(r.ContentLength, 0)) {
		writeErr(w, 507, "not enough free disk space for this upload")
		return
	}
	tmp, err := os.CreateTemp(dir, ".upload-*")
	if err != nil {
		writeErr(w, 403, "the panel may not write to this folder")
		return
	}
	defer os.Remove(tmp.Name())
	_, err = io.Copy(&guardedWriter{w: tmp, dir: dir}, http.MaxBytesReader(w, r.Body, maxUpload))
	if err == nil {
		err = tmp.Chmod(0o660)
	}
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		writeErr(w, 400, "upload failed (limit 4 GB, and there must be enough free disk)")
		return
	}
	// The transfer ran unlocked so it cannot stall other actions. Lock now and
	// check again that nothing started the server in the meantime.
	unlock, err := s.lockServer(i.ID)
	if err != nil {
		writeErr(w, 500, "could not lock this server; check that the panel can write to its data folder")
		return
	}
	defer unlock()
	if !stopped(s.statusOf(r, *i).State) {
		writeErr(w, 409, "the server was started during the upload; stop it and upload again")
		return
	}
	target := filepath.Join(dir, name)
	if r.URL.Query().Get("replace") == "1" {
		old, err := os.Lstat(target)
		if err != nil || !old.Mode().IsRegular() {
			writeErr(w, 404, "there is no file with that name to replace")
			return
		}
		// The game must keep the same access to the new file, group included.
		if sys, ok := old.Sys().(*syscall.Stat_t); ok {
			if err := os.Chown(tmp.Name(), -1, int(sys.Gid)); err != nil {
				writeErr(w, 403, "could not keep the file's access settings, so nothing was changed")
				return
			}
		}
		if err := os.Chmod(tmp.Name(), old.Mode().Perm()|0o600); err != nil {
			writeErr(w, 403, "could not replace the file")
			return
		}
		_ = os.Remove(target + ".bak")
		if err := os.Link(target, target+".bak"); err != nil {
			writeErr(w, 403, "could not keep a .bak copy, so nothing was changed")
			return
		}
		if err := os.Rename(tmp.Name(), target); err != nil {
			writeErr(w, 403, "could not replace the file")
			return
		}
		s.Audit.Log(c.User, "file.replace", i.ID, "ok", name)
		writeJSON(w, 200, map[string]bool{"ok": true})
		return
	}
	if err := os.Link(tmp.Name(), target); err != nil {
		writeErr(w, 409, "a file with that name already exists")
		return
	}
	s.Audit.Log(c.User, "file.upload", i.ID, "ok", name)
	writeJSON(w, 200, map[string]bool{"ok": true})
}
