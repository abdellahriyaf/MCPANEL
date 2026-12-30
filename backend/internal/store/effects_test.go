package store

import (
	"strings"
	"testing"
	"time"
)

func TestEffectQueueStore(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	now := time.Date(2026, 12, 27, 10, 0, 0, 0, time.UTC)
	e1 := QueuedEffect{ID: "e1", ServerID: "s1", UUID: "u1", Name: "Alex", Effect: "minecraft:speed", Seconds: 60, Level: 2, CreatedAt: now, CreatedBy: "owner"}
	e2 := QueuedEffect{ID: "e2", ServerID: "s1", UUID: "u1", Name: "Alex", Effect: "minecraft:night_vision", Seconds: 300, Level: 1, CreatedAt: now.Add(time.Second), CreatedBy: "owner"}
	e3 := QueuedEffect{ID: "e3", ServerID: "s1", UUID: "u2", Name: "Steve", Effect: "minecraft:speed", Seconds: 30, Level: 1, CreatedAt: now, CreatedBy: "owner"}
	e4 := QueuedEffect{ID: "e4", ServerID: "s2", UUID: "u1", Name: "Alex", Effect: "minecraft:speed", Seconds: 30, Level: 1, CreatedAt: now, CreatedBy: "owner"}
	for _, e := range []QueuedEffect{e2, e1, e3, e4} {
		if err := s.AddQueuedEffect(e); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.AddQueuedEffect(e1); err == nil {
		t.Fatal("duplicate queue id accepted")
	}
	list, err := s.QueuedEffects("s1", "u1")
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 || list[0].ID != "e1" || list[1].ID != "e2" {
		t.Fatalf("oldest first for one player: %+v", list)
	}
	if list[0].Effect != "minecraft:speed" || list[0].Seconds != 60 || list[0].Level != 2 || list[0].Name != "Alex" || list[0].CreatedBy != "owner" || list[0].Error != "" || !list[0].CreatedAt.Equal(now) {
		t.Fatalf("fields not preserved: %+v", list[0])
	}
	if list[0].ServerID != "s1" || list[0].UUID != "u1" {
		t.Fatalf("scope fields: %+v", list[0])
	}
	all, err := s.QueuedEffects("s1", "")
	if err != nil || len(all) != 3 {
		t.Fatalf("whole server: %d %v", len(all), err)
	}
	none, err := s.QueuedEffects("s3", "")
	if err != nil || none == nil || len(none) != 0 {
		t.Fatalf("empty list must be an empty array: %#v %v", none, err)
	}
	// An error is stored on the entry, cut to 300 bytes, and only for that server.
	if err := s.SetQueuedEffectError("s1", "e2", strings.Repeat("x", 400)); err != nil {
		t.Fatal(err)
	}
	if err := s.SetQueuedEffectError("s2", "e2", "wrong server"); err != nil {
		t.Fatal(err)
	}
	if err := s.SetQueuedEffectError("s3", "e1", "wrong server"); err != nil {
		t.Fatal(err)
	}
	list, _ = s.QueuedEffects("s1", "u1")
	if len(list[1].Error) != 300 || list[0].Error != "" {
		t.Fatalf("stored error: %q / %q", list[1].Error, list[0].Error)
	}
	// Deleting is scoped to server and player.
	if ok, err := s.DeleteQueuedEffect("s1", "u2", "e1"); err != nil || ok {
		t.Fatalf("deleted another player's entry: %v %v", ok, err)
	}
	if ok, err := s.DeleteQueuedEffect("s2", "u1", "e1"); err != nil || ok {
		t.Fatalf("deleted another server's entry: %v %v", ok, err)
	}
	if ok, err := s.DeleteQueuedEffect("s1", "u1", "e1"); err != nil || !ok {
		t.Fatalf("delete: %v %v", ok, err)
	}
	if ok, err := s.DeleteQueuedEffect("s1", "u1", "e1"); err != nil || ok {
		t.Fatalf("second delete should report nothing removed: %v %v", ok, err)
	}
	list, _ = s.QueuedEffects("s1", "u1")
	if len(list) != 1 || list[0].ID != "e2" {
		t.Fatalf("after delete: %+v", list)
	}
	// The queue survives closing and reopening the panel's store.
	dir := t.TempDir()
	s2, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := s2.AddQueuedEffect(e1); err != nil {
		t.Fatal(err)
	}
	s2.Close()
	s3, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer s3.Close()
	again, _ := s3.QueuedEffects("s1", "u1")
	if len(again) != 1 || again[0].ID != "e1" || again[0].Effect != "minecraft:speed" {
		t.Fatalf("queue did not persist: %+v", again)
	}
}
