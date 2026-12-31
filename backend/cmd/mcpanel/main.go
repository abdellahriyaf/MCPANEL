// Command mcpanel is the Minecraft Control Panel single binary.
package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"log"
	"mcpanel/internal/mc"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"mcpanel/internal/api"
	"mcpanel/internal/audit"
	"mcpanel/internal/auth"
	"mcpanel/internal/config"
	"mcpanel/internal/modrinth"
	"mcpanel/internal/restic"
	"mcpanel/internal/store"
	"mcpanel/internal/svc"
	"mcpanel/internal/web"
)

var version = "0.x-pre"

func main() {
	cmd, args := "serve", os.Args[1:]
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		cmd, args = args[0], args[1:]
	}
	var err error
	switch cmd {
	case "version":
		fmt.Println(version)
	case "serve":
		err = serve(args)
	case "mcp-stdio":
		err = mcpStdio(args)
	case "doctor":
		err = doctor(args)
	case "set-owner":
		err = setUser(args)
	case "delete-user":
		err = deleteUser(args)
	case "restic-init":
		err = resticInit(args)
	case "backup":
		err = backupCmd(args)
	case "audit-head":
		err = auditHead(args)
	default:
		err = fmt.Errorf("usage: mcpanel [version | serve -config FILE | serve -dev | set-owner -config FILE -user NAME [-role owner|viewer] | delete-user -config FILE -user NAME | restic-init -config FILE | backup -config FILE -server ID | audit-head -config FILE | mcp-stdio -config FILE | doctor -config FILE]")
	}
	if err != nil {
		log.Fatal(err)
	}
}

func serve(args []string) error {
	cfgPath, dev := "", false
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "-config":
			i++
			if i < len(args) {
				cfgPath = args[i]
			}
		case "-dev":
			dev = true
		}
	}
	var cfg *config.Config
	var ctl svc.Controller = svc.Systemd{}
	var err error
	if dev {
		if cfg, err = devFixture(); err != nil {
			return err
		}
		ctl = svc.NewMock()
	} else {
		if cfgPath == "" {
			return fmt.Errorf("-config FILE is required (or use -dev)")
		}
		if cfg, err = config.Load(cfgPath); err != nil {
			return err
		}
	}
	st, err := store.Open(cfg.DataDir)
	if err != nil {
		return err
	}
	defer st.Close()
	al, err := audit.OpenWithStore(cfg.AuditLog, st)
	if err != nil {
		return err
	}
	defer al.Close()
	if dev {
		if err := seedDev(st); err != nil {
			return err
		}
	}
	var pinger func(context.Context, string, int) (*mc.Ping, error)
	if dev {
		pinger = devPing
	}
	var sender func(config.Instance, string) error
	if dev {
		sender = devSend
	}
	s := &api.Server{Ping: pinger, Send: sender, Cfg: cfg, Store: st, Audit: al, Ctl: ctl, Modr: modrinth.New(cfg.UserAgent),
		Sess: auth.NewManager(st), Lim: auth.NewLimiter(), Web: web.Handler()}
	if err := s.LoadManaged(); err != nil {
		return err
	}
	// One signal context stops the schedulers, samplers and open event streams.
	stop, cancelStop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancelStop()
	go s.RunSchedules(stop)
	go s.RunTrash(stop)
	go s.RunHistory(stop)
	go s.RunPerf(stop)
	go s.RunEffectQueue(stop)
	go s.RunCloudDaily(stop)
	bridgeLn, err := net.Listen("tcp", cfg.BridgeListen)
	if err != nil {
		return fmt.Errorf("listen on bridge address %s: %w", cfg.BridgeListen, err)
	}
	defer bridgeLn.Close()
	bridgeSrv := &http.Server{Handler: s.BridgeHandler(), ReadHeaderTimeout: 10 * time.Second, ReadTimeout: 30 * time.Second, IdleTimeout: 2 * time.Minute}
	go func() {
		log.Printf("internal bridge listener bound to %s", cfg.BridgeListen)
		if err := bridgeSrv.Serve(bridgeLn); err != nil && err != http.ErrServerClosed {
			log.Printf("internal bridge listener stopped: %v", err)
		}
	}()
	srv := &http.Server{Addr: cfg.Listen, Handler: s.Handler(), ReadHeaderTimeout: 10 * time.Second, ReadTimeout: 30 * time.Second, IdleTimeout: 2 * time.Minute}
	log.Printf("listening on http://%s (dev=%v)", cfg.Listen, dev)
	// On stop: stop scheduling, end live streams, let requests in progress finish,
	// close the bridge listener, then wait for any cloud upload or restore to end
	// before exiting. A second signal exits at once.
	done := make(chan struct{})
	go func() {
		defer close(done)
		<-stop.Done()
		cancelStop() // a second signal exits at once
		s.BeginShutdown()
		c, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		_ = srv.Shutdown(c)
		_ = bridgeSrv.Shutdown(c)
		cancel()
		if s.CloudJobRunning() {
			log.Printf("waiting for the running cloud upload or restore to finish before exit")
		}
		s.WaitCloudJobs()
		log.Printf("mcpanel stopped")
	}()
	if err := srv.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	<-done
	return nil
}

func setUser(args []string) error {
	var cfgPath, user, role string = "", "", "owner"
	for i := 0; i+1 < len(args); i += 2 {
		switch args[i] {
		case "-config":
			cfgPath = args[i+1]
		case "-user":
			user = args[i+1]
		case "-role":
			role = args[i+1]
		}
	}
	if cfgPath == "" || user == "" || (role != "owner" && role != "viewer") {
		return fmt.Errorf("usage: mcpanel set-owner -config FILE -user NAME [-role owner|viewer]  (password is read from stdin)")
	}
	cfg, err := config.Load(cfgPath)
	if err != nil {
		return err
	}
	st, err := store.Open(cfg.DataDir)
	if err != nil {
		return err
	}
	defer st.Close()
	fmt.Fprint(os.Stderr, "New password (min 12 chars), then Enter: ")
	pw := readPassword()
	h, err := auth.HashPassword(strings.TrimRight(pw, "\r\n"))
	if err != nil {
		return err
	}
	sec := auth.NewTOTPSecret()
	if err := st.Put(store.User{Name: user, PassHash: h, TOTPSecret: sec, TOTPEnabled: true, Role: role}); err != nil {
		return err
	}
	fmt.Printf("User %q saved. Add this to your authenticator app (shown once):\nsecret: %s\nuri: otpauth://totp/MinecraftPanel:%s?secret=%s&issuer=MinecraftPanel\n", user, sec, user, sec)
	return nil
}

func loopback(addr string) bool {
	h, _, _ := net.SplitHostPort(addr)
	ip := net.ParseIP(h)
	return h == "localhost" || (ip != nil && ip.IsLoopback())
}

func cfgArg(args []string) (*config.Config, error) {
	for i := 0; i+1 < len(args); i++ {
		if args[i] == "-config" {
			return config.Load(args[i+1])
		}
	}
	return nil, fmt.Errorf("-config FILE is required")
}

// auditHead verifies the local chain and emits the current head for off-host collection.
func auditHead(args []string) error {
	cfg, err := cfgArg(args)
	if err != nil {
		return err
	}
	logger, err := audit.Open(cfg.AuditLog)
	if err != nil {
		return err
	}
	defer logger.Close()
	fmt.Printf("time=%s sha256=%s\n", time.Now().UTC().Format(time.RFC3339Nano), logger.Head())
	return nil
}

// mcpStdio serves read-only MCP tools on stdin/stdout. Run it as an SSH forced command; it opens no port.
func mcpStdio(args []string) error {
	cfg, err := cfgArg(args)
	if err != nil {
		return err
	}
	st, err := store.Open(cfg.DataDir)
	if err != nil {
		return err
	}
	defer st.Close()
	al, err := audit.OpenWithStore(cfg.AuditLog, st)
	if err != nil {
		return err
	}
	defer al.Close()
	s := &api.Server{Cfg: cfg, Store: st, Audit: al, Ctl: svc.Systemd{}}
	if err := s.LoadManaged(); err != nil {
		return err
	}
	return s.ServeStdio(context.Background(), os.Stdin, os.Stdout)
}

// resticInit explicitly initializes the configured repository. It never prunes or modifies
// an existing repository; Restic itself refuses to initialize a repository that already exists.
func resticInit(args []string) error {
	cfg, err := cfgArg(args)
	if err != nil {
		return err
	}
	if cfg.ResticRepository == "" || cfg.ResticPasswordFile == "" {
		return fmt.Errorf("configure resticRepository and resticPasswordFile first")
	}
	c, err := restic.New(restic.Config{Binary: cfg.ResticBinary, Repository: cfg.ResticRepository, PasswordFile: cfg.ResticPasswordFile, CacheDir: cfg.ResticCacheDir})
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	if err := c.Init(ctx); err != nil {
		return err
	}
	fmt.Println("Restic repository initialized. No snapshots were created or pruned.")
	return nil
}

// backupCmd takes one Restic backup of a stopped server. Intended for a systemd timer; it
// never stops or starts the service and exits non-zero if the server is not confirmed stopped.
func backupCmd(args []string) error {
	var cfgArgs []string
	server := ""
	for i := 0; i < len(args); i++ {
		if args[i] == "-server" && i+1 < len(args) {
			server = args[i+1]
			i++
			continue
		}
		cfgArgs = append(cfgArgs, args[i])
	}
	if server == "" {
		return fmt.Errorf("-server ID is required")
	}
	cfg, err := cfgArg(cfgArgs)
	if err != nil {
		return err
	}
	st, err := store.Open(cfg.DataDir)
	if err != nil {
		return err
	}
	defer st.Close()
	al, err := audit.OpenWithStore(cfg.AuditLog, st)
	if err != nil {
		return err
	}
	defer al.Close()
	s := &api.Server{Cfg: cfg, Store: st, Audit: al, Ctl: svc.Systemd{}}
	if err := s.LoadManaged(); err != nil {
		return err
	}
	id, err := s.BackupServer(context.Background(), server, "scheduler")
	if err != nil {
		return err
	}
	fmt.Println("backup snapshot", id)
	return nil
}

// readPassword reads one line from stdin, turning terminal echo off while typing.
// When stdin is not a terminal, stty fails and the line is read as before.
func readPassword() string {
	stty := func(arg string) error {
		c := exec.Command("stty", arg)
		c.Stdin = os.Stdin
		return c.Run()
	}
	if stty("-echo") == nil {
		sig := make(chan os.Signal, 1)
		signal.Notify(sig, os.Interrupt)
		done := make(chan struct{})
		go func() {
			select {
			case <-sig:
				_ = stty("echo")
				os.Exit(130)
			case <-done:
			}
		}()
		defer func() {
			signal.Stop(sig)
			close(done)
			_ = stty("echo")
			fmt.Fprintln(os.Stderr)
		}()
	}
	pw, _ := bufio.NewReader(os.Stdin).ReadString('\n')
	return pw
}

func deleteUser(args []string) error {
	cfg, err := cfgArg(args)
	if err != nil {
		return err
	}
	user := ""
	for i := 0; i+1 < len(args); i++ {
		if args[i] == "-user" {
			user = args[i+1]
		}
	}
	if user == "" {
		return fmt.Errorf("usage: mcpanel delete-user -config FILE -user NAME")
	}
	st, err := store.Open(cfg.DataDir)
	if err != nil {
		return err
	}
	defer st.Close()
	if err := st.DeleteUser(user); err != nil {
		return err
	}
	fmt.Printf("User %q deleted.\n", user)
	return nil
}
