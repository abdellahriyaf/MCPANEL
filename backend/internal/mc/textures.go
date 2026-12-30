package mc

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"io"
	"os"
	"regexp"
	"strings"
)

// Textures are read from the game's own jar, mod jars and resource packs. Every archive is
// untrusted: entry size, picture size, total size and the number of pictures are limited.
const (
	maxTexture      = 256 << 10
	maxTextureTotal = 64 << 20
	maxTextures     = 40000
)

// Before 1.13 the folders are "blocks" and "items"; the keys stay singular.
var textureRe = regexp.MustCompile(`^assets/([a-z0-9_.-]{1,64})/textures/(block|item)s?/([a-z0-9_.-]{1,96})\.png$`)

// TextureSet maps "namespace:block/name" and "namespace:item/name" to PNG bytes.
type TextureSet struct {
	files  map[string][]byte
	models map[string]map[string]string // "ns:name" to the textures of its block model
	total  int
}

// LoadTextures reads the archives in order; a later one replaces an earlier picture.
func LoadTextures(archives []string) *TextureSet {
	t := &TextureSet{files: map[string][]byte{}, models: map[string]map[string]string{}}
	for _, p := range archives {
		t.add(p)
	}
	t.aliasOld()
	return t
}

func (t *TextureSet) add(path string) {
	if st, err := os.Lstat(path); err != nil || !st.Mode().IsRegular() {
		return
	}
	z, err := zip.OpenReader(path)
	if err != nil {
		return
	}
	defer z.Close()
	for _, f := range z.File {
		t.addModel(f)
		m := textureRe.FindStringSubmatch(f.Name)
		if m == nil || f.UncompressedSize64 > maxTexture || len(t.files) >= maxTextures || t.total >= maxTextureTotal {
			continue
		}
		r, err := f.Open()
		if err != nil {
			continue
		}
		b, err := io.ReadAll(io.LimitReader(r, maxTexture+1))
		r.Close()
		if err != nil || len(b) > maxTexture {
			continue
		}
		c, err := png.DecodeConfig(bytes.NewReader(b))
		if err != nil || c.Width < 1 || c.Width > 256 || c.Height < 1 || c.Height > 8192 {
			continue
		}
		key := m[1] + ":" + m[2] + "/" + m[3]
		t.total += len(b) - len(t.files[key])
		t.files[key] = b
	}
}

// square decodes a texture; animated ones are a tall strip, so only the first frame is used.
func square(b []byte) (*image.NRGBA, bool) {
	img, err := png.Decode(bytes.NewReader(b))
	if err != nil {
		return nil, false
	}
	n := min(img.Bounds().Dx(), img.Bounds().Dy())
	out := image.NewNRGBA(image.Rect(0, 0, n, n))
	draw.Draw(out, out.Bounds(), img, img.Bounds().Min, draw.Src)
	return out, true
}

// Icon returns the picture for an item id such as "create:andesite_alloy".
func (t *TextureSet) Icon(ns, name string) ([]byte, bool) {
	for _, k := range []string{"item/" + name, "block/" + name, "block/" + name + "_front", "block/" + name + "_top", "block/" + name + "_side"} {
		if b, ok := t.files[ns+":"+k]; ok {
			img, ok := square(b)
			var buf bytes.Buffer
			if ok && png.Encode(&buf, img) == nil {
				return buf.Bytes(), true
			}
		}
	}
	return nil, false
}

// Cube draws a full block the way the inventory shows it. It reports false for items with
// their own flat picture and for see-through shapes such as plants, which stay flat.
func (t *TextureSet) Cube(ns, name string) ([]byte, bool) {
	if _, flat := t.files[ns+":item/"+name]; flat {
		return nil, false
	}
	face := func(suffixes ...string) *image.NRGBA {
		for _, s := range suffixes {
			if b, ok := t.files[ns+":block/"+name+s]; ok {
				if img, ok := square(b); ok {
					return img
				}
			}
		}
		model := t.models[ns+":"+name]
		keys := []string{"side", "all", "front", "end", "top"}
		switch suffixes[0] {
		case "_top":
			keys = []string{"top", "up", "end", "all", "side"}
		case "_front":
			keys = []string{"front", "north", "side", "all"}
		}
		for _, k := range keys {
			space, path, found := strings.Cut(model[k], ":")
			if !found {
				space, path = "minecraft", model[k]
			}
			if b, ok := t.files[space+":"+path]; ok {
				if img, ok := square(b); ok {
					return img
				}
			}
		}
		return nil
	}
	// The heavy core's one texture is an unfolded sheet: cut out its top and side.
	crop := func(x, y int) *image.NRGBA {
		b, ok := t.files[ns+":block/heavy_core"]
		if !ok {
			return nil
		}
		img, ok := square(b)
		if !ok || img.Bounds().Dx() < 16 {
			return nil
		}
		n := img.Bounds().Dx() / 2
		out := image.NewNRGBA(image.Rect(0, 0, n, n))
		draw.Draw(out, out.Bounds(), img, image.Pt(x*n, y*n), draw.Src)
		return out
	}
	top, left, right := face("_top", "", "_side", "_front"), face("_front", "_side", "", "_top"), face("_side", "", "_front", "_top")
	if name == "heavy_core" {
		top, left, right = crop(0, 0), crop(0, 1), crop(0, 1)
	}
	if top == nil || left == nil || right == nil {
		return nil, false
	}
	clear := 0
	for i := 3; i < len(left.Pix); i += 4 {
		if left.Pix[i] < 128 {
			clear++
		}
	}
	if clear*4 > len(left.Pix)/4 {
		return nil, false
	}
	out := image.NewNRGBA(image.Rect(0, 0, 64, 64))
	paint := func(img *image.NRGBA, x, y int, u, v, shade float64) {
		if u < 0 || u >= 1 || v < 0 || v >= 1 {
			return
		}
		n := img.Bounds().Dx()
		c := img.NRGBAAt(int(u*float64(n)), int(v*float64(n)))
		if c.A > 0 {
			out.SetNRGBA(x, y, color.NRGBA{uint8(float64(c.R) * shade), uint8(float64(c.G) * shade), uint8(float64(c.B) * shade), c.A})
		}
	}
	for y := 0; y < 64; y++ {
		for x := 0; x < 64; x++ {
			fx, fy := float64(x)+0.5, float64(y)+0.5
			// top diamond (32,1) (60,15) (32,29) (4,15); sides hang 34 below it
			a, b := (fx-4)/56, (fy-15)/28
			paint(top, x, y, a+b, b-a+1, 1)
			if fx < 32 {
				u := (fx - 4) / 28
				paint(left, x, y, u, (fy-15-14*u)/34, 0.8)
			} else {
				u := (fx - 32) / 28
				paint(right, x, y, u, (fy-29+14*u)/34, 0.6)
			}
		}
	}
	var buf bytes.Buffer
	err := png.Encode(&buf, out)
	return buf.Bytes(), err == nil
}

// Keys lists item ids that have a picture, as "name" for vanilla and "namespace.name" for mods.
func (t *TextureSet) Keys() []string {
	seen := map[string]bool{}
	out := []string{}
	for k := range t.files {
		ns, rest, _ := strings.Cut(k, ":")
		kind, name, _ := strings.Cut(rest, "/")
		if kind == "block" {
			for _, s := range []string{"_front", "_top", "_side"} {
				name = strings.TrimSuffix(name, s)
			}
		}
		if ns != "minecraft" {
			name = ns + "." + name
		}
		if !seen[name] {
			seen[name] = true
			out = append(out, name)
		}
	}
	return out
}

func average(img *image.NRGBA) (color.NRGBA, bool) {
	var r, g, b, n int
	for i := 0; i < len(img.Pix); i += 4 {
		if img.Pix[i+3] > 127 {
			r, g, b, n = r+int(img.Pix[i]), g+int(img.Pix[i+1]), b+int(img.Pix[i+2]), n+1
		}
	}
	if n == 0 {
		return color.NRGBA{}, false
	}
	return rgb(uint8(r/n), uint8(g/n), uint8(b/n)), true
}

// tint colors the grey pictures the game colors itself (grass, leaves, water).
func tint(name string, c color.NRGBA) color.NRGBA {
	if int(max(c.R, c.G, c.B))-int(min(c.R, c.G, c.B)) > 12 {
		return c
	}
	var by color.NRGBA
	switch {
	case strings.Contains(name, "water"):
		by = rgb(63, 118, 228)
	case strings.Contains(name, "grass") || strings.Contains(name, "leaves") || strings.Contains(name, "vine") || strings.Contains(name, "lily_pad"):
		by = rgb(121, 192, 90)
	default:
		return c
	}
	return rgb(uint8(int(c.R)*int(by.R)/160), uint8(min(255, int(c.G)*int(by.G)/160)), uint8(min(255, int(c.B)*int(by.B)/160)))
}

// BlockColors gives the top-down color of every block that has a texture, keyed by block id.
func (t *TextureSet) BlockColors() map[string]color.NRGBA {
	avg := map[string]color.NRGBA{}
	for k, b := range t.files {
		if ns, rest, ok := strings.Cut(k, ":"); ok && strings.HasPrefix(rest, "block/") {
			if img, ok := square(b); ok {
				if c, ok := average(img); ok {
					avg[ns+":"+rest[6:]] = c
				}
			}
		}
	}
	out := map[string]color.NRGBA{}
	// Lowest priority first: side, still (water, lava), the plain name, then the top face.
	for _, suffix := range []string{"_side", "_still", "", "_top"} {
		for k, c := range avg {
			if id, ok := strings.CutSuffix(k, suffix); ok {
				out[id] = tint(id, c)
			}
		}
	}
	// Stairs, slabs and walls have no texture of their own; borrow the full block's.
	for id := range out {
		for _, s := range []struct{ from, to string }{{"_planks", ""}, {"bricks", "brick"}, {"tiles", "tile"}, {"", ""}} {
			base, ok := strings.CutSuffix(id, s.from)
			if !ok {
				continue
			}
			for _, shape := range []string{"_stairs", "_slab", "_wall", "_fence"} {
				if _, have := out[base+s.to+shape]; !have {
					out[base+s.to+shape] = out[id]
				}
			}
		}
	}
	return out
}

var modelRe = regexp.MustCompile(`^assets/([a-z0-9_.-]+)/models/block/([a-z0-9_.-]+)\.json$`)

func (t *TextureSet) addModel(f *zip.File) {
	m := modelRe.FindStringSubmatch(f.Name)
	if m == nil || f.UncompressedSize64 > 64<<10 || len(t.models) >= maxTextures {
		return
	}
	r, err := f.Open()
	if err != nil {
		return
	}
	defer r.Close()
	var model struct {
		Textures map[string]string `json:"textures"`
	}
	if json.NewDecoder(io.LimitReader(r, 64<<10)).Decode(&model) == nil && len(model.Textures) > 0 {
		t.models[m[1]+":"+m[2]] = model.Textures
	}
}
