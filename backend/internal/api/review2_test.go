package api

import (
	"context"
	"errors"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"mcpanel/internal/config"
	"mcpanel/internal/mc"
)

func saveTestJobs(t *testing.T, e *env, jobs ...Job) {
	t.Helper()
	schedMu.Lock()
	defer schedMu.Unlock()
	if err := e.s.saveJobs(map[string][]Job{"s1": jobs}); err != nil {
		t.Fatal(err)
	}
}

func testJobs(t *testing.T, e *env) []Job {
	t.Helper()
	schedMu.Lock()
	defer schedMu.Unlock()
	m, err := e.s.loadJobs()
	if err != nil {
		t.Fatal(err)
	}
	return m["s1"]
}

func TestJobsForOneServerRunInOrder(t *testing.T) {
	e := setup(t)
	warnDelay = 0
	now := time.Now()
	day := []int{int(now.Weekday())}
	at := now.Format("15:04")
	saveTestJobs(t, e,
		Job{ID: "r1", Time: at, Days: day, Action: "restart", Enabled: true},
		Job{ID: "r2", Time: at, Days: day, Action: "restart", Enabled: true},
		Job{ID: "c", Time: at, Days: day, Action: "command", Command: "say hi", Enabled: true})
	sent := make(chan string, 8)
	e.s.Send = func(_ config.Instance, l string) error { sent <- l; return nil }
	e.mock.Do(context.Background(), "mc-s1.service", "start")
	due := e.s.due(now)
	for _, j := range testJobs(t, e) {
		if j.State != "pending" {
			t.Fatal("not marked before it starts", j)
		}
	}
	e.s.enqueue(context.Background(), due)
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		e.s.qMu.Lock()
		idle := len(e.s.queue) == 0
		e.s.qMu.Unlock()
		if idle {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("queue did not finish")
		}
	}
	if first := <-sent; first != "say hi" {
		t.Fatal("command did not go first", first)
	}
	// One warning: the second restart at the same time is not carried out.
	if len(sent) != 1 {
		t.Fatal(len(sent))
	}
	for _, j := range testJobs(t, e) {
		if j.State != "" {
			t.Fatal("left unfinished", j)
		}
	}
}

func TestRecoverUnfinishedJobs(t *testing.T) {
	e := setup(t)
	now := time.Now()
	slot := func(ago time.Duration) string { return now.Add(-ago).Format("2006-01-02 15:04") }
	day := []int{0, 1, 2, 3, 4, 5, 6}
	job := func(id, action, state string, ago time.Duration) Job {
		return Job{ID: id, Time: "04:00", Days: day, Action: action, Enabled: true, Last: slot(ago), State: state}
	}
	saveTestJobs(t, e, job("new", "restart", "pending", time.Minute), job("old", "restart", "pending", time.Hour),
		job("ran", "command", "running", time.Minute), job("bak", "backup", "stopped", time.Hour))
	again := e.s.recoverJobs(context.Background(), now)
	if len(again) != 1 || again[0].job.ID != "new" {
		t.Fatal(again)
	}
	st, _ := e.mock.Status(context.Background(), "mc-s1.service")
	if st.State != "active" {
		t.Fatal("server left stopped after an interrupted backup", st.State)
	}
	for _, j := range testJobs(t, e) {
		if (j.ID == "new") != (j.State == "pending") {
			t.Fatal(j)
		}
	}
}

func TestNoRestartWithoutWarningWhenPlayersMayBeOnline(t *testing.T) {
	e := setup(t)
	warnDelay = 0
	e.s.Send = func(config.Instance, string) error { return errors.New("no console") }
	e.mock.Do(context.Background(), "mc-s1.service", "start")
	online, fail := 2, false
	e.s.Ping = func(context.Context, string, int) (*mc.Ping, error) {
		if fail {
			return nil, errors.New("no answer")
		}
		return &mc.Ping{Online: online}, nil
	}
	i := e.s.instances()[0]
	run := func() bool {
		j := Job{ID: "a", Action: "restart", Last: "2026-12-22 04:00"}
		saveTestJobs(t, e, j)
		return e.s.runJob(context.Background(), i, j)
	}
	if run() {
		t.Fatal("restarted over players")
	}
	fail = true
	if run() {
		t.Fatal("restarted with an unknown player count")
	}
	fail, online = false, 0
	if !run() {
		t.Fatal("an empty server was not restarted")
	}
}

func TestUploadDownloadAndSaveStillWork(t *testing.T) {
	e := setup(t)
	c, csrf := e.login(t, "owner")
	r := httptest.NewRequest("POST", "/api/instances/s1/upload?path=world&name=a.txt", strings.NewReader("hello"))
	r.AddCookie(c)
	r.Header.Set("X-CSRF-Token", csrf)
	w := httptest.NewRecorder()
	e.h.ServeHTTP(w, r)
	if w.Code != 200 {
		t.Fatal(w.Code, w.Body)
	}
	if w := e.do("GET", "/api/instances/s1/download?path=world/a.txt", nil, c, ""); w.Code != 200 || w.Body.String() != "hello" || !strings.Contains(w.Header().Get("Content-Disposition"), "a.txt") {
		t.Fatal(w.Code, w.Body, w.Header())
	}
	if w := e.do("PUT", "/api/instances/s1/files?path=world/a.txt", map[string]string{"text": "bye", "base": "hello"}, c, csrf); w.Code != 200 {
		t.Fatal(w.Code, w.Body)
	}
	if b, _ := os.ReadFile(filepath.Join(e.dir, "world/a.txt")); string(b) != "bye" {
		t.Fatal(string(b))
	}
}
