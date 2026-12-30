// Package mc contains safe, confined access to a Minecraft server directory.
package mc

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

var ErrPath = errors.New("path escapes server directory")

// SafeJoin resolves rel inside root and rejects traversal and symlink escapes.
func SafeJoin(root, rel string) (string, error) {
	if rel == "" || filepath.IsAbs(rel) || strings.ContainsRune(rel, 0) {
		return "", ErrPath
	}
	rootR, err := filepath.EvalSymlinks(root)
	if err != nil {
		return "", err
	}
	full := filepath.Join(rootR, rel)
	if !within(rootR, full) {
		return "", ErrPath
	}
	// Resolve the longest existing ancestor so symlinked directories cannot be used to escape.
	for p := full; ; p = filepath.Dir(p) {
		if r, err := filepath.EvalSymlinks(p); err == nil {
			if !within(rootR, r) && r != rootR {
				return "", ErrPath
			}
			break
		}
		if p == rootR || p == filepath.Dir(p) {
			break
		}
	}
	return full, nil
}

func within(root, p string) bool {
	r, err := filepath.Rel(root, p)
	return err == nil && r != ".." && !strings.HasPrefix(r, ".."+string(filepath.Separator))
}

// TailLog returns up to n last lines from a regular file inside root (reads <=256 KiB).
func TailLog(root, rel string, n int) ([]string, error) {
	f, st, err := openRegular(root, rel, os.O_RDONLY)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	off := st.Size() - 256*1024
	if off < 0 {
		off = 0
	}
	f.Seek(off, io.SeekStart)
	var lines []string
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 256*1024)
	for sc.Scan() {
		lines = append(lines, sc.Text())
	}
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return lines, nil
}

// Editable properties and their validators (deny-by-default).
var (
	bools = func(v string) error {
		if v == "true" || v == "false" {
			return nil
		}
		return errors.New("must be true or false")
	}
	enum = func(opts ...string) func(string) error {
		return func(v string) error {
			for _, o := range opts {
				if v == o {
					return nil
				}
			}
			return fmt.Errorf("must be one of %s", strings.Join(opts, ", "))
		}
	}
	intRange = func(lo, hi int) func(string) error {
		return func(v string) error {
			n, err := strconv.Atoi(v)
			if err != nil || n < lo || n > hi {
				return fmt.Errorf("must be a number from %d to %d", lo, hi)
			}
			return nil
		}
	}
)

var Editable = map[string]func(string) error{
	"motd": func(v string) error {
		if len(v) > 200 {
			return errors.New("max 200 characters")
		}
		return nil
	},
	"max-players":         intRange(1, 1000),
	"difficulty":          enum("peaceful", "easy", "normal", "hard"),
	"gamemode":            enum("survival", "creative", "adventure", "spectator"),
	"pvp":                 bools,
	"white-list":          bools,
	"online-mode":         bools,
	"view-distance":       intRange(2, 32),
	"simulation-distance": intRange(2, 32),
}

func ValidateProperty(k, v string) error {
	f, ok := Editable[k]
	if !ok {
		return errors.New("setting is not editable")
	}
	if strings.ContainsAny(v, "\r\n\x00") {
		return errors.New("line breaks are not allowed")
	}
	return f(v)
}

func ReadProperties(dir string) (map[string]string, error) {
	f, _, err := openRegular(dir, "server.properties", os.O_RDONLY)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, (1<<20)+1))
	if err != nil || len(b) > 1<<20 {
		return nil, errors.New("server.properties is unreadable or too large")
	}
	m := map[string]string{}
	for _, l := range strings.Split(string(b), "\n") {
		l = strings.TrimRight(l, "\r")
		if l == "" || strings.HasPrefix(l, "#") {
			continue
		}
		if k, v, ok := strings.Cut(l, "="); ok {
			m[k] = v
		}
	}
	return m, nil
}

// writeProperties updates keys in place, preserving comments and unknown keys. Values must be pre-validated.
func writeProperties(dir string, upd map[string]string) error {
	p, err := SafeJoin(dir, "server.properties")
	if err != nil {
		return err
	}
	f, _, err := openRegular(dir, "server.properties", os.O_RDONLY)
	if err != nil {
		return err
	}
	b, readErr := io.ReadAll(io.LimitReader(f, (1<<20)+1))
	closeErr := f.Close()
	if readErr != nil || closeErr != nil || len(b) > 1<<20 {
		return errors.New("server.properties is unreadable or too large")
	}
	done := map[string]bool{}
	lines := strings.Split(string(b), "\n")
	for i, l := range lines {
		if k, _, ok := strings.Cut(l, "="); ok && !strings.HasPrefix(l, "#") {
			if v, has := upd[k]; has {
				lines[i] = k + "=" + v
				done[k] = true
			}
		}
	}
	keys := make([]string, 0)
	for k := range upd {
		if !done[k] {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	out := strings.TrimRight(strings.Join(lines, "\n"), "\n")
	for _, k := range keys {
		out += "\n" + k + "=" + upd[k]
	}
	// Reject a symlink or special file at the destination. Create the replacement
	// in the same directory so rename is atomic on the target filesystem.
	st, err := os.Lstat(p)
	if err != nil {
		return err
	}
	if !st.Mode().IsRegular() {
		return errors.New("server.properties is not a regular file")
	}
	tmp, err := os.CreateTemp(filepath.Dir(p), ".mcpanel-properties-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	mode := st.Mode().Perm()
	if mode == 0 {
		mode = 0o640
	}
	if err := tmp.Chmod(mode); err != nil {
		tmp.Close()
		return err
	}
	if _, err := io.WriteString(tmp, out+"\n"); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	// Recheck immediately before the atomic replacement. An attacker replacing
	// this path with a symlink cannot redirect the write (rename replaces links),
	// and non-regular replacements are refused.
	current, err := os.Lstat(p)
	if err != nil || !current.Mode().IsRegular() {
		return errors.New("server.properties changed during update")
	}
	if err := os.Rename(tmpName, p); err != nil {
		return err
	}
	if d, err := os.Open(filepath.Dir(p)); err == nil {
		_ = d.Sync()
		_ = d.Close()
	}
	return nil
}

func SetProperties(dir string, upd map[string]string) error {
	for k, v := range upd {
		if err := ValidateProperty(k, v); err != nil {
			return fmt.Errorf("%s: %w", k, err)
		}
	}
	return writeProperties(dir, upd)
}

var worldRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9 _.-]{0,63}$`)

type World struct {
	Name    string `json:"name"`
	Active  bool   `json:"active"`
	Pending bool   `json:"pending,omitempty"` // created on the next start
}

// ListWorlds returns directories containing level.dat; Active marks level-name.
func ListWorlds(dir string) ([]World, error) {
	props, err := ReadProperties(dir)
	if err != nil {
		return nil, err
	}
	cur := props["level-name"]
	ents, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var ws []World
	for _, e := range ents {
		if !e.IsDir() || !worldRe.MatchString(e.Name()) {
			continue
		}
		if st, err := os.Stat(filepath.Join(dir, e.Name(), "level.dat")); err == nil && st.Mode().IsRegular() {
			ws = append(ws, World{Name: e.Name(), Active: e.Name() == cur})
		}
	}
	if worldRe.MatchString(cur) {
		if _, err := os.Lstat(filepath.Join(dir, cur)); errors.Is(err, os.ErrNotExist) {
			ws = append(ws, World{Name: cur, Active: true, Pending: true})
		}
	}
	return ws, nil
}

// SwitchWorld sets level-name to an existing world. Caller must ensure the server is stopped.
// NewWorld points the server at a world that does not exist yet; the game creates it on the next start.
func NewWorld(dir, name string) error {
	if !worldRe.MatchString(name) {
		return errors.New("invalid world name")
	}
	if _, err := os.Lstat(filepath.Join(dir, name)); !errors.Is(err, os.ErrNotExist) {
		return errors.New("something with that name already exists")
	}
	return writeProperties(dir, map[string]string{"level-name": name})
}

func SwitchWorld(dir, name string) error {
	if !worldRe.MatchString(name) {
		return errors.New("invalid world name")
	}
	ws, err := ListWorlds(dir)
	if err != nil {
		return err
	}
	for _, w := range ws {
		if w.Name == name {
			return writeProperties(dir, map[string]string{"level-name": name})
		}
	}
	return errors.New("world not found")
}
