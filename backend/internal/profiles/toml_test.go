package profiles

import "testing"

func TestModsTOMLDependencies(t *testing.T) {
	got, err := parseModsTOML([]byte("[[mods]]\nmodId='real' # note\nversion=\"1.0\"\n[[dependencies.real]]\nmodId=\"forge\"\nversion=\"47\"\n"), "forge", "mods.toml")
	if err != nil || len(got) != 1 || got[0].ID != "real" || got[0].Version != "1.0" {
		t.Fatal(got, err)
	}
}
