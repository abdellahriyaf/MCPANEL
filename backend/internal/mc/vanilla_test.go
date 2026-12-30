package mc

import "testing"

func TestVanillaFallback(t *testing.T) {
	reg := func(v string) *Registry {
		r := &Registry{MCVersion: v, Items: []RegItem{{ID: "minecraft:diamond_sword"}}}
		AddVanillaFallback(r)
		return r
	}
	old := reg("1.12.2")
	if e := old.Enchant("minecraft:sharpness"); e == nil || e.NumericID == nil || *e.NumericID != 16 || len(e.Supported) != 1 {
		t.Fatalf("1.12 sharpness: %+v", e)
	}
	if old.Enchant("minecraft:swift_sneak") != nil || old.Potion("minecraft:slow_falling") != nil {
		t.Fatal("1.12 got newer data")
	}
	mid := reg("1.20.1")
	if mid.Enchant("minecraft:swift_sneak") == nil || mid.Effect("minecraft:weaving") != nil {
		t.Fatal("1.20.1 list is wrong")
	}
	now := reg("1.21.1")
	if now.Enchant("minecraft:density") == nil || now.Enchant("minecraft:lunge") != nil || now.Potion("minecraft:weaving") == nil || now.Potion("minecraft:long_healing") != nil || now.Potion("minecraft:strong_fire_resistance") != nil {
		t.Fatal("1.21.1 data is wrong")
	}
	// No game files at all: the version alone decides.
	for v, lunge := range map[string]bool{"1.17.1": false, "1.21.11": true, "26.2": true} {
		r := &Registry{MCVersion: v}
		AddVanillaFallback(r)
		if (r.Enchant("minecraft:lunge") != nil) != lunge || (r.Item("minecraft:iron_spear") != nil) != lunge {
			t.Fatal(v + " spear data is wrong")
		}
		if r.Enchant("minecraft:swift_sneak") != nil != lunge || r.Effect("minecraft:speed").MaxLevel != 2 {
			t.Fatal(v + " data is wrong")
		}
	}
	unknown := &Registry{}
	AddVanillaFallback(unknown)
	if len(unknown.Effects) != 0 {
		t.Fatal("invented data without a version")
	}
}
