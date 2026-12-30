package api

import (
	"net/http"
	"sync"
)

var progress struct {
	sync.Mutex
	Label       string
	Done, Total int
}

func setProgress(label string, done, total int) {
	progress.Lock()
	progress.Label, progress.Done, progress.Total = label, done, total
	progress.Unlock()
}

func (s *Server) progressGet(w http.ResponseWriter, _ *http.Request, _ ctx) {
	progress.Lock()
	defer progress.Unlock()
	writeJSON(w, 200, map[string]any{"label": progress.Label, "done": progress.Done, "total": progress.Total})
}
