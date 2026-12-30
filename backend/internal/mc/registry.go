package mc

// Item, creative tab, enchantment, effect and potion data for one server.
// The data comes from the export zip made by the client export mod, or (items
// and 1.21+ enchantments only) from the game's own jar and mod files. Nothing
// here is a list of vanilla names: if a version does not provide the data, the
// section stays empty and Notes says why.

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"unicode/utf8"
)

const (
	ExportFormat    = 1
	ExportKind      = "mcpanel-item-export"
	MaxExportZip    = 48 << 20
	maxRegistryJSON = 12 << 20
	maxExportFile   = 64 << 10
	maxExportIcons  = 20000
	maxExportTotal  = 128 << 20
	maxRegItems     = 30000
	maxRegTabs      = 500
	maxRegEnchants  = 5000
	maxRegEffects   = 2000
	maxRegPotions   = 5000
	maxPotionFX     = 16
	maxTabItems     = 100000
)

var (
	regIDRe     = regexp.MustCompile(`^[a-z0-9_.-]{1,64}:[a-z0-9_./-]{1,96}$`)
	regIconRe   = regexp.MustCompile(`^[a-z0-9_.-]{1,64}\.[a-z0-9_.-]{1,96}$`)
	regKeyRe    = regexp.MustCompile(`^[a-z0-9_.-]{1,64}$`)
	assetItemRe = regexp.MustCompile(`^assets/([a-z0-9_.-]{1,64})/(models/item|textures/item)/([a-z0-9_.-]{1,96})\.json$`)
	texItemRe   = regexp.MustCompile(`^assets/([a-z0-9_.-]{1,64})/textures/item/([a-z0-9_.-]{1,96})\.png$`)
	langRe      = regexp.MustCompile(`^assets/([a-z0-9_.-]{1,64})/lang/en_us\.json$`)
	itemDefRe   = regexp.MustCompile(`^assets/([a-z0-9_.-]{1,64})/items/([a-z0-9_.-]{1,96})\.json$`)
	enchRe      = regexp.MustCompile(`^data/([a-z0-9_.-]{1,64})/enchantment/([a-z0-9_./-]{1,96})\.json$`)
	tagRe       = regexp.MustCompile(`^data/([a-z0-9_.-]{1,64})/tags/item/([a-z0-9_./-]{1,96})\.json$`)
)

type Registry struct {
	Format       int          `json:"format,omitempty"`
	Source       string       `json:"source,omitempty"` // "export" or "gamefiles"
	Print        string       `json:"print,omitempty"`
	MCVersion    string       `json:"mcVersion,omitempty"`
	Loader       string       `json:"loader,omitempty"`
	DataVersion  int          `json:"dataVersion,omitempty"`
	ExportedAt   string       `json:"exportedAt,omitempty"`
	Mods         []string     `json:"mods,omitempty"`
	Items        []RegItem    `json:"items"`
	Tabs         []RegTab     `json:"tabs"`
	Enchantments []RegEnchant `json:"enchantments"`
	Effects      []RegEffect  `json:"effects"`
	Potions      []RegPotion  `json:"potions"`
	Notes        []string     `json:"notes,omitempty"`
	MissingIcons []string     `json:"missingIcons,omitempty"`
}

type RegItem struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Icon  string `json:"icon,omitempty"` // icon file key; empty when the export had no picture
	Stack int    `json:"stack,omitempty"`
}

type RegTab struct {
	ID    string   `json:"id"`
	Name  string   `json:"name"`
	Icon  string   `json:"icon,omitempty"` // an item id shown as the tab picture
	Items []string `json:"items"`
}

type RegEnchant struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Description string   `json:"description,omitempty"`
	MaxLevel    int      `json:"maxLevel"`
	Supported   []string `json:"supported"`
	Primary     []string `json:"primary,omitempty"`
	Exclusive   []string `json:"exclusive,omitempty"`
	Curse       bool     `json:"curse,omitempty"`
	Treasure    bool     `json:"treasure,omitempty"`
	Weight      int      `json:"weight,omitempty"`
	NumericID   *int     `json:"numericId,omitempty"` // 1.12 and older only
}

type RegEffect struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Category string `json:"category,omitempty"` // beneficial, harmful, neutral
	Instant  bool   `json:"instant,omitempty"`
	MaxLevel int    `json:"maxLevel,omitempty"` // vanilla effects only
}

type RegPotion struct {
	ID      string         `json:"id"`
	Name    string         `json:"name"`
	Icon    string         `json:"icon,omitempty"` // an item id shown as the potion picture
	Effects []PotionEffect `json:"effects"`
}

type PotionEffect struct {
	Effect  string `json:"effect"`
	Seconds int    `json:"seconds"`
	Level   int    `json:"level"`
}

// ExportManifest is manifest.json inside an export zip.
type ExportManifest struct {
	Format      int      `json:"format"`
	Kind        string   `json:"kind"`
	MCVersion   string   `json:"mcVersion"`
	Loader      string   `json:"loader"`
	DataVersion int      `json:"dataVersion"`
	ExportedAt  string   `json:"exportedAt"`
	Mods        []string `json:"mods,omitempty"`
	Exporter    string   `json:"exporter,omitempty"`
}

// NormalizeID adds the default namespace to an item or magic name.
func NormalizeID(id string) string {
	id = strings.ToLower(strings.TrimSpace(id))
	if id == "" || strings.Contains(id, ":") {
		return id
	}
	return "minecraft:" + id
}

// IconKey is the file name (without .png) an item's icon uses.
func IconKey(id string) string { return strings.Replace(id, ":", ".", 1) }

// ValidIconKey reports whether key is a plain icon file name (no folders).
func ValidIconKey(key string) bool { return regIconRe.MatchString(key) }

func (r *Registry) Item(id string) *RegItem {
	if r == nil {
		return nil
	}
	id = NormalizeID(id)
	for i := range r.Items {
		if r.Items[i].ID == id {
			return &r.Items[i]
		}
	}
	return nil
}

func (r *Registry) Enchant(id string) *RegEnchant {
	if r == nil {
		return nil
	}
	id = NormalizeID(id)
	for i := range r.Enchantments {
		if r.Enchantments[i].ID == id {
			return &r.Enchantments[i]
		}
	}
	return nil
}

func (r *Registry) Effect(id string) *RegEffect {
	if r == nil {
		return nil
	}
	id = NormalizeID(id)
	for i := range r.Effects {
		if r.Effects[i].ID == id {
			return &r.Effects[i]
		}
	}
	return nil
}

func (r *Registry) Potion(id string) *RegPotion {
	if r == nil {
		return nil
	}
	id = NormalizeID(id)
	for i := range r.Potions {
		if r.Potions[i].ID == id {
			return &r.Potions[i]
		}
	}
	return nil
}

func cleanText(s string, max int) bool {
	if len(s) > max || !utf8.ValidString(s) {
		return false
	}
	for _, c := range s {
		if c < 0x20 && c != '\n' && c != '\t' {
			return false
		}
	}
	return true
}

func hasControl(s string) bool { return strings.ContainsAny(s, "\x00\n\r\t") }

func decodeStrict(b []byte, v any) error {
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	if err := d.Decode(v); err != nil {
		return err
	}
	var extra any
	if d.Decode(&extra) != io.EOF {
		return errors.New("extra data after JSON")
	}
	return nil
}

// ValidateRegistry checks an export's registry.json before anything is saved.
func ValidateRegistry(r *Registry) error {
	if len(r.Items) > maxRegItems || len(r.Tabs) > maxRegTabs || len(r.Enchantments) > maxRegEnchants || len(r.Effects) > maxRegEffects || len(r.Potions) > maxRegPotions {
		return errors.New("the export has more entries than the panel allows")
	}
	items := map[string]bool{}
	for i, it := range r.Items {
		if !regIDRe.MatchString(it.ID) || hasControl(it.ID) || items[it.ID] {
			return fmt.Errorf("item %d has an invalid or repeated id", i+1)
		}
		if !cleanText(it.Name, 200) || hasControl(it.Name) || strings.TrimSpace(it.Name) == "" {
			return fmt.Errorf("item %s has an invalid name", it.ID)
		}
		if it.Stack < 0 || it.Stack > 999 {
			return fmt.Errorf("item %s has an invalid stack size", it.ID)
		}
		items[it.ID] = true
	}
	tabs, tabItems := map[string]bool{}, 0
	for _, t := range r.Tabs {
		if !regIDRe.MatchString(t.ID) || hasControl(t.ID) || tabs[t.ID] || !cleanText(t.Name, 200) || hasControl(t.Name) || strings.TrimSpace(t.Name) == "" {
			return fmt.Errorf("creative tab %q is invalid", t.ID)
		}
		tabs[t.ID] = true
		if t.Icon != "" && !items[t.Icon] {
			return fmt.Errorf("creative tab %s has a picture that is not in the item list", t.ID)
		}
		if len(t.Items) == 0 {
			return fmt.Errorf("creative tab %s has no items", t.ID)
		}
		tabItems += len(t.Items)
		if tabItems > maxTabItems {
			return errors.New("the creative tabs list too many items")
		}
		for _, id := range t.Items {
			if !items[id] {
				return fmt.Errorf("creative tab %s lists %q, which is not in the item list", t.ID, id)
			}
		}
	}
	ench := map[string]bool{}
	for _, e := range r.Enchantments {
		if !regIDRe.MatchString(e.ID) || hasControl(e.ID) || ench[e.ID] || !cleanText(e.Name, 200) || hasControl(e.Name) || strings.TrimSpace(e.Name) == "" || !cleanText(e.Description, 2000) {
			return fmt.Errorf("enchantment %q is invalid", e.ID)
		}
		if e.MaxLevel < 1 || e.MaxLevel > 255 {
			return fmt.Errorf("enchantment %s has an invalid highest level", e.ID)
		}
		ench[e.ID] = true
	}
	for _, e := range r.Enchantments {
		if len(e.Supported) > maxRegItems || len(e.Primary) > maxRegItems || len(e.Exclusive) > maxRegEnchants {
			return fmt.Errorf("enchantment %s lists too many items", e.ID)
		}
		for _, id := range e.Supported {
			if !items[id] {
				return fmt.Errorf("enchantment %s fits %q, which is not in the item list", e.ID, id)
			}
		}
		for _, id := range e.Primary {
			if !items[id] {
				return fmt.Errorf("enchantment %s lists %q, which is not in the item list", e.ID, id)
			}
		}
		for _, id := range e.Exclusive {
			if !ench[id] {
				return fmt.Errorf("enchantment %s names %q as incompatible, which is not in the enchantment list", e.ID, id)
			}
			if id == e.ID {
				return fmt.Errorf("enchantment %s is incompatible with itself", e.ID)
			}
		}
	}
	effects := map[string]bool{}
	for _, e := range r.Effects {
		if !regIDRe.MatchString(e.ID) || hasControl(e.ID) || effects[e.ID] || !cleanText(e.Name, 200) || hasControl(e.Name) || strings.TrimSpace(e.Name) == "" {
			return fmt.Errorf("effect %q is invalid", e.ID)
		}
		if e.Category != "" && e.Category != "beneficial" && e.Category != "harmful" && e.Category != "neutral" {
			return fmt.Errorf("effect %s has an unknown category", e.ID)
		}
		effects[e.ID] = true
	}
	potions := map[string]bool{}
	for _, p := range r.Potions {
		if !regIDRe.MatchString(p.ID) || hasControl(p.ID) || potions[p.ID] || !cleanText(p.Name, 200) || hasControl(p.Name) || strings.TrimSpace(p.Name) == "" {
			return fmt.Errorf("potion %q is invalid", p.ID)
		}
		if p.Icon != "" && !items[p.Icon] {
			return fmt.Errorf("potion %s has a picture that is not in the item list", p.ID)
		}
		if len(p.Effects) == 0 || len(p.Effects) > maxPotionFX {
			return fmt.Errorf("potion %s must have 1 to %d effects", p.ID, maxPotionFX)
		}
		for _, fx := range p.Effects {
			if !effects[fx.Effect] {
				return fmt.Errorf("potion %s uses %q, which is not in the effect list", p.ID, fx.Effect)
			}
			if fx.Seconds < 1 || fx.Seconds > 1_000_000 || fx.Level < 1 || fx.Level > 256 {
				return fmt.Errorf("potion %s has an invalid effect time or level", p.ID)
			}
		}
		potions[p.ID] = true
	}
	for _, n := range r.Notes {
		if !cleanText(n, 500) {
			return errors.New("the export has an invalid note")
		}
	}
	return nil
}

func validIconPNG(b []byte) bool {
	if len(b) < 8 || len(b) > maxExportFile || !bytes.Equal(b[:8], []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}) {
		return false
	}
	img, err := png.Decode(bytes.NewReader(b))
	if err != nil {
		return false
	}
	w, h := img.Bounds().Dx(), img.Bounds().Dy()
	return w >= 1 && w <= 128 && h >= 1 && h <= 128 && w == h
}

// ExtractExportZip validates an export zip completely and writes the registry
// and its icons into dir (which should be a fresh temporary folder). It never
// extracts paths from the zip: icons are written under names built here.
func ExtractExportZip(zipPath, dir, wantVersion, wantLoader string) (*Registry, error) {
	z, err := zip.OpenReader(zipPath)
	if err != nil {
		return nil, errors.New("this is not a zip file")
	}
	defer z.Close()
	if len(z.File) == 0 || len(z.File) > maxExportIcons+2 {
		return nil, errors.New("the zip has an unsupported number of files")
	}
	byName := map[string]*zip.File{}
	var total uint64
	for _, f := range z.File {
		n := f.Name
		if f.FileInfo().IsDir() || strings.Contains(n, "\\") || strings.HasPrefix(n, "/") || strings.Contains(n, "..") || f.UncompressedSize64 > maxExportTotal {
			return nil, fmt.Errorf("the zip contains an unsafe file name: %q", n)
		}
		limit := uint64(maxExportFile)
		switch {
		case n == "manifest.json":
			limit = 1 << 20
		case n == "registry.json":
			limit = maxRegistryJSON
		case strings.HasPrefix(n, "icons/") && strings.HasSuffix(n, ".png") && regIconRe.MatchString(strings.TrimSuffix(strings.TrimPrefix(n, "icons/"), ".png")):
		default:
			return nil, fmt.Errorf("the zip contains an unexpected file: %q", n)
		}
		if f.UncompressedSize64 > limit {
			return nil, fmt.Errorf("file %s is too large", n)
		}
		if byName[n] != nil {
			return nil, fmt.Errorf("the zip contains %s twice", n)
		}
		total += f.UncompressedSize64
		if total > maxExportTotal {
			return nil, errors.New("the zip unpacks to more than the panel allows")
		}
		byName[n] = f
	}
	read := func(n string, limit int) ([]byte, error) {
		f := byName[n]
		if f == nil {
			return nil, fmt.Errorf("the zip has no %s", n)
		}
		r, err := f.Open()
		if err != nil {
			return nil, fmt.Errorf("could not read %s", n)
		}
		defer r.Close()
		b, err := io.ReadAll(io.LimitReader(r, int64(limit)+1))
		if err != nil || len(b) > limit {
			return nil, fmt.Errorf("%s is too large", n)
		}
		return b, nil
	}
	mb, err := read("manifest.json", 1<<20)
	if err != nil {
		return nil, err
	}
	var m ExportManifest
	if err := decodeStrict(mb, &m); err != nil {
		return nil, errors.New("manifest.json is not valid: " + err.Error())
	}
	if m.Format != ExportFormat || m.Kind != ExportKind {
		return nil, errors.New("this zip was not made by the mcpanel export mod (or uses a newer format)")
	}
	if !regKeyRe.MatchString(strings.ToLower(m.Loader)) || strings.TrimSpace(m.MCVersion) == "" || len(m.MCVersion) > 40 {
		return nil, errors.New("manifest.json is missing the Minecraft version or loader")
	}
	if wantVersion != "" && strings.TrimSpace(m.MCVersion) != strings.TrimSpace(wantVersion) {
		return nil, fmt.Errorf("this export was made for Minecraft %s, but this server runs %s; make the export while connected to this server", m.MCVersion, wantVersion)
	}
	if wantLoader != "" && !strings.EqualFold(m.Loader, wantLoader) {
		return nil, fmt.Errorf("this export was made on %s, but this server runs %s; use the export that matches this server", m.Loader, wantLoader)
	}
	rb, err := read("registry.json", maxRegistryJSON)
	if err != nil {
		return nil, err
	}
	var reg Registry
	if err := decodeStrict(rb, &reg); err != nil {
		return nil, errors.New("registry.json is not valid: " + err.Error())
	}
	reg.Format, reg.Source, reg.MCVersion, reg.Loader, reg.DataVersion, reg.ExportedAt, reg.Mods = ExportFormat, "export", strings.TrimSpace(m.MCVersion), strings.ToLower(m.Loader), m.DataVersion, m.ExportedAt, m.Mods
	// Icons first (in memory), so nothing is written for an export that fails validation.
	icons := map[string][]byte{}
	for n := range byName {
		if strings.HasPrefix(n, "icons/") {
			b, err := read(n, maxExportFile)
			if err != nil {
				return nil, err
			}
			if !validIconPNG(b) {
				return nil, fmt.Errorf("%s is not a square PNG picture of at most 128 by 128 pixels", n)
			}
			icons[strings.TrimSuffix(strings.TrimPrefix(n, "icons/"), ".png")] = b
		}
	}
	used := map[string]bool{}
	reg.MissingIcons = []string{}
	for i := range reg.Items {
		key := IconKey(reg.Items[i].ID)
		if _, ok := icons[key]; ok && regIconRe.MatchString(key) {
			reg.Items[i].Icon = key
			used[key] = true
		} else {
			reg.Items[i].Icon = ""
			reg.MissingIcons = append(reg.MissingIcons, reg.Items[i].ID)
		}
	}
	for key := range icons {
		if !used[key] {
			return nil, fmt.Errorf("the zip has an icon for %s that is not an item in the export", key)
		}
	}
	if err := ValidateRegistry(&reg); err != nil {
		return nil, err
	}
	// Write validated data. Names came only from our own icon keys, never from zip paths.
	if err := os.MkdirAll(filepath.Join(dir, "icons"), 0o755); err != nil {
		return nil, err
	}
	for key, b := range icons {
		if !regIconRe.MatchString(key) {
			return nil, errors.New("invalid icon name")
		}
		if err := os.WriteFile(filepath.Join(dir, "icons", key+".png"), b, 0o644); err != nil {
			return nil, err
		}
	}
	out, err := json.Marshal(&reg)
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(out)
	reg.Print = hex.EncodeToString(sum[:])[:12]
	if out, err = json.Marshal(&reg); err != nil {
		return nil, err
	}
	if err := os.WriteFile(filepath.Join(dir, "registry.json"), out, 0o644); err != nil {
		return nil, err
	}
	return &reg, nil
}

// ---- reading the game's own files (no export zip) ----

// jarEnchant is the part of a 1.21+ enchantment data file the panel reads.
type jarEnchant struct {
	Description    any             `json:"description"`
	SupportedItems any             `json:"supported_items"`
	PrimaryItems   any             `json:"primary_items"`
	ExclusiveSet   any             `json:"exclusive_set"`
	MaxLevel       int             `json:"max_level"`
	Weight         int             `json:"weight"`
	AnvilCost      int             `json:"anvil_cost"`
	Slots          []string        `json:"slots"`
	Effects        json.RawMessage `json:"effects"`
}

// ScanGameData lists items and 1.21+ enchantments from the game jar, mod jars
// and resource packs. Creative tabs, effects and potions are code, not data, so
// they are left empty with a note instead of guessing a vanilla list.
func ScanGameData(archives []string) *Registry {
	reg := &Registry{Source: "gamefiles", Items: []RegItem{}, Tabs: []RegTab{}, Enchantments: []RegEnchant{}, Effects: []RegEffect{}, Potions: []RegPotion{}}
	models := map[string]bool{}
	defs := map[string]bool{} // 1.21.4+ item definitions: the exact item list
	defNS := map[string]bool{}
	lang := map[string]string{}
	var enchFiles []struct {
		ns, name string
		body     []byte
	}
	tags := map[string][]string{} // "ns:path" to entry values
	seenEnch := map[string]bool{}
	for _, p := range archives {
		z, err := zip.OpenReader(p)
		if err != nil {
			continue
		}
		for _, f := range z.File {
			n := f.Name
			if m := itemDefRe.FindStringSubmatch(n); m != nil {
				defs[m[1]+":"+m[2]], defNS[m[1]] = true, true
				continue
			}
			if m := assetItemRe.FindStringSubmatch(n); m != nil && f.UncompressedSize64 <= 1<<20 {
				models[m[1]+":"+m[3]] = true
				continue
			}
			if m := texItemRe.FindStringSubmatch(n); m != nil && f.UncompressedSize64 <= maxTexture {
				models[m[1]+":"+m[2]] = true
				continue
			}
			if m := langRe.FindStringSubmatch(n); m != nil && f.UncompressedSize64 <= 4<<20 {
				if b := readZipFile(f, 4<<20); b != nil {
					var one map[string]string
					if json.Unmarshal(b, &one) == nil {
						for k, v := range one {
							lang[k] = v
						}
					}
				}
				continue
			}
			if m := tagRe.FindStringSubmatch(n); m != nil && f.UncompressedSize64 <= 2<<20 {
				if b := readZipFile(f, 2<<20); b != nil {
					var t struct {
						Values []any `json:"values"`
					}
					if json.Unmarshal(b, &t) == nil {
						if j, err := json.Marshal(t.Values); err == nil {
							_ = j
						}
						vals := tagValues(b)
						tags[m[1]+":"+m[2]] = vals
					}
				}
				continue
			}
			if m := enchRe.FindStringSubmatch(n); m != nil && f.UncompressedSize64 <= 256<<10 {
				// a later archive (resource pack, mod) replaces the same file
				id := m[1] + ":" + m[2]
				if !seenEnch[id] {
					seenEnch[id] = true
					enchFiles = append(enchFiles, struct {
						ns, name string
						body     []byte
					}{m[1], m[2], nil})
				}
				if b := readZipFile(f, 256<<10); b != nil {
					// replace the last entry for this id
					for i := range enchFiles {
						if enchFiles[i].ns == m[1] && enchFiles[i].name == m[2] {
							enchFiles[i].body = b
						}
					}
				}
			}
		}
		z.Close()
	}
	// 1.21 data files might live in a nested server jar (bundler). Nothing else reads them here.
	// Older versions also ship helper models (bow_pulling_0); real items have a name.
	for id := range models {
		ns, name, _ := strings.Cut(id, ":")
		if defNS[ns] || ns == "minecraft" && len(lang) > 1000 && lang["item.minecraft."+name] == "" && lang["block.minecraft."+name] == "" {
			delete(models, id)
		}
	}
	for id := range defs {
		models[id] = true
	}
	delete(models, "minecraft:air")
	itemIDs := make([]string, 0, len(models))
	for id := range models {
		if regIDRe.MatchString(id) {
			itemIDs = append(itemIDs, id)
		}
	}
	sort.Strings(itemIDs)
	var expandTag func(ref string, depth int) []string
	expandTag = func(ref string, depth int) []string {
		if depth > 8 {
			return nil
		}
		var out []string
		seen := map[string]bool{}
		add := func(s string) {
			if !seen[s] {
				seen[s] = true
				out = append(out, s)
			}
		}
		if strings.HasPrefix(ref, "#") {
			vals := tags[strings.TrimPrefix(ref, "#")]
			for _, v := range vals {
				if strings.HasPrefix(v, "#") {
					for _, x := range expandTag(v, depth+1) {
						add(x)
					}
				} else {
					add(v)
				}
			}
			return out
		}
		add(ref)
		return out
	}
	known := func(id string) bool { return models[id] }
	filterItems := func(ref any) []string {
		out := []string{}
		seen := map[string]bool{}
		var one func(v any)
		one = func(v any) {
			switch x := v.(type) {
			case string:
				for _, id := range expandTag(x, 0) {
					id = NormalizeID(id)
					if !known(id) || seen[id] {
						continue
					}
					seen[id] = true
					out = append(out, id)
				}
			case []any:
				for _, y := range x {
					one(y)
				}
			}
		}
		one(ref)
		sort.Strings(out)
		return out
	}
	// Item names from the language files; fall back to a readable form of the id.
	for _, id := range itemIDs {
		ns, name, _ := strings.Cut(id, ":")
		nm := lang["item."+ns+"."+name]
		if nm == "" {
			nm = lang["block."+ns+"."+name]
		}
		if nm == "" {
			nm = strings.ReplaceAll(strings.ReplaceAll(name, "_", " "), "/", " ")
			if ns != "minecraft" {
				nm = ns + " " + nm
			}
			words := strings.Fields(nm)
			for i, w := range words {
				if w != "" {
					words[i] = strings.ToUpper(w[:1]) + w[1:]
				}
			}
			nm = strings.Join(words, " ")
		}
		if len(nm) > 200 {
			nm = nm[:200]
		}
		// Game-file items use the panel's existing picture route, not registry icons.
		reg.Items = append(reg.Items, RegItem{ID: id, Name: nm})
	}
	slices.SortFunc(reg.Enchantments, func(a, b RegEnchant) int { return strings.Compare(a.ID, b.ID) })
	names := map[string]bool{}
	for _, ef := range enchFiles {
		id := ef.ns + ":" + ef.name
		if len(ef.body) == 0 {
			continue
		}
		var je jarEnchant
		if json.Unmarshal(ef.body, &je) != nil || je.MaxLevel < 1 || je.MaxLevel > 255 {
			continue
		}
		nm := textOf(je.Description, lang)
		if nm == "" {
			nm = lang["enchantment."+ef.ns+"."+strings.ReplaceAll(ef.name, "/", ".")]
		}
		if nm == "" || len(nm) > 200 {
			nm = strings.ReplaceAll(ef.name, "_", " ")
		}
		names[id] = true
		reg.Enchantments = append(reg.Enchantments, RegEnchant{ID: id, Name: nm, Description: nm, MaxLevel: je.MaxLevel, Supported: filterItems(je.SupportedItems), Primary: filterItems(je.PrimaryItems), Weight: je.Weight})
	}
	for i := range reg.Enchantments {
		ex := reg.Enchantments[i]
		if ex.ID == "" {
			continue
		}
		for n, ef := range enchFiles {
			if ef.ns+":"+ef.name != ex.ID {
				continue
			}
			var je jarEnchant
			if json.Unmarshal(ef.body, &je) != nil {
				continue
			}
			var refs []string
			var one func(v any)
			one = func(v any) {
				switch x := v.(type) {
				case string:
					refs = append(refs, x)
				case []any:
					for _, y := range x {
						one(y)
					}
				}
			}
			one(je.ExclusiveSet)
			for _, r := range refs {
				for _, id := range expandTag(r, 0) {
					if names[id] && id != ex.ID && !slices.Contains(reg.Enchantments[i].Exclusive, id) {
						reg.Enchantments[i].Exclusive = append(reg.Enchantments[i].Exclusive, id)
					}
				}
			}
			_ = n
		}
	}
	if len(reg.Items) > 0 {
		reg.Notes = append(reg.Notes, "Item names and pictures come from the game and mod files. Creative tabs are not in those files; upload an export zip for the real creative menu.")
	} else if len(archives) > 0 {
		reg.Notes = append(reg.Notes, "No item models were found in the game files; upload an export zip made by the export mod.")
	} else {
		reg.Notes = append(reg.Notes, "The game files are not available yet; upload an export zip made by the export mod.")
	}
	if len(reg.Enchantments) > 0 {
		reg.Notes = append(reg.Notes, fmt.Sprintf("Enchantments were read from this version's own data files (%d found).", len(reg.Enchantments)))
	} else {
		reg.Notes = append(reg.Notes, "Enchantments are not in the game files of this version (or the game jar is missing); upload an export zip to enchant.")
	}
	reg.Notes = append(reg.Notes, "Effects and potions are game code, not data files, so they need an export zip made by the export mod.")
	return reg
}

func readZipFile(f *zip.File, limit int64) []byte {
	r, err := f.Open()
	if err != nil {
		return nil
	}
	defer r.Close()
	b, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err != nil || int64(len(b)) > limit {
		return nil
	}
	return b
}

func tagValues(b []byte) []string {
	var t struct {
		Values []any `json:"values"`
	}
	if json.Unmarshal(b, &t) != nil {
		return nil
	}
	var out []string
	for _, v := range t.Values {
		switch x := v.(type) {
		case string:
			out = append(out, x)
		case map[string]any:
			if id, ok := x["id"].(string); ok {
				out = append(out, id)
			}
		}
	}
	return out
}

// textOf reads a text component ("translate" or "text") using the given language map.
func textOf(v any, lang map[string]string) string {
	switch x := v.(type) {
	case string:
		return x
	case map[string]any:
		if tr, ok := x["translate"].(string); ok {
			var args []string
			if a, ok := x["with"].([]any); ok {
				for _, y := range a {
					if s, ok := y.(string); ok {
						args = append(args, s)
					} else if m, ok := y.(map[string]any); ok {
						args = append(args, textOf(m, lang))
					}
				}
			}
			if s := lang[tr]; s != "" {
				for i, a := range args {
					s = strings.ReplaceAll(s, "%"+fmt.Sprint(i+1)+"$s", a)
				}
				return s
			}
			if len(args) == 0 {
				return tr
			}
			return tr + " " + strings.Join(args, " ")
		}
		if tx, ok := x["text"].(string); ok {
			return tx
		}
	}
	return ""
}
