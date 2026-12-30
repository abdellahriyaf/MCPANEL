package api

// Pictures from the latest release, used only when the server's own version has
// none. They are downloaded from Mojang onto this server and never shipped with
// the panel. Which items exist still follows the server's version.

import (
	"os"
	"path/filepath"
	"strings"
)

var pictureManifest = "https://piston-meta.mojang.com/mc/game/version_manifest_v2.json"

// renamedPictures maps an older item name to its name in the latest release.
var renamedPictures = func() map[string]string {
	m := map[string]string{}
	for _, pair := range strings.Fields(`grass:short_grass tallgrass:short_grass grass_path:dirt_path scute:turtle_scute
		sign:oak_sign wooden_door:oak_door boat:oak_boat fence:oak_fence fence_gate:oak_fence_gate trapdoor:oak_trapdoor
		wooden_button:oak_button wooden_pressure_plate:oak_pressure_plate wooden_slab:oak_slab planks:oak_planks
		log:oak_log log2:acacia_log leaves:oak_leaves leaves2:acacia_leaves sapling:oak_sapling wool:white_wool
		carpet:white_carpet bed:red_bed banner:white_banner stained_glass:white_stained_glass
		stained_glass_pane:white_stained_glass_pane stained_hardened_clay:white_terracotta hardened_clay:terracotta
		concrete:white_concrete concrete_powder:white_concrete_powder stonebrick:stone_bricks brick_block:bricks
		noteblock:note_block web:cobweb deadbush:dead_bush yellow_flower:dandelion red_flower:poppy waterlily:lily_pad
		reeds:sugar_cane fish:cod cooked_fish:cooked_cod dye:ink_sac speckled_melon:glistering_melon_slice
		golden_rail:powered_rail lit_pumpkin:jack_o_lantern mob_spawner:spawner netherbrick:nether_brick
		quartz_ore:nether_quartz_ore fireworks:firework_rocket firework_charge:firework_star
		chorus_fruit_popped:popped_chorus_fruit snow_layer:snow slime:slime_block magma:magma_block
		record_13:music_disc_13 record_cat:music_disc_cat`) {
		old, now, _ := strings.Cut(pair, ":")
		m[old] = now
	}
	return m
}()

// fallbackPicture returns the latest-release picture for a file such as "grass.png".
func (s *Server) fallbackPicture(file string) (*os.File, error) {
	names := []string{file}
	if now := renamedPictures[strings.TrimSuffix(file, ".png")]; now != "" {
		names = append(names, now+".png")
	}
	err := os.ErrNotExist
	for _, n := range names {
		for _, sub := range []string{"rendered", "items"} {
			var f *os.File
			if f, err = os.Open(filepath.Join(s.Cfg.DataDir, "fallback", sub, n)); err == nil {
				return f, nil
			}
		}
	}
	return nil, err
}

// fallbackNames lists every picture name the fallback can answer.
func (s *Server) fallbackNames() []string {
	have := map[string]bool{}
	for _, sub := range []string{"rendered", "items"} {
		es, _ := os.ReadDir(filepath.Join(s.Cfg.DataDir, "fallback", sub))
		for _, e := range es {
			if e.Type().IsRegular() && itemRe.MatchString(e.Name()) {
				have[strings.TrimSuffix(e.Name(), ".png")] = true
			}
		}
	}
	for old, now := range renamedPictures {
		if have[now] {
			have[old] = true
		}
	}
	out := make([]string, 0, len(have))
	for n := range have {
		out = append(out, n)
	}
	return out
}

// buildFallback downloads the latest release's pictures, once per release.
func (s *Server) buildFallback() error {
	var list struct{ Latest struct{ Release string } }
	if _, err := download(pictureManifest, &list); err != nil {
		return err
	}
	root := filepath.Join(s.Cfg.DataDir, "fallback")
	done := filepath.Join(root, "version3")
	if b, err := os.ReadFile(done); err == nil && string(b) == list.Latest.Release {
		return nil
	}
	if err := os.RemoveAll(root); err != nil {
		return err
	}
	if err := vanillaPictures(list.Latest.Release, filepath.Join(root, "items"), nil); err != nil {
		return err
	}
	return os.WriteFile(done, []byte(list.Latest.Release), 0o640)
}
