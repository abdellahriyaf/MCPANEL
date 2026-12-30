package api

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"mcpanel/internal/config"
)

const jobsURL = "/api/instances/s1/schedule"

func job(action, command string) map[string]any {
	return map[string]any{"time": "04:00", "days": []int{1, 3}, "action": action, "command": command, "enabled": true}
}

func TestScheduleSaveDueAndRun(t *testing.T) {
	e := setup(t)
	c, csrf := e.login(t, "owner")
	body := map[string]any{"jobs": []any{job("restart", ""), job("backup", ""), job("command", "/say hi")}}
	if w := e.do("PUT", jobsURL, body, c, csrf); w.Code != 200 {
		t.Fatal(w.Code, w.Body)
	}
	monday := time.Date(2026, 12, 21, 4, 0, 0, 0, time.Local)
	if n := len(e.s.due(monday.AddDate(0, 0, 1))); n != 0 {
		t.Fatal("ran on an unchosen day", n)
	}
	due := e.s.due(monday)
	if len(due) != 3 || due[2].job.Command != "say hi" {
		t.Fatal(due)
	}
	if n := len(e.s.due(monday.Add(30 * time.Second))); n != 0 {
		t.Fatal("ran twice in one minute", n)
	}
	warnDelay = 0
	var sent []string
	e.s.Send = func(_ config.Instance, l string) error { sent = append(sent, l); return nil }
	e.mock.Do(context.Background(), "mc-s1.service", "start")
	e.s.runJob(context.Background(), due[2].inst, due[2].job)
	if len(sent) != 1 || sent[0] != "say hi" {
		t.Fatal(sent)
	}
	e.s.runJob(context.Background(), due[0].inst, due[0].job)
}

func TestScheduleRejectsAndConfirms(t *testing.T) {
	e := setup(t)
	c, csrf := e.login(t, "owner")
	noDays := job("restart", "")
	noDays["days"] = []int{}
	for _, bad := range []map[string]any{noDays, job("delete", ""), job("command", "say a\nstop"), job("command", " ")} {
		if w := e.do("PUT", jobsURL, map[string]any{"jobs": []any{bad}}, c, csrf); w.Code != 400 {
			t.Error(bad, w.Code)
		}
	}
	risky := map[string]any{"jobs": []any{job("command", "stop")}}
	if w := e.do("PUT", jobsURL, risky, c, csrf); w.Code == 200 {
		t.Fatal("saved without confirmation")
	}
	risky["confirm"] = true
	if w := e.do("PUT", jobsURL, risky, c, csrf); w.Code != 200 {
		t.Fatal(w.Code, w.Body)
	}
	v, vcsrf := e.login(t, "viewer")
	if w := e.do("PUT", jobsURL, risky, v, vcsrf); w.Code != 403 {
		t.Fatal("viewer saved", w.Code)
	}
}

func TestOldDailyJobCarriesOver(t *testing.T) {
	e := setup(t)
	old := filepath.Join(e.s.Cfg.DataDir, "schedules.json")
	os.WriteFile(old, []byte(`{"s1":{"time":"05:30","action":"backup","last":"2026-12-21"}}`), 0o600)
	m, err := e.s.loadJobs()
	if err != nil || len(m["s1"]) != 1 || len(m["s1"][0].Days) != 7 || m["s1"][0].Last != "2026-12-21 05:30" {
		t.Fatal(m, err)
	}
}
