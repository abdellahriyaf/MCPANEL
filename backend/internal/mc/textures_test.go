package mc

import (
	"archive/zip"
	"bytes"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"
)

func TestModTextures(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 16, 32)) // animated: two frames
	for y := 0; y < 32; y++ {
		for x := 0; x < 16; x++ {
			c := color.NRGBA{10, 20, 200, 255}
			if y >= 16 {
				c = color.NRGBA{200, 0, 0, 255}
			}
			img.Set(x, y, c)
		}
	}
	var pic, jar bytes.Buffer
	if err := png.Encode(&pic, img); err != nil {
		t.Fatal(err)
	}
	z := zip.NewWriter(&jar)
	for _, n := range []string{"assets/gems/textures/block/ruby_planks.png", "assets/gems/textures/item/ruby.png", "../evil.png"} {
		f, _ := z.Create(n)
		_, _ = f.Write(pic.Bytes())
	}
	_ = z.Close()
	p := filepath.Join(t.TempDir(), "gems.jar")
	if err := os.WriteFile(p, jar.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	set := LoadTextures([]string{p})
	colors := set.BlockColors()
	for _, id := range []string{"gems:ruby_planks", "gems:ruby_stairs"} {
		if colors[id] != rgb(10, 20, 200) {
			t.Fatal(id, colors[id])
		}
	}
	b, ok := set.Icon("gems", "ruby")
	if !ok {
		t.Fatal("no icon")
	}
	got, _ := png.Decode(bytes.NewReader(b))
	if got.Bounds().Dy() != 16 || len(set.Keys()) != 2 {
		t.Fatal(got.Bounds(), set.Keys())
	}
}
