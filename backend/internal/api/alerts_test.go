package api

import "testing"

func TestAlertSteps(t *testing.T) {
	a := &alertState{}
	n := func(up bool, tps, disk float64) int { return len(a.step("s", up, tps, disk)) }
	if n(false, -1, 10) != 0 || n(true, 20, 10) != 0 || n(false, -1, 10) != 1 || n(false, -1, 10) != 0 || n(true, 20, 10) != 1 {
		t.Fatal("down/up")
	}
	if n(true, 5, 95) != 1 || n(true, 5, 95) != 0 || n(true, 5, 95) != 1 || n(true, 20, 95) != 1 {
		t.Fatal("lag/disk")
	}
	if hookRe.MatchString("https://example.com/api/webhooks/1/a") || !hookRe.MatchString("https://discord.com/api/webhooks/1/a-b_c") {
		t.Fatal("link check")
	}
}
