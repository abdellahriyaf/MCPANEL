package main

import (
	"context"
	"fmt"
	"mcpanel/internal/mc"
	"os"
	"path/filepath"
	"time"

	"mcpanel/internal/auth"
	"mcpanel/internal/config"
	"mcpanel/internal/store"
)

const sampleProps = "#Minecraft server properties (SIMULATED FIXTURE)\nmotd=Simulated dev server\nmax-players=20\ndifficulty=normal\ngamemode=survival\npvp=true\nwhite-list=false\nonline-mode=true\nview-distance=10\nsimulation-distance=8\nlevel-name=world\nserver-port=25565\n"

// devFixture builds a disposable fake server tree; nothing real is touched.
func devFixture() (*config.Config, error) {
	root, err := os.MkdirTemp("", "mcpanel-dev-")
	if err != nil {
		return nil, err
	}
	cfg := &config.Config{Listen: "127.0.0.1:8080", DataDir: filepath.Join(root, "data"), InstancesRoot: filepath.Join(root, "new"), Dev: true}
	if !loopback(cfg.Listen) {
		return nil, fmt.Errorf("dev mode must bind to loopback")
	}
	for _, n := range []string{"survival", "creative"} {
		d := filepath.Join(root, n)
		for _, w := range []string{"world", "world_backup"} {
			os.MkdirAll(filepath.Join(d, w), 0o755)
			os.WriteFile(filepath.Join(d, w, "level.dat"), []byte("x"), 0o644)
		}
		os.MkdirAll(filepath.Join(d, "logs"), 0o755)
		os.MkdirAll(filepath.Join(d, "mods"), 0o755)
		os.WriteFile(filepath.Join(d, "mods/fabric-api-simulated.jar"), []byte("sim"), 0o644)
		os.WriteFile(filepath.Join(d, "whitelist.json"), []byte(`[{"name":"SimPlayerOne"},{"name":"SimPlayerTwo"}]`), 0o644)
		os.WriteFile(filepath.Join(d, "usercache.json"), []byte(`[{"name":"SimPlayerOne","uuid":"11111111-1111-1111-1111-111111111111"}]`), 0o644)
		os.MkdirAll(filepath.Join(d, "world/playerdata"), 0o755)
		os.WriteFile(filepath.Join(d, "world/playerdata/11111111-1111-1111-1111-111111111111.dat"), mc.SamplePlayerNBT(), 0o644)
		os.WriteFile(filepath.Join(d, "ops.json"), []byte(`[{"name":"SimPlayerOne"}]`), 0o644)
		os.WriteFile(filepath.Join(d, "server.properties"), []byte(sampleProps), 0o644)
		os.WriteFile(filepath.Join(d, "logs/latest.log"), []byte("[SIMULATED] [Server thread/INFO]: Starting minecraft server\n[SIMULATED] [Server thread/INFO]: Done (3.2s)! For help, type \"help\"\n"), 0o644)
		cfg.Instances = append(cfg.Instances, config.Instance{ID: n, Name: "Dev " + n, Unit: "dev-" + n + ".service", Dir: d, LogFile: "logs/latest.log", MCVersion: "1.21.1", Loader: "fabric"})
	}
	cfg.AuditLog = filepath.Join(root, "audit.log")
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	fmt.Println("DEV MODE: simulated data in", root)
	return cfg, nil
}

func seedDev(st *store.Store) error {
	pw := auth.RandomToken(12)
	h, err := auth.HashPassword(pw)
	if err != nil {
		return err
	}
	if err := st.Put(store.User{Name: "dev", PassHash: h, Role: "owner"}); err != nil {
		return err
	}
	fmt.Printf("Dev login -> username: dev   password: %s   (random, 2FA disabled in dev only)\n", pw)
	return nil
}

func devPing(_ context.Context, _ string, _ int) (*mc.Ping, error) {
	return &mc.Ping{Online: 2, Max: 20, Version: "1.21.1 (simulated)", Sample: []string{"SimPlayerOne", "SimPlayerTwo"}, MOTD: "Simulated dev server"}, nil
}

// devSend simulates a console: it appends to the fixture log instead of talking to a real server.
func devSend(i config.Instance, line string) error {
	f, err := os.OpenFile(filepath.Join(i.Dir, i.LogFile), os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = fmt.Fprintf(f, "[%s] [SIMULATED] [Server thread/INFO]: executed %q\n", time.Now().Format("15:04:05"), line)
	return err
}
