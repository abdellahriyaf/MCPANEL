package api

import (
	"compress/gzip"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"mcpanel/internal/mc"
)

const maxLog = 5 << 20

// tail keeps only the last maxLog bytes written to it.
type tail struct {
	b   []byte
	cut bool
}

func (t *tail) Write(p []byte) (int, error) {
	t.b = append(t.b, p...)
	if len(t.b) > maxLog {
		t.b = append(t.b[:0], t.b[len(t.b)-maxLog:]...)
		t.cut = true
	}
	return len(p), nil
}

// logFile lists the logs folder, or returns one whole log (.log or .log.gz).
func (s *Server) logFile(w http.ResponseWriter, r *http.Request, _ ctx) {
	i := s.inst(w, r)
	if i == nil {
		return
	}
	name := r.URL.Query().Get("name")
	if name == "" {
		names := []string{}
		if dir, ok := inside(i.Dir, "logs"); ok {
			list, _ := os.ReadDir(dir)
			for _, e := range list {
				if e.Type().IsRegular() && (strings.HasSuffix(e.Name(), ".log") || strings.HasSuffix(e.Name(), ".log.gz")) {
					names = append(names, e.Name())
				}
			}
		}
		writeJSON(w, 200, map[string]any{"files": names})
		return
	}
	if !(strings.HasSuffix(name, ".log") || strings.HasSuffix(name, ".log.gz")) || strings.ContainsAny(name, "/\\") || filepath.Base(name) != name {
		writeErr(w, 404, "log not found")
		return
	}
	// Open once without following a swapped-in symlink; the opened handle is
	// what is checked and read, so the path cannot change in between.
	f, st, err := mc.OpenInside(i.Dir, filepath.Join("logs", filepath.Base(name)), os.O_RDONLY)
	if err != nil {
		if errors.Is(err, os.ErrPermission) {
			writeErr(w, 403, "the panel cannot read this log")
		} else {
			writeErr(w, 404, "log not found")
		}
		return
	}
	if !st.Mode().IsRegular() {
		f.Close()
		writeErr(w, 404, "log not found")
		return
	}
	defer f.Close()
	var src io.Reader = f
	if strings.HasSuffix(name, ".gz") {
		z, err := gzip.NewReader(f)
		if err != nil {
			writeErr(w, 415, "damaged log file")
			return
		}
		defer z.Close()
		src = z
	}
	out := &tail{}
	if _, err := io.Copy(out, io.LimitReader(src, 200<<20)); err != nil {
		writeErr(w, 500, "could not read the log")
		return
	}
	writeJSON(w, 200, map[string]any{"text": strings.ToValidUTF8(string(out.b), "?"), "truncated": out.cut})
}
