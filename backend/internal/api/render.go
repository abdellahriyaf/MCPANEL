package api

// Draws inventory pictures from the game's and mods' own model files, so blocks
// look like 3D cubes as they do in game. Output goes to <dataDir>/rendered.

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"io"
	"log"
	"math"
	"os"
	"path"
	"path/filepath"
	"strings"
)

const iconSize = 64

type assets struct {
	files map[string]*zip.File
	tex   map[string]image.Image
}

func newAssets(jars ...*zip.Reader) *assets {
	a := &assets{files: map[string]*zip.File{}, tex: map[string]image.Image{}}
	for _, z := range jars {
		for _, f := range z.File {
			if strings.HasPrefix(f.Name, "assets/") {
				a.files[f.Name] = f
			}
		}
	}
	return a
}

func (a *assets) read(name string) []byte {
	f := a.files[name]
	if f == nil || f.UncompressedSize64 > 1<<20 {
		return nil
	}
	r, err := f.Open()
	if err != nil {
		return nil
	}
	defer r.Close()
	b, _ := io.ReadAll(io.LimitReader(r, 1<<20))
	return b
}

// assetPath turns "mod:block/x" into assets/mod/<kind>/block/x<ext>.
func assetPath(ref, kind, ext string) string {
	ns, p, ok := strings.Cut(ref, ":")
	if !ok {
		ns, p = "minecraft", ref
	}
	return "assets/" + ns + "/" + kind + "/" + p + ext
}

func (a *assets) texture(ref string) image.Image {
	p := assetPath(ref, "textures", ".png")
	if img, ok := a.tex[p]; ok {
		return img
	}
	var img image.Image
	b := a.read(p)
	if c, err := png.DecodeConfig(bytes.NewReader(b)); err == nil && c.Width <= 1024 && c.Height <= 8192 {
		img, _ = png.Decode(bytes.NewReader(b))
	}
	a.tex[p] = img
	return img
}

type face struct {
	UV       []float64
	Texture  string
	Rotation int
	Tint     *int `json:"tintindex"`
}
type element struct {
	From, To [3]float64
	Faces    map[string]face
}
type transform struct{ Rotation, Translation, Scale []float64 }
type model struct {
	Parent   string
	Textures map[string]any
	Elements []element
	Display  map[string]transform
}

// load follows the parent chain; a child's values win.
func (a *assets) load(ref string) (m model, generated bool, builtin bool) {
	m.Textures, m.Display = map[string]any{}, map[string]transform{}
	for depth := 0; ref != "" && depth < 12; depth++ {
		short := strings.TrimPrefix(ref, "minecraft:")
		if short == "item/generated" || short == "builtin/generated" || short == "item/handheld" {
			return m, true, false
		}
		if short == "builtin/entity" {
			return m, false, true
		}
		var x model
		if json.Unmarshal(a.read(assetPath(ref, "models", ".json")), &x) != nil {
			break
		}
		for k, v := range x.Textures {
			if _, ok := m.Textures[k]; !ok {
				m.Textures[k] = v
			}
		}
		for k, v := range x.Display {
			if _, ok := m.Display[k]; !ok {
				m.Display[k] = v
			}
		}
		if m.Elements == nil {
			m.Elements = x.Elements
		}
		ref = x.Parent
	}
	return m, false, false
}

func (m model) resolve(name string) string {
	for i := 0; i < 8 && strings.HasPrefix(name, "#"); i++ {
		name, _ = m.Textures[name[1:]].(string)
	}
	return name
}

// modelRef finds the plain model inside a 1.21.4+ item definition.
func modelRef(v any, depth int) string {
	switch x := v.(type) {
	case map[string]any:
		if s, ok := x["model"].(string); ok {
			return s
		}
		for _, k := range []string{"model", "fallback", "on_false", "cases", "entries"} {
			if s := modelRef(x[k], depth+1); s != "" && depth < 8 {
				return s
			}
		}
	case []any:
		for _, y := range x {
			if s := modelRef(y, depth+1); s != "" && depth < 8 {
				return s
			}
		}
	}
	return ""
}

// item renders one item, or returns nil when its model is not understood.
func (a *assets) item(ns, name string) (out image.Image) {
	defer func() {
		if recover() != nil {
			out = nil
		}
	}()
	if strings.HasSuffix(name, "shulker_box") {
		return a.shulker(strings.TrimSuffix(strings.TrimSuffix(name, "shulker_box"), "_"))
	}
	if name == "shield" && ns == "minecraft" {
		return a.shield()
	}
	if tex := chests[name]; tex != "" && ns == "minecraft" {
		return a.chest(tex)
	}
	ref := ns + ":item/" + name
	if a.files["assets/"+ns+"/models/item/"+name+".json"] == nil {
		var def any
		if json.Unmarshal(a.read("assets/"+ns+"/items/"+name+".json"), &def) == nil {
			if found := modelRef(def, 0); found != "" {
				ref = found
			}
		}
	}
	m, generated, builtin := a.load(ref)
	if builtin {
		return nil
	}
	if generated {
		dst := image.NewNRGBA(image.Rect(0, 0, iconSize, iconSize))
		drawn := false
		for _, l := range []string{"layer0", "layer1", "layer2", "layer3"} {
			s, _ := m.Textures[l].(string)
			img := a.texture(m.resolve(s))
			if s == "" || img == nil {
				continue
			}
			w := img.Bounds().Dx()
			for y := 0; y < iconSize; y++ {
				for x := 0; x < iconSize; x++ {
					c := color.NRGBAModel.Convert(img.At(x*w/iconSize, y*w/iconSize)).(color.NRGBA)
					if c.A > 25 {
						dst.SetNRGBA(x, y, c)
						drawn = true
					}
				}
			}
		}
		if !drawn {
			return nil
		}
		return dst
	}
	if len(m.Elements) == 0 || len(m.Elements) > 64 {
		return nil
	}
	return a.cubes(name, m)
}

type vec [3]float64

func rot(v vec, axis int, deg float64) vec {
	s, c := math.Sincos(deg * math.Pi / 180)
	i, j := (axis+1)%3, (axis+2)%3
	r := v
	r[i], r[j] = v[i]*c-v[j]*s, v[i]*s+v[j]*c
	return r
}

// corners gives a face's top left, top right and bottom left as seen from outside, and its default UV.
func corners(dir string, f, t [3]float64) (p [3]vec, uv []float64) {
	x1, y1, z1, x2, y2, z2 := f[0], f[1], f[2], t[0], t[1], t[2]
	switch dir {
	case "up":
		return [3]vec{{x1, y2, z1}, {x2, y2, z1}, {x1, y2, z2}}, []float64{x1, z1, x2, z2}
	case "down":
		return [3]vec{{x1, y1, z2}, {x2, y1, z2}, {x1, y1, z1}}, []float64{x1, 16 - z2, x2, 16 - z1}
	case "north":
		return [3]vec{{x2, y2, z1}, {x1, y2, z1}, {x2, y1, z1}}, []float64{16 - x2, 16 - y2, 16 - x1, 16 - y1}
	case "south":
		return [3]vec{{x1, y2, z2}, {x2, y2, z2}, {x1, y1, z2}}, []float64{x1, 16 - y2, x2, 16 - y1}
	case "west":
		return [3]vec{{x1, y2, z1}, {x1, y2, z2}, {x1, y1, z1}}, []float64{z1, 16 - y2, z2, 16 - y1}
	}
	return [3]vec{{x2, y2, z2}, {x2, y2, z1}, {x2, y1, z2}}, []float64{16 - z2, 16 - y2, 16 - z1, 16 - y1}
}

func (a *assets) cubes(name string, m model) image.Image {
	g, ok := m.Display["gui"]
	get := func(v []float64, i int, d float64) float64 {
		if ok && len(v) == 3 {
			return v[i]
		}
		return d
	}
	view := func(v vec) vec { // rotate as the game does: Z, then Y, then X
		v = rot(v, 2, get(g.Rotation, 2, 0))
		v = rot(v, 1, get(g.Rotation, 1, 0))
		return rot(v, 0, get(g.Rotation, 0, 0))
	}
	dst := image.NewNRGBA(image.Rect(0, 0, iconSize, iconSize))
	depth := [iconSize * iconSize]float64{}
	for i := range depth {
		depth[i] = math.Inf(-1)
	}
	drawn := false
	for _, e := range m.Elements {
		for dir, fc := range e.Faces {
			img := a.texture(m.resolve(fc.Texture))
			if img == nil {
				continue
			}
			p, uv := corners(dir, e.From, e.To)
			if len(fc.UV) == 4 {
				uv = fc.UV
			}
			var s [3]vec // screen space
			for i, c := range p {
				for k := range c {
					c[k] -= 8
				}
				c = view(c)
				for k := range c {
					c[k] = c[k]*get(g.Scale, k, 1) + get(g.Translation, k, 0)
				}
				px := float64(iconSize) / 16
				s[i] = vec{iconSize/2 + c[0]*px, iconSize/2 - c[1]*px, c[2] * px}
			}
			ux, uy, vx, vy := s[1][0]-s[0][0], s[1][1]-s[0][1], s[2][0]-s[0][0], s[2][1]-s[0][1]
			det := ux*vy - uy*vx
			if det <= 0.01 { // facing away
				continue
			}
			// light from the normal: top bright, left medium, right darker
			n := vec{(s[1][1]-s[0][1])*(s[2][2]-s[0][2]) - (s[1][2]-s[0][2])*(s[2][1]-s[0][1]),
				(s[1][2]-s[0][2])*(s[2][0]-s[0][0]) - (s[1][0]-s[0][0])*(s[2][2]-s[0][2]), det}
			shade := 0.6
			if l := math.Sqrt(n[0]*n[0] + n[1]*n[1] + n[2]*n[2]); n[1]/l < -0.5 { // screen y points down
				shade = 1
			} else if n[0] < 0 {
				shade = 0.8
			}
			if ok && len(g.Rotation) == 3 && g.Rotation[0] == 0 && g.Rotation[1] == 0 {
				shade = 1
			}
			tint := [3]float64{1, 1, 1}
			if fc.Tint != nil {
				if strings.Contains(name, "leaves") || strings.Contains(name, "vine") {
					tint = [3]float64{0.28, 0.71, 0.09}
				} else {
					tint = [3]float64{0.49, 0.74, 0.42}
				}
			}
			w := float64(img.Bounds().Dx())
			for y := 0; y < iconSize; y++ {
				for x := 0; x < iconSize; x++ {
					dx, dy := float64(x)+0.5-s[0][0], float64(y)+0.5-s[0][1]
					u, v := (dx*vy-dy*vx)/det, (ux*dy-uy*dx)/det
					if u < 0 || u > 1 || v < 0 || v > 1 {
						continue
					}
					z := s[0][2] + u*(s[1][2]-s[0][2]) + v*(s[2][2]-s[0][2])
					if z <= depth[y*iconSize+x] {
						continue
					}
					tu, tv := u, v
					switch fc.Rotation {
					case 90:
						tu, tv = v, 1-u
					case 180:
						tu, tv = 1-u, 1-v
					case 270:
						tu, tv = 1-v, u
					}
					sx := int(math.Min((uv[0]+tu*(uv[2]-uv[0]))*w/16, w-1))
					sy := int(math.Min((uv[1]+tv*(uv[3]-uv[1]))*w/16, w-1))
					c := color.NRGBAModel.Convert(img.At(max(sx, 0), max(sy, 0))).(color.NRGBA)
					if c.A <= 25 {
						continue
					}
					k := shade
					c.R, c.G, c.B = uint8(float64(c.R)*k*tint[0]), uint8(float64(c.G)*k*tint[1]), uint8(float64(c.B)*k*tint[2])
					dst.SetNRGBA(x, y, c)
					depth[y*iconSize+x] = z
					drawn = true
				}
			}
		}
	}
	if !drawn {
		return nil
	}
	return dst
}

// shulker boxes have no block model; build one from the entity texture.
func (a *assets) shulker(dye string) image.Image {
	ref := "entity/shulker/shulker"
	if dye != "" {
		ref += "_" + dye
	}
	img := a.texture(ref)
	if img == nil || img.Bounds().Dx() != 64 {
		return nil
	}
	sheet := image.NewNRGBA(image.Rect(0, 0, 32, 32))
	draw.Draw(sheet, image.Rect(0, 0, 16, 16), img, image.Pt(16, 0), draw.Src)   // top
	draw.Draw(sheet, image.Rect(16, 8, 32, 16), img, image.Pt(0, 44), draw.Src)  // base side
	draw.Draw(sheet, image.Rect(16, 0, 32, 12), img, image.Pt(0, 16), draw.Over) // lid side
	a.tex[assetPath("panel:shulker"+dye, "textures", ".png")] = sheet
	side := face{Texture: "panel:shulker" + dye, UV: []float64{8, 0, 16, 8}}
	m := model{Display: map[string]transform{"gui": {Rotation: []float64{30, 225, 0}, Translation: []float64{0, 0, 0}, Scale: []float64{.625, .625, .625}}},
		Elements: []element{{To: [3]float64{16, 16, 16}, Faces: map[string]face{
			"up": {Texture: "panel:shulker" + dye, UV: []float64{0, 0, 8, 8}}, "north": side, "east": side}}}}
	return a.cubes("shulker", m)
}

// shield draws the front of the shield plate (12x22 at 1,1 on a 64x64 sheet);
// the game has no flat picture for it.
func (a *assets) shield() image.Image {
	sheet := a.texture("entity/shield_base_nopattern")
	if sheet == nil {
		sheet = a.texture("entity/shield/shield_base_nopattern")
	}
	if sheet == nil {
		return nil
	}
	b := sheet.Bounds()
	unit := max(1, b.Dx()/64)
	dst := image.NewNRGBA(image.Rect(0, 0, iconSize, iconSize))
	w, h := iconSize*12/22, iconSize
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			dst.Set((iconSize-w)/2+x, y, sheet.At(b.Min.X+unit+x*12*unit/w, b.Min.Y+unit+y*22*unit/h))
		}
	}
	return dst
}

var chests = map[string]string{"chest": "normal", "trapped_chest": "trapped", "ender_chest": "ender"}

// chest builds the closed chest (base, lid, latch) from the 64x64 entity texture.
// The sheet stores the sides upside down, hence the 180 degree turn.
func (a *assets) chest(kind string) image.Image {
	ref := "entity/chest/" + kind
	if a.texture(ref) == nil {
		return nil
	}
	at := func(x, y, w, h float64, turn int) face { // texture pixels to model UV
		return face{Texture: ref, UV: []float64{x / 4, y / 4, (x + w) / 4, (y + h) / 4}, Rotation: turn}
	}
	box := func(from, to [3]float64, top, south, east, west face) element {
		return element{From: from, To: to, Faces: map[string]face{"up": top, "south": south, "east": east, "west": west}}
	}
	m := model{Display: map[string]transform{"gui": {Rotation: []float64{30, 45, 0}, Translation: []float64{0, 0, 0}, Scale: []float64{.625, .625, .625}}},
		Elements: []element{ // the lid comes first so it wins where it overlaps the base
			box([3]float64{1, 9, 1}, [3]float64{15, 14, 15}, at(28, 0, 14, 14, 0), at(42, 14, 14, 5, 180), at(28, 14, 14, 5, 180), at(0, 14, 14, 5, 180)),
			box([3]float64{1, 0, 1}, [3]float64{15, 10, 15}, at(28, 19, 14, 14, 0), at(42, 33, 14, 10, 180), at(28, 33, 14, 10, 180), at(0, 33, 14, 10, 180)),
			box([3]float64{7, 7, 15}, [3]float64{9, 11, 16}, at(3, 0, 2, 1, 0), at(4, 1, 2, 4, 180), at(3, 1, 1, 4, 180), at(0, 1, 1, 4, 180)),
		}}
	return a.cubes("chest", m)
}

func savePNG(dir, name string, img image.Image) {
	var b bytes.Buffer
	if img != nil && png.Encode(&b, img) == nil {
		if err := os.WriteFile(filepath.Join(dir, name+".png"), b.Bytes(), 0o640); err != nil {
			log.Print("item pictures: ", err)
		}
	}
}

func (a *assets) crop(ref string, x, y, n int) *image.NRGBA {
	img := a.texture(ref)
	if img == nil {
		return nil
	}
	out := image.NewNRGBA(image.Rect(0, 0, n, n))
	draw.Draw(out, out.Bounds(), img, image.Pt(x, y), draw.Src)
	return out
}

// gui saves the game's own hearts, food and empty armor slot pictures.
func (a *assets) gui(dir string) {
	// name: sprite (1.20.2+), position in icons.png (1.20.1), and the background under it
	for name, s := range map[string]struct {
		sprite string
		x, y   int
		back   string
		bx, by int
	}{
		"heart_full":  {"gui/sprites/hud/heart/full", 52, 0, "gui/sprites/hud/heart/container", 16, 0},
		"heart_half":  {"gui/sprites/hud/heart/half", 61, 0, "gui/sprites/hud/heart/container", 16, 0},
		"heart_empty": {"gui/sprites/hud/heart/container", 16, 0, "", 0, 0},
		"food_full":   {"gui/sprites/hud/food_full", 52, 27, "gui/sprites/hud/food_empty", 16, 27},
		"food_half":   {"gui/sprites/hud/food_half", 61, 27, "gui/sprites/hud/food_empty", 16, 27},
		"food_empty":  {"gui/sprites/hud/food_empty", 16, 27, "", 0, 0},
	} {
		part := func(sprite string, x, y int) *image.NRGBA {
			if p := a.crop(sprite, 0, 0, 9); p != nil {
				return p
			}
			return a.crop("gui/icons", x, y, 9)
		}
		top := part(s.sprite, s.x, s.y)
		if top == nil {
			continue
		}
		if s.back != "" {
			if bg := part(s.back, s.bx, s.by); bg != nil {
				draw.Draw(bg, bg.Bounds(), top, image.Point{}, draw.Over)
				top = bg
			}
		}
		savePNG(dir, "gui."+name, top)
	}
	for _, slot := range []string{"helmet", "chestplate", "leggings", "boots", "shield"} {
		img := a.texture("item/empty_armor_slot_" + slot)
		if img == nil {
			img = a.texture("gui/sprites/container/slot/" + slot)
		}
		savePNG(dir, "gui.empty_"+slot, img)
	}
}

// renderAll draws every item that has a model in the given jars (game first, then mods).
func renderAll(dir string, jars ...*zip.Reader) int {
	a := newAssets(jars...)
	a.gui(dir)
	n := 0
	done := map[string]bool{}
	for p := range a.files {
		parts := strings.Split(p, "/")
		model := len(parts) == 5 && parts[2] == "models" && parts[3] == "item"
		def := len(parts) == 4 && parts[2] == "items"
		if !(model || def) || !strings.HasSuffix(p, ".json") {
			continue
		}
		ns, name := parts[1], strings.TrimSuffix(path.Base(p), ".json")
		file := name
		if ns != "minecraft" {
			file = ns + "." + name
		}
		if done[file] || !itemRe.MatchString(file+".png") {
			continue
		}
		done[file] = true
		if img := a.item(ns, name); img != nil {
			savePNG(dir, file, img)
			n++
		}
	}
	return n
}
