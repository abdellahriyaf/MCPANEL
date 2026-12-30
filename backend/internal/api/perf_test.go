package api

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestPerfWindowAndBuckets(t *testing.T) {
	now := time.Date(2026, 12, 24, 15, 30, 0, 0, time.Local)
	from, to, bucket, ok := perfWindow(now, "today")
	if !ok || !to.Equal(now) || from.Hour() != 0 || from.Minute() != 0 || from.Day() != 24 || bucket != 2*time.Minute {
		t.Fatalf("today window = %v %v %v %v", from, to, bucket, ok)
	}
	from, _, bucket, ok = perfWindow(now, "30m")
	if !ok || !from.Equal(now.Add(-30*time.Minute)) || bucket != 10*time.Second {
		t.Fatalf("30m window = %v %v %v", from, bucket, ok)
	}
	if _, _, _, ok := perfWindow(now, "nope"); ok {
		t.Fatal("unknown range accepted")
	}

	start := now.Add(-20 * time.Second)
	var pts []perfPoint
	for i := 0; i < 20; i++ {
		p := perfPoint{At: start.Add(time.Duration(i) * time.Second).UnixMilli(), Mem: float64(i), Load: 2}
		if i < 10 {
			p.TPS = map[string]float64{"s1": 20}
		}
		pts = append(pts, p)
	}
	raw := bucketPerf(pts, "s1", start, now, 0)
	if len(raw) != 20 || raw[0].TPS == nil || *raw[0].TPS != 20 || raw[10].TPS != nil {
		t.Fatalf("raw bucketing = %d samples, first %+v, eleventh %+v", len(raw), raw[0], raw[10])
	}
	avg := bucketPerf(pts, "s1", start, now, 10*time.Second)
	if len(avg) != 2 {
		t.Fatalf("10s buckets = %d, want 2", len(avg))
	}
	if avg[0].Mem != 4.5 || avg[1].Mem != 14.5 || avg[0].TPS == nil || *avg[0].TPS != 20 || avg[1].TPS != nil {
		t.Fatalf("bucket averages = %+v %+v", avg[0], avg[1])
	}
}

func TestLiveHistoryEndpointAndDailyFile(t *testing.T) {
	e := setup(t)
	now := time.Now()
	for i := 0; i < 30; i++ {
		at := now.Add(-time.Duration(29-i) * 3 * time.Second)
		e.s.recordPerf(at, perfPoint{At: at.UnixMilli(), Mem: 50 + float64(i), Load: 1.5, TPS: map[string]float64{"s1": 19.5}})
	}

	path := filepath.Join(e.s.Cfg.DataDir, "perf", now.Format("2006-01-02")+".jsonl")
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("daily perf log: %v", err)
	}
	lines := strings.Split(strings.TrimSpace(string(b)), "\n")
	if len(lines) != 30 {
		t.Fatalf("daily perf log has %d lines, want 30", len(lines))
	}
	if st, err := os.Stat(path); err == nil && st.Mode().Perm()&0o077 != 0 {
		t.Fatalf("daily perf log permissions = %o, want owner only", st.Mode().Perm())
	}

	c, _ := e.login(t, "owner")
	get := func(query string) *perfOut {
		w := e.do("GET", "/api/instances/s1/live/history"+query, nil, c, "")
		if w.Code != 200 {
			t.Fatalf("range %s returned %d: %s", query, w.Code, w.Body)
		}
		var out perfOut
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		return &out
	}
	out := get("?range=10m")
	if len(out.Samples) != 30 || !out.HasTPS || out.Latest == nil || out.Latest.TPS == nil || *out.Latest.TPS != 19.5 || out.Latest.Mem != 79 {
		t.Fatalf("10m response = %+v latest %+v", out, out.Latest)
	}
	if out.Samples[0].T == 0 || out.Samples[0].T > out.Samples[29].T {
		t.Fatalf("samples are not in time order: %+v", out.Samples[:2])
	}
	avg := get("?range=30m")
	if len(avg.Samples) == 0 || len(avg.Samples) >= 30 {
		t.Fatalf("30m range should be bucketed, got %d samples", len(avg.Samples))
	}
	if w := e.do("GET", "/api/instances/s1/live/history?range=week", nil, c, ""); w.Code != 422 {
		t.Fatalf("unknown range returned %d", w.Code)
	}
	if w := e.do("GET", "/api/instances/nope/live/history?range=1h", nil, c, ""); w.Code != 404 {
		t.Fatalf("unknown instance returned %d", w.Code)
	}

	// Without the in-memory ring, the same readings come back from the daily file.
	perfMu.Lock()
	delete(perfRings, e.s)
	perfMu.Unlock()
	again := get("?range=10m")
	if len(again.Samples) != 30 || again.Latest == nil || again.Latest.Mem != 79 || again.Latest.TPS == nil || *again.Latest.TPS != 19.5 {
		t.Fatalf("reloaded from file: %d samples, latest %+v", len(again.Samples), again.Latest)
	}
}
