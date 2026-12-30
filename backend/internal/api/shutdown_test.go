package api

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func resetCloudState() {
	cloudMu.Lock()
	cloudState.Running, cloudState.Restoring = false, false
	cloudState.Result, cloudState.RestoreResult = "", ""
	cloudMu.Unlock()
}

// Open event streams may ask for the shutdown channel before shutdown begins;
// BeginShutdown must still close it, and calling it twice must be safe.
func TestBeginShutdownClosesOpenChannel(t *testing.T) {
	e := setup(t)
	ch := e.s.shutdownChan()
	select {
	case <-ch:
		t.Fatal("channel already closed before shutdown")
	default:
	}
	e.s.BeginShutdown()
	select {
	case <-ch:
	default:
		t.Fatal("BeginShutdown did not close the channel handed out earlier")
	}
	e.s.BeginShutdown()
}

// A second cloud job is refused, a job started before shutdown is waited for,
// and no new job is accepted once shutdown has begun.
func TestCloudJobBlocksOnShutdown(t *testing.T) {
	e := setup(t)
	resetCloudState()
	t.Cleanup(resetCloudState)
	if err := e.s.claimCloudJob(false, ""); err != nil {
		t.Fatal(err)
	}
	if err := e.s.claimCloudJob(true, "google"); err == nil || !strings.Contains(err.Error(), "already running") {
		t.Fatalf("second cloud job accepted: %v", err)
	}
	waited := make(chan struct{})
	go func() { e.s.WaitCloudJobs(); close(waited) }()
	select {
	case <-waited:
		t.Fatal("WaitCloudJobs returned while a job was running")
	case <-time.After(100 * time.Millisecond):
	}
	e.s.BeginShutdown()
	if !e.s.CloudJobRunning() {
		t.Fatal("running cloud job not reported")
	}
	// Let the status show idle, as a finishing job would, but keep it in the wait
	// group: a new job must still be refused because the panel is shutting down.
	cloudMu.Lock()
	cloudState.Running = false
	cloudMu.Unlock()
	if err := e.s.claimCloudJob(false, ""); err == nil || !strings.Contains(err.Error(), "shutting down") {
		t.Fatalf("job accepted during shutdown: %v", err)
	}
	if err := e.s.claimCloudJob(true, "google"); err == nil || !strings.Contains(err.Error(), "shutting down") {
		t.Fatalf("restore accepted during shutdown: %v", err)
	}
	e.s.cloudJobs.Done()
	select {
	case <-waited:
	case <-time.After(2 * time.Second):
		t.Fatal("WaitCloudJobs did not return after the job ended")
	}
	if e.s.CloudJobRunning() {
		t.Fatal("finished job still reported as running")
	}
}

// The real upload goroutine is tracked by the same wait: after BeginShutdown,
// WaitCloudJobs only returns once the slow (fake) rclone sync has finished.
func TestCloudUploadFinishesDuringShutdown(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses a shell script as a fake rclone")
	}
	e := setup(t)
	resetCloudState()
	t.Cleanup(resetCloudState)
	root := t.TempDir()
	repo := filepath.Join(root, "repo")
	write := func(rel, data string) {
		t.Helper()
		p := filepath.Join(repo, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("config", `{"version":2}`)
	write("keys/abc", "key")
	write("data/00/pack", "data")
	write("snapshots/def", `{"id":"def"}`)
	e.s.Cfg.ResticRepository = repo
	e.s.Cfg.ResticBinary = filepath.Join(root, "restic")
	e.s.Cfg.ResticPasswordFile = filepath.Join(root, "password")
	write("../restic", "#!/bin/sh\nexit 0\n")
	write("../password", "secret")
	if err := os.Chmod(e.s.Cfg.ResticBinary, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(e.s.Cfg.DataDir, "rclone.conf"), []byte("[google]\ntype = alias\nremote = /tmp\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	log := filepath.Join(root, "rclone.log")
	quote := "'" + strings.ReplaceAll(log, "'", `'\''`) + "'"
	bin := filepath.Join(root, "bin")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	script := "#!/bin/sh\necho \"$*\" >> " + quote + "\ncase \"$*\" in\n  *\" sync \"*) sleep 2 ;;\nesac\nexit 0\n"
	if err := os.WriteFile(filepath.Join(bin, "rclone"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	if err := e.s.cloudUpload(); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for !e.s.CloudJobRunning() {
		if time.Now().After(deadline) {
			t.Fatal("upload did not start")
		}
		time.Sleep(10 * time.Millisecond)
	}
	e.s.BeginShutdown()
	start := time.Now()
	e.s.WaitCloudJobs()
	if took := time.Since(start); took < time.Second {
		t.Fatalf("waited only %v; the slow upload was not awaited", took)
	}
	cloudMu.Lock()
	running, result := cloudState.Running, cloudState.Result
	cloudMu.Unlock()
	if running || result != "ok" {
		t.Fatalf("after wait: running=%v result=%q", running, result)
	}
	b, _ := os.ReadFile(log)
	if !strings.Contains(string(b), " sync ") {
		t.Fatalf("rclone sync did not run: %s", b)
	}
}

// Open live event streams must end on shutdown so the HTTP server can stop
// promptly even when a browser tab is still open.
func TestEventsStreamStopsOnShutdown(t *testing.T) {
	e := setup(t)
	c, _ := e.login(t, "owner")
	ts := httptest.NewServer(e.h)
	defer ts.Close()
	req, err := http.NewRequestWithContext(context.Background(), "GET", ts.URL+"/api/events", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.AddCookie(c)
	client := &http.Client{Timeout: 5 * time.Second}
	res, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		t.Fatalf("events status %d", res.StatusCode)
	}
	finished := make(chan error, 1)
	go func() {
		_, err := io.Copy(io.Discard, res.Body)
		finished <- err
	}()
	time.Sleep(100 * time.Millisecond)
	e.s.BeginShutdown()
	select {
	case <-finished:
	case <-time.After(2 * time.Second):
		t.Fatal("events stream stayed open after shutdown began")
	}
}
