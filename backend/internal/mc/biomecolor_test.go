package mc

import "testing"

func TestModBiomesDiffer(t *testing.T) {
	if biomeColor("betterend:foggy_mushroomland") == biomeColor("betterend:amber_land") {
		t.Fatal("BetterEnd biomes share one colour")
	}
}
