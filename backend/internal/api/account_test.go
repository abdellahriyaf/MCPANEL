package api

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"mcpanel/internal/auth"
	"mcpanel/internal/store"
)

// Staff and viewers set up their own two-step login under My account: start returns a
// secret, a wrong code is refused, confirming the right code turns it on and signs the
// account out, and the next sign-in needs a fresh code.
func TestStaffTwoStepLoginSetup(t *testing.T) {
	e := setup(t)
	owner, _ := e.s.Store.Get("owner")
	if err := e.s.Store.Put(store.User{Name: "alex", PassHash: owner.PassHash, Role: "staff"}); err != nil {
		t.Fatal(err)
	}
	c, csrf := e.login(t, "alex")
	w := e.do("GET", "/api/account", nil, c, "")
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"role":"staff"`) || !strings.Contains(w.Body.String(), `"twoStep":false`) {
		t.Fatalf("account: %d %s", w.Code, w.Body)
	}
	w = e.do("POST", "/api/account", map[string]any{"action": "totp-start", "password": "owner-password-123"}, c, csrf)
	if w.Code != 200 {
		t.Fatalf("totp-start: %d %s", w.Code, w.Body)
	}
	var setupOut struct {
		Secret string `json:"secret"`
		Link   string `json:"link"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &setupOut); err != nil || setupOut.Secret == "" || !strings.HasPrefix(setupOut.Link, "otpauth://totp/mcpanel:alex?") {
		t.Fatalf("totp-start body: %s (%v)", w.Body, err)
	}
	if w = e.do("POST", "/api/account", map[string]any{"action": "totp-confirm", "password": "owner-password-123", "code": "000000"}, c, csrf); w.Code != 422 {
		t.Fatalf("wrong code accepted: %d %s", w.Code, w.Body)
	}
	code, err := auth.TOTP(setupOut.Secret, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if w = e.do("POST", "/api/account", map[string]any{"action": "totp-confirm", "password": "owner-password-123", "code": code}, c, csrf); w.Code != 200 {
		t.Fatalf("totp-confirm: %d %s", w.Code, w.Body)
	}
	if u, _ := e.s.Store.Get("alex"); !u.TOTPEnabled || u.TOTPSecret != setupOut.Secret {
		t.Fatalf("not saved: %+v", u)
	}
	if w = e.do("GET", "/api/account", nil, c, ""); w.Code != 401 {
		t.Fatalf("old session after setup: %d", w.Code)
	}
	if w = e.do("POST", "/api/login", map[string]string{"username": "alex", "password": "owner-password-123"}, nil, ""); w.Code != 401 {
		t.Fatalf("login without code: %d %s", w.Code, w.Body)
	}
	code, _ = auth.TOTP(setupOut.Secret, time.Now())
	w = e.do("POST", "/api/login", map[string]string{"username": "alex", "password": "owner-password-123", "code": code}, nil, "")
	if w.Code != 200 {
		t.Fatalf("login with code: %d %s", w.Code, w.Body)
	}
	var loginOut struct {
		CSRF string `json:"csrf"`
	}
	json.NewDecoder(w.Body).Decode(&loginOut)
	c = w.Result().Cookies()[0]
	csrf = loginOut.CSRF
	if w = e.do("POST", "/api/login", map[string]string{"username": "alex", "password": "owner-password-123", "code": code}, nil, ""); w.Code != 401 {
		t.Fatalf("replayed code accepted: %d %s", w.Code, w.Body)
	}
	if w = e.do("POST", "/api/account", map[string]any{"action": "totp-off", "password": "owner-password-123"}, c, csrf); w.Code != 200 {
		t.Fatalf("totp-off: %d %s", w.Code, w.Body)
	}
	if u, _ := e.s.Store.Get("alex"); u.TOTPEnabled || u.TOTPSecret != "" {
		t.Fatalf("not cleared: %+v", u)
	}
	w = e.do("POST", "/api/login", map[string]string{"username": "alex", "password": "owner-password-123"}, nil, "")
	if w.Code != 200 || w.Result().Cookies()[0].SameSite != http.SameSiteStrictMode {
		t.Fatalf("login after turning two-step off: %d %s", w.Code, w.Body)
	}
	json.NewDecoder(w.Body).Decode(&loginOut)
	c = w.Result().Cookies()[0]
	csrf = loginOut.CSRF
	// Setting up a new authenticator must not treat its codes as already used.
	w = e.do("POST", "/api/account", map[string]any{"action": "totp-start", "password": "owner-password-123"}, c, csrf)
	if w.Code != 200 {
		t.Fatalf("second totp-start: %d %s", w.Code, w.Body)
	}
	json.Unmarshal(w.Body.Bytes(), &setupOut)
	code, _ = auth.TOTP(setupOut.Secret, time.Now())
	if w = e.do("POST", "/api/account", map[string]any{"action": "totp-confirm", "password": "owner-password-123", "code": code}, c, csrf); w.Code != 200 {
		t.Fatalf("second totp-confirm: %d %s", w.Code, w.Body)
	}
	code, _ = auth.TOTP(setupOut.Secret, time.Now())
	if w = e.do("POST", "/api/login", map[string]string{"username": "alex", "password": "owner-password-123", "code": code}, nil, ""); w.Code != 200 {
		t.Fatalf("login with new authenticator: %d %s", w.Code, w.Body)
	}
}
