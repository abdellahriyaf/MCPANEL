package mcversion

import "testing"

func TestGroups(t *testing.T) {
	for in, want := range map[string]string{
		"1.12": "1.12", "1.12.2": "1.12", "1.13": "1.13-1.16", "1.16.5": "1.13-1.16",
		"1.17": "1.17-1.20.4", "1.20.4": "1.17-1.20.4", "1.20.5": "1.20.5-1.21.4",
		"1.20.5-rc1": "1.20.5-1.21.4", "1.21.4": "1.20.5-1.21.4", "1.21.5": "1.21.5-1.21.11",
		"1.21.11": "1.21.5-1.21.11", "26.1": "26.x", "26.4.1": "26.x", "26.2-snapshot-3": "26.x",
		"": "", "24w14a": "", "1": "", "2.0": "", "latest": "", "1.11.2": "",
	} {
		if got := Parse(in).Group(); got != want {
			t.Errorf("%q: got %q, want %q", in, got, want)
		}
	}
	if u := Parse("24w14a"); u.AtLeast(8, 0) || u.Before(13, 0) || u.AtLeastVersion("1.12") {
		t.Error("an unknown version must answer no to all version checks")
	}
}

func TestAtLeastVersion(t *testing.T) {
	cases := []struct {
		have, want string
		atLeast    bool
	}{
		{"1.12.2", "1.12", true}, {"1.12.2", "1.13", false}, {"1.13", "1.13", true},
		{"1.16.5", "1.16", true}, {"1.17", "1.16.5", true}, {"1.20.4", "1.20.5", false},
		{"1.20.5", "1.20.5", true}, {"1.21.4", "1.21.5", false}, {"1.21.5", "1.21.4", true},
		{"1.21.11", "1.21.11", true}, {"1.21.11", "26.1", false},
		{"26.1", "1.21.11", true}, {"26.1.1", "26.1.1", true}, {"26.1.2", "26.1.1", true},
		{"26.1", "26.1.1", false}, {"26.4.1", "26.1", true}, {"26.1", "1.21.5", true},
		{"", "1.12", false}, {"1.20.1", "not-a-version", false}, {"24w14a", "1.12", false},
	}
	for _, c := range cases {
		if got := Parse(c.have).AtLeastVersion(c.want); got != c.atLeast {
			t.Errorf("AtLeastVersion(%q, %q) = %v, want %v", c.have, c.want, got, c.atLeast)
		}
	}
}

func TestFromDataVersion(t *testing.T) {
	for dv, want := range map[int]string{
		1139: "1.12", 1343: "1.12.2", 1519: "1.13", 1631: "1.13.2",
		1976: "1.14.4", 2230: "1.15.2", 2586: "1.16.5", 2730: "1.17.1",
		2975: "1.18.2", 3337: "1.19.4", 3465: "1.20.1", 3700: "1.20.4",
		3837: "1.20.5", 4189: "1.21.4", 4325: "1.21.5", 4671: "1.21.11",
		4787: "26.1", 4790: "26.1.2", 5141: "26.4.1",
	} {
		got, ok := FromDataVersion(dv)
		if !ok || got != want {
			t.Errorf("FromDataVersion(%d) = %q, %v; want %q", dv, got, ok, want)
		}
		if g := Parse(got).Group(); g == "" {
			t.Errorf("table version %q has no group", got)
		}
	}
	for _, dv := range []int{0, -1, 100, 1138, 3827, 4000, 5000, 5142, 99999} {
		if got, ok := FromDataVersion(dv); ok || got != "" {
			t.Errorf("FromDataVersion(%d) must be unknown, got %q", dv, got)
		}
	}
	if NewerDataVersion(5141) || !NewerDataVersion(5142) || NewerDataVersion(4000) {
		t.Error("NewerDataVersion boundary is wrong")
	}
}
