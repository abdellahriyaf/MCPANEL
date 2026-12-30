package api

// Live performance history: one machine-wide reading every 3 seconds with per-server
// TPS, kept for 24 hours in memory and appended to a daily JSON Lines file under
// <dataDir>/perf/YYYY-MM-DD.jsonl, so a finished day stays on disk as a log.

import (
	"bufio"
	"context"
	"encoding/json"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

type perfPoint struct {
	At   int64              `json:"at"` // unix milliseconds
	Mem  float64            `json:"mem"`
	Load float64            `json:"load"`
	TPS  map[string]float64 `json:"tps,omitempty"`
}

type perfSample struct {
	T    int64    `json:"t"`
	Mem  float64  `json:"mem"`
	Load float64  `json:"load"`
	TPS  *float64 `json:"tps"`
}

type perfSpec struct {
	window time.Duration // zero means since local midnight
	bucket time.Duration // zero sends the raw readings
}

var perfRanges = map[string]perfSpec{
	"sec":   {window: 3 * time.Minute},
	"1m":    {window: time.Minute},
	"10m":   {window: 10 * time.Minute},
	"30m":   {window: 30 * time.Minute, bucket: 10 * time.Second},
	"1h":    {window: time.Hour, bucket: 20 * time.Second},
	"6h":    {window: 6 * time.Hour, bucket: time.Minute},
	"12h":   {window: 12 * time.Hour, bucket: time.Minute},
	"today": {bucket: 2 * time.Minute},
}

const (
	perfInterval  = 3 * time.Second
	perfKeep      = 24 * time.Hour
	perfMaxPoints = int(perfKeep/perfInterval) + 120
	perfRetention = 31 * 24 * time.Hour
)

type perfRing struct {
	loaded bool
	day    string
	points []perfPoint
}

var (
	perfMu    sync.Mutex
	perfRings = map[*Server]*perfRing{}
)

func perfDir(dataDir string) string { return filepath.Join(dataDir, "perf") }

func perfFile(dataDir string, at time.Time) string {
	return filepath.Join(perfDir(dataDir), at.Format("2006-01-02")+".jsonl")
}

func round2(v float64) float64 { return math.Round(v*100) / 100 }

// readPerfFiles loads the last 24 hours from yesterday's and today's files.
func readPerfFiles(dataDir string, now time.Time, keep time.Duration) []perfPoint {
	cutoff := now.Add(-keep).UnixMilli()
	var out []perfPoint
	if dataDir == "" {
		return out
	}
	for i := 1; i >= 0; i-- {
		at := now.AddDate(0, 0, -i)
		f, err := os.Open(perfFile(dataDir, at))
		if err != nil {
			continue
		}
		sc := bufio.NewScanner(f)
		sc.Buffer(make([]byte, 0, 64*1024), 64*1024)
		for sc.Scan() {
			var p perfPoint
			if json.Unmarshal(sc.Bytes(), &p) != nil || p.At < cutoff {
				continue
			}
			out = append(out, p)
		}
		f.Close()
	}
	sort.SliceStable(out, func(a, b int) bool { return out[a].At < out[b].At })
	if len(out) > perfMaxPoints {
		out = out[len(out)-perfMaxPoints:]
	}
	return out
}

// prunePerfFiles removes daily files older than the retention period.
func prunePerfFiles(dataDir string, now time.Time) {
	if dataDir == "" {
		return
	}
	entries, err := os.ReadDir(perfDir(dataDir))
	if err != nil {
		return
	}
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || !strings.HasSuffix(name, ".jsonl") || len(name) != len("2006-01-02.jsonl") {
			continue
		}
		day, err := time.ParseInLocation("2006-01-02", strings.TrimSuffix(name, ".jsonl"), now.Location())
		if err != nil {
			continue
		}
		if now.Sub(day) > perfRetention {
			_ = os.Remove(filepath.Join(perfDir(dataDir), name))
		}
	}
}

// appendPerfFile adds one reading to the file of its local day.
func appendPerfFile(dataDir string, p perfPoint) {
	if dataDir == "" {
		return
	}
	if err := os.MkdirAll(perfDir(dataDir), 0o700); err != nil {
		return
	}
	b, err := json.Marshal(p)
	if err != nil {
		return
	}
	f, err := os.OpenFile(perfFile(dataDir, time.UnixMilli(p.At)), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return
	}
	_, _ = f.Write(append(b, '\n'))
	_ = f.Close()
}

// perfRingLocked returns the server's ring, loading saved readings on first use.
// The caller holds perfMu.
func (s *Server) perfRingLocked(now time.Time) *perfRing {
	r := perfRings[s]
	if r == nil {
		r = &perfRing{}
		perfRings[s] = r
	}
	if !r.loaded {
		r.loaded = true
		r.day = now.Format("2006-01-02")
		if s.Cfg != nil {
			r.points = readPerfFiles(s.Cfg.DataDir, now, perfKeep)
			prunePerfFiles(s.Cfg.DataDir, now)
		}
	}
	return r
}

// recordPerf adds one reading to memory and to the daily file.
func (s *Server) recordPerf(now time.Time, p perfPoint) {
	if p.At == 0 {
		p.At = now.UnixMilli()
	}
	day := now.Format("2006-01-02")
	var prune bool
	perfMu.Lock()
	r := s.perfRingLocked(now)
	if r.day != day {
		r.day = day
		prune = true
	}
	r.points = append(r.points, p)
	cutoff := now.Add(-perfKeep).UnixMilli()
	cut := 0
	for cut < len(r.points) && r.points[cut].At < cutoff {
		cut++
	}
	if cut > 0 {
		r.points = append([]perfPoint(nil), r.points[cut:]...)
	}
	if len(r.points) > perfMaxPoints {
		r.points = append([]perfPoint(nil), r.points[len(r.points)-perfMaxPoints:]...)
	}
	perfMu.Unlock()
	if s.Cfg == nil {
		return
	}
	appendPerfFile(s.Cfg.DataDir, p)
	if prune {
		prunePerfFiles(s.Cfg.DataDir, now)
	}
}

// takePerf reads the current machine and server values and records one reading.
func (s *Server) takePerf() { s.takePerfAt(time.Now()) }

func (s *Server) takePerfAt(now time.Time) {
	p := perfPoint{At: now.UnixMilli(), TPS: map[string]float64{}}
	total, avail := ParseMeminfo(readFile("/proc/meminfo"))
	p.Mem = round2(pctUsed(float64(total), float64(avail)))
	p.Load = round2(ParseLoadavg(readFile("/proc/loadavg"))[0])
	for _, i := range s.instances() {
		if t, _ := tpsSince("live "+i.Dir, i.Dir, 2*time.Second); t != nil {
			p.TPS[i.ID] = round2(*t)
		}
	}
	s.recordPerf(now, p)
}

// RunPerf records one reading every 3 seconds until ctx ends.
func (s *Server) RunPerf(ctx context.Context) {
	t := time.NewTicker(perfInterval)
	defer t.Stop()
	s.takePerf()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			s.takePerf()
		}
	}
}

// perfWindow returns the visible time span and bucket size for a range name.
func perfWindow(now time.Time, key string) (from, to time.Time, bucket time.Duration, ok bool) {
	spec, found := perfRanges[key]
	if !found {
		return from, to, 0, false
	}
	to = now
	if spec.window > 0 {
		from = now.Add(-spec.window)
	} else {
		y, m, d := now.Date()
		from = time.Date(y, m, d, 0, 0, 0, 0, now.Location())
	}
	return from, to, spec.bucket, true
}

// bucketPerf selects the readings in [from, to] for one server and averages them
// into fixed buckets when requested.
func bucketPerf(points []perfPoint, id string, from, to time.Time, bucket time.Duration) []perfSample {
	out := []perfSample{}
	f, end := from.UnixMilli(), to.UnixMilli()
	if bucket <= 0 {
		for _, p := range points {
			if p.At < f || p.At > end {
				continue
			}
			s := perfSample{T: p.At, Mem: round2(p.Mem), Load: round2(p.Load)}
			if v, ok := p.TPS[id]; ok {
				v = round2(v)
				s.TPS = &v
			}
			out = append(out, s)
		}
		return out
	}
	bms := bucket.Milliseconds()
	type acc struct {
		n                   int
		tSum, mem, load, tp float64
		tpsN                int
	}
	groups := map[int64]*acc{}
	var order []int64
	for _, p := range points {
		if p.At < f || p.At > end {
			continue
		}
		k := (p.At - f) / bms
		a := groups[k]
		if a == nil {
			a = &acc{}
			groups[k] = a
			order = append(order, k)
		}
		a.n++
		a.tSum += float64(p.At)
		a.mem += p.Mem
		a.load += p.Load
		if v, ok := p.TPS[id]; ok {
			a.tp += v
			a.tpsN++
		}
	}
	sort.Slice(order, func(i, j int) bool { return order[i] < order[j] })
	for _, k := range order {
		a := groups[k]
		n := float64(a.n)
		s := perfSample{T: int64(a.tSum / n), Mem: round2(a.mem / n), Load: round2(a.load / n)}
		if a.tpsN > 0 {
			v := round2(a.tp / float64(a.tpsN))
			s.TPS = &v
		}
		out = append(out, s)
	}
	return out
}

type perfOut struct {
	Range   string       `json:"range"`
	From    int64        `json:"from"`
	To      int64        `json:"to"`
	HasTPS  bool         `json:"hasTps"`
	Latest  *perfSample  `json:"latest"`
	Samples []perfSample `json:"samples"`
}

func (s *Server) liveHistory(w http.ResponseWriter, r *http.Request, _ ctx) {
	i := s.inst(w, r)
	if i == nil {
		return
	}
	key := r.URL.Query().Get("range")
	if key == "" {
		key = "1h"
	}
	now := time.Now()
	from, to, bucket, ok := perfWindow(now, key)
	if !ok {
		writeErr(w, 422, "unknown time range")
		return
	}
	perfMu.Lock()
	ring := s.perfRingLocked(now)
	pts := append([]perfPoint(nil), ring.points...)
	perfMu.Unlock()
	out := perfOut{Range: key, From: from.UnixMilli(), To: to.UnixMilli(), Samples: bucketPerf(pts, i.ID, from, to, bucket)}
	if len(pts) > 0 {
		p := pts[len(pts)-1]
		l := perfSample{T: p.At, Mem: round2(p.Mem), Load: round2(p.Load)}
		if v, ok := p.TPS[i.ID]; ok {
			v = round2(v)
			l.TPS = &v
		}
		out.Latest = &l
	}
	for _, sm := range out.Samples {
		if sm.TPS != nil {
			out.HasTPS = true
			break
		}
	}
	writeJSON(w, 200, out)
}
