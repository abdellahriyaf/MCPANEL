package mc

import (
	"archive/zip"
	"bytes"
	"compress/gzip"
	"encoding/json"
	"image"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// ---- fixtures ----

func exportPNG(t *testing.T, w, h int) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewNRGBA(image.Rect(0, 0, w, h))); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func writeTestZip(t *testing.T, files map[string][]byte) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "export.zip")
	f, err := os.Create(p)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	for name, body := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write(body); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	return p
}

func testManifest(mcVersion, loader string) []byte {
	b, _ := json.Marshal(ExportManifest{Format: ExportFormat, Kind: ExportKind, MCVersion: mcVersion, Loader: loader, DataVersion: 3955, ExportedAt: "2026-12-27T10:00:00Z", Exporter: "test"})
	return b
}

func testRegistry() Registry {
	return Registry{
		Items: []RegItem{
			{ID: "minecraft:diamond_sword", Name: "Diamond Sword", Stack: 1},
			{ID: "minecraft:diamond_boots", Name: "Diamond Boots", Stack: 1},
			{ID: "minecraft:enchanted_book", Name: "Enchanted Book", Stack: 1},
		},
		Tabs: []RegTab{{ID: "minecraft:combat", Name: "Combat", Icon: "minecraft:diamond_sword", Items: []string{"minecraft:diamond_sword", "minecraft:diamond_boots"}}},
		Enchantments: []RegEnchant{
			{ID: "minecraft:sharpness", Name: "Sharpness", MaxLevel: 5, Supported: []string{"minecraft:diamond_sword"}, Exclusive: []string{"minecraft:smite"}},
			{ID: "minecraft:smite", Name: "Smite", MaxLevel: 5, Supported: []string{"minecraft:diamond_sword"}, Exclusive: []string{"minecraft:sharpness"}},
			{ID: "minecraft:feather_falling", Name: "Feather Falling", MaxLevel: 4, Supported: []string{"minecraft:diamond_boots"}},
		},
		Effects: []RegEffect{{ID: "minecraft:speed", Name: "Speed", Category: "beneficial"}, {ID: "minecraft:night_vision", Name: "Night Vision", Category: "beneficial"}},
		Potions: []RegPotion{
			{ID: "minecraft:swiftness", Name: "Potion of Swiftness", Effects: []PotionEffect{{Effect: "minecraft:speed", Seconds: 180, Level: 1}}},
			{ID: "minecraft:night_vision", Name: "Potion of Night Vision", Effects: []PotionEffect{{Effect: "minecraft:night_vision", Seconds: 3600, Level: 1}}},
		},
	}
}

func exportFiles(t *testing.T, reg Registry) map[string][]byte {
	t.Helper()
	rb, err := json.Marshal(reg)
	if err != nil {
		t.Fatal(err)
	}
	return map[string][]byte{
		"manifest.json":                     testManifest("1.21.1", "fabric"),
		"registry.json":                     rb,
		"icons/minecraft.diamond_sword.png": exportPNG(t, 16, 16),
	}
}

func rawManifest(format int, kind, version, loader string) []byte {
	b, _ := json.Marshal(map[string]any{"format": format, "kind": kind, "mcVersion": version, "loader": loader, "dataVersion": 3955, "exportedAt": "2026-12-27T10:00:00Z"})
	return b
}

// ---- export zip ----

func TestExtractExportZip(t *testing.T) {
	files := exportFiles(t, testRegistry())
	swordPNG := files["icons/minecraft.diamond_sword.png"]
	dir := t.TempDir()
	got, err := ExtractExportZip(writeTestZip(t, files), dir, "1.21.1", "")
	if err != nil {
		t.Fatal(err)
	}
	if got.Source != "export" || got.MCVersion != "1.21.1" || got.Loader != "fabric" || got.DataVersion != 3955 {
		t.Fatalf("header: %+v", got)
	}
	if len(got.Print) != 12 {
		t.Fatalf("print %q", got.Print)
	}
	if got.Items[0].Icon != "minecraft.diamond_sword" || got.Items[1].Icon != "" || got.Items[2].Icon != "" {
		t.Fatalf("icons: %+v", got.Items)
	}
	if !slices.Equal(got.MissingIcons, []string{"minecraft:diamond_boots", "minecraft:enchanted_book"}) {
		t.Fatalf("missing icons: %v", got.MissingIcons)
	}
	onDisk, err := os.ReadFile(filepath.Join(dir, "icons", "minecraft.diamond_sword.png"))
	if err != nil || !bytes.Equal(onDisk, swordPNG) {
		t.Fatalf("icon not written unchanged: %v", err)
	}
	rb, err := os.ReadFile(filepath.Join(dir, "registry.json"))
	if err != nil {
		t.Fatal(err)
	}
	var saved Registry
	if err := json.Unmarshal(rb, &saved); err != nil {
		t.Fatal(err)
	}
	if saved.Print != got.Print || saved.Source != "export" || len(saved.Items) != 3 || saved.Items[0].Icon != "minecraft.diamond_sword" {
		t.Fatalf("saved registry: %+v", saved)
	}
	if _, err := os.Stat(filepath.Join(dir, "icons", "minecraft.diamond_boots.png")); err == nil {
		t.Fatal("icon that was not in the zip must not exist")
	}
}

func TestExtractExportZipRejects(t *testing.T) {
	good := func(t *testing.T) map[string][]byte { return exportFiles(t, testRegistry()) }
	cases := []struct {
		name            string
		edit            func(t *testing.T, m map[string][]byte)
		version, loader string
		wantErr         string
	}{
		{"wrong kind", func(t *testing.T, m map[string][]byte) {
			m["manifest.json"] = rawManifest(1, "something-else", "1.21.1", "fabric")
		}, "1.21.1", "", "not made by the mcpanel export mod"},
		{"newer format", func(t *testing.T, m map[string][]byte) {
			m["manifest.json"] = rawManifest(2, ExportKind, "1.21.1", "fabric")
		}, "1.21.1", "", "not made by the mcpanel export mod"},
		{"missing manifest", func(t *testing.T, m map[string][]byte) { delete(m, "manifest.json") }, "1.21.1", "", "no manifest.json"},
		{"missing version", func(t *testing.T, m map[string][]byte) { m["manifest.json"] = rawManifest(1, ExportKind, "", "fabric") }, "", "", "missing the Minecraft version"},
		{"bad loader", func(t *testing.T, m map[string][]byte) {
			m["manifest.json"] = rawManifest(1, ExportKind, "1.21.1", "fa bric")
		}, "1.21.1", "", "missing the Minecraft version"},
		{"other minecraft version", func(t *testing.T, m map[string][]byte) {}, "1.20.1", "", "made for Minecraft 1.21.1, but this server runs 1.20.1"},
		{"other loader when required", func(t *testing.T, m map[string][]byte) {}, "1.21.1", "forge", "made on fabric, but this server runs forge"},
		{"unknown extra field in manifest", func(t *testing.T, m map[string][]byte) {
			m["manifest.json"] = append([]byte(`{"format":1,"kind":"mcpanel-item-export","mcVersion":"1.21.1","loader":"fabric","dataVersion":3955,"exportedAt":"x","shell":"rm -rf /"}`), '\n')
		}, "1.21.1", "", "manifest.json is not valid"},
		{"unexpected file", func(t *testing.T, m map[string][]byte) { m["run.sh"] = []byte("echo hi") }, "1.21.1", "", "unexpected file"},
		{"path traversal", func(t *testing.T, m map[string][]byte) { m["icons/../evil.png"] = exportPNG(t, 8, 8) }, "1.21.1", "", "unsafe file name"},
		{"backslash path", func(t *testing.T, m map[string][]byte) { m["icons\\x.png"] = exportPNG(t, 8, 8) }, "1.21.1", "", "unsafe file name"},
		{"nested icon folder", func(t *testing.T, m map[string][]byte) {
			m["icons/sub/minecraft.diamond_sword.png"] = exportPNG(t, 8, 8)
		}, "1.21.1", "", "unexpected file"},
		{"icon not png", func(t *testing.T, m map[string][]byte) {
			m["icons/minecraft.diamond_sword.png"] = []byte("not a picture at all")
		}, "1.21.1", "", "not a square PNG"},
		{"icon not square", func(t *testing.T, m map[string][]byte) { m["icons/minecraft.diamond_sword.png"] = exportPNG(t, 16, 8) }, "1.21.1", "", "not a square PNG"},
		{"icon too large", func(t *testing.T, m map[string][]byte) {
			m["icons/minecraft.diamond_sword.png"] = exportPNG(t, 129, 129)
		}, "1.21.1", "", "not a square PNG"},
		{"icon for unknown item", func(t *testing.T, m map[string][]byte) { m["icons/minecraft.stick.png"] = exportPNG(t, 16, 16) }, "1.21.1", "", "not an item in the export"},
		{"icon name with path characters", func(t *testing.T, m map[string][]byte) {
			m["icons/a/b.png"] = exportPNG(t, 16, 16)
		}, "1.21.1", "", "unexpected file"},
		{"unknown registry field", func(t *testing.T, m map[string][]byte) {
			m["registry.json"] = []byte(`{"items":[{"id":"minecraft:dirt","name":"Dirt","evil":true}],"tabs":[],"enchantments":[],"effects":[],"potions":[]}`)
		}, "1.21.1", "", "registry.json is not valid"},
		{"registry is not json", func(t *testing.T, m map[string][]byte) { m["registry.json"] = []byte(`{"items":`) }, "1.21.1", "", "registry.json is not valid"},
		{"extra json value", func(t *testing.T, m map[string][]byte) {
			m["registry.json"] = append(m["registry.json"], []byte(`{"x":1}`)...)
		}, "1.21.1", "", "registry.json is not valid"},
		{"missing registry", func(t *testing.T, m map[string][]byte) { delete(m, "registry.json") }, "1.21.1", "", "no registry.json"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			files := good(t)
			tc.edit(t, files)
			dir := t.TempDir()
			_, err := ExtractExportZip(writeTestZip(t, files), dir, tc.version, tc.loader)
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("got %v, want error containing %q", err, tc.wantErr)
			}
			if entries, _ := os.ReadDir(filepath.Join(dir, "icons")); len(entries) != 0 {
				t.Fatalf("rejected export wrote icons: %v", entries)
			}
			if _, err := os.Stat(filepath.Join(dir, "registry.json")); err == nil {
				t.Fatal("rejected export wrote a registry")
			}
		})
	}
}

func TestExtractExportZipNotAZip(t *testing.T) {
	p := filepath.Join(t.TempDir(), "x.zip")
	os.WriteFile(p, []byte("this is not a zip"), 0o600)
	if _, err := ExtractExportZip(p, t.TempDir(), "1.21.1", ""); err == nil || !strings.Contains(err.Error(), "not a zip file") {
		t.Fatalf("got %v", err)
	}
}

func TestValidateRegistryDetailed(t *testing.T) {
	valid := func() Registry { return testRegistry() }
	cases := []struct {
		name    string
		mutate  func(r *Registry)
		wantErr string
	}{
		{"bad item id", func(r *Registry) { r.Items[0].ID = "Minecraft:Diamond Sword" }, "invalid or repeated id"},
		{"repeated item id", func(r *Registry) { r.Items[1].ID = r.Items[0].ID }, "invalid or repeated id"},
		{"item name with newline", func(r *Registry) { r.Items[0].Name = "Diamond\nSword" }, "invalid name"},
		{"item name blank", func(r *Registry) { r.Items[0].Name = "   " }, "invalid name"},
		{"item name too long", func(r *Registry) { r.Items[0].Name = strings.Repeat("a", 201) }, "invalid name"},
		{"item stack out of range", func(r *Registry) { r.Items[0].Stack = 1000 }, "invalid stack size"},
		{"tab item unknown", func(r *Registry) { r.Tabs[0].Items = append(r.Tabs[0].Items, "minecraft:stick") }, "not in the item list"},
		{"tab icon unknown", func(r *Registry) { r.Tabs[0].Icon = "minecraft:stick" }, "not in the item list"},
		{"tab without items", func(r *Registry) { r.Tabs[0].Items = nil }, "has no items"},
		{"repeated tab", func(r *Registry) { r.Tabs = append(r.Tabs, r.Tabs[0]) }, "creative tab"},
		{"enchantment level zero", func(r *Registry) { r.Enchantments[0].MaxLevel = 0 }, "invalid highest level"},
		{"enchantment supported unknown", func(r *Registry) { r.Enchantments[0].Supported = []string{"minecraft:stick"} }, "not in the item list"},
		{"enchantment primary unknown", func(r *Registry) { r.Enchantments[0].Primary = []string{"minecraft:stick"} }, "not in the item list"},
		{"enchantment exclusive unknown", func(r *Registry) { r.Enchantments[0].Exclusive = []string{"minecraft:looting"} }, "not in the enchantment list"},
		{"enchantment exclusive itself", func(r *Registry) { r.Enchantments[0].Exclusive = []string{"minecraft:sharpness"} }, "incompatible with itself"},
		{"repeated enchantment", func(r *Registry) { r.Enchantments[1].ID = r.Enchantments[0].ID }, "enchantment"},
		{"effect unknown category", func(r *Registry) { r.Effects[0].Category = "shiny" }, "unknown category"},
		{"potion without effects", func(r *Registry) { r.Potions[0].Effects = nil }, "must have 1 to"},
		{"potion effect unknown", func(r *Registry) { r.Potions[0].Effects[0].Effect = "minecraft:haste" }, "not in the effect list"},
		{"potion icon unknown", func(r *Registry) { r.Potions[0].Icon = "minecraft:stick" }, "not in the item list"},
		{"potion seconds zero", func(r *Registry) { r.Potions[0].Effects[0].Seconds = 0 }, "invalid effect time"},
		{"potion level too high", func(r *Registry) { r.Potions[0].Effects[0].Level = 300 }, "invalid effect time"},
		{"note with control character", func(r *Registry) { r.Notes = []string{"bad\x00note"} }, "invalid note"},
		{"note too long", func(r *Registry) { r.Notes = []string{strings.Repeat("a", 501)} }, "invalid note"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := valid()
			tc.mutate(&r)
			if err := ValidateRegistry(&r); err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("got %v, want %q", err, tc.wantErr)
			}
		})
	}
	if r := valid(); ValidateRegistry(&r) != nil {
		t.Fatal("valid registry rejected")
	}
}

// ---- reading game files ----

func TestScanGameData(t *testing.T) {
	enchSharp := `{"description":{"translate":"enchantment.minecraft.sharpness"},"supported_items":"#minecraft:enchantable/sword","primary_items":"#minecraft:enchantable/sword","exclusive_set":"#minecraft:exclusive_set/damage","max_level":5,"weight":10,"anvil_cost":1,"slots":["mainhand"]}`
	enchSmite := `{"description":{"translate":"enchantment.minecraft.smite"},"supported_items":"#minecraft:enchantable/sword","exclusive_set":["#minecraft:exclusive_set/damage"],"max_level":5,"weight":5}`
	jar := writeTestZip(t, map[string][]byte{
		"assets/minecraft/models/item/diamond_sword.json":          []byte(`{"parent":"item/handheld"}`),
		"assets/minecraft/textures/item/dirt.png":                  []byte("not decoded here"),
		"assets/minecraft/lang/en_us.json":                         []byte(`{"item.minecraft.diamond_sword":"Diamond Sword","enchantment.minecraft.sharpness":"Sharpness","enchantment.minecraft.smite":"Smite"}`),
		"data/minecraft/enchantment/sharpness.json":                []byte(enchSharp),
		"data/minecraft/enchantment/smite.json":                    []byte(enchSmite),
		"data/minecraft/enchantment/broken.json":                   []byte(`{"max_level":0}`),
		"data/minecraft/tags/item/enchantable/sword.json":          []byte(`{"values":["minecraft:diamond_sword","minecraft:missing_item"]}`),
		"data/minecraft/tags/item/exclusive_set/damage.json":       []byte(`{"values":["#minecraft:enchantment/smite_group","minecraft:sharpness"]}`),
		"data/minecraft/tags/item/enchantment/smite_group.json":    []byte(`{"values":["minecraft:smite"]}`),
		"data/minecraft/tags/enchantment/not_an_item_tag.json":     []byte(`{"values":["minecraft:sharpness"]}`),
		"assets/minecraft/models/item/not_an_item_dir/ignore.json": []byte(`{}`),
	})
	reg := ScanGameData([]string{jar})
	if reg.Source != "gamefiles" {
		t.Fatalf("source %q", reg.Source)
	}
	names := map[string]RegItem{}
	for _, it := range reg.Items {
		names[it.ID] = it
	}
	if len(reg.Items) != 2 || names["minecraft:diamond_sword"].Name != "Diamond Sword" || names["minecraft:dirt"].Name != "Dirt" {
		t.Fatalf("items: %+v", reg.Items)
	}
	for _, it := range reg.Items {
		if it.Icon != "" {
			t.Fatalf("game-file items must use the panel picture route, not registry icons: %+v", it)
		}
	}
	if len(reg.Enchantments) != 2 {
		t.Fatalf("enchantments: %+v", reg.Enchantments)
	}
	var sharp, smite *RegEnchant
	for i := range reg.Enchantments {
		switch reg.Enchantments[i].ID {
		case "minecraft:sharpness":
			sharp = &reg.Enchantments[i]
		case "minecraft:smite":
			smite = &reg.Enchantments[i]
		}
	}
	if sharp == nil || smite == nil {
		t.Fatalf("sorted enchantments missing: %+v", reg.Enchantments)
	}
	if sharp.Name != "Sharpness" || sharp.MaxLevel != 5 || sharp.Weight != 10 || !slices.Equal(sharp.Supported, []string{"minecraft:diamond_sword"}) {
		t.Fatalf("sharpness: %+v", sharp)
	}
	if !slices.Contains(sharp.Exclusive, "minecraft:smite") || !slices.Contains(smite.Exclusive, "minecraft:sharpness") {
		t.Fatalf("exclusive sets not resolved through tags: sharp=%v smite=%v", sharp.Exclusive, smite.Exclusive)
	}
	if len(reg.Tabs) != 0 || len(reg.Effects) != 0 || len(reg.Potions) != 0 {
		t.Fatalf("sections that are code, not data, must stay empty: %+v", reg)
	}
	notes := strings.Join(reg.Notes, "\n")
	for _, want := range []string{"Creative tabs are not in those files", "Effects and potions are game code", "Enchantments were read from this version"} {
		if !strings.Contains(notes, want) {
			t.Fatalf("notes missing %q: %s", want, notes)
		}
	}
}

func TestScanGameDataWithoutArchives(t *testing.T) {
	reg := ScanGameData(nil)
	if len(reg.Items) != 0 || len(reg.Enchantments) != 0 {
		t.Fatalf("nothing to scan must give an empty registry: %+v", reg)
	}
	notes := strings.Join(reg.Notes, "\n")
	if !strings.Contains(notes, "game files are not available yet") || !strings.Contains(notes, "Enchantments are not in the game files") || !strings.Contains(notes, "Effects and potions are game code") {
		t.Fatalf("notes: %s", notes)
	}
}

// ---- enchantment validation against the server registry ----

func TestCheckEnchantsRegistry(t *testing.T) {
	r := testRegistry()
	reg := &r
	if _, err := CheckEnchants(reg, "1.21.1", map[string]int{"minecraft:sharpness": 6}); err == nil || !strings.Contains(err.Error(), "level 1 to 5") {
		t.Fatalf("too high: %v", err)
	}
	if _, err := CheckEnchants(reg, "1.21.1", map[string]int{"minecraft:sharpness": 0}); err == nil {
		t.Fatal("level 0 accepted")
	}
	if _, err := CheckEnchants(reg, "1.21.1", map[string]int{"minecraft:looting": 3}); err == nil || !strings.Contains(err.Error(), "does not have the enchantment minecraft:looting") {
		t.Fatalf("unknown id: %v", err)
	}
	got, err := CheckEnchants(reg, "1.21.1", map[string]int{"sharpness": 5})
	if err != nil || got["minecraft:sharpness"] != 5 || len(got) != 1 {
		t.Fatalf("normalized value: %v %v", got, err)
	}
	if _, err := CheckEnchants(reg, "1.21.1", map[string]int{}); err == nil {
		t.Fatal("empty set accepted")
	}
	// 1.12 needs numeric ids from the data.
	if _, err := CheckEnchants(reg, "1.12.2", map[string]int{"minecraft:sharpness": 5}); err == nil || !strings.Contains(err.Error(), "stores enchantments as numbers") {
		t.Fatalf("1.12 without numbers: %v", err)
	}
	if _, err := NumericEnchantIDs(reg, map[string]int{"minecraft:sharpness": 5}); err == nil {
		t.Fatal("numeric ids invented")
	}
	n := 16
	for i := range reg.Enchantments {
		if reg.Enchantments[i].ID == "minecraft:sharpness" {
			reg.Enchantments[i].NumericID = &n
		}
	}
	if _, err := CheckEnchants(reg, "1.12.2", map[string]int{"minecraft:sharpness": 5}); err != nil {
		t.Fatalf("1.12 with number: %v", err)
	}
	nums, err := NumericEnchantIDs(reg, map[string]int{"minecraft:sharpness": 5})
	if err != nil || nums["minecraft:sharpness"] != 16 {
		t.Fatalf("numeric ids: %v %v", nums, err)
	}
	empty := &Registry{}
	if _, err := CheckEnchants(empty, "1.21.1", map[string]int{"minecraft:sharpness": 1}); err == nil || !strings.Contains(err.Error(), "could not be detected") {
		t.Fatalf("missing data: %v", err)
	}
	if _, err := CheckEnchants(nil, "1.21.1", map[string]int{"minecraft:sharpness": 1}); err == nil {
		t.Fatal("nil registry accepted")
	}
}

func TestCheckEnchantItemAndCompat(t *testing.T) {
	r := testRegistry()
	reg := &r
	if id, err := CheckEnchantItem(reg, "diamond_sword"); err != nil || id != "minecraft:diamond_sword" {
		t.Fatalf("short id: %q %v", id, err)
	}
	if _, err := CheckEnchantItem(reg, "minecraft:stick"); err == nil || !strings.Contains(err.Error(), "does not have the item") {
		t.Fatalf("unknown item: %v", err)
	}
	if _, err := CheckEnchantItem(&Registry{}, "minecraft:diamond_sword"); err == nil || !strings.Contains(err.Error(), "item list for this server is not loaded") {
		t.Fatalf("missing list: %v", err)
	}
	if err := CheckEnchantCompat(reg, "minecraft:diamond_sword", map[string]int{"minecraft:sharpness": 5}); err != nil {
		t.Fatalf("valid enchant refused: %v", err)
	}
	if err := CheckEnchantCompat(reg, "minecraft:diamond_boots", map[string]int{"minecraft:sharpness": 5}); err == nil || !strings.Contains(err.Error(), "Sharpness cannot be put on Diamond Boots") {
		t.Fatalf("wrong item accepted: %v", err)
	}
	if err := CheckEnchantCompat(reg, "minecraft:diamond_sword", map[string]int{"minecraft:sharpness": 5, "minecraft:smite": 5}); err == nil || !strings.Contains(err.Error(), "cannot be on the same item") {
		t.Fatalf("exclusive pair accepted: %v", err)
	}
	// Books take any enchantment, including pairs that exclude each other on items.
	if err := CheckEnchantCompat(reg, "minecraft:enchanted_book", map[string]int{"minecraft:sharpness": 5, "minecraft:smite": 5}); err == nil {
		t.Fatal("exclusive pair in a book accepted")
	}
	if err := CheckEnchantCompat(reg, "minecraft:enchanted_book", map[string]int{"minecraft:feather_falling": 4}); err != nil {
		t.Fatalf("book refused: %v", err)
	}
	// Without supported-item data the panel refuses instead of guessing.
	noSupport := &Registry{Items: reg.Items, Enchantments: []RegEnchant{{ID: "mod:odd", Name: "Odd", MaxLevel: 3}}}
	if err := CheckEnchantCompat(noSupport, "minecraft:diamond_sword", map[string]int{"mod:odd": 1}); err == nil || !strings.Contains(err.Error(), "does not say which items can take Odd") {
		t.Fatalf("unknown support accepted: %v", err)
	}
	// Modded enchantments and items work the same way.
	mod := &Registry{Items: append(slices.Clone(reg.Items), RegItem{ID: "mymod:rune_sword", Name: "Rune Sword"}), Enchantments: []RegEnchant{{ID: "mymod:frost", Name: "Frost", MaxLevel: 3, Supported: []string{"mymod:rune_sword"}}}}
	if err := CheckEnchantCompat(mod, "mymod:rune_sword", map[string]int{"mymod:frost": 3}); err != nil {
		t.Fatalf("modded enchant refused: %v", err)
	}
}

// ---- editing saved player files ----

const testPlayerID = "123e4567-e89b-12d3-a456-426614174099"

func readPlayerRoot(t *testing.T, dir, id string) *tag {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, "world", "playerdata", id+".dat"))
	if err != nil {
		t.Fatal(err)
	}
	gz, err := gzip.NewReader(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	data, err := io.ReadAll(gz)
	if err != nil || len(data) < 3 || data[0] != 10 {
		t.Fatalf("bad player file: %v", err)
	}
	r := bytes.NewReader(data[1:])
	if _, err := decodeTag(r, 8, 0); err != nil {
		t.Fatal(err)
	}
	root, err := decodeTag(r, 10, 0)
	if err != nil || r.Len() != 0 {
		t.Fatalf("bad root: %v", err)
	}
	return root
}

func playerRootWith(dv int, item *tag) *tag {
	root := comp()
	root.set("DataVersion", intTag(dv))
	root.set("Health", &tag{t: 5, raw: []byte{0x41, 0x94, 0x00, 0x00}})
	root.set("Inventory", &tag{t: 9, elem: 10, list: []*tag{item}})
	return root
}

func TestSetTagEnchantsVersions(t *testing.T) {
	ench := map[string]int{"minecraft:smite": 4}
	numeric := map[string]int{"minecraft:smite": 17}
	display := func() *tag { c := comp(); c.set("Name", strTag(`{"text":"Excalibur"}`)); return c }
	cases := []struct {
		name  string
		dv    int
		item  func() *tag
		ench  map[string]int
		id    string
		num   map[string]int
		check func(t *testing.T, it map[string]any)
		// the same edit read back through the inventory reader
		wantKey string
	}{
		{
			name: "1.12 numeric ids", dv: 1343,
			item: func() *tag {
				it := comp()
				it.set("Slot", byteTag(0))
				it.set("id", strTag("minecraft:diamond_sword"))
				it.set("Count", byteTag(1))
				tg := comp()
				d := display()
				tg.set("display", d)
				tg.set("Unbreaking", intTag(7))
				old := comp()
				old.set("id", shortTag(16))
				old.set("lvl", shortTag(2))
				tg.set("ench", &tag{t: 9, elem: 10, list: []*tag{old}})
				it.set("tag", tg)
				return it
			},
			ench: ench, num: numeric, wantKey: "#17",
			check: func(t *testing.T, it map[string]any) {
				tg := it["tag"].(map[string]any)
				list := tg["ench"].([]any)
				if len(list) != 1 {
					t.Fatalf("ench: %#v", tg["ench"])
				}
				e := list[0].(map[string]any)
				if e["id"] != int64(17) || e["lvl"] != int64(4) {
					t.Fatalf("1.12 enchant: %#v", e)
				}
				if tg["display"].(map[string]any)["Name"] != `{"text":"Excalibur"}` || tg["Unbreaking"] != int64(7) {
					t.Fatalf("other tag data lost: %#v", tg)
				}
			},
		},
		{
			name: "1.12 enchanted book uses stored enchantments", dv: 1343, id: "minecraft:enchanted_book",
			item: func() *tag {
				it := comp()
				it.set("Slot", byteTag(0))
				it.set("id", strTag("minecraft:enchanted_book"))
				it.set("Count", byteTag(1))
				tg := comp()
				old := comp()
				old.set("id", shortTag(16))
				old.set("lvl", shortTag(2))
				tg.set("StoredEnchantments", &tag{t: 9, elem: 10, list: []*tag{old}})
				it.set("tag", tg)
				return it
			},
			ench: ench, num: numeric, wantKey: "#17",
			check: func(t *testing.T, it map[string]any) {
				tg := it["tag"].(map[string]any)
				list, _ := tg["StoredEnchantments"].([]any)
				if len(list) != 1 {
					t.Fatalf("StoredEnchantments: %#v", tg)
				}
				e := list[0].(map[string]any)
				if e["id"] != int64(17) || e["lvl"] != int64(4) {
					t.Fatalf("1.12 book enchant: %#v", e)
				}
				if _, wrong := tg["ench"]; wrong {
					t.Fatalf("1.12 book must not get an item ench tag: %#v", tg)
				}
			},
		},
		{
			name: "1.13 to 1.20.4 list", dv: 2586,
			item: func() *tag {
				it := comp()
				it.set("Slot", byteTag(0))
				it.set("id", strTag("minecraft:diamond_sword"))
				it.set("Count", byteTag(1))
				tg := comp()
				tg.set("display", display())
				tg.set("Unbreaking", intTag(7))
				old := comp()
				old.set("id", strTag("minecraft:unbreaking"))
				old.set("lvl", shortTag(2))
				tg.set("Enchantments", &tag{t: 9, elem: 10, list: []*tag{old}})
				it.set("tag", tg)
				return it
			},
			ench: ench, wantKey: "minecraft:smite",
			check: func(t *testing.T, it map[string]any) {
				tg := it["tag"].(map[string]any)
				list := tg["Enchantments"].([]any)
				if len(list) != 1 {
					t.Fatalf("Enchantments: %#v", tg["Enchantments"])
				}
				e := list[0].(map[string]any)
				if e["id"] != "minecraft:smite" || e["lvl"] != int64(4) {
					t.Fatalf("1.16 enchant: %#v", e)
				}
				if tg["display"].(map[string]any)["Name"] != `{"text":"Excalibur"}` || tg["Unbreaking"] != int64(7) {
					t.Fatalf("other tag data lost: %#v", tg)
				}
			},
		},
		{
			name: "1.20.5 to 1.21.4 component levels", dv: 3955,
			item: func() *tag {
				it := comp()
				it.set("Slot", byteTag(0))
				it.set("id", strTag("minecraft:diamond_sword"))
				it.set("count", intTag(1))
				comps := comp()
				comps.set("minecraft:custom_name", strTag(`{"text":"Excalibur"}`))
				old := comp()
				old.set("minecraft:unbreaking", intTag(2))
				enc := comp()
				enc.set("levels", old)
				comps.set("minecraft:enchantments", enc)
				it.set("components", comps)
				return it
			},
			ench: ench, wantKey: "minecraft:smite",
			check: func(t *testing.T, it map[string]any) {
				comps := it["components"].(map[string]any)
				enc := comps["minecraft:enchantments"].(map[string]any)
				levels := enc["levels"].(map[string]any)
				if len(levels) != 1 || levels["minecraft:smite"] != int64(4) {
					t.Fatalf("1.20.5 enchant component: %#v", enc)
				}
				if comps["minecraft:custom_name"] != `{"text":"Excalibur"}` || it["count"] != int64(1) {
					t.Fatalf("other components lost: %#v", it)
				}
			},
		},
		{
			name: "1.21.5 flat patch component", dv: 4325,
			item: func() *tag {
				it := comp()
				it.set("Slot", byteTag(0))
				it.set("id", strTag("minecraft:diamond_sword"))
				it.set("count", intTag(1))
				comps := comp()
				comps.set("minecraft:custom_name", strTag(`{"text":"Excalibur"}`))
				old := comp()
				old.set("minecraft:unbreaking", intTag(2))
				comps.set("minecraft:enchantments", old)
				it.set("components", comps)
				return it
			},
			ench: ench, wantKey: "minecraft:smite",
			check: func(t *testing.T, it map[string]any) {
				comps := it["components"].(map[string]any)
				enc := comps["minecraft:enchantments"].(map[string]any)
				if len(enc) != 1 || enc["minecraft:smite"] != int64(4) {
					t.Fatalf("1.21.5 enchant component must be a flat patch map: %#v", enc)
				}
				if comps["minecraft:custom_name"] != `{"text":"Excalibur"}` {
					t.Fatalf("other components lost: %#v", comps)
				}
			},
		},
		{
			name: "enchanted book uses stored enchantments", dv: 4325,
			item: func() *tag {
				it := comp()
				it.set("Slot", byteTag(0))
				it.set("id", strTag("minecraft:enchanted_book"))
				it.set("count", intTag(1))
				comps := comp()
				old := comp()
				old.set("minecraft:unbreaking", intTag(2))
				comps.set("minecraft:stored_enchantments", old)
				comps.set("minecraft:enchantments", old)
				it.set("components", comps)
				return it
			},
			id: "minecraft:enchanted_book", ench: ench, wantKey: "minecraft:smite",
			check: func(t *testing.T, it map[string]any) {
				comps := it["components"].(map[string]any)
				stored := comps["minecraft:stored_enchantments"].(map[string]any)
				if stored["minecraft:smite"] != int64(4) {
					t.Fatalf("book stored enchantments: %#v", stored)
				}
				// the book's normal enchantments component is left as it was
				if comps["minecraft:enchantments"].(map[string]any)["minecraft:unbreaking"] != int64(2) {
					t.Fatalf("book enchantments component changed: %#v", comps["minecraft:enchantments"])
				}
			},
		},
	}
	for _, tc := range cases {
		if tc.id == "" {
			tc.id = "minecraft:diamond_sword"
		}
		t.Run(tc.name, func(t *testing.T) {
			dir, backups := t.TempDir(), filepath.Join(t.TempDir(), "backups")
			root := playerRootWith(tc.dv, tc.item())
			writePlayerFile(t, dir, testPlayerID, root)
			before, _ := os.ReadFile(filepath.Join(dir, "world", "playerdata", testPlayerID+".dat"))
			if err := EnchantFile(dir, testPlayerID, Loc{Path: []int{0}}, tc.id, tc.ench, tc.num, backups); err != nil {
				t.Fatal(err)
			}
			after := readPlayerRoot(t, dir, testPlayerID)
			if after.get("DataVersion").num() != tc.dv {
				t.Fatalf("DataVersion changed")
			}
			if string(after.get("Health").raw) != string([]byte{0x41, 0x94, 0x00, 0x00}) {
				t.Fatal("unrelated player fields changed")
			}
			items := after.get("Inventory").list
			if len(items) != 1 {
				t.Fatalf("inventory items: %d", len(items))
			}
			tc.check(t, items[0].plain().(map[string]any))
			iv, err := ReadInventory(dir, testPlayerID)
			if err != nil {
				t.Fatal(err)
			}
			if len(iv.Items) != 1 || iv.Items[0].ID != tc.id || iv.Items[0].Enchants[tc.wantKey] != 4 {
				t.Fatalf("read back: %+v", iv.Items)
			}
			baks, err := os.ReadDir(backups)
			if err != nil || len(baks) != 1 {
				t.Fatalf("backups: %v %v", baks, err)
			}
			saved, _ := os.ReadFile(filepath.Join(backups, baks[0].Name()))
			if !bytes.Equal(saved, before) {
				t.Fatal("backup is not the original file")
			}
		})
	}
}

func TestEnchantFileRefusals(t *testing.T) {
	newDir := func(t *testing.T, dv int, id string) (string, string) {
		dir, backups := t.TempDir(), filepath.Join(t.TempDir(), "backups")
		it := comp()
		it.set("Slot", byteTag(0))
		it.set("id", strTag(id))
		it.set("Count", byteTag(1))
		writePlayerFile(t, dir, testPlayerID, playerRootWith(dv, it))
		return dir, backups
	}
	t.Run("slot holds another item", func(t *testing.T) {
		dir, backups := newDir(t, 2586, "minecraft:diamond_boots")
		before, _ := os.ReadFile(filepath.Join(dir, "world", "playerdata", testPlayerID+".dat"))
		err := EnchantFile(dir, testPlayerID, Loc{Path: []int{0}}, "minecraft:diamond_sword", map[string]int{"minecraft:sharpness": 5}, nil, backups)
		if err == nil || !strings.Contains(err.Error(), "slot changed") {
			t.Fatalf("got %v", err)
		}
		after, _ := os.ReadFile(filepath.Join(dir, "world", "playerdata", testPlayerID+".dat"))
		if !bytes.Equal(before, after) {
			t.Fatal("file changed after refusal")
		}
		if _, err := os.Stat(backups); err == nil {
			t.Fatal("backup made for a refused edit")
		}
	})
	t.Run("empty slot", func(t *testing.T) {
		dir, backups := t.TempDir(), filepath.Join(t.TempDir(), "backups")
		writePlayerFile(t, dir, testPlayerID, playerRootWith(2586, comp()))
		// the empty compound is not an item, so it is located as an item without an id
		if err := EnchantFile(dir, testPlayerID, Loc{Path: []int{4}}, "minecraft:diamond_sword", map[string]int{"minecraft:sharpness": 5}, nil, backups); err == nil {
			t.Fatal("empty slot enchanted")
		}
	})
	t.Run("no data version", func(t *testing.T) {
		dir, backups := t.TempDir(), filepath.Join(t.TempDir(), "backups")
		it := comp()
		it.set("Slot", byteTag(0))
		it.set("id", strTag("minecraft:diamond_sword"))
		it.set("Count", byteTag(1))
		root := comp()
		root.set("Inventory", &tag{t: 9, elem: 10, list: []*tag{it}})
		writePlayerFile(t, dir, testPlayerID, root)
		err := EnchantFile(dir, testPlayerID, Loc{Path: []int{0}}, "minecraft:diamond_sword", map[string]int{"minecraft:sharpness": 5}, nil, backups)
		if err == nil || !strings.Contains(err.Error(), "does not say which Minecraft version") {
			t.Fatalf("got %v", err)
		}
	})
	t.Run("1.12 without number", func(t *testing.T) {
		dir, backups := newDir(t, 1343, "minecraft:diamond_sword")
		err := EnchantFile(dir, testPlayerID, Loc{Path: []int{0}}, "minecraft:diamond_sword", map[string]int{"minecraft:sharpness": 5}, nil, backups)
		if err == nil || !strings.Contains(err.Error(), "no 1.12 number") {
			t.Fatalf("got %v", err)
		}
	})
	t.Run("bad slot", func(t *testing.T) {
		dir, backups := newDir(t, 2586, "minecraft:diamond_sword")
		if err := EnchantFile(dir, testPlayerID, Loc{Path: []int{999}}, "minecraft:diamond_sword", map[string]int{"minecraft:sharpness": 5}, nil, backups); err == nil {
			t.Fatal("invalid slot accepted")
		}
	})
	t.Run("online on 1.12 refuses before touching anything", func(t *testing.T) {
		err := EnchantOnline(t.TempDir(), testPlayerID, "1.12.2", Loc{Path: []int{0}}, "minecraft:diamond_sword", map[string]int{"minecraft:sharpness": 5}, nil)
		if err == nil || !strings.Contains(err.Error(), "log out") {
			t.Fatalf("got %v", err)
		}
	})
}

// ---- live SNBT items ----

func TestTypedSNBTRoundTrip(t *testing.T) {
	src := `{Slot:0b,id:"minecraft:diamond_sword",Count:1b,tag:{display:{Name:"{\"text\":\"Excalibur\"}"},Unbreakable:1b,AttributeModifiers:[{AttributeName:"minecraft:generic.attack_damage",Amount:2.5d,Operation:0,UUID:[I;1,2,3,4]}],Colors:[B;1b,2b]}}`
	n, err := parseTypedSNBT(src)
	if err != nil {
		t.Fatal(err)
	}
	if n.String() != src {
		t.Fatalf("round trip changed the item:\n got %s\nwant %s", n.String(), src)
	}
	for _, bad := range []string{``, `{`, `{id:"x"`, `{id:"x"} trailing`, `{id:"unterminated}`, `{a:[1,2}`} {
		if _, err := parseTypedSNBT(bad); err == nil {
			t.Fatalf("accepted broken SNBT %q", bad)
		}
	}
	// escaped quotes and single-quoted strings read to the same value
	a, err := parseTypedSNBT(`{a:"say \"hi\" \\ ok"}`)
	if err != nil || a.get("a").str() != `say "hi" \ ok` {
		t.Fatalf("escapes: %v %v", a, err)
	}
	b, err := parseTypedSNBT(`{a:'{"text":"Ex"}'}`)
	if err != nil || b.get("a").str() != `{"text":"Ex"}` {
		t.Fatalf("single quotes: %v %v", b, err)
	}
}

func TestLiveEnchantCommand(t *testing.T) {
	ench := map[string]int{"minecraft:sharpness": 5}
	cases := []struct {
		name, version, raw, expectID string
		ench                         map[string]int
		want                         string
	}{
		{
			name: "1.21.1 keeps other components in order", version: "1.21.1",
			raw:      `{Slot:0b,id:"minecraft:diamond_sword",Count:1b,components:{"minecraft:custom_name":"{\"text\":\"Excalibur\"}","minecraft:damage":10}}`,
			expectID: "minecraft:diamond_sword", ench: ench,
			want: `item replace entity Alex hotbar.0 with minecraft:diamond_sword[minecraft:custom_name="{\"text\":\"Excalibur\"}",minecraft:damage=10,minecraft:enchantments={levels:{"minecraft:sharpness":5}}] 1`,
		},
		{
			name: "1.20.5 component uses levels", version: "1.20.5",
			raw:      `{id:"minecraft:diamond_sword",count:2,components:{"minecraft:enchantments":{levels:{"minecraft:unbreaking":3}}}}`,
			expectID: "minecraft:diamond_sword", ench: ench,
			want: `item replace entity Alex hotbar.0 with minecraft:diamond_sword[minecraft:enchantments={levels:{"minecraft:sharpness":5}}] 2`,
		},
		{
			name: "1.21.5 flat patch replaces the component", version: "1.21.5",
			raw:      `{id:"minecraft:diamond_sword",count:1,components:{"minecraft:enchantments":{"minecraft:unbreaking":2},"minecraft:custom_name":"Sword"}}`,
			expectID: "minecraft:diamond_sword", ench: ench,
			want: `item replace entity Alex hotbar.0 with minecraft:diamond_sword[minecraft:enchantments={"minecraft:sharpness":5},minecraft:custom_name="Sword"] 1`,
		},
		{
			name: "26.1 future version uses flat patch", version: "26.1",
			raw:      `{id:"minecraft:diamond_sword",count:1}`,
			expectID: "minecraft:diamond_sword", ench: ench,
			want: `item replace entity Alex hotbar.0 with minecraft:diamond_sword[minecraft:enchantments={"minecraft:sharpness":5}] 1`,
		},
		{
			name: "1.20.1 keeps tag data and short numbers", version: "1.20.1",
			raw:      `{Slot:0b,id:"minecraft:diamond_sword",Count:1b,tag:{display:{Name:"{\"text\":\"Ex\"}"},Damage:10,Enchantments:[{id:"minecraft:unbreaking",lvl:2s}]}}`,
			expectID: "minecraft:diamond_sword", ench: ench,
			want: `item replace entity Alex hotbar.0 with minecraft:diamond_sword{display:{Name:"{\"text\":\"Ex\"}"},Damage:10,Enchantments:[{id:"minecraft:sharpness",lvl:5s}]} 1`,
		},
		{
			name: "1.16.5 uses replaceitem", version: "1.16.5",
			raw:      `{Slot:0b,id:"minecraft:diamond_sword",Count:1b,tag:{Damage:3}}`,
			expectID: "minecraft:diamond_sword", ench: ench,
			want: `replaceitem entity Alex hotbar.0 minecraft:diamond_sword{Damage:3,Enchantments:[{id:"minecraft:sharpness",lvl:5s}]} 1`,
		},
		{
			name: "1.13 without tag creates it", version: "1.13.2",
			raw:      `{id:"minecraft:diamond_sword",Count:1b}`,
			expectID: "minecraft:diamond_sword", ench: ench,
			want: `replaceitem entity Alex hotbar.0 minecraft:diamond_sword{Enchantments:[{id:"minecraft:sharpness",lvl:5s}]} 1`,
		},
		{
			name: "enchanted book uses stored_enchantments", version: "1.21.1",
			raw:      `{id:"minecraft:enchanted_book",count:1,components:{}}`,
			expectID: "minecraft:enchanted_book", ench: ench,
			want: `item replace entity Alex hotbar.0 with minecraft:enchanted_book[minecraft:stored_enchantments={levels:{"minecraft:sharpness":5}}] 1`,
		},
		{
			name: "modded enchantment keeps its namespace", version: "1.21.1",
			raw:      `{id:"mymod:rune_sword",count:1}`,
			expectID: "mymod:rune_sword", ench: map[string]int{"mymod:frost": 3},
			want: `item replace entity Alex hotbar.0 with mymod:rune_sword[minecraft:enchantments={levels:{"mymod:frost":3}}] 1`,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := liveEnchantCommand(tc.version, "Alex", "hotbar.0", tc.raw, tc.expectID, tc.ench, nil)
			if err != nil {
				t.Fatal(err)
			}
			if got != tc.want {
				t.Fatalf("command\n got: %s\nwant: %s", got, tc.want)
			}
		})
	}
	good := `{id:"minecraft:diamond_sword",count:1}`
	if _, err := liveEnchantCommand("1.21.1", "Alex", "hotbar.0", good, "minecraft:diamond_boots", ench, nil); err == nil || !strings.Contains(err.Error(), "slot changed") {
		t.Fatalf("other item accepted: %v", err)
	}
	if _, err := liveEnchantCommand("1.12.2", "Alex", "hotbar.0", good, "minecraft:diamond_sword", ench, nil); err == nil || !strings.Contains(err.Error(), "log out") {
		t.Fatalf("1.12 live enchant accepted: %v", err)
	}
	if _, err := liveEnchantCommand("1.21.1", "Alex", "hotbar.0", `{id:"minecraft:diamond_sword",count:1`, "minecraft:diamond_sword", ench, nil); err == nil {
		t.Fatal("broken item data accepted")
	}
	if _, err := liveEnchantCommand("1.21.1", "Alex", "hotbar.0", `{id:"not an id",count:1}`, "not an id", ench, nil); err == nil {
		t.Fatal("invalid item id accepted")
	}
	if _, err := liveEnchantCommand("1.21.1", "Alex", "hotbar.0", `{id:"minecraft:diamond_sword",count:1,components:"oops"}`, "minecraft:diamond_sword", ench, nil); err == nil {
		t.Fatal("unexpected components shape accepted")
	}
}

func TestReadInventoryEnchantsAllLayouts(t *testing.T) {
	item := func(dv int) *tag {
		it := comp()
		it.set("Slot", byteTag(0))
		it.set("id", strTag("minecraft:diamond_sword"))
		switch {
		case dv >= 3837:
			it.set("count", intTag(1))
			comps := comp()
			if dv >= 4325 {
				c := comp()
				c.set("minecraft:sharpness", intTag(5))
				comps.set("minecraft:enchantments", c)
			} else {
				c := comp()
				l := comp()
				l.set("minecraft:sharpness", intTag(5))
				c.set("levels", l)
				comps.set("minecraft:enchantments", c)
			}
			it.set("components", comps)
		case dv >= 1510:
			it.set("Count", byteTag(1))
			e := comp()
			e.set("id", strTag("minecraft:sharpness"))
			e.set("lvl", shortTag(5))
			tg := comp()
			tg.set("Enchantments", &tag{t: 9, elem: 10, list: []*tag{e}})
			it.set("tag", tg)
		default:
			it.set("Count", byteTag(1))
			e := comp()
			e.set("id", shortTag(16))
			e.set("lvl", shortTag(5))
			tg := comp()
			tg.set("ench", &tag{t: 9, elem: 10, list: []*tag{e}})
			it.set("tag", tg)
		}
		return it
	}
	for _, tc := range []struct {
		dv  int
		key string
	}{
		{1343, "#16"}, {1510, "minecraft:sharpness"}, {2586, "minecraft:sharpness"}, {3955, "minecraft:sharpness"}, {4325, "minecraft:sharpness"},
	} {
		dir := t.TempDir()
		writePlayerFile(t, dir, testPlayerID, playerRootWith(tc.dv, item(tc.dv)))
		iv, err := ReadInventory(dir, testPlayerID)
		if err != nil {
			t.Fatal(err)
		}
		if len(iv.Items) != 1 || iv.Items[0].Enchants[tc.key] != 5 || len(iv.Items[0].Enchants) != 1 {
			t.Fatalf("DataVersion %d: %+v", tc.dv, iv.Items)
		}
	}
}
