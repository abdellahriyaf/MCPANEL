package mc

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestOldDimensionAndTPS(t *testing.T) {
	for in, want := range map[string]string{
		"Bob has the following entity data: -1":         "minecraft:the_nether",
		"Bob has the following entity data: 0":          "minecraft:overworld",
		`Bob has the following entity data: "mod:moon"`: "mod:moon",
		"No entity was found":                           "",
	} {
		if got := parseDimension(in); got != want {
			t.Errorf("%q: %q", in, got)
		}
	}
	for in, want := range map[string]float64{
		"§6TPS from last 1m, 5m, 15m: §a*20.0, §a19.9, §a19.8":                                         20,
		"Dim 0: Mean tick time: 9 ms. Mean TPS: 11\nOverall : Mean tick time: 60.0 ms. Mean TPS: 16.5": 16.5,
		"Overall: 19.500 TPS (12.000 ms/tick)":                                                         19.5,
	} {
		if got, ok := parseLoaderTPS(in); !ok || got != want {
			t.Errorf("%q: %v %v", in, got, ok)
		}
	}
	if _, ok := parseLoaderTPS("Unknown command"); ok {
		t.Error("unknown command read as TPS")
	}
}

func TestModdedDimensions(t *testing.T) {
	dir := t.TempDir()
	for _, p := range []string{"world/dimensions/mod/moon/region", "world/dimensions/minecraft/the_end/region", "world/DIM7/region", "world/DIM-1/region"} {
		if err := os.MkdirAll(filepath.Join(dir, p), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if got := ModdedDimensions(dir, "world"); !reflect.DeepEqual(got, []string{"mod:moon", "DIM7"}) {
		t.Fatal(got)
	}
	if _, ok := RegionRel(dir, "world", "..:x"); ok {
		t.Fatal("unsafe name accepted")
	}
}
