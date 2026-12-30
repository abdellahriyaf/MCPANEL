package api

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

func TestRenderModBlockAndItem(t *testing.T) {
	var b bytes.Buffer
	w := zip.NewWriter(&b)
	add := func(n string, data []byte) {
		f, _ := w.Create(n)
		f.Write(data)
	}
	tex := func(c color.NRGBA) []byte {
		img := image.NewNRGBA(image.Rect(0, 0, 16, 16))
		for x := 0; x < 16; x++ {
			for y := 0; y < 16; y++ {
				img.SetNRGBA(x, y, c)
			}
		}
		var p bytes.Buffer
		png.Encode(&p, img)
		return p.Bytes()
	}
	add("assets/minecraft/models/block/cube.json", []byte(`{"display":{"gui":{"rotation":[30,225,0],"translation":[0,0,0],"scale":[0.625,0.625,0.625]}},"elements":[{"from":[0,0,0],"to":[16,16,16],"faces":{"up":{"texture":"#t"},"north":{"texture":"#s"},"east":{"texture":"#s"},"south":{"texture":"#s"},"west":{"texture":"#s"},"down":{"texture":"#t"}}}]}`))
	add("assets/create/models/item/casing.json", []byte(`{"parent":"create:block/casing"}`))
	add("assets/create/models/block/casing.json", []byte(`{"parent":"minecraft:block/cube","textures":{"t":"create:block/top","s":"create:block/side"}}`))
	add("assets/create/models/item/wrench.json", []byte(`{"parent":"item/generated","textures":{"layer0":"create:item/w"}}`))
	add("assets/create/textures/block/top.png", tex(color.NRGBA{200, 0, 0, 255}))
	add("assets/create/textures/block/side.png", tex(color.NRGBA{0, 200, 0, 255}))
	add("assets/create/textures/item/w.png", tex(color.NRGBA{0, 0, 200, 255}))
	w.Close()
	z, _ := zip.NewReader(bytes.NewReader(b.Bytes()), int64(b.Len()))
	dir := t.TempDir()
	if n := renderAll(dir, z); n != 2 {
		t.Fatal(n)
	}
	f, err := os.Open(filepath.Join(dir, "create.casing.png"))
	if err != nil {
		t.Fatal(err)
	}
	img, _ := png.Decode(f)
	at := func(x, y int) color.NRGBA { return color.NRGBAModel.Convert(img.At(x, y)).(color.NRGBA) }
	top, left, right := at(32, 16), at(20, 40), at(44, 40)
	if at(1, 1).A != 0 || top.R != 200 || left.G == 0 || right.G == 0 || left.G <= right.G {
		t.Fatal("not a shaded cube", top, left, right)
	}
}

func TestRenderChest(t *testing.T) {
	var b, p bytes.Buffer
	w := zip.NewWriter(&b)
	img := image.NewNRGBA(image.Rect(0, 0, 64, 64))
	for x := 0; x < 64; x++ {
		for y := 0; y < 64; y++ {
			img.SetNRGBA(x, y, color.NRGBA{150, 100, 40, 255})
		}
	}
	png.Encode(&p, img)
	f, _ := w.Create("assets/minecraft/textures/entity/chest/normal.png")
	f.Write(p.Bytes())
	w.Close()
	z, _ := zip.NewReader(bytes.NewReader(b.Bytes()), int64(b.Len()))
	out := newAssets(z).item("minecraft", "chest")
	if out == nil {
		t.Fatal("no chest")
	}
	at := func(x, y int) color.NRGBA { return color.NRGBAModel.Convert(out.At(x, y)).(color.NRGBA) }
	if at(1, 1).A != 0 || at(32, 18).R != 150 || at(20, 38).A == 0 || at(44, 38).A == 0 {
		t.Fatal("chest faces missing", at(32, 18), at(20, 38), at(44, 38))
	}
}
