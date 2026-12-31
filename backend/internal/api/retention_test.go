package api

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"mcpanel/internal/restic"
)

func TestExpired(t *testing.T) {
	now := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	snap := func(id string, days int, tags ...string) restic.Snapshot {
		return restic.Snapshot{ID: id, Time: now.AddDate(0, 0, -days), Tags: tags}
	}
	list := []restic.Snapshot{snap("new", 0), snap("safe29", 29, "pre-restore"), snap("safe31", 31, "pre-mod-install"), snap("day1", 1), snap("day9", 9)}
	// A safety snapshot never takes a normal backup's place.
	list = append(list, restic.Snapshot{ID: "today-safe", Time: now.Add(time.Minute), Tags: []string{"pre-restore"}})
	for _, c := range []struct {
		limit, daily int
		want         []string
	}{{1, 0, []string{"day1", "day9", "safe31"}}, {0, 2, []string{"day9", "safe31"}}} {
		got := expired(list, c.limit, c.daily, 0, 0, now)
		slices.Sort(got)
		if !slices.Equal(got, c.want) {
			t.Fatal(c, got)
		}
	}
}

func TestTrashExpiresAfterSevenDays(t *testing.T) {
	e := setup(t)
	f := filepath.Join(e.dir, "x")
	os.WriteFile(f, nil, 0o644)
	id, err := e.s.trashMove(f, trashItem{Kind: "files", Server: "s1", Name: "x", Path: "x", dir: e.dir})
	if err != nil {
		t.Fatal(err)
	}
	e.s.purgeTrash(time.Now().Add(6 * 24 * time.Hour))
	if _, ok := e.s.trashRead(id); !ok {
		t.Fatal("removed too early")
	}
	e.s.purgeTrash(time.Now().Add(8 * 24 * time.Hour))
	if _, ok := e.s.trashRead(id); ok {
		t.Fatal("not removed")
	}
}
