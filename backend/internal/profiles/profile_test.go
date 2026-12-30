package profiles

import (
	"archive/zip"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func writeJar(t *testing.T, entries map[string]string) string {
	t.Helper()
	file := filepath.Join(t.TempDir(), "fixture.jar")
	f, err := os.Create(file)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	for name, body := range entries {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	return file
}

func TestEmbeddedProfilesValidateAndContainAnchoredRules(t *testing.T) {
	all, err := All()
	if err != nil {
		t.Fatal(err)
	}
	if len(all) < 7 {
		t.Fatalf("expected profile set, got %d", len(all))
	}
	for _, p := range all {
		if err := Validate(p); err != nil {
			t.Errorf("%s: %v", p.ID, err)
		}
	}
	// Fabric has no version-specific profile: every Fabric version uses the wildcard one.
	fabric, err := Find("fabric", "1.20.1")
	if err != nil {
		t.Fatal(err)
	}
	if fabric.ID != "fabric" || fabric.MinecraftVersionRange != "*" || fabric.BridgeAvailable || fabric.PlayerDataParserID != "" {
		t.Fatalf("wrong Fabric profile: %+v", fabric)
	}
}

func TestRequiredJarMetadataParsers(t *testing.T) {
	cases := []struct {
		name, body, wantLoader, wantID, wantName, wantVersion string
	}{
		{"fabric.mod.json", `{"id":"example-fabric","name":"Fabric Example","version":"1.2.3"}`, "fabric", "example-fabric", "Fabric Example", "1.2.3"},
		{"quilt.mod.json", `{"quilt_loader":{"id":"example-quilt","version":"2.0.0"},"metadata":{"name":"Quilt Example"}}`, "quilt", "example-quilt", "Quilt Example", "2.0.0"},
		{"META-INF/mods.toml", "[[mods]]\nmodId=\"exampleforge\"\ndisplayName=\"Forge Example\"\nversion=\"3.0\"\n", "forge", "exampleforge", "Forge Example", "3.0"},
		{"META-INF/neoforge.mods.toml", "[[mods]]\nmodId=\"exampleneo\"\ndisplayName=\"Neo Example\"\nversion=\"4.0\"\n", "neoforge", "exampleneo", "Neo Example", "4.0"},
		{"mcmod.info", `[{"modid":"legacyid","name":"Legacy Example","version":"1.0"}]`, "forge", "legacyid", "Legacy Example", "1.0"},
		{"plugin.yml", "name: ExamplePlugin\nversion: '1.0.0'\nmain: example.Plugin\n", "paper", "exampleplugin", "ExamplePlugin", "1.0.0"},
		{"paper-plugin.yml", "name: ExamplePaperPlugin\nversion: 2.1\n", "paper", "examplepaperplugin", "ExamplePaperPlugin", "2.1"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			jar := writeJar(t, map[string]string{tc.name: tc.body})
			got, err := ParseJar(jar)
			if err != nil {
				t.Fatal(err)
			}
			if len(got) != 1 {
				t.Fatalf("got %d records", len(got))
			}
			m := got[0]
			if m.Loader != tc.wantLoader || m.ID != tc.wantID || m.Name != tc.wantName || m.Version != tc.wantVersion {
				t.Fatalf("metadata mismatch: %+v", m)
			}
		})
	}
}

func TestParseJarRejectsCorruptionTraversalAndOversize(t *testing.T) {
	bad := filepath.Join(t.TempDir(), "bad.jar")
	if err := os.WriteFile(bad, []byte("not a zip"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := ParseJar(bad); err == nil {
		t.Fatal("corrupt archive accepted")
	}
	traversal := writeJar(t, map[string]string{"../fabric.mod.json": `{"id":"evil"}`})
	if _, err := ParseJar(traversal); err == nil {
		t.Fatal("path traversal entry accepted")
	}
	large := filepath.Join(t.TempDir(), "large.jar")
	f, err := os.Create(large)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Truncate(maxArchiveBytes + 1); err != nil {
		t.Fatal(err)
	}
	f.Close()
	if _, err := ParseJar(large); err == nil {
		t.Fatal("oversized archive accepted")
	}
}

func TestParseJarRejectsEntryCountLimit(t *testing.T) {
	file := filepath.Join(t.TempDir(), "many.jar")
	f, err := os.Create(file)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	for i := 0; i < maxArchiveFiles+1; i++ {
		w, err := zw.Create(filepath.ToSlash(filepath.Join("entries", strings.Repeat("x", 0)+fmtIndex(i))))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte("x")); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	f.Close()
	if _, err := ParseJar(file); err == nil {
		t.Fatal("archive entry-count limit not enforced")
	}
}

func fmtIndex(i int) string { return strconv.Itoa(i) }

func TestDetectionUsesMarkersAndFallsBackToCore(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "libraries/net/fabricmc/fabric-loader/0.16.10"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "logs"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "version.json"), []byte(`{"id":"1.20.1"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	log := "[main/INFO]: Starting minecraft server version 1.20.1\n[main/INFO]: Java version 17.0.12\n"
	if err := os.WriteFile(filepath.Join(dir, "logs/latest.log"), []byte(log), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := Detect(dir, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if got.Profile.ID != "fabric" || got.MinecraftVersion != "1.20.1" || got.JavaVersion != "17" || got.Tier != "aware" {
		t.Fatalf("unexpected detection: %+v", got)
	}
	unknown, err := Detect(t.TempDir(), "", "")
	if err != nil {
		t.Fatal(err)
	}
	if unknown.Profile.ID != "core" || unknown.Tier != "core" || unknown.Detected {
		t.Fatalf("unknown instance did not fall back to Core: %+v", unknown)
	}
}

func TestDetectionHonorsOwnerOverridesAndDoesNotFollowSymlink(t *testing.T) {
	dir := t.TempDir()
	got, err := Detect(dir, "fabric", "1.20.1")
	if err != nil {
		t.Fatal(err)
	}
	if got.Profile.ID != "fabric" || !strings.Contains(got.Confidence, "explicit owner configuration") {
		t.Fatalf("override not applied: %+v", got)
	}
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(dir, link); err != nil {
		t.Fatal(err)
	}
	if _, err := Detect(link, "", ""); err == nil {
		t.Fatal("symlinked instance directory accepted")
	}
}

func TestLogPatternsAndRecentPlayerState(t *testing.T) {
	p, err := Find("fabric", "1.20.1")
	if err != nil {
		t.Fatal(err)
	}
	lines := []string{
		"[Server thread/INFO]: Alex joined the game",
		"[Server thread/INFO]: <Alex> hello all",
		"[Server thread/INFO]: Steve joined the game",
		"[Server thread/INFO]: Alex left the game",
		"[Server thread/INFO]: Done (2.4s)! For help, type \"help\"",
		"[Server thread/INFO]: Stopping server",
	}
	players := ParseRecentPlayers(lines, p)
	if len(players) != 1 || players[0] != "Steve" {
		t.Fatalf("recent log players = %v", players)
	}
	chat, ok := ParseLogLine(p, lines[1])
	if !ok || chat.Kind != "chat" || chat.Player != "Alex" || chat.Text != "hello all" {
		t.Fatalf("chat event = %+v, %v", chat, ok)
	}
	if done, ok := ParseLogLine(p, lines[4]); !ok || done.Kind != "done" {
		t.Fatalf("done event = %+v, %v", done, ok)
	}
}

func TestProfileConsoleAllowlistAndHighRiskWhitelistOff(t *testing.T) {
	p, err := Find("fabric", "1.20.1")
	if err != nil {
		t.Fatal(err)
	}
	if ok, high := CheckCommand(p, "list"); !ok || high {
		t.Fatalf("list rule: %v %v", ok, high)
	}
	if ok, high := CheckCommand(p, "whitelist off"); !ok || !high {
		t.Fatalf("whitelist off must be high risk: %v %v", ok, high)
	}
	for _, line := range []string{"list\nstop", "/list", "execute as @a run say hi", "whitelist off; stop"} {
		if ok, _ := CheckCommand(p, line); ok {
			t.Errorf("unsafe console command accepted: %q", line)
		}
	}
}

func TestJavaExecutableVersionHint(t *testing.T) {
	cases := map[string]string{
		"/usr/lib/jvm/java-17-openjdk-amd64/bin/java": "17",
		"/opt/jdk-21.0.4/bin/java":                    "21",
		"/usr/bin/java":                               "",
		"/opt/jre-8/bin/java":                         "8",
	}
	for input, want := range cases {
		if got := JavaMajorFromExecutable(input); got != want {
			t.Errorf("%q => %q want %q", input, got, want)
		}
	}
}

func TestDetectForgeAndPaperFromMetadataFixtures(t *testing.T) {
	for _, tc := range []struct{ dir, entry, body, want string }{
		{"mods", "META-INF/mods.toml", "[[mods]]\nmodId=\"fixtureforge\"\nversion=\"1\"", "forge"},
		{"mods", "META-INF/neoforge.mods.toml", "[[mods]]\nmodId=\"fixtureneo\"\nversion=\"1\"", "neoforge"},
		{"plugins", "paper-plugin.yml", "name: FixturePlugin\nversion: 1", "paper"},
	} {
		root := t.TempDir()
		if err := os.MkdirAll(filepath.Join(root, tc.dir), 0o755); err != nil {
			t.Fatal(err)
		}
		jar := writeJar(t, map[string]string{tc.entry: tc.body})
		body, err := os.ReadFile(jar)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, tc.dir, "fixture.jar"), body, 0o600); err != nil {
			t.Fatal(err)
		}
		got, _ := detectLoader(root)
		if got != tc.want {
			t.Errorf("loader detected %q want %q", got, tc.want)
		}
	}
}
