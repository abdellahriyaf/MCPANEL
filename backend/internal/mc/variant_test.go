package mc

import "testing"

func TestVariantCommand(t *testing.T) {
	for _, c := range [][3]string{
		{"1.21.1", "potion", `give P minecraft:potion[potion_contents={potion:"minecraft:healing"}] 1`},
		{"1.20.1", "potion", `give P minecraft:potion{Potion:"minecraft:healing"} 1`},
		{"1.21.1", "enchanted_book", `give P minecraft:enchanted_book[stored_enchantments={levels:{"minecraft:healing":1}}] 1`},
		{"1.12.2", "potion", `give P minecraft:potion 1 0 {Potion:"minecraft:healing"}`},
	} {
		got, err := VariantCommand(c[0], "P", c[1], "minecraft:healing", 1, 1)
		if err != nil || got != c[2] {
			t.Fatalf("%q %v", got, err)
		}
	}
	// 1.12 enchanted books use numeric enchantment ids under StoredEnchantments.
	for _, c := range []struct {
		version, key string
		level, count int
		want         string
	}{
		{"1.12.2", "minecraft:sharpness", 5, 1, `give P minecraft:enchanted_book 1 0 {StoredEnchantments:[{id:16s,lvl:5s}]}`},
		{"1.12.2", "minecraft:protection", 4, 2, `give P minecraft:enchanted_book 2 0 {StoredEnchantments:[{id:0s,lvl:4s}]}`},
		{"1.12.2", "minecraft:sweeping_edge", 3, 1, `give P minecraft:enchanted_book 1 0 {StoredEnchantments:[{id:22s,lvl:3s}]}`},
		{"1.12", "minecraft:mending", 1, 1, `give P minecraft:enchanted_book 1 0 {StoredEnchantments:[{id:70s,lvl:1s}]}`},
	} {
		got, err := VariantCommand(c.version, "P", "enchanted_book", c.key, c.level, c.count)
		if err != nil || got != c.want {
			t.Fatalf("%s %s: %q %v", c.version, c.key, got, err)
		}
	}
	if _, err := VariantCommand("1.12.2", "P", "enchanted_book", "mymod:frost", 1, 1); err == nil {
		t.Fatal("a modded enchantment without a 1.12 number must be refused")
	}
	if _, err := VariantCommand("24w14a", "P", "enchanted_book", "minecraft:sharpness", 5, 1); err == nil {
		t.Fatal("an unknown version must be refused")
	}
}
