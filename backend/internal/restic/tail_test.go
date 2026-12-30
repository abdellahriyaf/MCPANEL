package restic

import (
	"strings"
	"testing"
)

func TestBackupOutputKeepsSummary(t *testing.T) {
	b := limitedBuffer{limit: 1024, tail: true}
	for i := 0; i < 500; i++ {
		b.Write([]byte("{\"message_type\":\"status\"}\n"))
	}
	b.Write([]byte("{\"snapshot_id\":\"abcdef12\"}\n"))
	if got := snapshotFromOutput(b.buf); got != "abcdef12" || len(b.buf) > 1024 {
		t.Fatalf("id %q, %d bytes", got, len(b.buf))
	}
	if !strings.Contains(string(b.buf), "status") {
		t.Fatal("expected earlier lines too")
	}
}
