package api

import (
	"testing"

	"mcpanel/internal/config"
)

func TestHistoryIsCapped(t *testing.T) {
	s := &Server{Cfg: &config.Config{}}
	histMu.Lock()
	hist[s] = make([]sample, maxSamples)
	histMu.Unlock()
	defer delete(hist, s)
	s.takeSample()
	if n := len(hist[s]); n != maxSamples {
		t.Fatalf("got %d samples", n)
	}
	if pctUsed(100, 25) != 75 || pctUsed(0, 0) != 0 {
		t.Fatal("wrong percentage")
	}
}
