package modrinth

import (
	"context"
	"crypto/sha512"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"testing"
)

func fixture(t *testing.T, body string, hashOK bool) (*Client, *Version) {
	sum := sha512.Sum512([]byte(body))
	hs := hex.EncodeToString(sum[:])
	if !hashOK {
		hs = hex.EncodeToString(make([]byte, 64))
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/project/abcd/version" {
			u := "http://" + r.Host + "/cdn/m.jar"
			fmt.Fprintf(w, `[{"id":"v1","version_number":"1.0","version_type":"beta","files":[{"url":%q,"filename":"m-1.0.jar","primary":true,"size":%d,"hashes":{"sha512":%q}}],"dependencies":[{"project_id":"P7","dependency_type":"required"},{"project_id":"P8","dependency_type":"optional"}]},{"id":"v0","version_number":"0.9","version_type":"release","files":[{"url":%q,"filename":"m-0.9.jar","primary":true,"size":%d,"hashes":{"sha512":%q}}]}]`, u, len(body), hs, u, len(body), hs)
			return
		}
		if r.URL.Path == "/cdn/m.jar" {
			w.Write([]byte(body))
			return
		}
		w.WriteHeader(404)
	}))
	t.Cleanup(srv.Close)
	u, _ := url.Parse(srv.URL)
	c := New("test")
	c.Base, c.AllowHost = srv.URL, u.Host
	v, err := c.LatestVersion(context.Background(), "abcd", "1.21.1", "fabric")
	if err != nil {
		t.Fatal(err)
	}
	return c, v
}

func TestInstallVerifiesHash(t *testing.T) {
	c, v := fixture(t, "jar-bytes", true)
	if v.ID != "v0" {
		t.Fatalf("should prefer release, got %s", v.ID)
	}
	dir := t.TempDir()
	name, _, err := c.Download(context.Background(), v, dir)
	if err != nil || name != "m-0.9.jar" {
		t.Fatal(err, name)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, name)); string(b) != "jar-bytes" {
		t.Fatal("content")
	}
	if _, _, err := c.Download(context.Background(), v, dir); err == nil {
		t.Fatal("overwrite must be refused")
	}
}

func TestBadHashInstallsNothing(t *testing.T) {
	c, v := fixture(t, "jar-bytes", false)
	dir := t.TempDir()
	if _, _, err := c.Download(context.Background(), v, dir); err == nil {
		t.Fatal("bad hash accepted")
	}
	if es, _ := os.ReadDir(dir); len(es) != 0 {
		t.Fatalf("leftover files: %v", es)
	}
}

func TestHostAndNameRules(t *testing.T) {
	c := New("t")
	v := &Version{Files: []File{{URL: "https://evil.example/x.jar", Filename: "x.jar", Primary: true}}}
	v.Files[0].Hashes.SHA512 = hex.EncodeToString(make([]byte, 64))
	if _, _, err := c.Download(context.Background(), v, t.TempDir()); err == nil {
		t.Fatal("foreign host accepted")
	}
	for _, bad := range []string{"../x.jar", "a/b.jar", "x.txt", ".jar", " a.jar"} {
		if ValidJar(bad) {
			t.Fatal(bad)
		}
	}
}
