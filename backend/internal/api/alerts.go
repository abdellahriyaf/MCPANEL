package api

// Discord alerts. The webhook link is a secret: kept in <dataDir>/alerts.json and never sent back.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"syscall"
	"time"
)

const (
	lowTPS   = 15.0
	lowFor   = 3 // minutes in a row
	diskFull = 90.0
)

// Only Discord addresses are accepted, so the panel cannot be made to call other places.
var hookRe = regexp.MustCompile(`^https://(discord\.com|discordapp\.com)/api/webhooks/\d+/[A-Za-z0-9_-]+$`)

type alertState struct {
	wasUp, down, lagging, full bool
	slow                       int
}

type alerter struct {
	mu    sync.Mutex
	state map[string]*alertState
}

var (
	alerters sync.Map // *Server -> *alerter
	// sendHook is replaced in tests.
	sendHook = postDiscord
)

func postDiscord(ctx context.Context, url, text string) error {
	b, _ := json.Marshal(map[string]any{"content": text, "allowed_mentions": map[string]any{"parse": []string{}}})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(b))
	if err != nil {
		return errors.New("bad webhook link")
	}
	req.Header.Set("Content-Type", "application/json")
	c := &http.Client{Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := c.Do(req)
	if err != nil {
		return errors.New("Discord could not be reached") // the error text would contain the link
	}
	res.Body.Close()
	if res.StatusCode/100 != 2 {
		return fmt.Errorf("Discord answered %d", res.StatusCode)
	}
	return nil
}

func (s *Server) webhook() string {
	var v struct {
		URL string `json:"url"`
	}
	b, err := os.ReadFile(filepath.Join(s.Cfg.DataDir, "alerts.json"))
	if err != nil || json.Unmarshal(b, &v) != nil || !hookRe.MatchString(v.URL) {
		return ""
	}
	return v.URL
}

// step returns the messages for one reading. up: the server runs; tps<0: no reading.
func (a *alertState) step(name string, up bool, tps, disk float64) []string {
	var out []string
	switch {
	case up && a.down:
		out, a.down = append(out, "✅ "+name+" is running again."), false
	case !up && a.wasUp:
		out, a.down = append(out, "🔴 "+name+" is no longer running."), true
	}
	a.wasUp = up
	if up && tps >= 0 && tps < lowTPS {
		a.slow++
		if a.slow >= lowFor && !a.lagging {
			out, a.lagging = append(out, fmt.Sprintf("🐢 %s is lagging: TPS %.1f.", name, tps)), true
		}
	} else {
		a.slow = 0
		if a.lagging && up && tps >= lowTPS {
			out, a.lagging = append(out, "✅ "+name+" is no longer lagging."), false
		} else if !up {
			a.lagging = false
		}
	}
	if disk >= diskFull && !a.full {
		out, a.full = append(out, fmt.Sprintf("💾 %s: the disk is %.0f%% full.", name, disk)), true
	} else if disk >= 0 && disk < diskFull-3 {
		a.full = false
	}
	return out
}

func (s *Server) checkAlerts(ctx context.Context, tps map[string]float64) {
	url := s.webhook()
	v, _ := alerters.LoadOrStore(s, &alerter{state: map[string]*alertState{}})
	a := v.(*alerter)
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, i := range s.instances() {
		st := a.state[i.ID]
		if st == nil {
			st = &alertState{}
			a.state[i.ID] = st
		}
		state := s.statusCtx(ctx, i).Status.State
		if state == "" || state == "unknown" {
			continue
		}
		t, ok := tps[i.ID]
		if !ok {
			t = -1
		}
		disk := -1.0
		var fs syscall.Statfs_t
		if syscall.Statfs(i.Dir, &fs) == nil {
			disk = pctUsed(float64(fs.Blocks), float64(fs.Bavail))
		}
		for _, m := range st.step(strings.TrimSpace(i.Name), state == "active", t, disk) {
			if url == "" {
				continue
			}
			if err := sendHook(ctx, url, m); err != nil {
				log.Printf("alerts: %v", err)
			}
		}
	}
}

func (s *Server) alerts(w http.ResponseWriter, r *http.Request, _ ctx) {
	if r.Method == http.MethodPost {
		var req struct {
			URL    string `json:"url"`
			Remove bool   `json:"remove"`
			Test   bool   `json:"test"`
		}
		if !decode(w, r, &req) {
			return
		}
		path := filepath.Join(s.Cfg.DataDir, "alerts.json")
		switch {
		case req.Test:
			url := s.webhook()
			if url == "" {
				writeErr(w, 400, "save a webhook link first")
				return
			}
			if err := sendHook(r.Context(), url, "✅ Test alert from your Minecraft panel."); err != nil {
				writeErr(w, 502, err.Error())
				return
			}
		case req.Remove:
			if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
				writeErr(w, 500, "could not remove the link")
				return
			}
		default:
			u := strings.TrimSpace(req.URL)
			if !hookRe.MatchString(u) {
				writeErr(w, 400, "that is not a Discord webhook link")
				return
			}
			b, _ := json.Marshal(map[string]string{"url": u})
			err := os.WriteFile(path+".tmp", b, 0o600)
			if err == nil {
				err = os.Rename(path+".tmp", path)
			}
			if err != nil {
				writeErr(w, 500, "could not save the link")
				return
			}
		}
	}
	writeJSON(w, 200, map[string]any{"set": s.webhook() != ""})
}
