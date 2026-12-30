package api

import (
	"archive/zip"
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
)

func TestFallbackPicturesFromLatestRelease(t *testing.T) {
	var jar bytes.Buffer
	z := zip.NewWriter(&jar)
	w, _ := z.Create("assets/minecraft/textures/item/short_grass.png")
	_, _ = w.Write(regTestPNG(t, 16))
	_ = z.Close()
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/list":
			_, _ = io.WriteString(w, `{"latest":{"release":"26.9"},"versions":[{"id":"26.9","url":"`+srv.URL+`/v"}]}`)
		case "/v":
			_, _ = io.WriteString(w, `{"downloads":{"client":{"url":"`+srv.URL+`/jar"}}}`)
		default:
			_, _ = w.Write(jar.Bytes())
		}
	}))
	defer srv.Close()
	old := pictureManifest
	pictureManifest = srv.URL + "/list"
	defer func() { pictureManifest = old }()

	e := setup(t)
	if err := e.s.buildFallback(); err != nil {
		t.Fatal(err)
	}
	c, _ := e.login(t, "owner")
	for _, name := range []string{"short_grass", "grass"} {
		if !slices.Contains(e.s.fallbackNames(), name) {
			t.Fatal("not listed: " + name)
		}
		if res := e.do("GET", "/api/item-assets/"+name+".png", nil, c, ""); res.Code != 200 {
			t.Fatalf("%s: %d", name, res.Code)
		}
	}
}
