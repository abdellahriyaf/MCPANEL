package curseforge

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestSearchAndLatest(t *testing.T) {
	var query string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		query = r.URL.RawQuery
		if r.URL.Path == "/mods/search" {
			w.Write([]byte(`{"data":[{"id":1}]}`))
			return
		}
		w.Write([]byte(`{"data":[{"id":1,"releaseType":1,"fileDate":"2025"},{"id":2,"releaseType":2,"fileDate":"2026"}]}`))
	}))
	defer srv.Close()
	c := &Client{Base: srv.URL}
	if _, err := c.Search(context.Background(), "k", "", "1.21.1", "", "6", 17, 0, 0); err != nil {
		t.Fatal(err)
	}
	if query == "" {
		t.Fatal("no query")
	}
	f, err := c.Latest(context.Background(), "k", 5, "1.21.1", "fabric")
	if err != nil || f.ID != 1 {
		t.Fatal(f, err)
	}
	if _, err := c.Latest(context.Background(), "k", 5, "1.21.1", "paper"); err == nil {
		t.Fatal("unknown loader accepted")
	}
}
