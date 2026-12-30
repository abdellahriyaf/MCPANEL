package main

import (
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
)

// doctor checks the real host setup (systemd units, polkit permission, folders, command pipes)
// without starting or stopping anything. Run it as the same user that runs the panel.
func doctor(args []string) error {
	cfg, err := cfgArg(args)
	if err != nil {
		return err
	}
	bad, warned := 0, 0
	check := func(ok bool, what, hint string) {
		if ok {
			fmt.Println("  OK    ", what)
			return
		}
		bad++
		fmt.Println("  FAIL  ", what, "-", hint)
	}
	_, e1 := exec.LookPath("systemctl")
	check(e1 == nil, "systemctl is installed", "this host does not use systemd")
	_, e2 := exec.LookPath("pkcheck")
	check(e2 == nil, "pkcheck (polkit) is installed", "install polkit")
	if st, err := os.Stat(cfg.DataDir); err == nil && st.IsDir() {
		check(true, "data folder "+cfg.DataDir, "")
	} else {
		check(false, "data folder "+cfg.DataDir, "create it and make it writable for the panel user")
	}
	for _, i := range cfg.Instances {
		fmt.Println("Server", i.ID)
		st, err := os.Stat(i.Dir)
		check(err == nil && st.IsDir(), "folder "+i.Dir, "must exist and be readable by the panel user")
		out, err := exec.Command("systemctl", "show", "-p", "LoadState", "--value", "--", i.Unit).Output()
		check(err == nil && string(out) == "loaded\n", "service "+i.Unit+" exists", "install the unit file and run: systemctl daemon-reload")
		for _, verb := range []string{"start", "stop", "restart"} {
			out, err := exec.Command("pkcheck", "--action-id", "org.freedesktop.systemd1.manage-units", "--process", strconv.Itoa(os.Getpid()),
				"--detail", "unit", i.Unit, "--detail", "verb", verb).CombinedOutput()
			if err != nil && pkcheckUnverifiable(string(out)) {
				fmt.Printf("  WARN   polkit %s for %s cannot be verified as a non-root user; test it with: sudo -u mcpanel systemctl %s %s (this really does %s the server)\n", verb, i.Unit, verb, i.Unit, verb)
				warned++
				continue
			}
			check(err == nil, "polkit allows "+verb+" for "+i.Unit, "install deploy/50-mcpanel.rules.example for the panel user")
		}
		if i.CommandFifo != "" {
			fi, err := os.Stat(i.CommandFifo)
			check(err == nil && fi.Mode()&os.ModeNamedPipe != 0, "command pipe "+i.CommandFifo, "create it with the systemd socket unit from deploy/")
		}
	}
	if bad > 0 {
		return fmt.Errorf("%d check(s) failed", bad)
	}
	if warned > 0 {
		fmt.Printf("No failures, but %d check(s) could not be verified.\n", warned)
		return nil
	}
	fmt.Println("All checks passed.")
	return nil
}

// pkcheck refuses --detail from untrusted (non-root) callers; that says nothing about the rule.
func pkcheckUnverifiable(output string) bool { return strings.Contains(output, "Only trusted callers") }
