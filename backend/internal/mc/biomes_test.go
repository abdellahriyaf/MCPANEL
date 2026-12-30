package mc

import "testing"

func TestModdedBiomeColor(t *testing.T) {
	a := biomeColor("terralith:alpine_grove")
	if a != biomeColor("terralith:alpine_grove") {
		t.Fatal("colour is not stable")
	}
	if a == biomeColor("terralith:lavender_valley") {
		t.Fatal("two modded biomes share a colour")
	}
}
