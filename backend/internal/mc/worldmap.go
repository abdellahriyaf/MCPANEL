package mc

// Top-down pictures of the world, read from <level>/region/r.X.Z.mca (Java 1.18+ chunk layout).
// Only the Overworld for now. Chunks that were never fully generated stay transparent.
// Block colors are a small built-in table until jar textures are used.

import (
	"bytes"
	"compress/gzip"
	"compress/zlib"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"image/color"
	"io"
	"math"
	"math/bits"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"mcpanel/internal/mcversion"
)

const (
	regionSize    = 512
	maxRegionFile = 512 << 20
	maxChunkData  = 16 << 20
	maxSections   = 256  // the tallest world a datapack can make has 254
	maxPalette    = 4096 // one entry per block in a section
	MaxRegions    = 4096 // areas listed at once, nearest to the world's middle first
)

// Limits for drawing one region, so a damaged or hostile file cannot keep the panel busy.
// Real regions stay far below both.
var (
	maxTileData  = 1 << 30 // decompressed bytes
	maxTileNodes = 1 << 26 // NBT values
)

// ErrTooComplex means a region file asks for more work than any real world needs.
var ErrTooComplex = errors.New("region file is too large or damaged to draw")

type budget struct {
	data, nodes int
	buf         bytes.Buffer // reused between chunks
}

var regionRe = regexp.MustCompile(`^r\.(-?\d{1,6})\.(-?\d{1,6})\.mca$`)

// Region is one 512x512 block square that has a file on disk.
type Region struct {
	X       int   `json:"x"`
	Z       int   `json:"z"`
	ModTime int64 `json:"modTime"` // unix milliseconds
}

func levelName(dir string) string {
	if p, err := ReadProperties(dir); err == nil {
		if l := strings.TrimSpace(p["level-name"]); l != "" {
			return l
		}
	}
	return "world"
}

// ListRegions returns the world name and its Overworld region files.
func ListRegions(dir string) (string, []Region, error) { return ListDimRegions(dir, "overworld") }

// maxScan bounds how many directory entries one listing reads.
const maxScan = 200_000

// ListDimRegions is ListRegions for the overworld, nether or end.
func ListDimRegions(dir, dim string) (string, []Region, error) {
	world := levelName(dir)
	rel, ok := RegionRel(dir, world, dim)
	if !ok {
		return world, nil, errors.New("unknown dimension")
	}
	p, err := SafeJoin(dir, rel)
	if err != nil {
		return world, nil, err
	}
	out := []Region{}
	d, err := os.Open(p)
	if errors.Is(err, os.ErrNotExist) {
		return world, out, nil
	}
	if err != nil {
		return world, nil, err
	}
	defer d.Close()
	far := func(r Region) int { return max(r.X, -r.X-1, r.Z, -r.Z-1) }
	// Only the nearest MaxRegions are ever held, plus one batch.
	nearest := func() {
		if len(out) > MaxRegions {
			sort.Slice(out, func(a, b int) bool { return far(out[a]) < far(out[b]) })
			out = out[:MaxRegions]
		}
	}
	for seen := 0; seen < maxScan; {
		ents, err := d.ReadDir(1024)
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return world, nil, err
		}
		seen += len(ents)
		for _, e := range ents {
			m := regionRe.FindStringSubmatch(e.Name())
			if m == nil || !e.Type().IsRegular() {
				continue
			}
			fi, err := e.Info()
			if err != nil || fi.Size() < 8192 { // empty placeholder files have no chunks
				continue
			}
			x, _ := strconv.Atoi(m[1])
			z, _ := strconv.Atoi(m[2])
			out = append(out, Region{x, z, fi.ModTime().UnixMilli()})
		}
		nearest()
	}
	sort.Slice(out, func(a, b int) bool {
		return out[a].Z < out[b].Z || out[a].Z == out[b].Z && out[a].X < out[b].X
	})
	return world, out, nil
}

// OpenRegion opens one Overworld region file. The caller closes it.
func OpenRegion(dir string, x, z int) (world string, f *os.File, st os.FileInfo, err error) {
	return OpenDimRegion(dir, "overworld", x, z)
}

// OpenDimRegion is OpenRegion for any dimension.
func OpenDimRegion(dir, dim string, x, z int) (world string, f *os.File, st os.FileInfo, err error) {
	world = levelName(dir)
	rel, ok := RegionRel(dir, world, dim)
	if !ok {
		return world, nil, nil, errors.New("unknown dimension")
	}
	f, st, err = openRegular(dir, fmt.Sprintf("%s/r.%d.%d.mca", rel, x, z), os.O_RDONLY)
	if err == nil && (st.Size() < 8192 || st.Size() > maxRegionFile) {
		f.Close()
		return world, nil, nil, errors.New("region file has an unexpected size")
	}
	return world, f, st, err
}

// RegionImage draws a region, one pixel per block. skipped counts chunks that could not be read
// (damaged, being written, or saved in a format this reader does not know).
func RegionImage(ctx context.Context, f io.ReaderAt) (img *image.NRGBA, skipped int, err error) {
	return DimImage(ctx, f, false)
}

// DimImage is RegionImage; roofed looks under the Nether's bedrock ceiling.
func DimImage(ctx context.Context, f io.ReaderAt, roofed bool) (img *image.NRGBA, skipped int, err error) {
	return drawRegion(ctx, f, roofed, nil, nil)
}

// The heights a Y level can be asked for: the widest world a datapack can make.
const (
	MinLevel = -2032
	MaxLevel = 2031
)

// LevelImage draws the highest visible block at or below level. Blocks further down are darker,
// so caves and drops stand out from the layer itself.
func LevelImage(ctx context.Context, f io.ReaderAt, level int) (img *image.NRGBA, skipped int, err error) {
	return drawRegion(ctx, f, false, &level, nil)
}

// Draw is DimImage or LevelImage using the server's own texture colors where it has them.
func Draw(ctx context.Context, f io.ReaderAt, roofed bool, level *int, colors map[string]color.NRGBA) (*image.NRGBA, int, error) {
	return drawRegion(ctx, f, roofed && level == nil, level, colors)
}

func drawRegion(ctx context.Context, f io.ReaderAt, roofed bool, level *int, colors map[string]color.NRGBA) (img *image.NRGBA, skipped int, err error) {
	var head [4096]byte
	if _, err := f.ReadAt(head[:], 0); err != nil {
		return nil, 0, err
	}
	img = image.NewNRGBA(image.Rect(0, 0, regionSize, regionSize))
	height := make([]int, regionSize*regionSize)
	used := map[uint32]bool{} // sectors already claimed by a chunk
	left := &budget{data: maxTileData, nodes: maxTileNodes}
	for i := 0; i < 1024; i++ {
		if err := ctx.Err(); err != nil {
			return nil, 0, err
		}
		loc := binary.BigEndian.Uint32(head[i*4:])
		if loc == 0 {
			continue
		}
		if !claim(used, loc>>8, loc&0xff) {
			skipped++ // two chunks cannot share sectors
			continue
		}
		root, err := readChunk(f, int64(loc>>8)*4096, int(loc&0xff)*4096, left)
		if errors.Is(err, ErrTooComplex) {
			return nil, 0, err
		}
		if err != nil || !drawChunk(img, height, i%32*16, i/32*16, root, roofed, level, colors) {
			skipped++
		}
	}
	shade(img, height)
	return img, skipped, nil
}

func claim(used map[uint32]bool, first, count uint32) bool {
	if count == 0 {
		return false
	}
	for n := first; n < first+count; n++ {
		if used[n] {
			return false
		}
	}
	for n := first; n < first+count; n++ {
		used[n] = true
	}
	return true
}

func readChunk(f io.ReaderAt, off int64, room int, left *budget) (map[string]any, error) {
	var h [5]byte
	if off < 8192 {
		return nil, errNBT
	}
	if _, err := f.ReadAt(h[:], off); err != nil {
		return nil, err
	}
	n := int(binary.BigEndian.Uint32(h[:4]))
	if n < 2 || n+4 > room {
		return nil, errNBT
	}
	var r io.Reader = io.NewSectionReader(f, off+5, int64(n-1))
	var err error
	switch h[4] {
	case 1:
		r, err = gzip.NewReader(r)
	case 2:
		r, err = zlib.NewReader(r)
	case 3:
	case 4:
		var raw []byte
		if raw, err = lz4Blocks(r, maxChunkData); err == nil {
			r = bytes.NewReader(raw)
		}
	default: // an external .mcc file
		return nil, errNBT
	}
	if err != nil {
		return nil, err
	}
	limit := min(maxChunkData, left.data)
	left.buf.Reset()
	_, err = left.buf.ReadFrom(io.LimitReader(r, int64(limit)+1))
	got := left.buf.Len()
	left.data -= min(got, limit)
	if got > limit {
		if limit < maxChunkData {
			return nil, ErrTooComplex
		}
		return nil, errNBT
	}
	if err != nil {
		return nil, err
	}
	allowed := min(maxDocNodes, left.nodes)
	d := &nbtR{r: bytes.NewReader(left.buf.Bytes()), longs: true, bytes: true, ints: true, nodes: allowed}
	defer func() {
		left.nodes -= allowed - max(d.nodes, 0)
	}()
	if t, err := d.b(); err != nil || t != 10 {
		return nil, errNBT
	}
	if _, err := d.str(); err != nil {
		return nil, err
	}
	v, err := d.payload(10, 0)
	if err != nil {
		if d.nodes < 0 && allowed < maxDocNodes {
			return nil, ErrTooComplex
		}
		return nil, err
	}
	return v.(map[string]any), nil
}

type section struct {
	y       int
	palette []string
	data    []int64
	legacy  bool // before 1.16, indexes span across the 64-bit longs
}

// drawChunk paints the highest visible block of each column. It reports false for an unknown layout.
func drawChunk(img *image.NRGBA, height []int, ox, oz int, root map[string]any, roofed bool, level *int, colors map[string]color.NRGBA) bool {
	root = upgradeChunk(root)
	if root == nil {
		return false
	}
	status, _ := root["Status"].(string)
	list, ok := root["sections"].([]any)
	if !ok || status == "" || len(list) > maxSections {
		return false
	}
	if strings.TrimPrefix(status, "minecraft:") != "full" {
		return true // not finished generating: leave blank
	}
	secs := make([]section, 0, len(list))
	for _, v := range list {
		m := obj(v)
		bs := obj(m["block_states"])
		pl, _ := bs["palette"].([]any)
		if len(pl) == 0 {
			continue
		}
		if len(pl) > maxPalette {
			return false
		}
		y, _ := m["Y"].(int64)
		s := section{y: int(y), palette: make([]string, len(pl))}
		visible := false
		for i, p := range pl {
			s.palette[i], _ = obj(p)["Name"].(string)
			visible = visible || !unseen(s.palette[i])
		}
		s.data, _ = bs["data"].([]int64)
		s.legacy, _ = bs["legacy"].(bool)
		if visible || roofed {
			secs = append(secs, s)
		}
	}
	sort.Slice(secs, func(a, b int) bool { return secs[a].y > secs[b].y })
	var done, open [256]bool
	left := 256
	for _, s := range secs {
		width := max(4, bits.Len(uint(len(s.palette)-1)))
		per := 64 / width
		if len(s.palette) > 1 {
			need := (4096 + per - 1) / per
			if s.legacy {
				need = (4096*width + 63) / 64
			}
			if len(s.data) < need {
				return false
			}
		}
		top := 15
		if level != nil {
			if s.y > MaxLevel/16 || s.y*16 > *level {
				continue
			}
			top = min(15, *level-s.y*16)
		}
		for y := top; y >= 0 && left > 0; y-- {
			for c := 0; c < 256; c++ {
				if done[c] {
					continue
				}
				id := 0
				if len(s.palette) > 1 {
					i := y*256 + c
					if s.legacy {
						bit := i * width
						v := uint64(s.data[bit/64]) >> (bit % 64)
						if bit%64+width > 64 {
							v |= uint64(s.data[bit/64+1]) << (64 - bit%64)
						}
						id = int(v & (1<<width - 1))
					} else {
						id = int(uint64(s.data[i/per]) >> (i % per * width) & (1<<width - 1))
					}
				}
				if id >= len(s.palette) || unseen(s.palette[id]) {
					open[c] = open[c] || (roofed && s.y*16+y < 127)
					continue
				}
				if roofed && !open[c] {
					continue // still in the ceiling
				}
				x, z := ox+c%16, oz+c/16
				col, ok := colors[s.palette[id]]
				if !ok {
					col = blockColor(s.palette[id])
				}
				if level != nil {
					col = darker(col, *level-(s.y*16+y))
				}
				img.SetNRGBA(x, z, col)
				height[z*regionSize+x] = s.y*16 + y
				done[c] = true
				left--
			}
		}
	}
	return true
}

// darker dims a block by how far it lies below the chosen level, down to 40% brightness.
func darker(c color.NRGBA, depth int) color.NRGBA {
	f := max(0.4, 1-float64(depth)*0.04)
	return rgb(uint8(float64(c.R)*f), uint8(float64(c.G)*f), uint8(float64(c.B)*f))
}

// shade makes slopes visible: brighter when higher than the block to the north, darker when lower.
func shade(img *image.NRGBA, height []int) {
	for i := regionSize; i < len(height); i++ {
		p, north := i*4, (i-regionSize)*4
		if img.Pix[p+3] == 0 || img.Pix[north+3] == 0 || height[i] == height[i-regionSize] {
			continue
		}
		f := 1.15
		if height[i] < height[i-regionSize] {
			f = 0.82
		}
		for k := 0; k < 3; k++ {
			img.Pix[p+k] = uint8(math.Min(255, float64(img.Pix[p+k])*f))
		}
	}
}

// unseen lists air and small things that would only speckle the ground.
func unseen(id string) bool {
	switch strings.TrimPrefix(id, "minecraft:") {
	case "", "air", "cave_air", "void_air", "barrier", "light", "structure_void",
		"short_grass", "grass", "tall_grass", "fern", "large_fern", "dead_bush":
		return true
	}
	return false
}

// Checked in order; the first word found in the block name wins.
var blockColors = []struct {
	word string
	c    color.NRGBA
}{
	{"water", rgb(63, 118, 228)}, {"seagrass", rgb(63, 118, 228)}, {"kelp", rgb(63, 118, 228)}, {"bubble_column", rgb(63, 118, 228)},
	{"lava", rgb(232, 100, 24)}, {"snow", rgb(240, 245, 248)}, {"ice", rgb(150, 190, 250)},
	{"sandstone", rgb(216, 203, 155)}, {"red_sand", rgb(190, 102, 33)}, {"soul_", rgb(80, 62, 50)}, {"sand", rgb(219, 207, 163)},
	{"gravel", rgb(131, 127, 126)}, {"clay", rgb(160, 166, 179)},
	{"cherry_leaves", rgb(229, 173, 194)}, {"leaves", rgb(52, 101, 36)},
	{"grass_block", rgb(110, 166, 70)}, {"moss", rgb(89, 109, 45)}, {"mycelium", rgb(111, 99, 105)}, {"podzol", rgb(106, 67, 24)},
	{"farmland", rgb(120, 80, 50)}, {"dirt", rgb(134, 96, 67)}, {"mud", rgb(60, 57, 61)},
	{"netherrack", rgb(111, 54, 53)}, {"nylium", rgb(130, 40, 50)}, {"basalt", rgb(75, 74, 80)}, {"blackstone", rgb(42, 36, 41)}, {"wart_block", rgb(120, 20, 20)}, {"end_stone", rgb(219, 222, 158)}, {"obsidian", rgb(20, 18, 30)},
	{"terracotta", rgb(152, 94, 68)}, {"deepslate", rgb(80, 80, 82)}, {"brick", rgb(150, 97, 83)},
	{"planks", rgb(162, 130, 78)}, {"_log", rgb(102, 81, 50)}, {"_wood", rgb(102, 81, 50)},
	{"stone", rgb(125, 125, 125)}, {"andesite", rgb(136, 136, 137)}, {"diorite", rgb(189, 188, 189)}, {"granite", rgb(149, 103, 86)},
}

func rgb(r, g, b uint8) color.NRGBA { return color.NRGBA{r, g, b, 255} }

// unknownColor is used for blocks the table does not know, including most mod blocks.
var unknownColor = rgb(160, 140, 165)

// The game's map colors for the 16 dyes. light_ names come first so "blue" does not claim them.
var dyes = []struct {
	name string
	c    color.NRGBA
}{
	{"light_blue", rgb(102, 153, 216)}, {"light_gray", rgb(153, 153, 153)}, {"white", rgb(234, 236, 237)}, {"orange", rgb(216, 127, 51)},
	{"magenta", rgb(178, 76, 216)}, {"yellow", rgb(229, 229, 51)}, {"lime", rgb(127, 204, 25)}, {"pink", rgb(242, 127, 165)},
	{"gray", rgb(76, 76, 76)}, {"cyan", rgb(76, 127, 153)}, {"purple", rgb(127, 63, 178)}, {"blue", rgb(51, 76, 178)},
	{"brown", rgb(102, 76, 51)}, {"green", rgb(102, 127, 51)}, {"red", rgb(153, 51, 51)}, {"black", rgb(25, 25, 25)},
}

var dyed = []string{"_wool", "_carpet", "_concrete", "_concrete_powder", "_terracotta", "_stained_glass", "_stained_glass_pane", "_shulker_box", "_bed", "_banner"}

// Blocks whose names would otherwise match a wider word or nothing.
var exactColors = map[string]color.NRGBA{
	"blue_ice": rgb(116, 168, 253), "red_sandstone": rgb(186, 99, 29), "prismarine": rgb(99, 156, 151), "dark_prismarine": rgb(51, 91, 75),
	"prismarine_bricks": rgb(99, 172, 158), "sea_lantern": rgb(172, 200, 190), "quartz_block": rgb(236, 230, 223), "smooth_quartz": rgb(236, 230, 223),
	"calcite": rgb(223, 224, 220), "tuff": rgb(108, 109, 102), "bedrock": rgb(85, 85, 85), "amethyst_block": rgb(133, 97, 191), "sculk": rgb(13, 30, 36),
	"gold_block": rgb(246, 208, 62), "iron_block": rgb(220, 220, 220), "diamond_block": rgb(98, 237, 228), "emerald_block": rgb(42, 203, 87),
	"lapis_block": rgb(31, 67, 140), "redstone_block": rgb(175, 24, 5), "coal_block": rgb(16, 15, 15), "copper_block": rgb(192, 107, 79),
	"oxidized_copper": rgb(82, 162, 132), "glowstone": rgb(171, 131, 84), "pumpkin": rgb(198, 118, 24), "melon": rgb(111, 144, 30), "hay_block": rgb(166, 138, 12),
	"spruce_planks": rgb(114, 84, 48), "birch_planks": rgb(192, 175, 121), "jungle_planks": rgb(160, 115, 80), "acacia_planks": rgb(168, 90, 50),
	"dark_oak_planks": rgb(66, 43, 20), "mangrove_planks": rgb(117, 54, 48), "cherry_planks": rgb(226, 178, 172), "bamboo_planks": rgb(193, 173, 80),
	"crimson_planks": rgb(101, 48, 70), "warped_planks": rgb(43, 104, 99),
}

func blockColor(id string) color.NRGBA {
	_, name, ok := strings.Cut(id, ":")
	if !ok {
		name = id
	}
	if c, ok := exactColors[name]; ok {
		return c
	}
	for _, suffix := range dyed {
		base, ok := strings.CutSuffix(name, suffix)
		if !ok {
			continue
		}
		base = strings.TrimSuffix(base, "_glazed")
		for _, d := range dyes {
			if base == d.name {
				return d.c
			}
		}
	}
	for _, b := range blockColors {
		if strings.Contains(name, b.word) {
			return b.c
		}
	}
	return unknownColor
}

// Pre-1.13 saves store blocks as numeric ids with a 4-bit data value. These
// tables map the common ids to modern names so the colour table keeps working.
var legacyDyeNames = [16]string{"white", "orange", "magenta", "light_blue", "yellow", "lime", "pink", "gray", "light_gray", "cyan", "purple", "blue", "brown", "green", "red", "black"}

var legacyBlockIDs = map[int]string{
	0: "air", 1: "stone", 2: "grass_block", 3: "dirt", 4: "cobblestone", 5: "oak_planks",
	6: "grass", 7: "bedrock", 8: "water", 9: "water", 10: "lava", 11: "lava", 12: "sand",
	13: "gravel", 14: "gold_ore", 15: "iron_ore", 16: "coal_ore", 17: "oak_log", 18: "oak_leaves",
	19: "sponge", 20: "glass", 21: "lapis_ore", 22: "lapis_block", 23: "dispenser", 24: "sandstone",
	25: "note_block", 26: "red_bed", 27: "powered_rail", 28: "detector_rail", 29: "sticky_piston",
	30: "cobweb", 31: "grass", 32: "dead_bush", 33: "piston", 34: "piston_head", 35: "white_wool",
	36: "moving_piston", 37: "grass", 38: "grass", 39: "grass", 40: "grass", 41: "gold_block",
	42: "iron_block", 43: "stone", 44: "stone", 45: "bricks", 46: "tnt", 47: "bookshelf",
	48: "mossy_cobblestone", 49: "obsidian", 50: "torch", 51: "fire", 52: "spawner",
	53: "oak_stairs", 54: "chest", 55: "redstone_wire", 56: "diamond_ore", 57: "diamond_block",
	58: "crafting_table", 59: "grass", 60: "farmland", 61: "furnace", 62: "furnace", 63: "oak_sign",
	64: "oak_planks", 65: "ladder", 66: "rail", 67: "stone_stairs", 68: "oak_sign", 69: "lever",
	70: "stone_pressure_plate", 71: "iron_block", 72: "oak_planks", 73: "redstone_ore", 74: "redstone_ore",
	75: "redstone_torch", 76: "redstone_torch", 77: "stone_button", 78: "snow", 79: "ice",
	80: "snow_block", 81: "cactus", 82: "clay", 83: "grass", 84: "jukebox", 85: "oak_fence",
	86: "pumpkin", 87: "netherrack", 88: "soul_sand", 89: "glowstone", 90: "nether_portal",
	91: "jack_o_lantern", 92: "cake", 93: "repeater", 94: "repeater", 95: "white_stained_glass",
	96: "oak_planks", 97: "stone", 98: "stone_bricks", 99: "brown_mushroom_block", 100: "red_mushroom_block",
	101: "iron_bars", 102: "glass_pane", 103: "melon", 104: "grass", 105: "grass", 106: "vine",
	107: "oak_fence_gate", 108: "brick_stairs", 109: "stone_brick_stairs", 110: "mycelium", 111: "lily_pad",
	112: "nether_bricks", 113: "nether_brick_fence", 114: "nether_brick_stairs", 115: "grass",
	116: "enchanting_table", 117: "brewing_stand", 118: "cauldron", 119: "obsidian", 120: "end_stone",
	121: "end_stone", 122: "dragon_egg", 123: "redstone_lamp", 124: "redstone_lamp", 125: "oak_planks",
	126: "oak_planks", 127: "grass", 128: "sandstone_stairs", 129: "emerald_ore", 130: "ender_chest",
	131: "tripwire_hook", 132: "tripwire", 133: "emerald_block", 134: "spruce_stairs", 135: "birch_stairs",
	136: "jungle_stairs", 137: "command_block", 138: "beacon", 139: "cobblestone_wall", 140: "flower_pot",
	141: "grass", 142: "grass", 143: "oak_button", 144: "skeleton_skull", 145: "anvil", 146: "trapped_chest",
	147: "gold_block", 148: "iron_block", 149: "comparator", 150: "comparator", 151: "daylight_detector",
	152: "redstone_block", 153: "quartz_ore", 154: "hopper", 155: "quartz_block", 156: "quartz_stairs",
	157: "activator_rail", 158: "dropper", 159: "white_terracotta", 160: "white_stained_glass_pane",
	161: "oak_leaves", 162: "oak_log", 163: "acacia_stairs", 164: "dark_oak_stairs", 165: "slime_block",
	166: "barrier", 167: "iron_trapdoor", 168: "prismarine", 169: "sea_lantern", 170: "hay_block",
	171: "white_carpet", 172: "terracotta", 173: "coal_block", 174: "packed_ice", 175: "tall_grass",
	176: "white_banner", 177: "white_banner", 178: "daylight_detector", 179: "red_sandstone",
	180: "red_sandstone_stairs", 181: "red_sandstone", 182: "red_sandstone", 183: "spruce_fence_gate",
	184: "birch_fence_gate", 185: "jungle_fence_gate", 186: "dark_oak_fence_gate", 187: "acacia_fence_gate",
	188: "spruce_fence", 189: "birch_fence", 190: "jungle_fence", 191: "dark_oak_fence", 192: "acacia_fence",
	193: "spruce_planks", 194: "birch_planks", 195: "jungle_planks", 196: "acacia_planks", 197: "dark_oak_planks",
	198: "end_rod", 199: "chorus_plant", 200: "chorus_flower", 201: "purpur_block", 202: "purpur_pillar",
	203: "purpur_stairs", 204: "purpur_block", 205: "purpur_block", 206: "end_stone_bricks", 207: "grass",
	208: "dirt", 209: "end_gateway", 210: "repeating_command_block", 211: "chain_command_block", 212: "frosted_ice",
	213: "magma_block", 214: "nether_wart_block", 215: "red_nether_bricks", 216: "bone_block", 217: "structure_void",
	218: "observer", 255: "structure_block",
}

func legacyBlockName(id, data int) string {
	data &= 15
	switch id {
	case 17: // old logs: 0-3 choose the wood, 4/12 mark bark-only blocks
		kind := [4]string{"oak", "spruce", "birch", "jungle"}[data&3]
		if data&12 == 4 || data&12 == 12 {
			return "minecraft:" + kind + "_wood"
		}
		return "minecraft:" + kind + "_log"
	case 162:
		kind := "acacia"
		if data&3 == 1 {
			kind = "dark_oak"
		}
		if data&12 == 4 || data&12 == 12 {
			return "minecraft:" + kind + "_wood"
		}
		return "minecraft:" + kind + "_log"
	case 35:
		return "minecraft:" + legacyDyeNames[data] + "_wool"
	case 95:
		return "minecraft:" + legacyDyeNames[data] + "_stained_glass"
	case 159:
		return "minecraft:" + legacyDyeNames[data] + "_terracotta"
	case 160:
		return "minecraft:" + legacyDyeNames[data] + "_stained_glass_pane"
	case 171:
		return "minecraft:" + legacyDyeNames[data] + "_carpet"
	case 251:
		return "minecraft:" + legacyDyeNames[data] + "_concrete"
	case 252:
		return "minecraft:" + legacyDyeNames[data] + "_concrete_powder"
	}
	if id >= 219 && id <= 234 {
		return "minecraft:" + legacyDyeNames[id-219] + "_shulker_box"
	}
	if id >= 235 && id <= 250 {
		return "minecraft:" + legacyDyeNames[id-235] + "_glazed_terracotta"
	}
	if name, ok := legacyBlockIDs[id]; ok {
		return "minecraft:" + name
	}
	return "legacy:block_" + strconv.Itoa(id)
}

func nibble(b []byte, i int) int {
	if i/2 >= len(b) {
		return 0
	}
	if i&1 == 0 {
		return int(b[i/2] & 15)
	}
	return int(b[i/2] >> 4)
}

// legacySection turns a pre-1.13 section (Blocks/Data/Add) into a palette and
// packed indexes, marked legacy so the indexes span across longs.
func legacySection(y any, blocks, dataArr, addArr []byte) (map[string]any, bool) {
	if len(blocks) < 4096 {
		return nil, false
	}
	names := make([]string, 0, 32)
	seen := map[int]int{}
	idx := make([]int, 4096)
	for i := range idx {
		id := int(blocks[i])
		if len(addArr) > 0 {
			id |= nibble(addArr, i) << 8
		}
		meta := nibble(dataArr, i)
		key := id<<4 | meta
		n, ok := seen[key]
		if !ok {
			n = len(names)
			seen[key] = n
			names = append(names, legacyBlockName(id, meta))
		}
		idx[i] = n
	}
	pl := make([]any, len(names))
	for i, name := range names {
		pl[i] = map[string]any{"Name": name}
	}
	bs := map[string]any{"palette": pl}
	if len(names) > 1 {
		width := max(4, bits.Len(uint(len(names)-1)))
		packed := make([]int64, (4096*width+63)/64)
		for i, v := range idx {
			bit := i * width
			packed[bit/64] |= int64(v) << (bit % 64)
			if bit%64+width > 64 {
				packed[bit/64+1] |= int64(v) >> (64 - bit%64)
			}
		}
		bs["data"] = packed
		bs["legacy"] = true
	}
	return map[string]any{"Y": y, "block_states": bs}, true
}

// globalPaletteSection turns a 1.13-1.15 section that has no Palette list (so
// BlockStates holds global block state ids) into a named palette and packed
// indexes like legacySection does. The bit width comes from that version's
// block state count. Older or unknown versions return false, so the chunk is skipped.
func globalPaletteSection(y any, states []int64, version int64) (map[string]any, bool) {
	names := globalPaletteFor(version)
	if len(names) == 0 {
		return nil, false
	}
	width := max(4, bits.Len(uint(len(names)-1)))
	if len(states) < (4096*width+63)/64 {
		return nil, false
	}
	seen := make(map[string]int)
	palette := make([]string, 0, 32)
	idx := make([]int, 4096)
	for i := range idx {
		bit := i * width
		v := uint64(states[bit/64]) >> (bit % 64)
		if bit%64+width > 64 {
			v |= uint64(states[bit/64+1]) << (64 - bit%64)
		}
		id := int(v & (1<<width - 1))
		if id >= len(names) {
			return nil, false
		}
		name := names[id]
		n, ok := seen[name]
		if !ok {
			n = len(palette)
			seen[name] = n
			palette = append(palette, name)
		}
		idx[i] = n
	}
	pl := make([]any, len(palette))
	for i, name := range palette {
		pl[i] = map[string]any{"Name": "minecraft:" + name}
	}
	bs := map[string]any{"palette": pl}
	if len(palette) > 1 {
		w := max(4, bits.Len(uint(len(palette)-1)))
		packed := make([]int64, (4096*w+63)/64)
		for i, v := range idx {
			bit := i * w
			packed[bit/64] |= int64(v) << (bit % 64)
			if bit%64+w > 64 {
				packed[bit/64+1] |= int64(v) >> (64 - bit%64)
			}
		}
		bs["data"] = packed
		bs["legacy"] = true
	}
	return map[string]any{"Y": y, "block_states": bs}, true
}

// upgradeChunk reshapes pre-1.18 chunks into today's layout. Before 1.16 the
// block indexes span across longs; those are marked legacy for drawChunk.
// Pre-1.13 numeric blocks are mapped to names with legacyBlockName.
// 1.13-1.15 sections without a Palette list use that version's global palette.
// It returns nil for layouts it does not understand.
func upgradeChunk(root map[string]any) map[string]any {
	level, ok := root["Level"].(map[string]any)
	if !ok {
		return root // 1.18 and newer already use this layout
	}
	version, _ := root["DataVersion"].(int64)
	status, _ := level["Status"].(string)
	if strings.TrimPrefix(status, "minecraft:") == "postprocessed" {
		status = "minecraft:full"
	}
	out := make([]any, 0, 24)
	legacy := version < 2529
	list, ok := level["Sections"].([]any)
	if !ok {
		// Very old chunks keep one Blocks array for y 0-127 without sections.
		blocks, has := level["Blocks"].([]byte)
		if !has || len(blocks) < 32768 {
			return nil
		}
		dataArr, _ := level["Data"].([]byte)
		for y := 0; y < 8; y++ {
			var d []byte
			if len(dataArr) >= 16384 {
				d = dataArr[y*2048 : (y+1)*2048]
			}
			s, ok := legacySection(int64(y), blocks[y*4096:(y+1)*4096], d, nil)
			if !ok {
				return nil
			}
			out = append(out, s)
		}
		if status == "" {
			status = "minecraft:full"
		}
		return map[string]any{"Status": status, "sections": out}
	}
	for _, v := range list {
		m := obj(v)
		if blocks, old := m["Blocks"].([]byte); old {
			dataArr, _ := m["Data"].([]byte)
			addArr, _ := m["Add"].([]byte)
			s, ok := legacySection(m["Y"], blocks, dataArr, addArr)
			if !ok {
				return nil
			}
			out = append(out, s)
			continue
		} else if _, old := m["Blocks"]; old {
			return nil
		}
		pl, ok := m["Palette"].([]any)
		if !ok {
			states, global := m["BlockStates"].([]int64)
			if !global {
				if _, present := m["BlockStates"]; present {
					return nil
				}
				continue // section without blocks
			}
			s, ok := globalPaletteSection(m["Y"], states, version)
			if !ok {
				return nil
			}
			out = append(out, s)
			continue
		}
		bs := map[string]any{"palette": pl, "data": m["BlockStates"]}
		if legacy {
			bs["legacy"] = true
		}
		out = append(out, map[string]any{"Y": m["Y"], "block_states": bs})
	}
	if status == "" && version < mcversion.DataFlattening {
		status = "minecraft:full"
	}
	return map[string]any{"Status": status, "sections": out}
}
