package api

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

// Uses real restic and rclone with an rclone alias remote pointing at a temporary
// folder, so the whole upload and restore-from-cloud path runs without an account.
func TestCloudUploadAndRestoreFromCopy(t *testing.T) {
	if _, err := exec.LookPath("restic"); err != nil {
		t.Skip("restic not installed")
	}
	if _, err := exec.LookPath("rclone"); err != nil {
		t.Skip("rclone not installed")
	}
	e := setup(t)
	root := t.TempDir()
	pass := filepath.Join(root, "pass")
	if err := os.WriteFile(pass, []byte("test-password"), 0o600); err != nil {
		t.Fatal(err)
	}
	e.s.Cfg.ResticRepository = filepath.Join(root, "repo")
	e.s.Cfg.ResticPasswordFile = pass
	e.s.Cfg.ResticCacheDir = filepath.Join(root, "cache")
	remote := filepath.Join(root, "remote")
	if err := os.MkdirAll(remote, 0o755); err != nil {
		t.Fatal(err)
	}
	conf := "[google]\ntype = alias\nremote = " + filepath.ToSlash(remote) + "\n"
	if err := os.WriteFile(filepath.Join(e.s.Cfg.DataDir, "rclone.conf"), []byte(conf), 0o600); err != nil {
		t.Fatal(err)
	}
	client, err := e.s.resticClient()
	if err != nil {
		t.Fatal(err)
	}
	if err := client.Init(context.Background()); err != nil {
		t.Fatal(err)
	}
	c, csrf := e.login(t, "owner")
	if w := e.do("POST", "/api/instances/s1/backups", map[string]any{}, c, csrf); w.Code != 201 {
		t.Fatal("backup", w.Code, w.Body)
	}
	level := filepath.Join(e.dir, "world", "level.dat")
	if err := os.WriteFile(level, []byte("changed after the backup"), 0o644); err != nil {
		t.Fatal(err)
	}
	waitCloud := func(what string, done func() bool) {
		t.Helper()
		deadline := time.Now().Add(60 * time.Second)
		for time.Now().Before(deadline) {
			if done() {
				return
			}
			time.Sleep(100 * time.Millisecond)
		}
		t.Fatal("timed out waiting for " + what)
	}
	type cloudInfo struct {
		Status struct {
			Running         bool   `json:"running"`
			Result          string `json:"result"`
			Restoring       bool   `json:"restoring"`
			RestoreProvider string `json:"restoreProvider"`
			RestoreResult   string `json:"restoreResult"`
			RestoreSnapshot string `json:"restoreSnapshot"`
		} `json:"status"`
	}
	info := func() (ci cloudInfo) {
		w := e.do("GET", "/api/cloud", nil, c, "")
		if w.Code != 200 {
			t.Fatal("cloud info", w.Code, w.Body)
		}
		if err := json.Unmarshal(w.Body.Bytes(), &ci); err != nil {
			t.Fatal(err)
		}
		return ci
	}
	cloudMu.Lock()
	cloudState.Running, cloudState.Restoring, cloudState.Result, cloudState.RestoreResult = false, false, "", ""
	cloudMu.Unlock()
	if w := e.do("POST", "/api/cloud/upload", nil, c, csrf); w.Code != 202 {
		t.Fatal("upload start", w.Code, w.Body)
	}
	waitCloud("upload", func() bool { ci := info(); return !ci.Status.Running })
	if ci := info(); ci.Status.Result != "ok" {
		t.Fatal("upload result", ci.Status.Result)
	}
	if _, err := os.Stat(filepath.Join(remote, "mcpanel-backup", "config")); err != nil {
		t.Fatal("cloud copy missing", err)
	}
	if w := e.do("POST", "/api/instances/s1/backups/from-cloud", map[string]any{"provider": "google", "confirm": true}, c, csrf); w.Code != 202 {
		t.Fatal("restore start", w.Code, w.Body)
	}
	waitCloud("restore", func() bool { ci := info(); return !ci.Status.Restoring })
	ci := info()
	if ci.Status.RestoreResult != "ok" || ci.Status.RestoreProvider != "google" || ci.Status.RestoreSnapshot == "" {
		t.Fatal("restore status", ci.Status)
	}
	got, err := os.ReadFile(level)
	if err != nil || string(got) != "" {
		t.Fatalf("level.dat was not restored: %q %v", got, err)
	}
	list, err := client.Snapshots(context.Background(), "server:s1")
	if err != nil || len(list) < 2 {
		t.Fatal("safety snapshot missing", len(list), err)
	}
	pre := false
	for _, s := range list {
		for _, tag := range s.Tags {
			if tag == "pre-restore" {
				pre = true
			}
		}
	}
	if !pre {
		t.Fatal("no pre-restore snapshot")
	}
}
