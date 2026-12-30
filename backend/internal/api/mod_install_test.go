package api

import (
	"bytes"
	"crypto/sha512"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestInstallStagedJarCopiesAtomicallyWithoutOverwrite(t *testing.T) {
	root := t.TempDir()
	stage := filepath.Join(root, "stage")
	target := filepath.Join(root, "server", "mods")
	if err := os.MkdirAll(stage, 0o700); err != nil {
		t.Fatal(err)
	}
	want := []byte("synthetic jar bytes")
	if err := os.WriteFile(filepath.Join(stage, "sample-1.0.jar"), want, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := installStagedJar(stage, "sample-1.0.jar", target); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(target, "sample-1.0.jar"))
	if err != nil || string(got) != string(want) {
		t.Fatalf("installed contents = %q, err=%v", got, err)
	}
	if err := installStagedJar(stage, "sample-1.0.jar", target); err == nil {
		t.Fatal("second install unexpectedly overwrote existing JAR")
	}
	got, err = os.ReadFile(filepath.Join(target, "sample-1.0.jar"))
	if err != nil || string(got) != string(want) {
		t.Fatalf("existing contents changed: %q, err=%v", got, err)
	}
}

func TestInstallStagedJarRejectsSymlinkAndUnsafeInputs(t *testing.T) {
	root := t.TempDir()
	stage := filepath.Join(root, "stage")
	if err := os.Mkdir(stage, 0o700); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(root, "outside.jar")
	if err := os.WriteFile(outside, []byte("not for install"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(stage, "link.jar")); err != nil {
		t.Fatal(err)
	}
	if err := installStagedJar(stage, "link.jar", filepath.Join(root, "target")); err == nil {
		t.Fatal("symlinked staged source accepted")
	}
	if err := installStagedJar(stage, "../outside.jar", filepath.Join(root, "target")); err == nil {
		t.Fatal("path traversal filename accepted")
	}
}

func TestInstallStagedJarRejectsSymlinkedTargetDir(t *testing.T) {
	root := t.TempDir()
	stage := filepath.Join(root, "stage")
	outside := filepath.Join(root, "outside")
	if err := os.MkdirAll(stage, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(outside, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(stage, "ok.jar"), []byte("jar"), 0o600); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(root, "target")
	if err := os.Symlink(outside, target); err != nil {
		t.Fatal(err)
	}
	if err := installStagedJar(stage, "ok.jar", target); err == nil {
		t.Fatal("symlinked target directory accepted")
	}
}

func TestModInstallAddsRequiredDependencies(t *testing.T) {
	demoBytes := []byte("synthetic-demo-jar")
	libBytes := []byte("synthetic-lib-jar")
	demoHash := sha512.Sum512(demoBytes)
	libHash := sha512.Sum512(libBytes)
	modrinthServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v2/project/demo/version":
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprintf(w, `[{"id":"v-demo","version_number":"1.0.0","version_type":"release","files":[{"url":"http://%s/download/demo.jar","filename":"demo.jar","primary":true,"size":%d,"hashes":{"sha512":"%s"}}],"dependencies":[{"project_id":"lib","dependency_type":"required"}]}]`,
				r.Host, len(demoBytes), hex.EncodeToString(demoHash[:]))
		case "/v2/project/lib/version":
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprintf(w, `[{"id":"v-lib","version_number":"2.0.0","version_type":"release","files":[{"url":"http://%s/download/lib.jar","filename":"lib.jar","primary":true,"size":%d,"hashes":{"sha512":"%s"}}],"dependencies":[]}]`,
				r.Host, len(libBytes), hex.EncodeToString(libHash[:]))
		case "/download/demo.jar":
			_, _ = w.Write(demoBytes)
		case "/download/lib.jar":
			_, _ = w.Write(libBytes)
		default:
			http.NotFound(w, r)
		}
	}))
	defer modrinthServer.Close()

	e := setup(t)
	e.s.Modr.Base = modrinthServer.URL + "/v2"
	e.s.Modr.AllowHost = strings.TrimPrefix(modrinthServer.URL, "http://")
	e.s.Modr.HTTP = modrinthServer.Client()
	passwordFile := filepath.Join(e.dir, "restic.password")
	if err := os.WriteFile(passwordFile, []byte("test-only-restic-password\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	fakeRestic := filepath.Join(e.dir, "restic-test-double")
	script := `#!/bin/sh
if [ "$1" = backup ]; then
  printf '%s\n' '{"message_type":"summary","snapshot_id":"abcdef0123456789abcdef0123456789abcdef0123456789abcdef0123456789","total_bytes_processed":23,"time":"2026-12-20T18:00:00Z"}'
  exit 0
fi
exit 2
`
	if err := os.WriteFile(fakeRestic, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	e.s.Cfg.ResticBinary = fakeRestic
	e.s.Cfg.ResticRepository = filepath.Join(e.dir, "repository")
	e.s.Cfg.ResticPasswordFile = passwordFile

	c, csrf := e.login(t, "owner")
	w := e.do("POST", "/api/instances/s1/mods", map[string]any{"project": "demo", "confirm": true}, c, csrf)
	if w.Code != 201 {
		t.Fatalf("mod install with dependency returned %d: %s", w.Code, w.Body)
	}
	for file, want := range map[string][]byte{"demo.jar": demoBytes, "lib.jar": libBytes} {
		got, err := os.ReadFile(filepath.Join(e.dir, "mods", file))
		if err != nil || string(got) != string(want) {
			t.Fatalf("%s contents %q, err=%v", file, got, err)
		}
	}
	if !bytes.Contains(w.Body.Bytes(), []byte(`"file":"lib.jar"`)) || !bytes.Contains(w.Body.Bytes(), []byte(`"project":"lib"`)) {
		t.Fatalf("response did not list the automatically installed dependency: %s", w.Body)
	}
}

func TestModInstallRequiresAndRecordsSafetyBackup(t *testing.T) {
	for _, tc := range []struct {
		name     string
		backupOK bool
		wantCode int
		wantFile bool
	}{
		{name: "backup succeeds", backupOK: true, wantCode: 201, wantFile: true},
		{name: "backup fails", backupOK: false, wantCode: 502, wantFile: false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			jarBytes := []byte("synthetic-modrinth-jar")
			hash := sha512.Sum512(jarBytes)
			hashHex := hex.EncodeToString(hash[:])
			modrinthServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch {
				case r.URL.Path == "/v2/project/demo/version":
					w.Header().Set("Content-Type", "application/json")
					fmt.Fprintf(w, `[{"id":"version-id","version_number":"1.0.0","version_type":"release","files":[{"url":"http://%s/download","filename":"demo.jar","primary":true,"size":%d,"hashes":{"sha512":"%s"}}],"dependencies":[]}]`, r.Host, len(jarBytes), hashHex)
				case r.URL.Path == "/download":
					_, _ = w.Write(jarBytes)
				default:
					http.NotFound(w, r)
				}
			}))
			defer modrinthServer.Close()

			e := setup(t)
			e.s.Modr.Base = modrinthServer.URL + "/v2"
			e.s.Modr.AllowHost = strings.TrimPrefix(modrinthServer.URL, "http://")
			e.s.Modr.HTTP = modrinthServer.Client()

			passwordFile := filepath.Join(e.dir, "restic.password")
			if err := os.WriteFile(passwordFile, []byte("test-only-restic-password\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			argsFile := filepath.Join(e.dir, "restic-args.log")
			fakeRestic := filepath.Join(e.dir, "restic-test-double")
			backupExit := "0"
			if !tc.backupOK {
				backupExit = "1"
			}
			script := fmt.Sprintf(`#!/bin/sh
printf '%%s\n' "$*" >> %q
if [ "$1" = backup ]; then
  if [ %s -ne 0 ]; then exit 1; fi
  printf '%%s\n' '{"message_type":"summary","snapshot_id":"abcdef0123456789abcdef0123456789abcdef0123456789abcdef0123456789","total_bytes_processed":23,"time":"2026-12-20T18:00:00Z"}'
  exit 0
fi
exit 2
`, argsFile, backupExit)
			if err := os.WriteFile(fakeRestic, []byte(script), 0o700); err != nil {
				t.Fatal(err)
			}
			e.s.Cfg.ResticBinary = fakeRestic
			e.s.Cfg.ResticRepository = filepath.Join(e.dir, "repository")
			e.s.Cfg.ResticPasswordFile = passwordFile

			cookie, csrf := e.login(t, "owner")
			w := e.do("POST", "/api/instances/s1/mods", map[string]any{"project": "demo", "confirm": true}, cookie, csrf)
			if w.Code != tc.wantCode {
				t.Fatalf("mod install returned %d, expected %d: %s", w.Code, tc.wantCode, w.Body)
			}
			installed := filepath.Join(e.dir, "mods", "demo.jar")
			_, statErr := os.Stat(installed)
			if (statErr == nil) != tc.wantFile {
				t.Fatalf("installed file exists=%v, want %v (stat error %v)", statErr == nil, tc.wantFile, statErr)
			}
			if tc.wantFile {
				got, err := os.ReadFile(installed)
				if err != nil || string(got) != string(jarBytes) {
					t.Fatalf("installed file bytes %q err=%v", got, err)
				}
				if !bytes.Contains(w.Body.Bytes(), []byte(`"preInstallBackup":"abcdef01"`)) {
					t.Fatalf("response omitted safety backup: %s", w.Body)
				}
				if b, err := os.ReadFile(argsFile); err != nil || !bytes.Contains(b, []byte("pre-mod-install")) {
					t.Fatalf("safety snapshot tag absent: %s err=%v", b, err)
				}
			}
		})
	}
}
