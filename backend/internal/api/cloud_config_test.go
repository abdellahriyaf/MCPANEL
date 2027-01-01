package api

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"

	"mcpanel/internal/config"
)

func TestCloudReadErrorsAreNotTreatedAsEmpty(t *testing.T) {
	s := &Server{Cfg: &config.Config{DataDir: t.TempDir()}}
	if err := os.Mkdir(s.rcloneConf(), 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := s.cloudRead(); err == nil {
		t.Fatal("directory read as empty cloud settings")
	}
	w := httptest.NewRecorder()
	s.cloudGet(w, httptest.NewRequest("GET", "/api/cloud", nil), ctx{User: "owner", Role: "owner"})
	if w.Code != 500 {
		t.Fatalf("cloudGet with unreadable settings: %d %s", w.Code, w.Body)
	}
	if err := s.cloudUpload(); err == nil || !strings.Contains(err.Error(), "could not be read") {
		t.Fatalf("cloudUpload with unreadable settings: %v", err)
	}
	// Saving must not replace unreadable settings with a new file.
	r := httptest.NewRequest("POST", "/api/cloud", strings.NewReader(`{"provider":"google","remove":true}`))
	r.Header.Set("Content-Type", "application/json")
	w = httptest.NewRecorder()
	s.cloudSave(w, r, ctx{User: "owner", Role: "owner"})
	if w.Code != 500 || !strings.Contains(w.Body.String(), "could not read the saved cloud settings") {
		t.Fatalf("cloudSave with unreadable settings: %d %s", w.Code, w.Body)
	}
	if fi, err := os.Stat(s.rcloneConf()); err != nil || !fi.IsDir() {
		t.Fatalf("unreadable settings were replaced: %v %v", fi, err)
	}
	if err := os.Remove(s.rcloneConf()); err != nil {
		t.Fatal(err)
	}
	// Damaged content is refused, not read as "no services connected".
	if err := os.WriteFile(s.rcloneConf(), []byte("this is not an rclone config\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := s.cloudRead(); err == nil {
		t.Fatal("damaged settings accepted")
	}
	// Other rclone sections (not cloud backups) are allowed and mean no
	// cloud service is connected.
	if err := os.WriteFile(s.rcloneConf(), []byte("[other]\ntype = alias\nremote = /tmp\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got, err := s.cloudRead(); err != nil || len(got) != 0 {
		t.Fatalf("unrelated section: %v %v", got, err)
	}
	// A missing file still means no service is connected.
	if err := os.Remove(s.rcloneConf()); err != nil {
		t.Fatal(err)
	}
	if got, err := s.cloudRead(); err != nil || len(got) != 0 {
		t.Fatalf("missing file: %v %v", got, err)
	}
}

func TestOAuthSettingsReadErrorsAndPrivateSave(t *testing.T) {
	s := &Server{Cfg: &config.Config{DataDir: t.TempDir()}}
	path := filepath.Join(s.Cfg.DataDir, "oauth.json")
	if err := os.Mkdir(path, 0o700); err != nil {
		t.Fatal(err)
	}
	body := func() io.Reader {
		return strings.NewReader(`{"provider":"google","id":"id","secret":"secret","origin":"https://example.com"}`)
	}
	call := func() *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		r := httptest.NewRequest("POST", "https://example.com/api/cloud/oauth", body())
		r.Header.Set("Content-Type", "application/json")
		s.oauthStart(w, r, ctx{User: "owner", Role: "owner"})
		return w
	}
	if w := call(); w.Code != 500 || !strings.Contains(w.Body.String(), "could not read the saved sign-in settings") {
		t.Fatalf("unreadable oauth settings: %d %s", w.Code, w.Body)
	}
	if fi, err := os.Stat(path); err != nil || !fi.IsDir() {
		t.Fatalf("unreadable oauth settings were replaced: %v %v", fi, err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("{broken"), 0o600); err != nil {
		t.Fatal(err)
	}
	if w := call(); w.Code != 500 {
		t.Fatalf("damaged oauth settings accepted: %d %s", w.Code, w.Body)
	}
	if b, err := os.ReadFile(path); err != nil || string(b) != "{broken" {
		t.Fatalf("damaged oauth settings overwritten: %q %v", b, err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if w := call(); w.Code != 200 {
		t.Fatalf("save oauth settings: %d %s", w.Code, w.Body)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var apps map[string]oauthApp
	if err := json.Unmarshal(b, &apps); err != nil || apps["google"].ID != "id" || apps["google"].Secret != "secret" {
		t.Fatalf("saved oauth settings: %s %v", b, err)
	}
	if runtime.GOOS != "windows" && runtime.GOOS != "js" {
		if fi, err := os.Stat(path); err != nil || fi.Mode().Perm() != 0o600 {
			t.Fatalf("oauth settings mode: %v %v", fi, err)
		}
	}
	assertNoSettingsTemps(t, s.Cfg.DataDir)
}

func assertNoSettingsTemps(t *testing.T, dir string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		name := e.Name()
		if strings.HasPrefix(name, ".rclone.conf-") || strings.HasPrefix(name, ".oauth.json-") ||
			strings.HasPrefix(name, ".cloud-off.json-") || strings.HasPrefix(name, ".cloud-status.json-") ||
			name == "rclone.conf.new" || name == "oauth.json.new" || name == "cloud-off.json.new" {
			t.Fatalf("temporary settings file left behind: %s", name)
		}
	}
}

func TestCloudSettingsConcurrentSavesKeepBoth(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses a shell script as fake rclone")
	}
	e := setup(t)
	root := t.TempDir()
	writeFakeRclone(t, root, "exit 0\n")
	c, csrf := e.login(t, "owner")

	providers := []struct{ name, token string }{{"google", "token-google"}, {"dropbox", "token-dropbox"}}
	out := make([]*httptest.ResponseRecorder, len(providers))
	var wg sync.WaitGroup
	for i, p := range providers {
		wg.Add(1)
		go func(i int, name, token string) {
			defer wg.Done()
			out[i] = e.do("POST", "/api/cloud", map[string]any{"provider": name, "values": map[string]string{"token": token}}, c, csrf)
		}(i, p.name, p.token)
	}
	wg.Wait()
	for i, w := range out {
		if w.Code != 200 {
			t.Fatalf("save %s: %d %s", providers[i].name, w.Code, w.Body)
		}
	}
	sections, err := e.s.cloudRead()
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range providers {
		if !strings.Contains(sections[p.name], "token = "+p.token) {
			t.Fatalf("lost %s settings after concurrent saves: %v", p.name, sections)
		}
	}

	oauthOut := make([]*httptest.ResponseRecorder, len(providers))
	for i, p := range providers {
		wg.Add(1)
		go func(i int, name string) {
			defer wg.Done()
			oauthOut[i] = e.do("POST", "/api/cloud/oauth", map[string]string{
				"provider": name, "id": "id-" + name, "secret": "secret-" + name, "origin": "https://example.com",
			}, c, csrf)
		}(i, p.name)
	}
	wg.Wait()
	for i, w := range oauthOut {
		if w.Code != 200 {
			t.Fatalf("oauth %s: %d %s", providers[i].name, w.Code, w.Body)
		}
	}
	b, err := os.ReadFile(filepath.Join(e.s.Cfg.DataDir, "oauth.json"))
	if err != nil {
		t.Fatal(err)
	}
	var apps map[string]oauthApp
	if err := json.Unmarshal(b, &apps); err != nil {
		t.Fatal(err)
	}
	for _, p := range providers {
		if apps[p.name].ID != "id-"+p.name || apps[p.name].Secret != "secret-"+p.name {
			t.Fatalf("lost %s app after concurrent saves: %+v", p.name, apps)
		}
	}
	assertNoSettingsTemps(t, e.s.Cfg.DataDir)
}

func TestOAuthBackRestoresPreviousSettingsWhenOpenFails(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses a shell script as fake rclone")
	}
	e := setup(t)
	root := t.TempDir()
	writeFakeRclone(t, root, "exit 1\n")
	tokenSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.FormValue("code") != "good" {
			w.WriteHeader(400)
			return
		}
		w.Write([]byte(`{"access_token":"new-access","token_type":"bearer","refresh_token":"new-refresh","expires_in":60}`))
	}))
	defer tokenSrv.Close()
	p := oauthProviders["google"]
	oldTokenURL := p.tokenURL
	p.tokenURL = tokenSrv.URL
	oauthProviders["google"] = p
	defer func() {
		p.tokenURL = oldTokenURL
		oauthProviders["google"] = p
	}()
	oldConf := "[google]\ntype = drive\ntoken = old-google-token\n\n[dropbox]\ntype = dropbox\ntoken = keep-dropbox-token\n\n"
	if err := os.WriteFile(e.s.rcloneConf(), []byte(oldConf), 0o600); err != nil {
		t.Fatal(err)
	}
	c, csrf := e.login(t, "owner")
	w := e.do("POST", "/api/cloud/oauth", map[string]string{
		"provider": "google", "id": "client-id", "secret": "client-secret", "origin": "https://example.com",
	}, c, csrf)
	if w.Code != 200 {
		t.Fatalf("oauth start: %d %s", w.Code, w.Body)
	}
	var started struct{ URL string }
	if err := json.Unmarshal(w.Body.Bytes(), &started); err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse(started.URL)
	if err != nil {
		t.Fatal(err)
	}
	state := u.Query().Get("state")
	if state == "" {
		t.Fatalf("no state in %q", started.URL)
	}
	back := e.do("GET", "/oauth/cloud?code=good&state="+url.QueryEscape(state), nil, nil, "")
	if back.Code != 200 || !strings.Contains(back.Body.String(), "could not be opened") {
		t.Fatalf("oauth back: %d %s", back.Code, back.Body)
	}
	b, err := os.ReadFile(e.s.rcloneConf())
	if err != nil {
		t.Fatal(err)
	}
	conf := string(b)
	if !strings.Contains(conf, "old-google-token") || !strings.Contains(conf, "keep-dropbox-token") {
		t.Fatalf("previous settings lost after failed open: %s", conf)
	}
	if strings.Contains(conf, "new-refresh") || strings.Contains(conf, "new-access") {
		t.Fatalf("failed new settings kept: %s", conf)
	}
	assertNoSettingsTemps(t, e.s.Cfg.DataDir)
}

func TestWritePrivateFileConcurrentAndTidy(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "settings.json")
	const n = 24
	payloads := make([]string, n)
	for i := range payloads {
		payloads[i] = strings.Repeat(string(rune('a'+i)), 4096)
	}
	var wg sync.WaitGroup
	errs := make(chan error, n)
	for i := range payloads {
		wg.Add(1)
		go func(payload string) {
			defer wg.Done()
			if err := writePrivateFile(path, []byte(payload)); err != nil {
				errs <- err
			}
		}(payloads[i])
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatal(err)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	matched := false
	for _, p := range payloads {
		if string(b) == p {
			matched = true
			break
		}
	}
	if !matched {
		t.Fatalf("final file is not one complete payload (len %d)", len(b))
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != "settings.json" {
		t.Fatalf("temporary files left behind: %v", entries)
	}
	if runtime.GOOS != "windows" && runtime.GOOS != "js" {
		if fi, err := os.Stat(path); err != nil || fi.Mode().Perm() != 0o600 {
			t.Fatalf("mode: %v %v", fi, err)
		}
	}
}

func TestCloudSwitchFileUsesUniqueTemp(t *testing.T) {
	s := &Server{Cfg: &config.Config{DataDir: t.TempDir()}}
	for _, name := range []string{"google", "mega", "dropbox"} {
		if err := s.setCloudOff(name, true); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.setCloudOff("mega", false); err != nil {
		t.Fatal(err)
	}
	if off, err := s.cloudOff(); err != nil || len(off) != 3-1 {
		t.Fatalf("switches: %v %v", off, err)
	}
	assertNoSettingsTemps(t, s.Cfg.DataDir)
	// A unique temp name must not collide with an existing fixed-name file.
	if err := os.WriteFile(s.cloudOffFile()+".new", []byte("left by an old version"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := s.setCloudOff("google", false); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(s.Cfg.DataDir)
	if err != nil {
		t.Fatal(err)
	}
	names := []string{}
	for _, e := range entries {
		names = append(names, e.Name())
	}
	if len(names) != 2 {
		t.Fatalf("unexpected files after switch save: %v", names)
	}
}

// A stale save must not overwrite a two-step change made after the owner
// loaded the form; exercise the API path that used to write whole users.
func TestStaffSaveKeepsConcurrentTwoStepChange(t *testing.T) {
	e := setup(t)
	owner, csrf := e.login(t, "owner")
	w := e.do("POST", "/api/users", map[string]any{"name": "helper", "password": "helper-password-123", "role": "viewer", "new": true}, owner, csrf)
	if w.Code != 200 {
		t.Fatalf("create helper: %d %s", w.Code, w.Body)
	}
	before, ok := e.s.Store.Get("helper")
	if !ok || before.Role != "viewer" {
		t.Fatalf("helper: %+v %v", before, ok)
	}
	if err := e.s.Store.SetTOTP("helper", "JBSWY3DPEHPK3PXP", true); err != nil {
		t.Fatal(err)
	}
	// The owner changes only the role; two-step login must stay on.
	w = e.do("POST", "/api/users", map[string]any{"name": "helper", "password": "helper-password-456", "role": "staff"}, owner, csrf)
	if w.Code != 200 {
		t.Fatalf("update helper: %d %s", w.Code, w.Body)
	}
	after, ok := e.s.Store.Get("helper")
	if !ok || after.Role != "staff" || !after.TOTPEnabled || after.TOTPSecret != "JBSWY3DPEHPK3PXP" {
		t.Fatalf("two-step change lost: %+v", after)
	}
	// Resetting two-step clears only the authenticator.
	w = e.do("POST", "/api/users", map[string]any{"name": "helper", "password": "helper-password-789", "role": "staff", "resetTwoStep": true}, owner, csrf)
	if w.Code != 200 {
		t.Fatalf("reset helper: %d %s", w.Code, w.Body)
	}
	after, ok = e.s.Store.Get("helper")
	if !ok || after.TOTPEnabled || after.TOTPSecret != "" {
		t.Fatalf("two-step not reset: %+v", after)
	}
	// Owner cannot be edited through the staff form.
	if w := e.do("POST", "/api/users", map[string]any{"name": "owner", "password": "new-owner-password-123", "role": "staff"}, owner, csrf); w.Code != 409 {
		t.Fatalf("owner changed through staff form: %d %s", w.Code, w.Body)
	}
}
