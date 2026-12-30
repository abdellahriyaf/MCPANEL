package api

import (
	"context"
	"net/http"
	"sync"
	"syscall"
	"time"
)

// sample is one point of machine history. Percentages, 0 to 100.
type sample struct {
	At    int64              `json:"at"`
	Mem   float64            `json:"mem"`
	Load  float64            `json:"load"`
	Disks map[string]float64 `json:"disks"`
	TPS   map[string]float64 `json:"tps"`
}

const maxSamples = 1440 // 24 hours at one per minute; kept in memory only

var (
	histMu sync.Mutex
	hist   = map[*Server][]sample{}
)

func pctUsed(total, free float64) float64 {
	if total <= 0 {
		return 0
	}
	return 100 * (total - free) / total
}

func (s *Server) takeSample() {
	p := sample{At: time.Now().Unix(), Disks: map[string]float64{}, TPS: map[string]float64{}}
	total, avail := ParseMeminfo(readFile("/proc/meminfo"))
	p.Mem = pctUsed(float64(total), float64(avail))
	p.Load = ParseLoadavg(readFile("/proc/loadavg"))[0]
	for _, i := range s.instances() {
		if t, _ := tpsSince("history "+i.Dir, i.Dir, 30*time.Second); t != nil {
			p.TPS[i.ID] = *t
		}
		var st syscall.Statfs_t
		if syscall.Statfs(i.Dir, &st) == nil {
			p.Disks[i.ID] = pctUsed(float64(st.Blocks), float64(st.Bavail))
		}
	}
	s.checkAlerts(context.Background(), p.TPS)
	histMu.Lock()
	defer histMu.Unlock()
	h := append(hist[s], p)
	if len(h) > maxSamples {
		h = h[len(h)-maxSamples:]
	}
	hist[s] = h
}

// RunHistory records one sample a minute until ctx ends.
func (s *Server) RunHistory(ctx context.Context) {
	t := time.NewTicker(time.Minute)
	defer t.Stop()
	for {
		s.takeSample()
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func (s *Server) history(w http.ResponseWriter, _ *http.Request, _ ctx) {
	histMu.Lock()
	out := append([]sample{}, hist[s]...)
	histMu.Unlock()
	writeJSON(w, 200, map[string]any{"samples": out})
}
