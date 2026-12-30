package api

import (
	"net/http"
	"sync"
	"time"

	"mcpanel/internal/mc"
)

// clock remembers the last game time read for a server, to work out TPS from the next one.
type clock struct {
	ticks int64
	at    time.Time
	tps   *float64
}

var (
	clockMu sync.Mutex
	clocks  = map[string]clock{}
)

// tpsSince returns ok=false when RCON cannot be reached. tps is nil until there are two readings.
// Readings closer than min apart return the previous value.
func tpsSince(key, dir string, gap time.Duration) (*float64, bool) {
	ticks, ok := mc.GameTime(dir)
	now := time.Now()
	clockMu.Lock()
	defer clockMu.Unlock()
	if !ok {
		delete(clocks, key)
		return nil, false
	}
	old, seen := clocks[key]
	d := now.Sub(old.at)
	if seen && d < gap {
		return old.tps, true
	}
	next := clock{ticks: ticks, at: now}
	if seen && d < 3*time.Minute && ticks >= old.ticks {
		v := min(20, float64(ticks-old.ticks)/d.Seconds())
		next.tps = &v
	}
	clocks[key] = next
	return next.tps, true
}

func (s *Server) live(w http.ResponseWriter, r *http.Request, _ ctx) {
	i := s.inst(w, r)
	if i == nil {
		return
	}
	tps, rcon := tpsSince("live "+i.Dir, i.Dir, 2*time.Second)
	total, avail := ParseMeminfo(readFile("/proc/meminfo"))
	writeJSON(w, 200, map[string]any{"rcon": rcon, "tps": tps, "mem": pctUsed(float64(total), float64(avail)), "load": ParseLoadavg(readFile("/proc/loadavg"))[0]})
}
