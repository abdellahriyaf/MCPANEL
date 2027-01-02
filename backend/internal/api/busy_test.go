package api

import (
	"bufio"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// Run as a separate process by the test below: holds a server lock until stdin closes.
func TestHoldServerLockHelper(t *testing.T) {
	dir := os.Getenv("MCPANEL_LOCK_DIR")
	if dir == "" {
		return
	}
	e := setup(t)
	e.s.Cfg.DataDir = dir
	unlock, err := e.s.lockServer("s1")
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	os.Stdout.WriteString("locked\n")
	_, _ = bufio.NewReader(os.Stdin).ReadString('\n')
}

func TestAnotherProcessBlocksStartAndBackup(t *testing.T) {
	e := setup(t)
	c, csrf := e.login(t, "owner")
	cmd := exec.Command(os.Args[0], "-test.run=^TestHoldServerLockHelper$")
	cmd.Env = append(os.Environ(), "MCPANEL_LOCK_DIR="+e.s.Cfg.DataDir)
	in, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { in.Close(); _ = cmd.Wait() }()
	for lines := bufio.NewScanner(out); ; {
		if !lines.Scan() {
			t.Fatal("helper did not take the lock")
		}
		if lines.Text() == "locked" {
			break
		}
	}
	r := e.do("POST", "/api/instances/s1/power", map[string]any{"action": "start"}, c, csrf)
	if r.Code != 409 || !strings.Contains(r.Body.String(), "for example a backup") {
		t.Fatal("start was not refused with a reason:", r.Code, r.Body)
	}
	old := backupLockWait
	backupLockWait = 300 * time.Millisecond
	defer func() { backupLockWait = old }()
	if _, err := e.s.BackupServer(context.Background(), "s1", "scheduler"); !errors.Is(err, errServerBusy) {
		t.Fatal("backup was not refused:", err)
	}
	in.Close()
	_ = cmd.Wait()
	// With the other process gone both work again.
	if _, err := e.s.BackupServer(context.Background(), "s1", "scheduler"); errors.Is(err, errServerBusy) {
		t.Fatal(err)
	}
	if r := e.do("POST", "/api/instances/s1/power", map[string]any{"action": "start"}, c, csrf); r.Code != 202 {
		t.Fatal(r.Code, r.Body)
	}
}

func TestChunkExportNeedsStoppedFreeServer(t *testing.T) {
	e := setup(t)
	c, csrf := e.login(t, "owner")
	req := map[string]any{"chunks": [][2]int{{0, 0}}}
	post := func(want int, text string) {
		t.Helper()
		r := e.do("POST", "/api/instances/s1/map/export", req, c, csrf)
		if r.Code != want || !strings.Contains(r.Body.String(), text) {
			t.Fatal(r.Code, r.Body)
		}
	}
	if err := e.mock.Do(context.Background(), "mc-s1.service", "start"); err != nil {
		t.Fatal(err)
	}
	post(409, "stop the server before exporting chunks")
	if err := e.mock.Do(context.Background(), "mc-s1.service", "stop"); err != nil {
		t.Fatal(err)
	}
	unlock, err := e.s.lockServer("s1")
	if err != nil {
		t.Fatal(err)
	}
	post(409, "another operation")
	unlock()
	post(404, "none of the selected chunks")
}

// cloud.last is made a pipe, so writing it waits until the test reads it. The
// upload must still count as running during that wait.
func TestCloudUploadRunningUntilFinished(t *testing.T) {
	e := setup(t)
	resetCloudState()
	t.Cleanup(resetCloudState)
	root := t.TempDir()
	prepareCloudUpload(t, e.s, root, "exit 0\n")
	if err := os.WriteFile(e.s.rcloneConf(), []byte("[google]\ntype = drive\ntoken = {}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	last := filepath.Join(e.s.Cfg.DataDir, "cloud.last")
	if err := syscall.Mkfifo(last, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := e.s.cloudUpload(); err != nil {
		t.Fatal(err)
	}
	time.Sleep(500 * time.Millisecond)
	running := e.s.CloudJobRunning()
	f, err := os.OpenFile(last, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	waitCloudIdle(t, e.s)
	if !running {
		t.Fatal("reported as finished before cloud.last was written")
	}
}
