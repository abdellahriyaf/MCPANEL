package mc

import (
	"strings"
	"testing"
)

func TestMove112(t *testing.T) {
	slots := map[int64]map[string]any{0: {"Slot": int64(0), "id": "minecraft:dirt", "Count": int64(5), "Damage": int64(0)}}
	read := func() (map[string]any, error) {
		l := []any{}
		for _, v := range slots {
			l = append(l, v)
		}
		return map[string]any{"Inventory": l}, nil
	}
	ask := func(c string) (string, error) {
		switch {
		case strings.Contains(c, "hotbar.1 minecraft:dirt 5 0"):
			slots[1] = map[string]any{"Slot": int64(1), "id": "minecraft:dirt", "Count": int64(5), "Damage": int64(0)}
		case strings.Contains(c, "hotbar.0 minecraft:air"):
			delete(slots, 0)
		}
		return "Replaced slot", nil
	}
	if err := move112(ask, read, "Alex", Loc{Path: []int{0}}, Loc{Path: []int{1}}); err != nil || slots[0] != nil || slots[1] == nil {
		t.Fatal(err, slots)
	}
	slots[1]["tag"] = map[string]any{}
	if err := move112(ask, read, "Alex", Loc{Path: []int{1}}, Loc{Path: []int{0}}); err == nil || slots[0] != nil {
		t.Fatal("tagged item moved")
	}
}

func TestSplit112(t *testing.T) {
	item := func(slot, n int64) any {
		return map[string]any{"Slot": slot, "id": "minecraft:dirt", "Count": n, "Damage": int64(0)}
	}
	inv := []any{item(0, 5)}
	read := func() (map[string]any, error) { return map[string]any{"Inventory": inv}, nil }
	var sent []string
	ask := func(c string) (string, error) {
		sent = append(sent, c)
		if strings.Contains(c, "hotbar.1 minecraft:dirt 2 0") {
			inv = []any{item(0, 5), item(1, 2)}
		}
		return "Replaced slot", nil
	}
	if err := split112(ask, read, "Alex", Loc{Path: []int{0}}, []Loc{{Path: []int{1}}}, 2); err != nil || !strings.Contains(sent[len(sent)-1], "hotbar.0 minecraft:dirt 3 0") {
		t.Fatal(err, sent)
	}
}
