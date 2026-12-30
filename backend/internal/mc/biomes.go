package mc

import (
	"context"
	"encoding/binary"
	"errors"
	"hash/fnv"
	"image"
	"image/color"
	"io"
	"math/bits"
	"sort"
	"strconv"
	"strings"

	"mcpanel/internal/mcversion"
)

// DrawBiomes paints one pixel per block with the colour of the biome in that column.
// Modern chunks keep biomes per 4x4x4 cell in each section; older chunks keep a
// flat Level.Biomes array. It returns the picture and the number of unreadable chunks.
func DrawBiomes(ctx context.Context, f io.ReaderAt, mods map[string]color.NRGBA) (*image.NRGBA, int, error) {
	var head [4096]byte
	if _, err := f.ReadAt(head[:], 0); err != nil {
		return nil, 0, err
	}
	img := image.NewNRGBA(image.Rect(0, 0, regionSize, regionSize))
	used := map[uint32]bool{}
	left := &budget{data: maxTileData, nodes: maxTileNodes}
	skipped := 0
	for i := 0; i < 1024; i++ {
		if err := ctx.Err(); err != nil {
			return nil, 0, err
		}
		loc := binary.BigEndian.Uint32(head[i*4:])
		if loc == 0 {
			continue
		}
		if !claim(used, loc>>8, loc&0xff) {
			skipped++
			continue
		}
		root, err := readChunk(f, int64(loc>>8)*4096, int(loc&0xff)*4096, left)
		if errors.Is(err, ErrTooComplex) {
			return nil, 0, err
		}
		if err != nil || !drawChunkBiomes(img, i%32*16, i/32*16, root, mods) {
			skipped++
		}
	}
	return img, skipped, nil
}

func fillBiome(img *image.NRGBA, filled *[256]bool, ox, oz, x0, z0, w, h int, name string, mods map[string]color.NRGBA) {
	col, ok := mods[name]
	if !ok {
		col = biomeColor(name)
	}
	for z := z0; z < z0+h; z++ {
		for x := x0; x < x0+w; x++ {
			k := z*16 + x
			if filled[k] || x < 0 || x > 15 || z < 0 || z > 15 {
				continue
			}
			filled[k] = true
			img.SetNRGBA(ox+x, oz+z, col)
		}
	}
}

func drawChunkBiomes(img *image.NRGBA, ox, oz int, root map[string]any, mods map[string]color.NRGBA) bool {
	if level, ok := root["Level"].(map[string]any); ok {
		return drawLegacyBiomes(img, ox, oz, level, root, mods)
	}
	status, _ := root["Status"].(string)
	list, ok := root["sections"].([]any)
	if !ok || status == "" || len(list) > maxSections {
		return false
	}
	if strings.TrimPrefix(status, "minecraft:") != "full" {
		return true // not finished generating: leave blank
	}
	type sec struct {
		y       int
		palette []string
		data    []int64
	}
	secs := make([]sec, 0, len(list))
	for _, v := range list {
		m := obj(v)
		b := obj(m["biomes"])
		pl, _ := b["palette"].([]any)
		if len(pl) == 0 {
			continue
		}
		if len(pl) > maxPalette {
			return false
		}
		y, _ := m["Y"].(int64)
		s := sec{y: int(y), palette: make([]string, len(pl))}
		for i, p := range pl {
			s.palette[i], _ = p.(string)
		}
		s.data, _ = b["data"].([]int64)
		secs = append(secs, s)
	}
	if len(secs) == 0 {
		return false
	}
	sort.Slice(secs, func(a, b int) bool { return secs[a].y > secs[b].y })
	var filled [256]bool
	for _, s := range secs {
		width := max(1, bits.Len(uint(len(s.palette)-1)))
		per := 64 / width
		if len(s.palette) > 1 && len(s.data) < (64+per-1)/per {
			return false
		}
		mask := uint64(1<<width - 1)
		for cz := 0; cz < 4; cz++ {
			for cx := 0; cx < 4; cx++ {
				if filled[cz*4*16+cx*4] {
					continue
				}
				id := 0
				if len(s.palette) > 1 {
					// cell index: x fastest, then z, then the vertical cell; the top cell is the surface
					i := 3*16 + cz*4 + cx
					id = int(uint64(s.data[i/per]) >> (i % per * width) & mask)
				}
				if id >= len(s.palette) {
					return false
				}
				fillBiome(img, &filled, ox, oz, cx*4, cz*4, 4, 4, s.palette[id], mods)
			}
		}
	}
	return true
}

func drawLegacyBiomes(img *image.NRGBA, ox, oz int, level, root map[string]any, mods map[string]color.NRGBA) bool {
	version, _ := root["DataVersion"].(int64)
	status, _ := level["Status"].(string)
	if status != "" && strings.TrimPrefix(status, "minecraft:") != "full" && strings.TrimPrefix(status, "minecraft:") != "postprocessed" {
		return true
	}
	if status == "" && version >= mcversion.DataFlattening {
		return false // 1.13+ chunks without a status are incomplete or unknown
	}
	var filled [256]bool
	switch b := level["Biomes"].(type) {
	case []byte:
		if len(b) < 256 {
			return false
		}
		for c := 0; c < 256; c++ {
			name := numericBiome(int(b[c]))
			fillBiome(img, &filled, ox, oz, c%16, c/16, 1, 1, name, mods)
		}
		return true
	case []int32:
		if len(b) >= 1024 {
			// 1.15-1.17: 4x4x4 cells per section, y=0-255; take the topmost cell y=252-255.
			for cz := 0; cz < 4; cz++ {
				for cx := 0; cx < 4; cx++ {
					i := 63*16 + cz*4 + cx
					fillBiome(img, &filled, ox, oz, cx*4, cz*4, 4, 4, numericBiome(int(b[i])), mods)
				}
			}
			return true
		}
		if len(b) >= 256 {
			for c := 0; c < 256; c++ {
				fillBiome(img, &filled, ox, oz, c%16, c/16, 1, 1, numericBiome(int(b[c])), mods)
			}
			return true
		}
	case []int64:
		if len(b) >= 256 {
			for c := 0; c < 256; c++ {
				fillBiome(img, &filled, ox, oz, c%16, c/16, 1, 1, numericBiome(int(b[c])), mods)
			}
			return true
		}
	}
	return false
}

// numericBiome maps the numeric biome ids used before 1.18 to modern names.
var numericBiomeNames = map[int]string{
	0: "ocean", 1: "plains", 2: "desert", 3: "windswept_hills", 4: "forest", 5: "taiga",
	6: "swamp", 7: "river", 8: "nether_wastes", 9: "the_end", 10: "frozen_ocean",
	11: "frozen_river", 12: "snowy_plains", 13: "snowy_slopes", 14: "mushroom_fields",
	15: "mushroom_field_shore", 16: "beach", 17: "desert", 18: "windswept_forest",
	19: "taiga", 20: "stony_shore", 21: "jungle", 22: "jungle", 23: "jungle",
	24: "deep_ocean", 25: "stony_shore", 26: "snowy_beach", 27: "birch_forest",
	28: "birch_forest", 29: "dark_forest", 30: "snowy_taiga", 31: "snowy_taiga",
	32: "old_growth_pine_taiga", 33: "old_growth_pine_taiga", 34: "windswept_forest",
	35: "savanna", 36: "savanna_plateau", 37: "badlands", 38: "wooded_badlands",
	39: "badlands", 40: "the_end", 41: "the_end", 42: "the_end", 43: "the_end",
	44: "warm_ocean", 45: "lukewarm_ocean", 46: "cold_ocean", 47: "warm_ocean",
	48: "lukewarm_ocean", 49: "cold_ocean", 50: "frozen_ocean", 127: "the_void",
	129: "sunflower_plains", 130: "desert", 131: "windswept_hills", 132: "flower_forest",
	133: "taiga", 134: "swamp", 140: "ice_spikes", 149: "jungle", 151: "sparse_jungle",
	155: "old_growth_birch_forest", 156: "old_growth_birch_forest", 157: "dark_forest",
	158: "snowy_taiga", 160: "old_growth_spruce_taiga", 161: "old_growth_spruce_taiga",
	162: "windswept_gravelly_hills", 163: "windswept_hills", 164: "wooded_badlands",
	165: "badlands", 166: "bamboo_jungle", 167: "bamboo_jungle",
	168: "soul_sand_valley", 169: "crimson_forest", 170: "warped_forest", 171: "basalt_deltas",
}

func numericBiome(id int) string {
	if name, ok := numericBiomeNames[id]; ok {
		return name
	}
	// Mods use their own numbers before 1.18; give each one its own colour.
	return "modded:" + strconv.Itoa(id)
}

var biomeColors = map[string]color.NRGBA{
	"ocean":                    rgb(63, 118, 228),
	"deep_ocean":               rgb(42, 82, 170),
	"frozen_ocean":             rgb(115, 150, 220),
	"deep_frozen_ocean":        rgb(80, 115, 190),
	"cold_ocean":               rgb(75, 130, 220),
	"deep_cold_ocean":          rgb(55, 100, 180),
	"lukewarm_ocean":           rgb(80, 150, 220),
	"deep_lukewarm_ocean":      rgb(60, 120, 200),
	"warm_ocean":               rgb(90, 170, 220),
	"deep_warm_ocean":          rgb(70, 140, 205),
	"river":                    rgb(80, 140, 235),
	"frozen_river":             rgb(130, 170, 230),
	"beach":                    rgb(250, 222, 165),
	"snowy_beach":              rgb(240, 240, 248),
	"stony_shore":              rgb(140, 140, 138),
	"plains":                   rgb(141, 179, 99),
	"sunflower_plains":         rgb(160, 190, 90),
	"meadow":                   rgb(150, 180, 110),
	"snowy_plains":             rgb(235, 240, 248),
	"ice_spikes":               rgb(200, 225, 250),
	"snowy_slopes":             rgb(220, 235, 245),
	"frozen_peaks":             rgb(210, 230, 250),
	"jagged_peaks":             rgb(170, 190, 200),
	"stony_peaks":              rgb(150, 155, 150),
	"grove":                    rgb(200, 220, 230),
	"cherry_grove":             rgb(229, 190, 200),
	"desert":                   rgb(235, 200, 120),
	"badlands":                 rgb(200, 100, 60),
	"wooded_badlands":          rgb(150, 95, 60),
	"eroded_badlands":          rgb(190, 95, 55),
	"forest":                   rgb(5, 102, 33),
	"flower_forest":            rgb(120, 170, 80),
	"birch_forest":             rgb(100, 150, 80),
	"old_growth_birch_forest":  rgb(110, 160, 85),
	"dark_forest":              rgb(40, 80, 35),
	"taiga":                    rgb(11, 102, 89),
	"old_growth_pine_taiga":    rgb(60, 110, 85),
	"old_growth_spruce_taiga":  rgb(55, 100, 80),
	"snowy_taiga":              rgb(190, 210, 215),
	"windswept_forest":         rgb(90, 140, 110),
	"windswept_hills":          rgb(120, 150, 120),
	"windswept_gravelly_hills": rgb(140, 145, 135),
	"windswept_savanna":        rgb(170, 165, 90),
	"savanna":                  rgb(191, 183, 85),
	"savanna_plateau":          rgb(175, 170, 95),
	"jungle":                   rgb(83, 100, 50),
	"sparse_jungle":            rgb(100, 130, 60),
	"bamboo_jungle":            rgb(90, 160, 70),
	"swamp":                    rgb(60, 90, 45),
	"mangrove_swamp":           rgb(80, 100, 55),
	"mushroom_fields":          rgb(180, 120, 170),
	"mushroom_field_shore":     rgb(170, 140, 160),
	"nether_wastes":            rgb(127, 30, 30),
	"crimson_forest":           rgb(150, 30, 50),
	"warped_forest":            rgb(30, 110, 100),
	"soul_sand_valley":         rgb(90, 60, 50),
	"basalt_deltas":            rgb(80, 80, 85),
	"the_end":                  rgb(219, 222, 158),
	"end_highlands":            rgb(219, 222, 158),
	"end_midlands":             rgb(205, 212, 150),
	"end_barrens":              rgb(190, 200, 140),
	"small_end_islands":        rgb(200, 205, 160),
	"the_void":                 rgb(20, 20, 25),
}

func biomeColor(name string) color.NRGBA {
	name = strings.TrimPrefix(name, "minecraft:")
	if c, ok := biomeColors[name]; ok {
		return c
	}
	// Mod biomes are named "mod:biome". Guessing from words there painted all of
	// "betterend:..." as plain End, so each gets its own colour.
	if strings.Contains(name, ":") {
		return moddedBiomeColor(name)
	}
	switch {
	case strings.Contains(name, "ocean"):
		return rgb(63, 118, 228)
	case strings.Contains(name, "river"):
		return rgb(80, 140, 235)
	case strings.Contains(name, "end"):
		return rgb(219, 222, 158)
	case strings.Contains(name, "peak") || strings.Contains(name, "slope"):
		return rgb(200, 215, 230)
	}
	return moddedBiomeColor(name)
}

// moddedBiomeColor gives a biome the panel does not know its own colour, worked
// out from the name, so it stays the same on every draw.
func moddedBiomeColor(name string) color.NRGBA {
	h := fnv.New32a()
	_, _ = h.Write([]byte(name))
	n := h.Sum32()
	// Three channels from separate bytes, kept away from black and white.
	ch := func(shift uint) uint8 { return uint8(60 + (n>>shift&0xff)*170/255) }
	return color.NRGBA{ch(0), ch(8), ch(16), 255}
}
