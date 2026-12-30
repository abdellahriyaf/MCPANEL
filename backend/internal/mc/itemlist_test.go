package mc

import (
	"archive/zip"
	"os"
	"path/filepath"
	"testing"
)

func TestItemListFromDefinitions(t *testing.T) {
	p := filepath.Join(t.TempDir(), "client.jar")
	f, err := os.Create(p)
	if err != nil {
		t.Fatal(err)
	}
	z := zip.NewWriter(f)
	for _, n := range []string{"assets/minecraft/items/stone.json", "assets/minecraft/items/tnt.json", "assets/minecraft/models/item/bow_pulling_0.json"} {
		w, _ := z.Create(n)
		_, _ = w.Write([]byte("{}"))
	}
	_ = z.Close()
	_ = f.Close()
	r := ScanGameData([]string{p})
	if r.Item("stone") == nil || r.Item("tnt") == nil || r.Item("bow_pulling_0") != nil {
		t.Fatalf("items: %+v", r.Items)
	}
}
