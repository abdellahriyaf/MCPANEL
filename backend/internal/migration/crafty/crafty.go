// Package crafty performs a read-only inventory and a non-destructive staged copy of
// Crafty-managed server directories. It intentionally does not parse undocumented Crafty
// database schemas or modify the source Crafty installation.
package crafty

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

type Candidate struct {
	ID               string   `json:"id"`
	Name             string   `json:"name"`
	Source           string   `json:"source"` // path relative to configured Crafty staging root
	Directory        string   `json:"directory"`
	MinecraftVersion string   `json:"minecraftVersion,omitempty"`
	Loader           string   `json:"loader"`
	LevelName        string   `json:"levelName,omitempty"`
	Worlds           []string `json:"worlds"`
	HasEULA          bool     `json:"hasEula"`
	HasServerJar     bool     `json:"hasServerJar"`
	HasBackups       bool     `json:"hasBackups"`
	FileCount        int64    `json:"fileCount"`
	Bytes            int64    `json:"bytes"`
	HasSymlinks      bool     `json:"hasSymlinks"`
	Problems         []string `json:"problems"`
	Warnings         []string `json:"warnings"`
	Importable       bool     `json:"importable"`
}
type Report struct {
	Root               string      `json:"root"`
	TargetRoot         string      `json:"targetRoot"`
	ScannedDirectories int         `json:"scannedDirectories"`
	Candidates         []Candidate `json:"candidates"`
	Warnings           []string    `json:"warnings"`
}

var (
	idPattern      = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,31}$`)
	versionPattern = regexp.MustCompile(`([0-9]+\.[0-9]+(?:\.[0-9]+)?)`)
)

func cleanRoot(p string) (string, error) {
	if !filepath.IsAbs(p) || filepath.Clean(p) != p {
		return "", errors.New("migration roots must be clean absolute paths")
	}
	st, err := os.Lstat(p)
	if err != nil {
		return "", err
	}
	if st.Mode()&os.ModeSymlink != 0 || !st.IsDir() {
		return "", errors.New("migration root must be a real directory, not a symlink")
	}
	return filepath.EvalSymlinks(p)
}
func inside(root, p string) bool {
	rel, err := filepath.Rel(root, p)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}
func slug(s string) string {
	s = strings.ToLower(s)
	var b strings.Builder
	dash := false
	for _, r := range s {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
			b.WriteRune(r)
			dash = false
		} else if !dash && b.Len() > 0 {
			b.WriteByte('-')
			dash = true
		}
	}
	v := strings.Trim(b.String(), "-")
	if len(v) > 32 {
		v = v[:32]
	}
	return v
}
func parseProperties(path string) map[string]string {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	m := map[string]string{}
	for _, line := range strings.Split(string(b), "\n") {
		line = strings.TrimRight(line, "\r")
		if k, v, ok := strings.Cut(line, "="); ok && !strings.HasPrefix(k, "#") {
			m[k] = v
		}
	}
	return m
}

// DryRun scans at most depth 4 below root and reports server directories containing
// server.properties. It does not start/stop processes and never writes source or target files.
func DryRun(root, targetRoot string) (Report, error) {
	r, err := cleanRoot(root)
	if err != nil {
		return Report{}, fmt.Errorf("Crafty staging root: %w", err)
	}
	t, err := cleanRoot(targetRoot)
	if err != nil {
		return Report{}, fmt.Errorf("migration target root: %w", err)
	}
	if inside(r, t) || inside(t, r) {
		return Report{}, errors.New("Crafty source and target roots must be separate, non-nested directories")
	}
	report := Report{Root: r, TargetRoot: t, Candidates: []Candidate{}}
	entries := 0
	seenIDs := map[string]int{}
	assignedIDs := map[string]bool{}
	err = filepath.WalkDir(r, func(path string, d os.DirEntry, walkErr error) error {
		if walkErr != nil {
			report.Warnings = append(report.Warnings, fmt.Sprintf("cannot inspect %s: %v", path, walkErr))
			return nil
		}
		rel, _ := filepath.Rel(r, path)
		depth := 0
		if rel != "." {
			depth = len(strings.Split(rel, string(filepath.Separator)))
		}
		if d.Type()&os.ModeSymlink != 0 {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			entries++
			report.ScannedDirectories++
			if depth > 4 || entries > 10000 {
				return filepath.SkipDir
			}
			if depth > 0 && (d.Name() == ".git" || d.Name() == "cache" || d.Name() == "logs") {
				return filepath.SkipDir
			}
			return nil
		}
		if d.Name() != "server.properties" {
			return nil
		}
		dir := filepath.Dir(path)
		candidate := inspectCandidate(r, t, dir)
		baseID := candidate.ID
		if assignedIDs[baseID] {
			for {
				seenIDs[baseID]++
				suffix := fmt.Sprintf("-%d", seenIDs[baseID]+1)
				root := baseID
				maxBase := 32 - len(suffix)
				if len(root) > maxBase {
					root = root[:maxBase]
				}
				candidate.ID = root + suffix
				if !assignedIDs[candidate.ID] {
					break
				}
			}
		}
		assignedIDs[candidate.ID] = true
		report.Candidates = append(report.Candidates, candidate)
		return filepath.SkipDir
	})
	if err != nil {
		return Report{}, err
	}
	sort.Slice(report.Candidates, func(i, j int) bool { return report.Candidates[i].Source < report.Candidates[j].Source })
	if len(report.Candidates) == 0 {
		report.Warnings = append(report.Warnings, "No server.properties files were found. Configure CraftyRoot to the server-storage directory, not the application database directory.")
	}
	return report, nil
}
func inspectCandidate(root, target, dir string) Candidate {
	rel, _ := filepath.Rel(root, dir)
	base := filepath.Base(dir)
	id := slug(base)
	if !idPattern.MatchString(id) {
		id = "server"
	}
	c := Candidate{ID: id, Name: base, Source: filepath.ToSlash(rel), Directory: dir, Loader: "unknown", Worlds: []string{}, Problems: []string{}, Warnings: []string{}}
	props := parseProperties(filepath.Join(dir, "server.properties"))
	if props == nil {
		c.Problems = append(c.Problems, "server.properties is unreadable")
	}
	if v := props["level-name"]; v != "" {
		c.LevelName = v
	} else {
		c.LevelName = "world"
	}
	if filepath.IsAbs(c.LevelName) || strings.Contains(c.LevelName, "..") || strings.ContainsAny(c.LevelName, "/\\") {
		c.Problems = append(c.Problems, "level-name is not a safe single directory name")
	} else if st, err := os.Stat(filepath.Join(dir, c.LevelName, "level.dat")); err == nil && st.Mode().IsRegular() {
		c.Worlds = append(c.Worlds, c.LevelName)
	} else {
		c.Warnings = append(c.Warnings, "configured level-name has no level.dat in the source folder")
	}
	if es, err := os.ReadDir(dir); err == nil {
		for _, e := range es {
			if !e.IsDir() {
				continue
			}
			if st, err := os.Stat(filepath.Join(dir, e.Name(), "level.dat")); err == nil && st.Mode().IsRegular() {
				found := false
				for _, w := range c.Worlds {
					if w == e.Name() {
						found = true
					}
				}
				if !found {
					c.Worlds = append(c.Worlds, e.Name())
				}
			}
		}
	}
	sort.Strings(c.Worlds)
	if b, err := os.ReadFile(filepath.Join(dir, "eula.txt")); err == nil {
		c.HasEULA = strings.Contains(strings.ToLower(string(b)), "eula=true")
	}
	if !c.HasEULA {
		c.Warnings = append(c.Warnings, "EULA acceptance is absent or not true; the server must not be started until the operator reviews it")
	}
	if es, err := os.ReadDir(dir); err == nil {
		for _, e := range es {
			n := strings.ToLower(e.Name())
			if strings.HasSuffix(n, ".jar") && (strings.Contains(n, "server") || strings.Contains(n, "fabric")) {
				c.HasServerJar = true
				if c.Loader == "unknown" && strings.Contains(n, "fabric") {
					c.Loader = "fabric"
				}
				if v := versionPattern.FindString(n); v != "" {
					c.MinecraftVersion = v
				}
			}
			if n == "backups" && e.IsDir() {
				c.HasBackups = true
			}
		}
	}
	if c.Loader == "unknown" {
		if _, err := os.Stat(filepath.Join(dir, "libraries", "net", "fabricmc", "fabric-loader")); err == nil {
			c.Loader = "fabric"
		}
	}
	if c.Loader == "unknown" {
		c.Warnings = append(c.Warnings, "loader could not be verified from known Fabric markers; loader/version must not be guessed")
	}
	if c.MinecraftVersion == "" {
		c.Warnings = append(c.Warnings, "Minecraft version could not be verified from known server JAR names; check Crafty metadata manually")
	}
	if _, err := os.Stat(filepath.Join(target, c.ID)); err == nil {
		c.Problems = append(c.Problems, "target directory already exists; import will not overwrite it")
	}
	_ = filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			c.Problems = append(c.Problems, "source contains unreadable paths")
			return filepath.SkipAll
		}
		if d.Type()&os.ModeSymlink != 0 {
			c.HasSymlinks = true
			c.Problems = append(c.Problems, "source contains symlinks; staged import refuses them")
			return nil
		}
		if d.IsDir() {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			c.Problems = append(c.Problems, "source contains unreadable files")
			return nil
		}
		if info.Mode().IsRegular() {
			c.FileCount++
			c.Bytes += info.Size()
			if strings.Contains(strings.ToLower(p), string(filepath.Separator)+"backups"+string(filepath.Separator)) {
				c.HasBackups = true
			}
		} else {
			c.Problems = append(c.Problems, "source contains special filesystem objects")
		}
		return nil
	})
	if !c.HasServerJar {
		c.Warnings = append(c.Warnings, "no recognizable server JAR found; staged copy is data-only and is not immediately runnable")
	}
	if c.Loader != "fabric" {
		c.Problems = append(c.Problems, "this control-panel build currently supports Fabric servers only")
	}
	c.Importable = len(c.Problems) == 0
	return c
}

// Import copies a verified candidate into a new staging directory. It never removes,
// renames, chmods, or otherwise mutates the source. The destination must not exist.
func Import(ctx context.Context, root, targetRoot, sourceRel, id string) (string, error) {
	r, err := cleanRoot(root)
	if err != nil {
		return "", err
	}
	t, err := cleanRoot(targetRoot)
	if err != nil {
		return "", err
	}
	if inside(r, t) || inside(t, r) {
		return "", errors.New("source and target roots must be separate")
	}
	if !idPattern.MatchString(id) {
		return "", errors.New("invalid import id")
	}
	rel := filepath.Clean(filepath.FromSlash(sourceRel))
	if rel == "." || filepath.IsAbs(rel) || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", errors.New("invalid source selection")
	}
	src := filepath.Join(r, rel)
	real, err := filepath.EvalSymlinks(src)
	if err != nil || !inside(r, real) || real != src {
		return "", errors.New("source path is unavailable or resolves through a symlink")
	}
	props := filepath.Join(src, "server.properties")
	if st, err := os.Lstat(props); err != nil || !st.Mode().IsRegular() {
		return "", errors.New("selected source is not a server directory")
	}
	dest := filepath.Join(t, id)
	if _, err := os.Lstat(dest); err == nil {
		return "", errors.New("target already exists; nothing was overwritten")
	} else if !os.IsNotExist(err) {
		return "", err
	}
	temp, err := os.MkdirTemp(t, ".mcpanel-import-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(temp)
	if err := copyTree(ctx, src, temp); err != nil {
		return "", err
	}
	manifest := map[string]any{"sourceRoot": r, "source": filepath.ToSlash(rel), "importedAt": timeNowUTC(), "sourcePreserved": true, "ownershipPreserved": false}
	b, _ := json.MarshalIndent(manifest, "", "  ")
	if err := os.WriteFile(filepath.Join(temp, "mcpanel-migration.json"), b, 0o600); err != nil {
		return "", err
	}
	if err := os.Rename(temp, dest); err != nil {
		return "", err
	}
	return dest, nil
}
func timeNowUTC() string { return time.Now().UTC().Format(time.RFC3339) }
func copyTree(ctx context.Context, src, dst string) error {
	return filepath.WalkDir(src, func(p string, d os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		rel, err := filepath.Rel(src, p)
		if err != nil {
			return err
		}
		if rel == "." {
			return nil
		}
		if d.Type()&os.ModeSymlink != 0 {
			return fmt.Errorf("refusing source symlink: %s", rel)
		}
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o700)
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("refusing special source file: %s", rel)
		}
		in, err := os.Open(p)
		if err != nil {
			return err
		}
		openedInfo, statErr := in.Stat()
		pathInfo, pathErr := os.Lstat(p)
		if statErr != nil || pathErr != nil || !openedInfo.Mode().IsRegular() || !os.SameFile(openedInfo, pathInfo) {
			in.Close()
			return fmt.Errorf("source file changed or became unsafe during copy: %s", rel)
		}
		out, err := os.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if err != nil {
			in.Close()
			return err
		}
		_, copyErr := io.Copy(out, in)
		inCloseErr := in.Close()
		syncErr := out.Sync()
		closeErr := out.Close()
		if copyErr != nil {
			return copyErr
		}
		if inCloseErr != nil {
			return inCloseErr
		}
		if syncErr != nil {
			return syncErr
		}
		if closeErr != nil {
			return closeErr
		}
		mode := info.Mode().Perm()&0o640 | 0o600
		if err := os.Chmod(target, mode); err != nil {
			return err
		}
		return nil
	})
}
