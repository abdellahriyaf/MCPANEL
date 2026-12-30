package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func good() Instance {
	return Instance{ID: "main", Name: "Main", Unit: "minecraft-main.service", Dir: "/srv/mc/main", LogFile: "logs/latest.log", MCVersion: "1.21.1", Loader: "fabric"}
}

func TestValidateInstanceRejects(t *testing.T) {
	cases := map[string]func(*Instance){
		"bad id":        func(i *Instance) { i.ID = "Main!" },
		"bad unit":      func(i *Instance) { i.Unit = "ssh.socket" },
		"relative dir":  func(i *Instance) { i.Dir = "srv/main" },
		"dir traversal": func(i *Instance) { i.Dir = "/srv/../etc" },
		"abs log":       func(i *Instance) { i.LogFile = "/var/log/x" },
		"log traversal": func(i *Instance) { i.LogFile = "../x" },
		"no name":       func(i *Instance) { i.Name = "" },
		"bad version":   func(i *Instance) { i.MCVersion = "latest" },
		"bad loader":    func(i *Instance) { i.Loader = "bad loader!" },
		"bad fifo":      func(i *Instance) { i.CommandFifo = "run/x" },
		"bad keep":      func(i *Instance) { i.BackupKeep = 999 },
	}
	for n, mut := range cases {
		i := good()
		mut(&i)
		if ValidateInstance(i) == nil {
			t.Errorf("%s accepted", n)
		}
	}
	if err := ValidateInstance(good()); err != nil {
		t.Fatal(err)
	}
}

func TestLoadStrict(t *testing.T) {
	d := t.TempDir()
	w := func(s string) string {
		p := filepath.Join(d, "c.json")
		os.WriteFile(p, []byte(s), 0o600)
		return p
	}
	if _, err := Load(w(`{"listen":"127.0.0.1:8080","dataDir":"/d","secureCookies":true,"instances":[]}`)); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(w(`{"listen":"127.0.0.1:8080","dataDir":"/d","instances":[]}`)); err == nil || !strings.Contains(err.Error(), "secureCookies") {
		t.Fatal("production config without secure cookies accepted")
	}
	if _, err := Load(w(`{"listen":"127.0.0.1:8080","dataDir":"/d","surprise":1}`)); err == nil {
		t.Fatal("unknown field accepted")
	}
	if _, err := Load(w(`{"listen":"","dataDir":"/d"}`)); err == nil {
		t.Fatal("missing listen accepted")
	}
	if _, err := Load(w(`{"listen":"x","dataDir":"/d","instancesRoot":"rel"}`)); err == nil {
		t.Fatal("relative instancesRoot accepted")
	}
	dup := `{"listen":"x","dataDir":"/d","secureCookies":true,"instances":[{"id":"a","name":"A","unit":"a.service","dir":"/a","logFile":"l","mcVersion":"1.21","loader":"fabric"},{"id":"a","name":"B","unit":"b.service","dir":"/b","logFile":"l","mcVersion":"1.21","loader":"fabric"}]}`
	if _, err := Load(w(dup)); err == nil || !strings.Contains(err.Error(), "duplicate") {
		t.Fatal("duplicate id accepted")
	}
	// the old network MCP block is gone and must be refused, not silently ignored
	if _, err := Load(w(`{"listen":"x","dataDir":"/d","mcp":{"enabled":true}}`)); err == nil {
		t.Fatal("old mcp block accepted")
	}
}

func TestLoadRejectsTrailingJSONAndNonCleanPaths(t *testing.T) {
	d := t.TempDir()
	p := filepath.Join(d, "c.json")
	base := `{"listen":"127.0.0.1:8080","dataDir":"/var/lib/mcpanel","secureCookies":true,"instances":[]}`
	if err := os.WriteFile(p, []byte(base+` {}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(p); err == nil {
		t.Fatal("trailing JSON accepted")
	}
	c := &Config{Listen: "127.0.0.1:8080", DataDir: "/var/lib/../tmp", SecureCookies: true}
	if err := c.Validate(); err == nil {
		t.Fatal("non-clean dataDir accepted")
	}
}

func TestEnvironmentOverrides(t *testing.T) {
	d := t.TempDir()
	p := filepath.Join(d, "c.json")
	base := `{"listen":"127.0.0.1:8080","dataDir":"/var/lib/mcpanel","secureCookies":true,"instances":[]}`
	if err := os.WriteFile(p, []byte(base), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("MCPANEL_LISTEN", "127.0.0.1:9090")
	t.Setenv("MCPANEL_BACKUP_KEEP", "12")
	c, err := Load(p)
	if err != nil {
		t.Fatal(err)
	}
	if c.Listen != "127.0.0.1:9090" || c.BackupKeep != 12 {
		t.Fatalf("environment overrides not applied: %+v", c)
	}
	t.Setenv("MCPANEL_SECURE_COOKIES", "not-a-bool")
	if _, err := Load(p); err == nil {
		t.Fatal("invalid bool override accepted")
	}
}

func TestBridgeListenMustBeLoopback(t *testing.T) {
	c := &Config{Listen: "127.0.0.1:8080", DataDir: "/var/lib/mcpanel", SecureCookies: true, BridgeListen: "0.0.0.0:8081"}
	if err := c.Validate(); err == nil || !strings.Contains(err.Error(), "loopback") {
		t.Fatalf("non-loopback bridge listener accepted: %v", err)
	}
	c.BridgeListen = "localhost:8081"
	if err := c.Validate(); err == nil {
		t.Fatal("hostname-based bridge listener must be rejected; use an explicit loopback IP")
	}
	c.BridgeListen = "127.0.0.1:8081"
	if err := c.Validate(); err != nil {
		t.Fatalf("loopback bridge listener rejected: %v", err)
	}
}

func TestTrustedProxiesMustBeCIDRs(t *testing.T) {
	c := &Config{Listen: "127.0.0.1:8080", DataDir: "/var/lib/mcpanel", SecureCookies: true, TrustedProxies: []string{"10.0.0.1"}}
	if err := c.Validate(); err == nil || !strings.Contains(err.Error(), "trustedProxies") {
		t.Fatalf("invalid trusted proxy accepted: %v", err)
	}
	c.TrustedProxies = []string{"10.0.0.0/8"}
	if err := c.Validate(); err != nil {
		t.Fatalf("valid trusted proxy rejected: %v", err)
	}
}

func TestOptionalAutoDetectionFieldsAndSupportedLoaders(t *testing.T) {
	i := good()
	i.MCVersion = ""
	i.Loader = ""
	if err := ValidateInstance(i); err != nil {
		t.Fatalf("empty loader/version should auto-detect: %v", err)
	}
	for _, loader := range []string{"vanilla", "fabric", "quilt", "forge", "neoforge", "paper", "spigot", "purpur", "folia", "bukkit"} {
		i := good()
		i.Loader = loader
		if err := ValidateInstance(i); err != nil {
			t.Errorf("loader %q rejected: %v", loader, err)
		}
	}
}
