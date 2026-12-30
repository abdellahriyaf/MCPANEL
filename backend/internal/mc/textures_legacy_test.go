package mc

import "testing"

func TestAliasOld(t *testing.T) {
	s := &TextureSet{files: map[string][]byte{"minecraft:block/log_oak": {1}, "minecraft:block/log_spruce": {2}, "minecraft:block/log_spruce_top": {3}, "minecraft:item/gold_sword": {4}}}
	s.aliasOld()
	for _, k := range []string{"block/spruce_log", "block/spruce_log_top", "item/golden_sword"} {
		if s.files["minecraft:"+k] == nil {
			t.Error("missing", k)
		}
	}
}
