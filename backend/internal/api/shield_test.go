package api

import (
	"archive/zip"
	"bytes"
	"testing"
)

func TestShieldPictureIsDrawn(t *testing.T) {
	var jar bytes.Buffer
	z := zip.NewWriter(&jar)
	w, _ := z.Create("assets/minecraft/textures/entity/shield_base_nopattern.png")
	_, _ = w.Write(regTestPNG(t, 64))
	_ = z.Close()
	r, err := zip.NewReader(bytes.NewReader(jar.Bytes()), int64(jar.Len()))
	if err != nil {
		t.Fatal(err)
	}
	if newAssets(r).item("minecraft", "shield") == nil {
		t.Fatal("no shield picture")
	}
}
