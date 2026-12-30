package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"mcpanel/internal/auth"
)

func loginFrom(e *env, ip, password, code string) *httptest.ResponseRecorder {
	var b bytes.Buffer
	json.NewEncoder(&b).Encode(map[string]string{"username": "owner", "password": password, "code": code})
	r := httptest.NewRequest(http.MethodPost, "/api/login", &b)
	r.RemoteAddr = ip + ":1000"
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	e.h.ServeHTTP(w, r)
	return w
}

func TestStrangerCannotLockOutOwner(t *testing.T) {
	e := setup(t)
	for range 8 {
		loginFrom(e, "203.0.113.5", "wrong-password-000", "")
	}
	if w := loginFrom(e, "203.0.113.5", "owner-password-123", ""); w.Code != 429 {
		t.Fatal("guesser not slowed", w.Code)
	}
	if w := loginFrom(e, "198.51.100.9", "owner-password-123", ""); w.Code != 200 {
		t.Fatal("owner locked out", w.Code, w.Body)
	}
}

func TestWrongCodesAreLimitedAcrossAddresses(t *testing.T) {
	e := setup(t)
	u, _ := e.s.Store.Get("owner")
	u.TOTPSecret, u.TOTPEnabled = auth.NewTOTPSecret(), true
	if err := e.s.Store.Put(u); err != nil {
		t.Fatal(err)
	}
	right, _ := auth.TOTP(u.TOTPSecret, time.Now())
	wrong := "000000"
	if right == wrong {
		wrong = "111111"
	}
	for n := range 20 {
		loginFrom(e, "203.0.113."+strconv.Itoa(n+1), "owner-password-123", wrong)
	}
	if w := loginFrom(e, "198.51.100.9", "owner-password-123", right); w.Code != 429 {
		t.Fatal("codes can be guessed from many addresses", w.Code)
	}
}

func TestReplaceFileKeepsModeAndLeavesNoTemp(t *testing.T) {
	d := t.TempDir()
	p := filepath.Join(d, "a.cfg")
	os.WriteFile(p, []byte("old"), 0o600)
	os.Chmod(p, 0o660)
	before, _ := os.Stat(p)
	if err := replaceFile(p, []byte("new")); err != nil {
		t.Fatal(err)
	}
	after, _ := os.Stat(p)
	b, _ := os.ReadFile(p)
	if string(b) != "new" || after.Mode() != before.Mode() || os.SameFile(before, after) {
		t.Fatal(string(b), after.Mode())
	}
	if list, _ := os.ReadDir(d); len(list) != 1 {
		t.Fatal("temporary file left", list)
	}
	os.Symlink(p, filepath.Join(d, "link"))
	if replaceFile(filepath.Join(d, "link"), []byte("x")) == nil {
		t.Fatal("wrote through a link")
	}
}
