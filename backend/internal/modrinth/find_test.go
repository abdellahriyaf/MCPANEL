package modrinth

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestFindAndVersions(t *testing.T) {
	var last string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		last = r.URL.Query().Get("facets") + r.URL.Query().Get("loaders")
		if r.URL.Path == "/search" {
			w.Write([]byte(`{"hits":[{"project_id":"ab"}],"total_hits":7}`))
			return
		}
		w.Write([]byte(`[{"id":"b","version_type":"beta","files":[{}]},{"id":"r","version_type":"release","files":[{}]},{"id":"none"}]`))
	}))
	defer srv.Close()
	c := New("test")
	c.Base = srv.URL
	hits, total, err := c.Find(context.Background(), Query{Kind: "plugin", Loader: "paper", Sort: "downloads"})
	if err != nil || len(hits) != 1 || total != 7 || !strings.Contains(last, "categories:spigot") {
		t.Fatal(hits, total, err, last)
	}
	if _, _, err := c.Find(context.Background(), Query{Kind: "datapack", Loader: "datapack", Sort: "newest"}); err != nil || strings.Contains(last, "server_side") {
		t.Fatal(err, last)
	}
	v, err := c.LatestVersion(context.Background(), "ab", "1.21.1", "quilt")
	if err != nil || v.ID != "r" || !strings.Contains(last, "fabric") {
		t.Fatal(v, err, last)
	}
}
