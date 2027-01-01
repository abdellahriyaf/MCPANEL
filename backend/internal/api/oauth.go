package api

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

// "Connect with Google/Dropbox": the usual OAuth code flow, using the owner's own app.

type oauthProvider struct{ authURL, tokenURL, scope string }

var oauthProviders = map[string]oauthProvider{
	// drive.file only reaches files this app made
	"google":  {"https://accounts.google.com/o/oauth2/v2/auth", "https://oauth2.googleapis.com/token", "https://www.googleapis.com/auth/drive.file"},
	"dropbox": {"https://www.dropbox.com/oauth2/authorize", "https://api.dropboxapi.com/oauth2/token", ""},
}

type oauthApp struct {
	ID     string `json:"id"`
	Secret string `json:"secret"`
}

type oauthWait struct {
	provider, redirect, user string
	app                      oauthApp
	expires                  time.Time
}

var (
	oauthMu      sync.Mutex
	oauthPending = map[string]oauthWait{}
)

// oauthAppsLocked reads the saved app keys. A missing file means none are saved;
// any other read or parse problem is an error so saved keys are never replaced
// with an empty set. The caller holds cloudSettingsMu.
func (s *Server) oauthAppsLocked() (map[string]oauthApp, error) {
	out := map[string]oauthApp{}
	b, err := os.ReadFile(filepath.Join(s.Cfg.DataDir, "oauth.json"))
	if errors.Is(err, os.ErrNotExist) {
		return out, nil
	}
	if err != nil {
		return nil, err
	}
	if len(strings.TrimSpace(string(b))) == 0 || json.Unmarshal(b, &out) != nil || out == nil {
		return nil, errors.New("the saved sign-in settings are damaged")
	}
	return out, nil
}

func oneLine(v string) bool { return v != "" && len(v) < 500 && !strings.ContainsAny(v, " \r\n\t\x00") }

// oauthStart saves the app keys and returns the sign-in page to open.
func (s *Server) oauthStart(w http.ResponseWriter, r *http.Request, c ctx) {
	var req struct {
		Provider string `json:"provider"`
		ID       string `json:"id"`
		Secret   string `json:"secret"`
		Origin   string `json:"origin"`
	}
	if !decode(w, r, &req) {
		return
	}
	p, ok := oauthProviders[req.Provider]
	if !ok || c.Role != "owner" {
		writeErr(w, 403, "only the owner can connect cloud services")
		return
	}
	if req.Origin != "https://"+r.Host {
		writeErr(w, 422, "open the panel with its https:// address first")
		return
	}
	cloudSettingsMu.Lock()
	apps, err := s.oauthAppsLocked()
	if err != nil {
		cloudSettingsMu.Unlock()
		log.Printf("sign-in settings: %v", err)
		writeErr(w, 500, "could not read the saved sign-in settings; nothing was changed")
		return
	}
	app := apps[req.Provider]
	if req.ID != "" || req.Secret != "" {
		app = oauthApp{strings.TrimSpace(req.ID), strings.TrimSpace(req.Secret)}
	}
	if !oneLine(app.ID) || !oneLine(app.Secret) {
		cloudSettingsMu.Unlock()
		writeErr(w, 422, "enter the client ID and secret of your app")
		return
	}
	apps[req.Provider] = app
	b, err := json.Marshal(apps)
	if err == nil {
		err = writePrivateFile(filepath.Join(s.Cfg.DataDir, "oauth.json"), b)
	}
	cloudSettingsMu.Unlock()
	if err != nil {
		log.Printf("sign-in settings: save: %v", err)
		writeErr(w, 500, "could not save the settings")
		return
	}
	raw := make([]byte, 24)
	if _, err := rand.Read(raw); err != nil {
		writeErr(w, 500, "could not start the sign-in")
		return
	}
	state := hex.EncodeToString(raw)
	redirect := req.Origin + "/oauth/cloud"
	oauthMu.Lock()
	for k, v := range oauthPending {
		if time.Now().After(v.expires) {
			delete(oauthPending, k)
		}
	}
	if len(oauthPending) >= 20 {
		clear(oauthPending)
	}
	oauthPending[state] = oauthWait{req.Provider, redirect, c.User, app, time.Now().Add(10 * time.Minute)}
	oauthMu.Unlock()
	q := url.Values{"client_id": {app.ID}, "redirect_uri": {redirect}, "response_type": {"code"}, "state": {state}}
	if req.Provider == "google" {
		q.Set("scope", p.scope)
		q.Set("access_type", "offline")
		q.Set("prompt", "consent")
	} else {
		q.Set("token_access_type", "offline")
	}
	writeJSON(w, 200, map[string]string{"url": p.authURL + "?" + q.Encode()})
}

// safeReason limits what is repeated from a provider to a short error code.
var safeReason = regexp.MustCompile(`^[a-z_]{1,40}$`)

// oauthToken trades the code for a token and returns it the way rclone stores it.
func oauthToken(c context.Context, tokenURL, code string, wait oauthWait) (string, error) {
	form := url.Values{"grant_type": {"authorization_code"}, "code": {code}, "redirect_uri": {wait.redirect}, "client_id": {wait.app.ID}, "client_secret": {wait.app.Secret}}
	req, err := http.NewRequestWithContext(c, "POST", tokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	res, err := (&http.Client{Timeout: 30 * time.Second}).Do(req)
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	var t struct {
		Access  string `json:"access_token"`
		Type    string `json:"token_type"`
		Refresh string `json:"refresh_token"`
		Expires int    `json:"expires_in"`
		Error   string `json:"error"`
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 64<<10)).Decode(&t); err != nil || res.StatusCode != 200 || t.Refresh == "" {
		if safeReason.MatchString(t.Error) {
			return "", errors.New("the sign-in was not accepted (" + t.Error + ")")
		}
		return "", errors.New("the sign-in was not accepted")
	}
	b, err := json.Marshal(map[string]any{"access_token": t.Access, "token_type": t.Type, "refresh_token": t.Refresh, "expiry": time.Now().Add(time.Duration(t.Expires) * time.Second).UTC().Format(time.RFC3339)})
	return string(b), err
}

// oauthBack is where Google or Dropbox sends the browser. It has no session cookie
// check: the one-time state, made by the signed-in owner, is the proof.
func (s *Server) oauthBack(w http.ResponseWriter, r *http.Request) {
	state := r.URL.Query().Get("state")
	oauthMu.Lock()
	wait, ok := oauthPending[state]
	delete(oauthPending, state)
	oauthMu.Unlock()
	message := "Sign-in failed or expired. Go back to the panel and try again."
	if code := r.URL.Query().Get("code"); ok && code != "" && time.Now().Before(wait.expires) {
		token, err := oauthToken(r.Context(), oauthProviders[wait.provider].tokenURL, code, wait)
		if err != nil {
			s.Audit.Log(wait.user, "cloud.save", wait.provider, "failed", "oauth")
			if strings.HasPrefix(err.Error(), "the sign-in was not accepted") {
				message = "Sign-in failed: " + err.Error() + ". Check the client ID, secret and redirect address."
			}
		}
		if err == nil {
			p := wait.provider
			lines := []string{"type = " + cloudKinds[p].Type, "client_id = " + wait.app.ID, "client_secret = " + wait.app.Secret, "token = " + token}
			if p == "google" {
				lines = append(lines, "scope = drive.file")
			}
			// Hold the settings lock through the read, write and rollback so a
			// concurrent save cannot be overwritten or lost.
			cloudSettingsMu.Lock()
			sections, rerr := s.cloudReadLocked()
			var old string
			var hadOld bool
			if rerr == nil {
				old, hadOld = sections[p]
				sections[p] = strings.Join(lines, "\n")
				rerr = s.cloudWriteLocked(sections)
			}
			if rerr == nil {
				check, cancel := context.WithTimeout(r.Context(), time.Minute)
				err = s.cloudOpen(check, p)
				cancel()
			} else {
				err = rerr
			}
			if err != nil {
				// Do not keep details that cannot read and write the backup folder.
				if rerr == nil {
					if hadOld {
						sections[p] = old
					} else {
						delete(sections, p)
					}
					if werr := s.cloudWriteLocked(sections); werr != nil {
						log.Printf("cloud settings: rollback: %v", werr)
						message = "Sign-in worked, but the cloud settings could not be saved or undone. Check the panel data folder and try again."
					} else {
						message = "Sign-in worked, but the mcpanel-backup folder could not be opened. Check the app permissions and try again."
					}
				} else {
					log.Printf("cloud settings: %v", err)
					message = "Sign-in worked, but the cloud settings could not be saved. Check the panel data folder and try again."
				}
				cloudSettingsMu.Unlock()
			} else {
				cloudSettingsMu.Unlock()
				message = "Connected. You can close this tab and go back to the panel."
				s.Audit.Log(wait.user, "cloud.save", p, "ok", "oauth")
			}
		}
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = io.WriteString(w, message)
}
