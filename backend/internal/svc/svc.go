// Package svc controls named systemd units only. No shell is ever invoked.
package svc

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

type Status struct {
	State     string `json:"state"` // active | inactive | failed | activating | deactivating | unknown
	PID       int    `json:"pid"`
	RSSKB     int    `json:"rssKB"`
	Simulated bool   `json:"simulated"`
}

type Controller interface {
	Status(ctx context.Context, unit string) (Status, error)
	Do(ctx context.Context, unit, action string) error
}

var unitRe = regexp.MustCompile(`^[A-Za-z0-9@._-]{1,100}\.service$`)

var allowed = map[string]bool{"start": true, "stop": true, "restart": true, "kill": true}

type Systemd struct{}

func (Systemd) Do(ctx context.Context, unit, action string) error {
	if !allowed[action] || !unitRe.MatchString(unit) {
		return fmt.Errorf("rejected")
	}
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	if action == "kill" {
		out, err := exec.CommandContext(ctx, "systemctl", "--no-ask-password", "kill", "--kill-who=all", "--signal=SIGKILL", "--", unit).CombinedOutput()
		if err != nil {
			return fmt.Errorf("systemctl kill failed: %s", strings.TrimSpace(string(out)))
		}
		return nil
	}
	if action == "start" {
		// Clear a failed state and systemd's start rate limit, so its 3-crash limit
		// cannot block a manual start after the cause was fixed.
		_ = exec.CommandContext(ctx, "systemctl", "--no-ask-password", "reset-failed", "--", unit).Run()
	}
	out, err := exec.CommandContext(ctx, "systemctl", "--no-ask-password", action, "--", unit).CombinedOutput()
	if err != nil {
		return fmt.Errorf("systemctl %s failed: %s", action, strings.TrimSpace(string(out)))
	}
	return nil
}

func (Systemd) Status(ctx context.Context, unit string) (Status, error) {
	if !unitRe.MatchString(unit) {
		return Status{State: "unknown"}, fmt.Errorf("rejected")
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "systemctl", "show", "-p", "ActiveState", "-p", "MainPID", "--", unit).Output()
	if err != nil {
		return Status{State: "unknown"}, err
	}
	st := Status{State: "unknown"}
	for _, l := range strings.Split(string(out), "\n") {
		k, v, _ := strings.Cut(l, "=")
		switch k {
		case "ActiveState":
			st.State = v
		case "MainPID":
			st.PID, _ = strconv.Atoi(v)
		}
	}
	if st.PID > 0 {
		st.RSSKB = rssKB(st.PID)
	}
	return st, nil
}

func rssKB(pid int) int {
	f, err := os.Open(fmt.Sprintf("/proc/%d/status", pid))
	if err != nil {
		return 0
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		if strings.HasPrefix(sc.Text(), "VmRSS:") {
			fs := strings.Fields(sc.Text())
			if len(fs) >= 2 {
				n, _ := strconv.Atoi(fs[1])
				return n
			}
		}
	}
	return 0
}

// Mock is used in development mode only; every status is flagged Simulated.
type Mock struct {
	mu sync.Mutex
	st map[string]string
}

func NewMock() *Mock { return &Mock{st: map[string]string{}} }

func (m *Mock) Status(_ context.Context, unit string) (Status, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s := m.st[unit]
	if s == "" {
		s = "inactive"
	}
	st := Status{State: s, Simulated: true}
	if s == "active" {
		st.PID, st.RSSKB = 4242, 2*1024*1024
	}
	return st, nil
}

func (m *Mock) Do(_ context.Context, unit, action string) error {
	if !allowed[action] || !unitRe.MatchString(unit) {
		return fmt.Errorf("rejected")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if action == "kill" {
		m.st[unit] = "failed"
		return nil
	}
	if action == "stop" {
		m.st[unit] = "inactive"
	} else {
		m.st[unit] = "active"
	}
	return nil
}
