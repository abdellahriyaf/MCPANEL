package api

import "testing"

func TestJavaForVersion(t *testing.T) {
	for mc, want := range map[string]string{"1.16.5": "8", "1.17.1": "16 or newer", "1.20.4": "17 or newer", "1.20.5": "21 or newer", "1.21.1": "21 or newer", "26.1": "25 or newer", "24w14a": "varies"} {
		if got := javaForVersion(mc, "varies"); got != want {
			t.Errorf("%s: got %q want %q", mc, got, want)
		}
	}
}
