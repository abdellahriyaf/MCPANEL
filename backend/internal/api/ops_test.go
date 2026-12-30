package api

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"

	"mcpanel/internal/config"
	"mcpanel/internal/mc"
)

func TestBackupNeedsConfiguredRestic(t *testing.T) {
	e := setup(t)
	c, csrf := e.login(t, "owner")
	b := "/api/instances/s1/backups"
	if w := e.do("GET", b, nil, c, ""); w.Code != 503 {
		t.Fatalf("list without Restic config: %d %s", w.Code, w.Body)
	}
	if w := e.do("POST", b, map[string]any{}, c, csrf); w.Code != 503 {
		t.Fatalf("create without Restic config: %d %s", w.Code, w.Body)
	}
}

func TestBackupCreateRequiresStoppedServer(t *testing.T) {
	e := setup(t)
	c, csrf := e.login(t, "owner")
	e.do("POST", "/api/instances/s1/power", map[string]any{"action": "start"}, c, csrf)
	if w := e.do("POST", "/api/instances/s1/backups", map[string]any{}, c, csrf); w.Code != 409 {
		t.Fatalf("backup while running: %d %s", w.Code, w.Body)
	}
}

func TestViewerCannotBackupOrRemoveMods(t *testing.T) {
	e := setup(t)
	c, csrf := e.login(t, "viewer")
	if w := e.do("POST", "/api/instances/s1/backups", map[string]any{}, c, csrf); w.Code != 403 {
		t.Fatal(w.Code)
	}
	if w := e.do("DELETE", "/api/instances/s1/mods", map[string]any{"name": "a.jar", "confirm": true}, c, csrf); w.Code != 403 {
		t.Fatal(w.Code)
	}
	if w := e.do("POST", "/api/instances/s1/mods", map[string]any{"project": "example", "confirm": true}, c, csrf); w.Code != 403 {
		t.Fatalf("viewer mod install: %d %s", w.Code, w.Body)
	}
	if w := e.do("GET", "/api/instances/s1/players", nil, c, ""); w.Code != 200 {
		t.Fatal(w.Code)
	}
}

func TestPlayersAndModRemove(t *testing.T) {
	e := setup(t)
	e.s.Ping = func(context.Context, string, int) (*mc.Ping, error) {
		return &mc.Ping{Online: 1, Max: 5, Sample: []string{"Al"}}, nil
	}
	c, csrf := e.login(t, "owner")
	e.do("POST", "/api/instances/s1/power", map[string]any{"action": "start"}, c, csrf)
	if w := e.do("GET", "/api/instances/s1/players", nil, c, ""); w.Code != 200 || !bytes.Contains(w.Body.Bytes(), []byte(`"Al"`)) {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	os.MkdirAll(filepath.Join(e.dir, "mods"), 0o755)
	os.WriteFile(filepath.Join(e.dir, "mods/x.jar"), []byte("x"), 0o644)
	if w := e.do("DELETE", "/api/instances/s1/mods", map[string]any{"name": "../server.properties", "confirm": true}, c, csrf); w.Code != 422 {
		t.Fatalf("traversal %d", w.Code)
	}
	e.do("POST", "/api/instances/s1/power", map[string]any{"action": "stop", "confirm": true}, c, csrf)
	if w := e.do("DELETE", "/api/instances/s1/mods", map[string]any{"name": "x.jar", "confirm": true}, c, csrf); w.Code != 200 {
		t.Fatalf("remove %d", w.Code)
	}
}

func TestConsole(t *testing.T) {
	e := setup(t)
	var sent []string
	e.s.Send = func(_ config.Instance, l string) error { sent = append(sent, l); return nil }
	c, csrf := e.login(t, "owner")
	u := "/api/instances/s1/console"
	if w := e.do("POST", u, map[string]any{"command": "list"}, c, csrf); w.Code != 409 {
		t.Fatalf("stopped server %d", w.Code)
	}
	e.do("POST", "/api/instances/s1/power", map[string]any{"action": "start"}, c, csrf)
	if w := e.do("POST", u, map[string]any{"command": "list"}, c, csrf); w.Code != 200 || len(sent) != 1 {
		t.Fatalf("list %d", w.Code)
	}
	// The owner gets a confirmation for other commands; multi-line input is always refused.
	if w := e.do("POST", u, map[string]any{"command": "op Steve"}, c, csrf); w.Code != 409 || len(sent) != 1 {
		t.Fatalf("unconfirmed owner command %d", w.Code)
	}
	if w := e.do("POST", u, map[string]any{"command": "list\nstop", "confirm": true}, c, csrf); w.Code != 422 {
		t.Fatalf("multi-line %d", w.Code)
	}
	if w := e.do("POST", u, map[string]any{"command": "kick Steve"}, c, csrf); w.Code != 409 {
		t.Fatalf("kick w/o confirm %d", w.Code)
	}
	if w := e.do("POST", u, map[string]any{"command": "kick Steve", "confirm": true}, c, csrf); w.Code != 200 {
		t.Fatalf("kick %d", w.Code)
	}
	if len(sent) != 2 {
		t.Fatalf("sent %v", sent)
	}
	cv, cs := e.login(t, "viewer")
	if w := e.do("POST", u, map[string]any{"command": "list"}, cv, cs); w.Code != 403 {
		t.Fatalf("viewer %d", w.Code)
	}
	if w := e.do("GET", "/api/instances/s1/players/123e4567-e89b-12d3-a456-426614174000/inventory", nil, cv, ""); w.Code != 403 {
		t.Fatalf("viewer inventory %d", w.Code)
	}
}

func TestInventoryEndpoint(t *testing.T) {
	e := setup(t)
	c, _ := e.login(t, "owner")
	if w := e.do("GET", "/api/instances/s1/players/not-a-uuid/inventory", nil, c, ""); w.Code != 404 {
		t.Fatalf("bad id %d", w.Code)
	}
	if w := e.do("GET", "/api/instances/s1/players/123e4567-e89b-12d3-a456-426614174000/inventory", nil, c, ""); w.Code != 404 {
		t.Fatalf("readable version with no player file should say not found: %d %s", w.Code, w.Body)
	}
}

func TestOfflineInventoryWorksWhenServiceFailed(t *testing.T) {
	e := setup(t)
	uuid := "123e4567-e89b-12d3-a456-426614174000"
	if err := os.MkdirAll(filepath.Join(e.dir, "world", "playerdata"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(e.dir, "world", "playerdata", uuid+".dat"), mc.SamplePlayerNBT(), 0o600); err != nil {
		t.Fatal(err)
	}
	c, csrf := e.login(t, "owner")
	// Start and then kill it: the unit enters the systemd "failed" state.
	e.do("POST", "/api/instances/s1/power", map[string]any{"action": "start"}, c, csrf)
	if w := e.do("POST", "/api/instances/s1/power", map[string]any{"action": "kill", "confirm": true}, c, csrf); w.Code != 202 {
		t.Fatalf("kill %d %s", w.Code, w.Body)
	}
	if st, _ := e.mock.Status(context.Background(), "mc-s1.service"); st.State != "failed" {
		t.Fatalf("mock state %q", st.State)
	}
	u := "/api/instances/s1/players/" + uuid + "/inventory"
	if w := e.do("GET", u, nil, c, ""); w.Code != 200 {
		t.Fatalf("inventory open while failed: %d %s", w.Code, w.Body)
	}
	body := map[string]any{"slot": 0, "id": "minecraft:stone", "count": 5}
	if w := e.do("POST", u, body, c, csrf); w.Code != 204 {
		t.Fatalf("inventory edit while failed: %d %s", w.Code, w.Body)
	}
	iv, err := mc.ReadInventory(e.dir, uuid)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, it := range iv.Items {
		if it.Slot == 0 && it.ID == "minecraft:stone" && it.Count == 5 {
			found = true
		}
	}
	if !found {
		t.Fatalf("edited item missing: %+v", iv.Items)
	}
}

func TestBackupServerGuards(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	if _, err := e.s.BackupServer(ctx, "nope", "scheduler"); err == nil {
		t.Fatal("unknown server must fail")
	}
	if err := e.mock.Do(ctx, "mc-s1.service", "start"); err != nil {
		t.Fatal(err)
	}
	if _, err := e.s.BackupServer(ctx, "s1", "scheduler"); err == nil || !bytes.Contains([]byte(err.Error()), []byte("stopped")) {
		t.Fatalf("running server must be refused, got %v", err)
	}
	if err := e.mock.Do(ctx, "mc-s1.service", "stop"); err != nil {
		t.Fatal(err)
	}
	if _, err := e.s.BackupServer(ctx, "s1", "scheduler"); err == nil || !bytes.Contains([]byte(err.Error()), []byte("not configured")) {
		t.Fatalf("stopped server without restic must report not configured, got %v", err)
	}
}

func TestProfileStatusInventoryGuardAndConsoleHighRisk(t *testing.T) {
	e := setup(t)
	e.s.Cfg.Instances[0].MCVersion = "1.20.1"
	logDir := filepath.Join(e.dir, "logs")
	if err := os.MkdirAll(logDir, 0o755); err != nil {
		t.Fatal(err)
	}
	logLine := "[Server thread/INFO]: Alex joined the game\n[Server thread/INFO]: Java version 17.0.12\n"
	if err := os.WriteFile(filepath.Join(logDir, "latest.log"), []byte(logLine), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(e.dir, "latest.log"), []byte(logLine), 0o600); err != nil {
		t.Fatal(err)
	}
	c, csrf := e.login(t, "owner")
	w := e.do("GET", "/api/instances", nil, c, "")
	if w.Code != 200 || !bytes.Contains(w.Body.Bytes(), []byte(`"profileId":"fabric"`)) || !bytes.Contains(w.Body.Bytes(), []byte(`"javaVersion":"17"`)) || !bytes.Contains(w.Body.Bytes(), []byte(`"tier":"aware"`)) {
		t.Fatalf("profile status %d %s", w.Code, w.Body)
	}
	e.mock.Do(context.Background(), "mc-s1.service", "start")
	var sent []string
	e.s.Send = func(_ config.Instance, line string) error { sent = append(sent, line); return nil }
	if w := e.do("POST", "/api/instances/s1/console", map[string]any{"command": "whitelist off"}, c, csrf); w.Code != 409 || !bytes.Contains(w.Body.Bytes(), []byte(`"risk":"high"`)) {
		t.Fatalf("whitelist off must require high-risk confirmation: %d %s", w.Code, w.Body)
	}
	if w := e.do("POST", "/api/instances/s1/console", map[string]any{"command": "whitelist off", "confirm": true}, c, csrf); w.Code != 200 || len(sent) != 1 {
		t.Fatalf("confirmed whitelist off: %d %s", w.Code, w.Body)
	}
	if w := e.do("GET", "/api/instances/s1/players/123e4567-e89b-12d3-a456-426614174000/inventory", nil, c, ""); w.Code != 404 {
		t.Fatalf("expected inventory read to be unavailable without player file, got %d %s", w.Code, w.Body)
	}
	if w := e.do("GET", "/api/instances/s1/logs?lines=20", nil, c, ""); w.Code != 200 || !bytes.Contains(w.Body.Bytes(), []byte(`"kind":"join"`)) {
		t.Fatalf("profile log event parse: %d %s", w.Code, w.Body)
	}
	if w := e.do("GET", "/api/instances/s1/players", nil, c, ""); w.Code != 200 || !bytes.Contains(w.Body.Bytes(), []byte(`"logPlayers":["Alex"]`)) {
		t.Fatalf("log-derived player list: %d %s", w.Code, w.Body)
	}
}

func TestProfileControlsPluginDirectory(t *testing.T) {
	e := setup(t)
	e.s.Cfg.Instances[0].Loader = "paper"
	plugins := filepath.Join(e.dir, "plugins")
	if err := os.MkdirAll(plugins, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(plugins, "Example.jar"), []byte("fixture"), 0o644); err != nil {
		t.Fatal(err)
	}
	c, _ := e.login(t, "owner")
	w := e.do("GET", "/api/instances/s1/mods", nil, c, "")
	if w.Code != 200 || !bytes.Contains(w.Body.Bytes(), []byte(`"directory":"plugins"`)) || !bytes.Contains(w.Body.Bytes(), []byte(`"Example.jar"`)) {
		t.Fatalf("Paper plugin inventory: %d %s", w.Code, w.Body)
	}
}
