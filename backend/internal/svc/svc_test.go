package svc

import (
	"context"
	"testing"
)

func TestSystemdRejectsUnapprovedActionAndUnit(t *testing.T) {
	c := Systemd{}
	if err := c.Do(context.Background(), "minecraft-main.service", "shell"); err == nil {
		t.Fatal("unknown action accepted")
	}
	if err := c.Do(context.Background(), "../../root.service", "start"); err == nil {
		t.Fatal("invalid unit accepted")
	}
	if _, err := c.Status(context.Background(), "bad;unit.service"); err == nil {
		t.Fatal("invalid status unit accepted")
	}
}

func TestMockControlsOnlyAllowlistedActions(t *testing.T) {
	m := NewMock()
	if err := m.Do(context.Background(), "minecraft-main.service", "start"); err != nil {
		t.Fatal(err)
	}
	if st, err := m.Status(context.Background(), "minecraft-main.service"); err != nil || st.State != "active" || !st.Simulated {
		t.Fatal(st, err)
	}
	if err := m.Do(context.Background(), "minecraft-main.service", "exec"); err == nil {
		t.Fatal("mock accepted unsupported action")
	}
}
