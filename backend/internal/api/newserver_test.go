package api

import (
	"archive/zip"
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoaderHelpers(t *testing.T) {
	all := []string{"21.0.1", "21.1.5", "21.1.9-beta", "26.1.0.3-beta"}
	for mcv, want := range map[string]string{"1.21.1": "21.1.5", "1.21": "21.0.1", "26.1": "26.1.0.3-beta", "1.20.1": ""} {
		if got := neoVersion(mcv, all); got != want {
			t.Fatalf("%s: %q want %q", mcv, got, want)
		}
	}
	old := javaList
	defer func() { javaList = old }()
	javaList = func() map[int]string { return map[int]string{17: "j17", 25: "j25"} }
	if p, _ := pickJava(16); p != "j17" {
		t.Fatal(p)
	}
	if _, err := pickJava(8); err == nil {
		t.Fatal("java 8 must be exact")
	}
}

func fabricServerJar(t *testing.T, version, loader, installer string) []byte {
	t.Helper()
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	add := func(name, body string) {
		w, err := z.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	add("META-INF/MANIFEST.MF", "Manifest-Version: 1.0\r\nImplementation-Title: FabricInstaller\r\nImplementation-Version: "+installer+"\r\nMain-Class: net.fabricmc.installer.ServerLauncher\r\n\r\n")
	add("install.properties", "fabric-loader-version="+loader+"\ngame-version="+version+"\n")
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestInstallFabricServer(t *testing.T) {
	var meta *httptest.Server
	jar := fabricServerJar(t, "1.21.1", "0.16.0", "1.0.1")
	wrong := fabricServerJar(t, "1.21.1", "0.16.0", "1.0.2")
	serveWrong := false
	meta = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/list":
			fmt.Fprintf(w, `{"versions":[{"id":"1.21.1","url":"%s/v"}]}`, meta.URL)
		case "/v":
			fmt.Fprint(w, `{"javaVersion":{"majorVersion":21}}`)
		case "/loader/1.21.1":
			fmt.Fprint(w, `[{"loader":{"version":"0.16.0","stable":true}}]`)
		case "/installer":
			fmt.Fprint(w, `[{"version":"1.0.1","stable":true}]`)
		case "/loader/1.21.1/0.16.0/1.0.1/server/jar":
			if serveWrong {
				w.Write(wrong)
				return
			}
			w.Write(jar)
		default:
			w.WriteHeader(404)
		}
	}))
	defer meta.Close()
	e := setup(t)
	e.s.Cfg.InstancesRoot = filepath.Join(e.s.Cfg.DataDir, "new")
	oldT, oldF, oldM, oldJ := templateUnit, fabricMeta, mojangList, javaList
	defer func() { templateUnit, fabricMeta, mojangList, javaList = oldT, oldF, oldM, oldJ }()
	templateUnit, fabricMeta, mojangList = filepath.Join(t.TempDir(), "t"), meta.URL, meta.URL+"/list"
	javaList = func() map[int]string { return map[int]string{21: "/j21"} }
	// Use made-up ports: the test must pass even when the host uses 25567 or 25568.
	oldProbe := probePort
	defer func() { probePort = oldProbe }()
	busy := 0
	probePort = func(port int) error {
		if port == busy {
			return fmt.Errorf("port %d is already in use on this machine", port)
		}
		return nil
	}
	c, csrf := e.login(t, "owner")
	body := func(port int, eula bool) map[string]any {
		return map[string]any{"id": "two", "name": "Two", "mcVersion": "1.21.1",
			"install": map[string]any{"port": port, "memoryGB": 2, "acceptEula": eula}}
	}
	post := func(b map[string]any, want int) {
		t.Helper()
		if w := e.do("POST", "/api/instances", b, c, csrf); w.Code != want {
			t.Fatalf("got %d want %d: %s", w.Code, want, w.Body)
		}
	}
	post(body(25567, true), 422) // template missing
	if err := os.WriteFile(templateUnit, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	post(body(25567, false), 422)
	post(body(25565, true), 422)
	busy = 25570 // a port used by another program on the host
	post(body(25570, true), 422)
	busy = 0
	javaList = func() map[int]string { return map[int]string{17: "/j17"} }
	post(body(25567, true), 502)
	dir := filepath.Join(e.s.Cfg.InstancesRoot, "two")
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatal("a refused install left a folder")
	}
	javaList = func() map[int]string { return map[int]string{21: "/j21"} }
	serveWrong = true // a jar built for another installer version is refused
	post(body(25567, true), 502)
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatal("a refused download left a server folder")
	}
	serveWrong = false
	post(body(25567, true), 201)
	for _, f := range []string{"server.jar", "eula.txt", "server.properties", "start.sh"} {
		if st, err := os.Stat(filepath.Join(dir, f)); err != nil || st.Mode().Perm() != 0o660 {
			t.Fatalf("%s: %v", f, err)
		}
	}
	if b, err := os.ReadFile(filepath.Join(dir, "server.jar")); err != nil || !bytes.Equal(b, jar) {
		t.Fatalf("server.jar is not the verified download: %v", err)
	}
	if left, _ := filepath.Glob(filepath.Join(e.s.Cfg.DataDir, ".download-*")); len(left) != 0 {
		t.Fatal("temporary download was left behind", left)
	}
	// Another server cannot take the same port; after removing it, the id can be used again.
	other := body(25567, true)
	other["id"] = "three"
	post(other, 422)
	other = body(25568, true)
	other["id"] = "three"
	post(other, 201)
	if w := e.do("DELETE", "/api/instances/three", map[string]any{"confirm": true}, c, csrf); w.Code != 200 {
		t.Fatalf("remove %d %s", w.Code, w.Body)
	}
	post(other, 201)
	if old, _ := filepath.Glob(filepath.Join(e.s.Cfg.InstancesRoot, "three.old-*", "server.jar")); len(old) != 1 {
		t.Fatal("old files were not kept")
	}
	del := func(name string, want int) {
		t.Helper()
		if w := e.do("POST", "/api/leftovers/delete", map[string]any{"name": name, "confirm": true}, c, csrf); w.Code != want {
			t.Fatalf("delete %s: %d %s", name, w.Code, w.Body)
		}
	}
	del("two", 409)
	del("..", 404)
	old, _ := filepath.Glob(filepath.Join(e.s.Cfg.InstancesRoot, "three.old-*"))
	del(filepath.Base(old[0]), 200)
	if w := e.do("POST", "/api/instances/two/rebuild", map[string]any{"confirm": true, "mcVersion": "1.21.1",
		"install": map[string]any{"type": "fabric", "port": 25567, "memoryGB": 1, "acceptEula": true}}, c, csrf); w.Code != 200 {
		t.Fatalf("rebuild %d %s", w.Code, w.Body)
	}
	if w := e.do("DELETE", "/api/instances/three", map[string]any{"confirm": true, "deleteFiles": true}, c, csrf); w.Code != 200 {
		t.Fatalf("delete with files %d %s", w.Code, w.Body)
	}
	if _, err := os.Stat(filepath.Join(e.s.Cfg.InstancesRoot, "three")); !os.IsNotExist(err) {
		t.Fatal("files were not deleted")
	}
	if m, err := os.ReadFile(filepath.Join(dir, "server.properties")); err != nil || !strings.Contains(string(m), "enable-rcon=true") || !strings.Contains(string(m), "white-list=true") {
		t.Fatalf("rcon not set up: %v", err)
	}
	for _, i := range e.s.instances() {
		if i.ID == "two" && i.Unit == "mcserver@two.service" && i.CommandFifo != "" {
			return
		}
	}
	t.Fatal("server not recorded")
}

func TestFace(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 64, 64))
	img.Set(8, 8, color.NRGBA{255, 0, 0, 255})
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	out, err := skinFace(b.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	got, _ := png.Decode(bytes.NewReader(out))
	if r, _, _, _ := got.At(0, 0).RGBA(); got.Bounds().Dx() != 8 || r != 0xffff {
		t.Fatal("wrong face")
	}
}
