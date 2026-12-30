// Package bridge validates the authenticated, versioned Fabric bridge heartbeat protocol.
package bridge

import (
	"crypto/subtle"
	"errors"
	"io"
	"math"
	"os"
	"regexp"
	"strings"
	"syscall"
	"time"
)

const ProtocolVersion = 1

var (
	serverIDRe  = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,31}$`)
	uuidRe      = regexp.MustCompile(`(?i)^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
	mcVersionRe = regexp.MustCompile(`^([0-9]+(\.[0-9]+){1,2}(-(pre|rc|snapshot)-?[0-9]+)?|[0-9]{2}w[0-9]{2}[a-z])$`)
)

type Player struct {
	UUID      string  `json:"uuid"`
	Name      string  `json:"name"`
	Dimension string  `json:"dimension"`
	X         float64 `json:"x"`
	Y         float64 `json:"y"`
	Z         float64 `json:"z"`
	Health    float64 `json:"health"`
	Food      int     `json:"food"`
	XPLevel   int     `json:"xpLevel"`
}
type Heartbeat struct {
	Protocol         int       `json:"protocol"`
	ServerID         string    `json:"serverId"`
	MinecraftVersion string    `json:"minecraftVersion"`
	SentAt           time.Time `json:"sentAt"`
	Ticks            int64     `json:"ticks"`
	Online           int       `json:"online"`
	MaxPlayers       int       `json:"maxPlayers"`
	Players          []Player  `json:"players"`
}

func LoadToken(path string) (string, error) {
	if path == "" {
		return "", errors.New("bridge is disabled")
	}
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return "", errors.New("bridge token file unavailable")
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() || st.Mode().Perm()&0o077 != 0 {
		return "", errors.New("bridge token file must be regular and mode 0600 or stricter")
	}
	b, err := io.ReadAll(io.LimitReader(f, 1024))
	if err != nil {
		return "", errors.New("bridge token file unavailable")
	}
	v := strings.TrimSpace(string(b))
	if len(v) < 32 || len(v) > 256 {
		return "", errors.New("bridge token must contain 32-256 characters")
	}
	return v, nil
}
func VerifyToken(expected, authorization string) bool {
	if len(expected) == 0 || !strings.HasPrefix(authorization, "Bearer ") {
		return false
	}
	got := strings.TrimPrefix(authorization, "Bearer ")
	return subtle.ConstantTimeCompare([]byte(expected), []byte(got)) == 1
}
func Validate(h Heartbeat, now time.Time, expectedID, expectedVersion string) error {
	if h.Protocol != ProtocolVersion {
		return errors.New("unsupported bridge protocol version")
	}
	if !serverIDRe.MatchString(h.ServerID) || h.ServerID != expectedID {
		return errors.New("bridge server identity mismatch")
	}
	if !mcVersionRe.MatchString(h.MinecraftVersion) {
		return errors.New("invalid Minecraft version")
	}
	if expectedVersion != "" && h.MinecraftVersion != expectedVersion {
		return errors.New("Minecraft version does not match configured server")
	}
	if h.SentAt.IsZero() || h.SentAt.Before(now.Add(-30*time.Second)) || h.SentAt.After(now.Add(30*time.Second)) {
		return errors.New("stale or future bridge heartbeat")
	}
	if h.Online < 0 || h.MaxPlayers < 0 || h.MaxPlayers > 1000 || h.Online > 1000 || len(h.Players) > 1000 || len(h.Players) != h.Online {
		return errors.New("invalid bridge player counts")
	}
	seen := map[string]bool{}
	for _, p := range h.Players {
		if !uuidRe.MatchString(p.UUID) || len(p.Name) < 1 || len(p.Name) > 16 || !regexp.MustCompile(`^[A-Za-z0-9_]+$`).MatchString(p.Name) {
			return errors.New("invalid bridge player identity")
		}
		k := strings.ToLower(p.UUID)
		if seen[k] {
			return errors.New("duplicate bridge player")
		}
		seen[k] = true
		if len(p.Dimension) < 1 || len(p.Dimension) > 128 || math.IsNaN(p.X) || math.IsNaN(p.Y) || math.IsNaN(p.Z) || math.IsInf(p.X, 0) || math.IsInf(p.Y, 0) || math.IsInf(p.Z, 0) || math.Abs(p.X) > 30_000_000 || math.Abs(p.Z) > 30_000_000 || math.Abs(p.Y) > 30_000_000 || math.IsNaN(p.Health) || math.IsInf(p.Health, 0) || p.Health < 0 || p.Health > 1_000_000 || p.Food < 0 || p.Food > 20 || p.XPLevel < 0 || p.XPLevel > 1_000_000 {
			return errors.New("invalid bridge player state")
		}
	}
	return nil
}
