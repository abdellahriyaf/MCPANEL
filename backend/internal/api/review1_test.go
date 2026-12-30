package api

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"mcpanel/internal/auth"
	"mcpanel/internal/mc"
)

func TestOwnerNeedsAuthenticator(t *testing.T) {
	e := setup(t)
	old, _ := e.login(t, "owner") // signed in while the check was off
	e.s.Cfg.Dev = false
	body := map[string]string{"username": "owner", "password": "owner-password-123"}
	if w := e.do("POST", "/api/login", body, nil, ""); w.Code != 403 || len(w.Result().Cookies()) != 0 {
		t.Fatal("owner without TOTP signed in", w.Code, w.Body)
	}
	if w := e.do("GET", "/api/instances", nil, old, ""); w.Code != 401 {
		t.Fatal("old session still works", w.Code)
	}
	e.login(t, "viewer")
	// Enabled but with no secret must not count either.
	u, _ := e.s.Store.Get("owner")
	u.TOTPEnabled, u.TOTPSecret = true, ""
	if err := e.s.Store.Put(u); err != nil {
		t.Fatal(err)
	}
	if w := e.do("POST", "/api/login", body, nil, ""); w.Code == 200 {
		t.Fatal("empty secret accepted")
	}
	u.TOTPSecret = auth.NewTOTPSecret()
	if err := e.s.Store.Put(u); err != nil {
		t.Fatal(err)
	}
	if w := e.do("POST", "/api/login", body, nil, ""); w.Code != 401 {
		t.Fatal("password alone accepted", w.Code)
	}
}

func TestRescheduledRiskyCommandNeedsConfirmation(t *testing.T) {
	e := setup(t)
	c, csrf := e.login(t, "owner")
	job := func(id, at string, days []int, on bool) map[string]any {
		return map[string]any{"id": id, "time": at, "days": days, "action": "command", "command": "stop", "enabled": on, "last": ""}
	}
	put := func(confirm bool, jobs ...map[string]any) int {
		return e.do("PUT", "/api/instances/s1/schedule", map[string]any{"jobs": jobs, "confirm": confirm}, c, csrf).Code
	}
	base := job("a", "04:00", []int{1}, true)
	if put(false, base) != 409 || put(true, base) != 200 {
		t.Fatal("new risky job")
	}
	if code := put(false, base); code != 200 {
		t.Fatal("unchanged job asked again", code)
	}
	for name, j := range map[string]map[string]any{
		"days": job("a", "04:00", []int{0, 1, 2}, true),
		"time": job("a", "05:00", []int{1}, true),
	} {
		if code := put(false, j); code != 409 {
			t.Fatal(name, code)
		}
	}
	if code := put(false, base, base); code != 409 {
		t.Fatal("copy of a job with the same id", code)
	}
	off := job("a", "04:00", []int{1}, false)
	if code := put(false, off); code != 200 {
		t.Fatal("switching off", code)
	}
	if code := put(false, base); code != 409 {
		t.Fatal("switching on again", code)
	}
}

func TestProposalRechecksPlayersUnderLock(t *testing.T) {
	e := setup(t)
	e.mock.Do(context.Background(), "mc-s1.service", "start")
	calls := 0
	e.s.Ping = func(context.Context, string, int) (*mc.Ping, error) {
		calls++
		if calls == 1 {
			return &mc.Ping{}, nil
		}
		return &mc.Ping{Online: 1, Sample: []string{"Late"}}, nil
	}
	p, err := e.s.CreateProposal("server.stop", "s1", "claude-key")
	if err != nil {
		t.Fatal(err)
	}
	c, csrf, code := e.ownerSessionWithTOTP(t)
	w := e.do("POST", "/api/proposals/"+p.ID+"/approve", map[string]any{"code": code}, c, csrf)
	st, _ := e.mock.Status(context.Background(), "mc-s1.service")
	saved, _, _ := e.s.Store.Proposal(p.ID)
	if w.Code != 409 || st.State != "active" || saved.Status != "pending" {
		t.Fatal(w.Code, w.Body, st.State, saved.Status)
	}
}

func TestMapTileThatTakesTooLongIsNotRetried(t *testing.T) {
	e := setup(t)
	if err := os.MkdirAll(filepath.Join(e.dir, "world/region"), 0o755); err != nil {
		t.Fatal(err)
	}
	region := make([]byte, 8192)
	if err := os.WriteFile(filepath.Join(e.dir, "world/region/r.0.0.mca"), region, 0o644); err != nil {
		t.Fatal(err)
	}
	c, _ := e.login(t, "viewer")
	old := mapTimeout
	mapTimeout = -time.Second
	w := e.do("GET", "/api/instances/s1/map/tile?x=0&z=0", nil, c, "")
	mapTimeout = old
	if w.Code != 500 {
		t.Fatal(w.Code)
	}
	if w := e.do("GET", "/api/instances/s1/map/tile?x=0&z=0", nil, c, ""); w.Code != 500 {
		t.Fatal("tried again", w.Code)
	}
}
