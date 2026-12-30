package mc

import (
	"errors"
	"os"
	"regexp"
	"strings"
	"syscall"
)

// Console commands are deny-by-default: a line must match one of these patterns exactly.
// Nothing here can stop the server, run functions/execute, change ops, or touch files.
const nm = `[A-Za-z0-9_.]{1,16}`

var cmdAllow = []struct {
	re   *regexp.Regexp
	High bool
}{
	{regexp.MustCompile(`\Alist\z`), false},
	{regexp.MustCompile(`\Asay [^\x00-\x1f\x7f]{1,200}\z`), false},
	{regexp.MustCompile(`\Asave-all( flush)?\z`), false},
	{regexp.MustCompile(`\Awhitelist (add|remove) ` + nm + `\z`), false},
	{regexp.MustCompile(`\Awhitelist (on|reload|list)\z`), false},
	{regexp.MustCompile(`\Awhitelist off\z`), true},
	{regexp.MustCompile(`\Akick ` + nm + `( [^\x00-\x1f\x7f]{1,100})?\z`), true},
	{regexp.MustCompile(`\Atime set (day|night|noon|midnight)\z`), false},
	{regexp.MustCompile(`\Aweather (clear|rain|thunder)\z`), false},
	{regexp.MustCompile(`\Adifficulty (peaceful|easy|normal|hard)\z`), false},
}

// CheckCommand reports whether the line is allowed and whether it needs confirmation.
func CheckCommand(line string) (ok, high bool) {
	line = strings.TrimSpace(line)
	if line == "" || len(line) > 300 || strings.HasPrefix(line, "/") || strings.ContainsAny(line, "\x00\r\n\x7f") {
		return false, false
	}
	for _, c := range cmdAllow {
		if c.re.MatchString(line) {
			return true, c.High
		}
	}
	return false, false
}

// SendFIFO writes one command line to the server's stdin FIFO (systemd StandardInput=socket + ListenFIFO).
// It never blocks: if nothing is reading, it fails.
func SendFIFO(path, line string) error {
	fi, err := os.Lstat(path)
	if err != nil || fi.Mode()&os.ModeSymlink != 0 || fi.Mode()&os.ModeNamedPipe == 0 {
		return errors.New("command input is not set up for this server")
	}
	f, err := os.OpenFile(path, os.O_WRONLY|syscall.O_NONBLOCK|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return errors.New("the server is not listening for commands")
	}
	defer f.Close()
	opened, err := f.Stat()
	if err != nil || opened.Mode()&os.ModeNamedPipe == 0 {
		return errors.New("command input is not a FIFO")
	}
	_, err = f.WriteString(line + "\n")
	return err
}
