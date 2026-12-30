package api

import "testing"

func TestTrustedLink(t *testing.T) {
	for link, want := range map[string]bool{
		"https://piston-data.mojang.com/a.jar": true,
		"https://maven.quiltmc.org/a.jar":      true,
		"http://maven.quiltmc.org/a.jar":       false,
		"https://evilmojang.com/a.jar":         false,
		"https://mojang.com.example.com/a.jar": false,
	} {
		if trustedLink(link) != want {
			t.Errorf("%s: want %v", link, want)
		}
	}
}
