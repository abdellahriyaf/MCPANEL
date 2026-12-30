package bridge

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func valid() Heartbeat {
	return Heartbeat{Protocol: 1, ServerID: "main", MinecraftVersion: "1.21.1", SentAt: time.Now(), Online: 1, MaxPlayers: 20, Players: []Player{{UUID: "123e4567-e89b-12d3-a456-426614174000", Name: "Steve", Dimension: "minecraft:overworld", X: 1, Y: 64, Z: 2, Health: 20, Food: 20}}}
}
func TestHeartbeatValidation(t *testing.T) {
	h := valid()
	if err := Validate(h, time.Now(), "main", "1.21.1"); err != nil {
		t.Fatal(err)
	}
	cases := []func(*Heartbeat){func(x *Heartbeat) { x.Protocol = 2 }, func(x *Heartbeat) { x.ServerID = "other" }, func(x *Heartbeat) { x.Online = 3 }, func(x *Heartbeat) { x.Players[0].X = 1e99 }, func(x *Heartbeat) { x.SentAt = time.Now().Add(-time.Hour) }, func(x *Heartbeat) { x.Players[0].UUID = "bad" }}
	for i, mut := range cases {
		x := valid()
		mut(&x)
		if Validate(x, time.Now(), "main", "1.21.1") == nil {
			t.Errorf("case %d accepted", i)
		}
	}
}
func TestTokenPermissionsAndAuthentication(t *testing.T) {
	p := filepath.Join(t.TempDir(), "token")
	os.WriteFile(p, []byte("0123456789abcdef0123456789abcdef"), 0o600)
	v, err := LoadToken(p)
	if err != nil {
		t.Fatal(err)
	}
	if !VerifyToken(v, "Bearer "+v) || VerifyToken(v, "Bearer wrong") {
		t.Fatal("token check")
	}
	os.Chmod(p, 0o644)
	if _, err := LoadToken(p); err == nil {
		t.Fatal("weak permissions accepted")
	}
}

func TestTokenRejectsSymlink(t *testing.T) {
	d := t.TempDir()
	target := filepath.Join(d, "target")
	link := filepath.Join(d, "link")
	if err := os.WriteFile(target, []byte("0123456789abcdef0123456789abcdef"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	if _, err := LoadToken(link); err == nil {
		t.Fatal("symlink token accepted")
	}
}
