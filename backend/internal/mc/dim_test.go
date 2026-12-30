package mc

import "testing"

func TestDimensionNamesAndText(t *testing.T) {
	if _, ok := RegionRel("/x", "world", "mod:a/b.c"); !ok {
		t.Fatal("nested dimension refused")
	}
	for _, bad := range []string{"mod:../x", "..:x", "mod:a/../../x", "mod:/x", "mod:.."} {
		if _, ok := RegionRel("/x", "world", bad); ok {
			t.Fatal("unsafe accepted", bad)
		}
	}
	if got := plainName(`{"text":"A","extra":[{"text":"B"}]}`); got != "AB" {
		t.Fatal(got)
	}
}
