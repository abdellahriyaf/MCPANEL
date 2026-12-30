package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestOAuthToken(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.FormValue("code") != "good" || r.FormValue("client_secret") != "s" {
			w.WriteHeader(400)
			return
		}
		w.Write([]byte(`{"access_token":"a","token_type":"bearer","refresh_token":"r","expires_in":60}`))
	}))
	defer srv.Close()
	wait := oauthWait{app: oauthApp{"i", "s"}}
	got, err := oauthToken(context.Background(), srv.URL, "good", wait)
	if err != nil || !strings.Contains(got, `"refresh_token":"r"`) {
		t.Fatal(got, err)
	}
	if _, err := oauthToken(context.Background(), srv.URL, "bad", wait); err == nil {
		t.Fatal("bad code accepted")
	}
}
