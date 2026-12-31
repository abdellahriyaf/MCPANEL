package api

import (
	"mcpanel/internal/config"
	"os"
	"slices"
	"strings"
	"testing"
)

func TestCloudSwitches(t *testing.T) {
	s := &Server{Cfg: &config.Config{DataDir: t.TempDir()}}
	if off, err := s.cloudOff(); err != nil || len(off) != 0 {
		t.Fatal("default must be all on", off, err)
	}
	for _, n := range []string{"mega", "google", "mega"} {
		if err := s.setCloudOff(n, true); err != nil {
			t.Fatal(err)
		}
	}
	if off, _ := s.cloudOff(); !slices.Equal(off, []string{"google", "mega"}) {
		t.Fatal(off)
	}
	if err := s.cloudWrite(map[string]string{"google": "type = drive", "mega": "type = mega"}); err != nil {
		t.Fatal(err)
	}
	if err := s.cloudUpload(); err == nil || !strings.Contains(err.Error(), "switched off") {
		t.Fatal("uploaded with everything off", err)
	}
	if err := s.setCloudOff("google", false); err != nil {
		t.Fatal(err)
	}
	if off, _ := s.cloudOff(); !slices.Equal(off, []string{"mega"}) {
		t.Fatal(off)
	}
	for _, bad := range []string{"", "{}", "null", "[1]"} {
		if err := os.WriteFile(s.cloudOffFile(), []byte(bad), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := s.cloudUpload(); err != errCloudOff {
			t.Fatalf("%q: %v", bad, err)
		}
		if s.setCloudOff("mega", false) == nil {
			t.Fatalf("%q was overwritten", bad)
		}
	}
}
