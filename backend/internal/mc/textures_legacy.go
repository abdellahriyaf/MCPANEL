package mc

import "strings"

// The 1.8 to 1.12 game jar names many pictures differently ("log_spruce"
// instead of "spruce_log"). aliasOld also files them under the modern names.
func (t *TextureSet) aliasOld() {
	if _, ok := t.files["minecraft:block/log_oak"]; !ok {
		return
	}
	add := func(kind, old, name string) {
		for _, side := range []string{"", "_top"} {
			from, to := "minecraft:"+kind+"/"+old+side, "minecraft:"+kind+"/"+name+side
			if b, ok := t.files[from]; ok {
				if _, have := t.files[to]; !have {
					t.files[to] = b
				}
			}
		}
	}
	for _, w := range strings.Fields("oak spruce birch jungle acacia dark_oak") {
		old := w
		if w == "dark_oak" {
			old = "big_oak"
		}
		add("block", "log_"+old, w+"_log")
		add("block", "planks_"+old, w+"_planks")
		add("block", "leaves_"+old, w+"_leaves")
		add("block", "sapling_"+map[string]string{"dark_oak": "roofed_oak"}[w]+strings.Replace(w, "dark_oak", "", 1), w+"_sapling")
	}
	for _, c := range oldColors {
		old := c
		if c == "light_gray" {
			old = "silver"
		}
		add("block", "wool_colored_"+old, c+"_wool")
		add("block", "glass_"+old, c+"_stained_glass")
		add("block", "hardened_clay_stained_"+old, c+"_terracotta")
		add("block", "concrete_"+old, c+"_concrete")
		add("block", "concrete_powder_"+old, c+"_concrete_powder")
		add("item", "dye_powder_"+old, c+"_dye")
	}
	for _, s := range strings.Fields("granite diorite andesite") {
		add("block", "stone_"+s, s)
		add("block", "stone_"+s+"_smooth", "polished_"+s)
	}
	for old, name := range map[string]string{
		"grass_side": "grass_block_side", "grass_top": "grass_block_top", "stonebrick": "stone_bricks", "brick": "bricks",
		"cobblestone_mossy": "mossy_cobblestone", "sandstone_normal": "sandstone", "torch_on": "torch",
	} {
		add("block", old, name)
	}
	for _, m := range []struct{ old, now string }{{"wood", "wooden"}, {"gold", "golden"}} {
		for _, tool := range strings.Fields("sword pickaxe axe shovel hoe helmet chestplate leggings boots") {
			add("item", m.old+"_"+tool, m.now+"_"+tool)
		}
	}
	for old, name := range map[string]string{
		"beef_raw": "beef", "beef_cooked": "cooked_beef", "chicken_raw": "chicken", "chicken_cooked": "cooked_chicken",
		"porkchop_raw": "porkchop", "porkchop_cooked": "cooked_porkchop", "mutton_raw": "mutton", "mutton_cooked": "cooked_mutton",
		"fish_cod_raw": "cod", "fish_cod_cooked": "cooked_cod", "fish_salmon_raw": "salmon", "fish_salmon_cooked": "cooked_salmon",
		"apple_golden": "golden_apple", "seeds_wheat": "wheat_seeds", "bucket_empty": "bucket", "bucket_water": "water_bucket",
		"bucket_lava": "lava_bucket", "bucket_milk": "milk_bucket", "bow_standby": "bow", "book_normal": "book", "potato_baked": "baked_potato",
	} {
		add("item", old, name)
	}
}
