package api

import (
	"context"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"mcpanel/internal/config"
	"mcpanel/internal/svc"
)

func TestOpLocksPerKey(t *testing.T) {
	var l opLocks
	unlockA := l.TryLock("s1")
	if unlockA == nil {
		t.Fatal("free key s1 was reported busy")
	}
	if unlock := l.TryLock("s1"); unlock != nil {
		unlock()
		t.Fatal("s1 was taken twice at once")
	}
	unlockB := l.TryLock("s2")
	if unlockB == nil {
		t.Fatal("s2 was blocked by s1")
	}
	unlockB()

	got := make(chan func(), 1)
	started := make(chan struct{})
	go func() {
		close(started)
		got <- l.Lock("s1") // must wait for unlockA
	}()
	<-started
	select {
	case unlock := <-got:
		unlock()
		t.Fatal("s1 lock was handed out while unlockA was still held")
	case <-time.After(50 * time.Millisecond):
	}
	unlockA()
	select {
	case unlock := <-got:
		unlock()
	case <-time.After(2 * time.Second):
		t.Fatal("waiting lock on s1 did not run after unlockA")
	}
	l.mu.Lock()
	n := len(l.m)
	l.mu.Unlock()
	if n != 0 {
		t.Fatalf("%d lock entries left after all locks were released", n)
	}
}

// gatedCtl holds every service-manager action until released and reports which
// unit reached it.
type gatedCtl struct {
	*svc.Mock
	entered chan string
	release chan struct{}
}

func (g *gatedCtl) Do(ctx context.Context, unit, action string) error {
	g.entered <- unit
	select {
	case <-g.release:
	case <-ctx.Done():
		return ctx.Err()
	}
	return g.Mock.Do(ctx, unit, action)
}

func TestDifferentServersOperateConcurrently(t *testing.T) {
	e := setup(t)
	d2 := filepath.Join(t.TempDir(), "s2")
	if err := os.MkdirAll(filepath.Join(d2, "world"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(d2, "world/level.dat"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	e.s.Cfg.Instances = append(e.s.Cfg.Instances, config.Instance{ID: "s2", Name: "S2", Unit: "mc-s2.service", Dir: d2,
		LogFile: "latest.log", MCVersion: "1.21.1", Loader: "fabric"})
	g := &gatedCtl{Mock: e.mock, entered: make(chan string, 4), release: make(chan struct{})}
	e.s.Ctl = g
	c, csrf := e.login(t, "owner")

	done := make(chan *httptest.ResponseRecorder, 1)
	go func() {
		done <- e.do("POST", "/api/instances/s1/power", map[string]any{"action": "start"}, c, csrf)
	}()
	select {
	case unit := <-g.entered:
		if unit != "mc-s1.service" {
			t.Fatalf("s1 start reached %q", unit)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("s1 start did not reach the service manager")
	}
	// The same server is refused while its operation is in flight.
	if w := e.do("POST", "/api/instances/s1/power", map[string]any{"action": "start"}, c, csrf); w.Code != 409 {
		t.Fatalf("second operation on s1: %d %s", w.Code, w.Body)
	}
	// A different server is not blocked by s1.
	s2done := make(chan *httptest.ResponseRecorder, 1)
	go func() {
		s2done <- e.do("POST", "/api/instances/s2/power", map[string]any{"action": "start"}, c, csrf)
	}()
	select {
	case unit := <-g.entered:
		if unit != "mc-s2.service" {
			t.Fatalf("s2 start reached %q", unit)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("start on s2 was blocked by an operation on s1")
	}
	close(g.release)
	for name, ch := range map[string]chan *httptest.ResponseRecorder{"s1": done, "s2": s2done} {
		select {
		case w := <-ch:
			if w.Code != 202 {
				t.Fatalf("%s start: %d %s", name, w.Code, w.Body)
			}
		case <-time.After(2 * time.Second):
			t.Fatalf("%s start did not finish", name)
		}
	}
}
