package mc

import "strings"

// Before 1.13 one id covered many items, told apart by the "Damage" number, and
// some ids were different. legacyArt gives the modern name to use for the picture.
// The stored id is not changed, because commands on those versions need it.

var oldColors = strings.Fields("white orange magenta light_blue yellow lime pink gray light_gray cyan purple blue brown green red black")

var oldVariants = map[string][]string{
	"log":          strings.Fields("oak_log spruce_log birch_log jungle_log"),
	"log2":         strings.Fields("acacia_log dark_oak_log"),
	"planks":       strings.Fields("oak_planks spruce_planks birch_planks jungle_planks acacia_planks dark_oak_planks"),
	"sapling":      strings.Fields("oak_sapling spruce_sapling birch_sapling jungle_sapling acacia_sapling dark_oak_sapling"),
	"leaves":       strings.Fields("oak_leaves spruce_leaves birch_leaves jungle_leaves"),
	"leaves2":      strings.Fields("acacia_leaves dark_oak_leaves"),
	"wooden_slab":  strings.Fields("oak_slab spruce_slab birch_slab jungle_slab acacia_slab dark_oak_slab"),
	"stone":        strings.Fields("stone granite polished_granite diorite polished_diorite andesite polished_andesite"),
	"dirt":         strings.Fields("dirt coarse_dirt podzol"),
	"sand":         strings.Fields("sand red_sand"),
	"coal":         strings.Fields("coal charcoal"),
	"fish":         strings.Fields("cod salmon tropical_fish pufferfish"),
	"cooked_fish":  strings.Fields("cooked_cod cooked_salmon"),
	"golden_apple": strings.Fields("golden_apple enchanted_golden_apple"),
	"sandstone":    strings.Fields("sandstone chiseled_sandstone cut_sandstone"),
	"stonebrick":   strings.Fields("stone_bricks mossy_stone_bricks cracked_stone_bricks chiseled_stone_bricks"),
	"red_flower":   strings.Fields("poppy blue_orchid allium azure_bluet red_tulip orange_tulip white_tulip pink_tulip oxeye_daisy"),
	"dye":          strings.Fields("ink_sac red_dye green_dye cocoa_beans lapis_lazuli purple_dye cyan_dye light_gray_dye gray_dye pink_dye lime_dye yellow_dye light_blue_dye magenta_dye orange_dye bone_meal"),
}

var oldColored = map[string]string{
	"wool": "wool", "carpet": "carpet", "stained_glass": "stained_glass", "stained_glass_pane": "stained_glass_pane",
	"stained_hardened_clay": "terracotta", "concrete": "concrete", "concrete_powder": "concrete_powder",
}

var oldNames = map[string]string{
	"grass": "grass_block", "tallgrass": "short_grass", "yellow_flower": "dandelion", "waterlily": "lily_pad",
	"web": "cobweb", "noteblock": "note_block", "golden_rail": "powered_rail", "wooden_door": "oak_door",
	"sign": "oak_sign", "boat": "oak_boat", "fence": "oak_fence", "fence_gate": "oak_fence_gate",
	"wooden_button": "oak_button", "wooden_pressure_plate": "oak_pressure_plate", "trapdoor": "oak_trapdoor",
	"melon": "melon_slice", "melon_block": "melon", "reeds": "sugar_cane", "netherbrick": "nether_brick",
	"brick_block": "bricks", "hardened_clay": "terracotta", "snow_layer": "snow", "snow": "snow_block",
	"lit_pumpkin": "jack_o_lantern", "mob_spawner": "spawner", "speckled_melon": "glistering_melon_slice",
	"fireworks": "firework_rocket", "firework_charge": "firework_star", "quartz_ore": "nether_quartz_ore",
	"stone_stairs": "cobblestone_stairs", "nether_brick": "nether_bricks",
}

func legacyArt(id string, damage int64) string {
	name, ok := strings.CutPrefix(id, "minecraft:")
	if !ok {
		return ""
	}
	if v := oldVariants[name]; v != nil && damage >= 0 && damage < int64(len(v)) {
		return "minecraft:" + v[damage]
	}
	if kind := oldColored[name]; kind != "" && damage >= 0 && damage < 16 {
		return "minecraft:" + oldColors[damage] + "_" + kind
	}
	if n := oldNames[name]; n != "" {
		return "minecraft:" + n
	}
	return ""
}
