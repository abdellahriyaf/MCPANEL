package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"mcpanel/internal/bridge"
)

func TestBridgeAuthenticatedHeartbeatProvidesLivePlayers(t *testing.T) {
	e := setup(t)
	token := filepath.Join(t.TempDir(), "bridge.token")
	if err := os.WriteFile(token, []byte("0123456789abcdef0123456789abcdef"), 0o600); err != nil {
		t.Fatal(err)
	}
	e.s.Cfg.BridgeTokenFile = token
	if err := e.mock.Do(context.Background(), "mc-s1.service", "start"); err != nil {
		t.Fatal(err)
	}
	hb := bridge.Heartbeat{Protocol: 1, ServerID: "s1", MinecraftVersion: "1.21.1", SentAt: time.Now().UTC(), Online: 1, MaxPlayers: 20, Players: []bridge.Player{{UUID: "123e4567-e89b-12d3-a456-426614174000", Name: "Steve", Dimension: "minecraft:overworld", X: 1, Y: 64, Z: 2, Health: 20, Food: 20}}}
	b, _ := json.Marshal(hb)
	r := httptest.NewRequest("POST", "/internal/bridge/v1/heartbeat", bytes.NewReader(b))
	r.RemoteAddr = "127.0.0.1:1234"
	r.Header.Set("Authorization", "Bearer 0123456789abcdef0123456789abcdef")
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	e.s.BridgeHandler().ServeHTTP(w, r)
	if w.Code != 202 {
		t.Fatalf("heartbeat %d %s", w.Code, w.Body)
	}
	c, _ := e.login(t, "owner")
	w = e.do("GET", "/api/instances/s1/players", nil, c, "")
	if w.Code != 200 || !bytes.Contains(w.Body.Bytes(), []byte(`"bridgeFresh":true`)) || !bytes.Contains(w.Body.Bytes(), []byte(`"Steve"`)) {
		t.Fatalf("players %d %s", w.Code, w.Body)
	}
}

func TestBridgeRejectsWrongTokenRemoteSourceAndReplay(t *testing.T) {
	e := setup(t)
	token := filepath.Join(t.TempDir(), "token")
	os.WriteFile(token, []byte("0123456789abcdef0123456789abcdef"), 0o600)
	e.s.Cfg.BridgeTokenFile = token
	hb := bridge.Heartbeat{Protocol: 1, ServerID: "s1", MinecraftVersion: "1.21.1", SentAt: time.Now().UTC(), Online: 0, MaxPlayers: 20, Players: []bridge.Player{}}
	bridgeHandler := e.s.BridgeHandler()
	send := func(remote, auth string) int {
		b, _ := json.Marshal(hb)
		r := httptest.NewRequest("POST", "/internal/bridge/v1/heartbeat", bytes.NewReader(b))
		r.RemoteAddr = remote
		r.Header.Set("Authorization", auth)
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		bridgeHandler.ServeHTTP(w, r)
		return w.Code
	}
	if got := send("127.0.0.1:99", "Bearer wrong"); got != 401 {
		t.Fatalf("bad token %d", got)
	}
	if got := send("203.0.113.5:99", "Bearer 0123456789abcdef0123456789abcdef"); got != 403 {
		t.Fatalf("remote source %d", got)
	}
	if got := send("127.0.0.1:99", "Bearer 0123456789abcdef0123456789abcdef"); got != 202 {
		t.Fatalf("first heartbeat %d", got)
	}
	if got := send("127.0.0.1:99", "Bearer 0123456789abcdef0123456789abcdef"); got != 409 {
		t.Fatalf("replay %d", got)
	}
}

func TestPublicMuxDoesNotExposeBridgeEvenBehindProxy(t *testing.T) {
	e := setup(t)
	token := filepath.Join(t.TempDir(), "token")
	if err := os.WriteFile(token, []byte("0123456789abcdef0123456789abcdef"), 0o600); err != nil {
		t.Fatal(err)
	}
	e.s.Cfg.BridgeTokenFile = token
	body, _ := json.Marshal(bridge.Heartbeat{Protocol: 1, ServerID: "s1", MinecraftVersion: "1.21.1", SentAt: time.Now().UTC(), Players: []bridge.Player{}, MaxPlayers: 20})
	r := httptest.NewRequest("POST", "/internal/bridge/v1/heartbeat", bytes.NewReader(body))
	r.RemoteAddr = "127.0.0.1:4567" // a reverse proxy's upstream connection
	r.Header.Set("X-Forwarded-For", "198.51.100.10")
	r.Header.Set("Authorization", "Bearer 0123456789abcdef0123456789abcdef")
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	e.h.ServeHTTP(w, r)
	if w.Code != http.StatusNotFound {
		t.Fatalf("public mux bridge route = %d, want 404", w.Code)
	}
}

func TestBridgeRejectsStaleAndWrongProtocol(t *testing.T) {
	e := setup(t)
	token := filepath.Join(t.TempDir(), "token")
	if err := os.WriteFile(token, []byte("0123456789abcdef0123456789abcdef"), 0o600); err != nil {
		t.Fatal(err)
	}
	e.s.Cfg.BridgeTokenFile = token
	handler := e.s.BridgeHandler()
	send := func(hb bridge.Heartbeat) int {
		b, _ := json.Marshal(hb)
		r := httptest.NewRequest("POST", "/internal/bridge/v1/heartbeat", bytes.NewReader(b))
		r.RemoteAddr = "127.0.0.1:99"
		r.Header.Set("Authorization", "Bearer 0123456789abcdef0123456789abcdef")
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		return w.Code
	}
	base := bridge.Heartbeat{Protocol: 1, ServerID: "s1", MinecraftVersion: "1.21.1", SentAt: time.Now().UTC(), Players: []bridge.Player{}, MaxPlayers: 20}
	stale := base
	stale.SentAt = time.Now().Add(-time.Minute)
	if got := send(stale); got != 422 {
		t.Fatalf("stale heartbeat = %d", got)
	}
	wrong := base
	wrong.Protocol = 999
	if got := send(wrong); got != 422 {
		t.Fatalf("wrong protocol = %d", got)
	}
}
