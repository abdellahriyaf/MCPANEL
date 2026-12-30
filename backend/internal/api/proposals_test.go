package api

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"mcpanel/internal/auth"
	"mcpanel/internal/mc"
	"mcpanel/internal/store"
	"net/http"
)

func (e *env) ownerSessionWithTOTP(t *testing.T) (*http.Cookie, string, string) {
	t.Helper()
	u, ok := e.s.Store.Get("owner")
	if !ok {
		t.Fatal("owner account missing")
	}
	secret := auth.NewTOTPSecret()
	u.TOTPSecret, u.TOTPEnabled = secret, true
	if err := e.s.Store.Put(u); err != nil {
		t.Fatal(err)
	}
	token, sess, err := e.s.Sess.Create("owner", "owner")
	if err != nil {
		t.Fatal(err)
	}
	code, err := auth.TOTP(secret, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	return &http.Cookie{Name: cookieName, Value: token, HttpOnly: true, SameSite: http.SameSiteStrictMode}, sess.CSRF, code
}

func TestMCPProposalDoesNotExecuteUntilOwnerApproves(t *testing.T) {
	e := setup(t)
	status, _ := e.mock.Status(context.Background(), "mc-s1.service")
	if status.State != "inactive" {
		t.Fatal(status)
	}
	p, err := e.s.CreateProposal("server.start", "s1", "claude-key")
	if err != nil {
		t.Fatal(err)
	}
	status, _ = e.mock.Status(context.Background(), "mc-s1.service")
	if status.State != "inactive" {
		t.Fatal("MCP proposal executed without approval", status)
	}
	saved, ok, err := e.s.Store.Proposal(p.ID)
	if err != nil || !ok || saved.Status != "pending" || saved.Requester != "claude-key" {
		t.Fatal(saved, ok, err)
	}
	owner, csrf, code := e.ownerSessionWithTOTP(t)
	if w := e.do("POST", "/api/proposals/"+p.ID+"/approve", map[string]any{"code": code}, owner, csrf); w.Code != 200 {
		t.Fatalf("approve %d %s", w.Code, w.Body)
	}
	status, _ = e.mock.Status(context.Background(), "mc-s1.service")
	if status.State != "active" {
		t.Fatal("approved proposal not executed", status)
	}
	if w := e.do("POST", "/api/proposals/"+p.ID+"/approve", map[string]any{}, owner, csrf); w.Code != 409 {
		t.Fatalf("replay %d", w.Code)
	}
	saved, _, _ = e.s.Store.Proposal(p.ID)
	if saved.Status != "approved" {
		t.Fatal(saved.Status)
	}
}

func TestProposalApprovalWrongCodesAreLimited(t *testing.T) {
	e := setup(t)
	owner, csrf, code := e.ownerSessionWithTOTP(t)
	p, err := e.s.CreateProposal("server.start", "s1", "test-key")
	if err != nil {
		t.Fatal(err)
	}
	wrong := "000000"
	if code == wrong {
		wrong = "111111"
	}
	for i := 0; i < 5; i++ {
		w := e.do("POST", "/api/proposals/"+p.ID+"/approve", map[string]any{"code": wrong}, owner, csrf)
		if w.Code != 401 {
			t.Fatalf("wrong code attempt %d: got %d %s", i+1, w.Code, w.Body)
		}
	}
	if w := e.do("POST", "/api/proposals/"+p.ID+"/approve", map[string]any{"code": code}, owner, csrf); w.Code != 429 {
		t.Fatalf("valid code was not blocked after repeated wrong codes: %d %s", w.Code, w.Body)
	}
	saved, _, _ := e.s.Store.Proposal(p.ID)
	if saved.Status != "pending" {
		t.Fatalf("limited approval changed proposal: %+v", saved)
	}
	status, _ := e.mock.Status(context.Background(), "mc-s1.service")
	if status.State != "inactive" {
		t.Fatal("limited proposal executed")
	}
}

func TestProposalRejectAndViewerCannotApprove(t *testing.T) {
	e := setup(t)
	p, err := e.s.CreateProposal("server.stop", "s1", "mcp-ssh")
	if err != nil {
		t.Fatal(err)
	}
	viewer, vcsrf := e.login(t, "viewer")
	if w := e.do("POST", "/api/proposals/"+p.ID+"/approve", map[string]any{}, viewer, vcsrf); w.Code != 403 {
		t.Fatal(w.Code)
	}
	owner, csrf := e.login(t, "owner")
	if w := e.do("POST", "/api/proposals/"+p.ID+"/reject", map[string]any{}, owner, csrf); w.Code != 200 {
		t.Fatalf("reject %d %s", w.Code, w.Body)
	}
	saved, _, _ := e.s.Store.Proposal(p.ID)
	if saved.Status != "rejected" {
		t.Fatal(saved.Status)
	}
}

func TestExpiredProposalCannotExecute(t *testing.T) {
	e := setup(t)
	now := time.Now().Add(-time.Hour)
	p := store.Proposal{ID: "expired-proposal", Operation: "server.start", Target: "s1", Parameters: json.RawMessage(`{}`), Requester: "mcp-ssh", Status: "pending", CreatedAt: now, ExpiresAt: now.Add(time.Minute)}
	if err := e.s.Store.AddProposal(p); err != nil {
		t.Fatal(err)
	}
	owner, csrf := e.login(t, "owner")
	if w := e.do("POST", "/api/proposals/"+p.ID+"/approve", map[string]any{}, owner, csrf); w.Code != 409 {
		t.Fatalf("expired %d %s", w.Code, w.Body)
	}
	saved, _, _ := e.s.Store.Proposal(p.ID)
	if saved.Status != "expired" {
		t.Fatal(saved.Status)
	}
	status, _ := e.mock.Status(context.Background(), "mc-s1.service")
	if status.State != "inactive" {
		t.Fatal("expired proposal executed", status)
	}
}

func TestMCPToolProposeActionOnlyCreatesPendingProposal(t *testing.T) {
	e := setup(t)
	res, err := e.s.mcpCall(context.Background(), "propose_action", "", 0, "server.start", "s1")
	if err != "" {
		t.Fatal(err)
	}
	b, _ := json.Marshal(res)
	if string(b) == "" || !strings.Contains(string(b), `"executed":false`) {
		t.Fatalf("%s", b)
	}
	status, _ := e.mock.Status(context.Background(), "mc-s1.service")
	if status.State != "inactive" {
		t.Fatal(status)
	}
	if _, err := e.s.CreateProposal("shell.exec", "s1", "mcp-ssh"); err == nil {
		t.Fatal("unsupported proposal operation accepted")
	}
}

func TestProposalStopRequiresPlayerAcknowledgementAndFreshTOTP(t *testing.T) {
	e := setup(t)
	owner, csrf, code := e.ownerSessionWithTOTP(t)
	if err := e.mock.Do(context.Background(), "mc-s1.service", "start"); err != nil {
		t.Fatal(err)
	}
	e.s.Ping = func(context.Context, string, int) (*mc.Ping, error) {
		return &mc.Ping{Online: 2, Max: 20, Sample: []string{"Alex", "Steve"}}, nil
	}
	p, err := e.s.CreateProposal("server.stop", "s1", "test-key")
	if err != nil {
		t.Fatal(err)
	}
	w := e.do("POST", "/api/proposals/"+p.ID+"/approve", map[string]any{"code": code}, owner, csrf)
	if w.Code != 409 || !bytes.Contains(w.Body.Bytes(), []byte(`"code":"players_online"`)) || !bytes.Contains(w.Body.Bytes(), []byte("Alex")) {
		t.Fatalf("expected player warning, got %d %s", w.Code, w.Body)
	}
	saved, ok, err := e.s.Store.Proposal(p.ID)
	if err != nil || !ok || saved.Status != "pending" {
		t.Fatalf("warning changed proposal state: %+v %v %v", saved, ok, err)
	}
	// The first warning does not consume the valid code; it must only be consumed
	// after the owner explicitly acknowledges the player impact.
	w = e.do("POST", "/api/proposals/"+p.ID+"/approve", map[string]any{"code": code, "acknowledgePlayers": true}, owner, csrf)
	if w.Code != 200 {
		t.Fatalf("acknowledged stop failed: %d %s", w.Code, w.Body)
	}
	status, _ := e.mock.Status(context.Background(), "mc-s1.service")
	if status.State != "inactive" {
		t.Fatalf("stop not executed: %+v", status)
	}
	w = e.do("POST", "/api/proposals/"+p.ID+"/approve", map[string]any{"code": code, "acknowledgePlayers": true}, owner, csrf)
	if w.Code != 409 {
		t.Fatalf("replayed proposal should not execute: %d", w.Code)
	}
}
