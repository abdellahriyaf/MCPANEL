package mc

import (
	"archive/zip"
	"bytes"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"
)

func TestTexturesBefore113(t *testing.T) {
	var img, z bytes.Buffer
	png.Encode(&img, image.NewNRGBA(image.Rect(0, 0, 16, 16)))
	w := zip.NewWriter(&z)
	f, _ := w.Create("assets/minecraft/textures/items/apple.png")
	f.Write(img.Bytes())
	w.Close()
	p := filepath.Join(t.TempDir(), "a.jar")
	os.WriteFile(p, z.Bytes(), 0o600)
	if _, ok := LoadTextures([]string{p}).Icon("minecraft", "apple"); !ok {
		t.Fatal("1.12 item picture not found")
	}
}

func TestSetCommand(t *testing.T) {
	for how, want := range map[OldCommand]string{
		ItemReplace:     "item replace entity A hotbar.0 with stone 2",
		ReplaceItem:     "replaceitem entity A hotbar.0 stone 2",
		ReplaceItemSlot: "replaceitem entity A slot.hotbar.0 stone 2",
	} {
		if got := setCommand(how, "A", "hotbar.0", "stone", 2); got != want {
			t.Errorf("%q, want %q", got, want)
		}
	}
}
