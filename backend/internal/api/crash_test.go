package api

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAnalyzeCrashFindings(t *testing.T) {
	cases := []struct {
		name string
		text string
		want string
	}{
		{"java", "java.lang.UnsupportedClassVersionError: net/minecraft/server/Main has been compiled by a more recent version", "Wrong Java version"},
		{"memory", "java.lang.OutOfMemoryError: Java heap space", "Not enough memory"},
		{"missing dependency", "Mod 'Sodium' (sodium) 0.5.8 requires version 0.5.9 or later of mod 'Fabric API' (fabric-api), which is missing!", "Missing mod dependency"},
		{"incompatible mod", "Incompatible mods found!\n\tMod 'Sodium' requires minecraft 1.21", "Mod incompatible with this server"},
		{"duplicate mod", "Duplicate mods found: sodium, sodium-extra", "Duplicate mod"},
		{"mixin", "org.spongepowered.asm.mixin.transformer.throwables.MixinTransformerError: An unexpected critical error occurred", "A mod crashed the game (Mixin)"},
		{"port", "[Server thread/ERROR]: **** FAILED TO BIND TO PORT!", "Port already in use"},
		{"eula", "You need to agree to the EULA in order to run the server.", "Minecraft EULA not accepted"},
		{"jar", "Error: Unable to access jarfile server.jar", "Server jar missing or damaged"},
		{"world", "java.util.zip.ZipException: Region file /srv/world/region/r.0.0.mca is corrupt", "World data problem"},
		{"generic", "---- Minecraft Crash Report ----\njava.lang.NullPointerException: Cannot invoke something", "Server crashed"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := analyzeCrash(tc.text)
			if len(got) == 0 || got[0].Title != tc.want {
				t.Fatalf("analyzeCrash = %+v, want first title %q", got, tc.want)
			}
			if got[0].Fix == "" {
				t.Fatal("finding has no fix")
			}
		})
	}
	if got := analyzeCrash(""); len(got) != 0 {
		t.Fatalf("empty text produced %+v", got)
	}
	if got := analyzeCrash("all players are sleeping"); len(got) != 0 {
		t.Fatalf("harmless text produced %+v", got)
	}
}

func TestCrashEndpointReadsReportAndLog(t *testing.T) {
	e := setup(t)
	if err := os.MkdirAll(filepath.Join(e.dir, "crash-reports"), 0o755); err != nil {
		t.Fatal(err)
	}
	report := "---- Minecraft Crash Report ----\njava.lang.OutOfMemoryError: Java heap space\n"
	if err := os.WriteFile(filepath.Join(e.dir, "crash-reports", "crash-2026-12-24_10.00.00-server.txt"), []byte(report), 0o644); err != nil {
		t.Fatal(err)
	}
	c, _ := e.login(t, "viewer")
	w := e.do("GET", "/api/instances/s1/crash", nil, c, "")
	if w.Code != 200 {
		t.Fatalf("crash endpoint returned %d: %s", w.Code, w.Body)
	}
	body := w.Body.String()
	if !strings.Contains(body, "crash-2026-12-24_10.00.00-server.txt") || !strings.Contains(body, "Not enough memory") {
		t.Fatalf("unexpected crash response: %s", body)
	}
	if w := e.do("GET", "/api/instances/nope/crash", nil, c, ""); w.Code != 404 {
		t.Fatalf("unknown instance returned %d", w.Code)
	}
}

func TestCrashEndpointFailedServiceWithoutLog(t *testing.T) {
	e := setup(t)
	_ = e.mock.Do(context.Background(), "mc-s1.service", "kill")
	c, _ := e.login(t, "owner")
	w := e.do("GET", "/api/instances/s1/crash", nil, c, "")
	if w.Code != 200 || !strings.Contains(w.Body.String(), "stopped with an error") {
		t.Fatalf("failed service response %d: %s", w.Code, w.Body)
	}
}
