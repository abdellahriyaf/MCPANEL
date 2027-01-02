package mc

import "testing"

func TestItemDataFlag(t *testing.T) {
	for name, c := range map[string]struct {
		m    map[string]any
		want bool
	}{
		"plain":      {map[string]any{"id": "minecraft:dirt", "count": int64(3)}, false},
		"components": {map[string]any{"id": "minecraft:potion", "components": map[string]any{"minecraft:potion_contents": "x"}}, true},
		"old tag":    {map[string]any{"id": "minecraft:potion", "tag": map[string]any{"Potion": "x"}}, true},
		"old damage": {map[string]any{"id": "minecraft:wool", "Damage": int64(14)}, true},
	} {
		if it, ok := readItem(c.m, 0); !ok || it.Data != c.want {
			t.Errorf("%s: data = %v", name, it.Data)
		}
	}
}
