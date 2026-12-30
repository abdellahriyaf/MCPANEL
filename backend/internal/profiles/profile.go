// Package profiles provides embedded, data-driven Minecraft server profiles and
// bounded read-only instance detection. Unknown servers deliberately fall back
// to the universal Core tier instead of receiving a guessed loader profile.
package profiles

import (
	"archive/zip"
	"bytes"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
)

//go:embed profiles/*.json
var profileFiles embed.FS

const (
	SchemaVersion        = 1
	maxArchiveBytes      = 256 << 20
	maxArchiveFiles      = 20000
	maxMetadataBytes     = 1 << 20
	maxJarCandidates     = 32
	maxMetadataScanBytes = 64 << 20
	maxLogLines          = 80
	maxLogBytes          = 256 << 10
)

type CommandRule struct {
	Pattern  string `json:"pattern"`
	HighRisk bool   `json:"highRisk,omitempty"`
}

type Profile struct {
	SchemaVersion         int               `json:"schemaVersion"`
	ID                    string            `json:"id"`
	Loader                string            `json:"loader"`
	MinecraftVersionRange string            `json:"minecraftVersionRange"`
	JavaVersionRange      string            `json:"javaVersionRange"`
	ModDirectory          string            `json:"modDirectory,omitempty"`
	PluginDirectory       string            `json:"pluginDirectory,omitempty"`
	MetadataParserID      string            `json:"metadataParserId,omitempty"`
	LogPatterns           map[string]string `json:"logPatterns"`
	ConsoleAllowlist      []CommandRule     `json:"consoleAllowlist"`
	PlayerDataParserID    string            `json:"playerDataParserId,omitempty"`
	BridgeAvailable       bool              `json:"bridgeAvailable"`
	SupportLabel          string            `json:"supportLabel"`
}

type Detection struct {
	Profile          Profile `json:"profile"`
	Loader           string  `json:"loader"`
	MinecraftVersion string  `json:"minecraftVersion,omitempty"`
	JavaVersion      string  `json:"javaVersion,omitempty"`
	Tier             string  `json:"tier"`
	Confidence       string  `json:"confidence"`
	Detected         bool    `json:"detected"`
}

type LogEvent struct {
	Kind   string `json:"kind"`
	Player string `json:"player,omitempty"`
	Text   string `json:"text,omitempty"`
}

type Metadata struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Version string `json:"version"`
	Loader  string `json:"loader"`
	Parser  string `json:"parser"`
}

func All() ([]Profile, error) {
	entries, err := profileFiles.ReadDir("profiles")
	if err != nil {
		return nil, err
	}
	out := make([]Profile, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		b, err := profileFiles.ReadFile(path.Join("profiles", entry.Name()))
		if err != nil {
			return nil, err
		}
		var p Profile
		dec := json.NewDecoder(bytes.NewReader(b))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&p); err != nil {
			return nil, fmt.Errorf("profile %s: %w", entry.Name(), err)
		}
		var extra any
		if err := dec.Decode(&extra); err != io.EOF {
			return nil, fmt.Errorf("profile %s: trailing JSON data", entry.Name())
		}
		if err := Validate(p); err != nil {
			return nil, fmt.Errorf("profile %s: %w", entry.Name(), err)
		}
		out = append(out, p)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

func Validate(p Profile) error {
	if p.SchemaVersion != SchemaVersion || p.ID == "" || !regexp.MustCompile(`^[a-z0-9][a-z0-9.-]{0,63}$`).MatchString(p.ID) {
		return errors.New("invalid profile schema version or id")
	}
	if p.Loader == "" || p.MinecraftVersionRange == "" || p.JavaVersionRange == "" {
		return errors.New("loader and version ranges are required")
	}
	switch p.SupportLabel {
	case "verified", "best-effort", "unsupported":
	default:
		return errors.New("invalid support label")
	}
	if len(p.ConsoleAllowlist) > 64 || len(p.LogPatterns) > 16 {
		return errors.New("profile rule count exceeds limit")
	}
	for _, directory := range []string{p.ModDirectory, p.PluginDirectory} {
		if directory == "" {
			continue
		}
		clean := filepath.Clean(directory)
		if filepath.IsAbs(directory) || clean != directory || clean == "." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) || strings.ContainsRune(directory, 0) {
			return errors.New("profile mod/plugin directories must be clean relative paths")
		}
	}
	for _, rule := range p.ConsoleAllowlist {
		if !strings.HasPrefix(rule.Pattern, `\A`) || !strings.HasSuffix(rule.Pattern, `\z`) {
			return errors.New("console patterns must be anchored with \\A and \\z")
		}
		if _, err := cached(rule.Pattern); err != nil {
			return fmt.Errorf("invalid console pattern: %w", err)
		}
	}
	for _, pattern := range p.LogPatterns {
		if !strings.HasPrefix(pattern, `\A`) || !strings.HasSuffix(pattern, `\z`) {
			return errors.New("log patterns must be anchored with \\A and \\z")
		}
		if _, err := cached(pattern); err != nil {
			return fmt.Errorf("invalid log pattern: %w", err)
		}
	}
	return nil
}

func Find(loader, version string) (Profile, error) {
	all, err := All()
	if err != nil {
		return Profile{}, err
	}
	loader = normalizeLoader(loader)
	var wildcard *Profile
	for i := range all {
		p := &all[i]
		if p.Loader != loader {
			continue
		}
		if p.MinecraftVersionRange == version && version != "" {
			return *p, nil
		}
		if p.MinecraftVersionRange == "*" {
			wildcard = p
		}
	}
	if wildcard != nil {
		return *wildcard, nil
	}
	return coreProfile(all)
}

func coreProfile(all []Profile) (Profile, error) {
	for _, p := range all {
		if p.ID == "core" {
			return p, nil
		}
	}
	return Profile{}, errors.New("embedded Core profile is missing")
}

func normalizeLoader(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	switch s {
	case "folia":
		return "folia" // Paper plugins are not safe on Folia
	case "paper", "purpur", "spigot", "bukkit":
		return "paper"
	case "forge", "minecraftforge":
		return "forge"
	case "neoforge", "neo-forge":
		return "neoforge"
	case "vanilla", "fabric", "quilt":
		return s
	default:
		return "unknown"
	}
}

func Detect(dir, overrideLoader, overrideVersion string) (Detection, error) {
	all, err := All()
	if err != nil {
		return Detection{}, err
	}
	core, err := coreProfile(all)
	if err != nil {
		return Detection{}, err
	}
	result := Detection{Profile: core, Loader: "unknown", Tier: "core", Confidence: "No recognized server or loader marker; universal Core tier only."}
	if regularFile(filepath.Join(dir, "server.properties")) {
		result.Confidence += " server.properties was found; it is treated as an instance marker, not a loader/version oracle."
	}
	st, err := os.Lstat(dir)
	if err != nil {
		return result, nil
	}
	if !st.IsDir() || st.Mode()&os.ModeSymlink != 0 {
		return result, errors.New("instance directory is not a regular directory")
	}

	loader, loaderNote := detectLoader(dir)
	version, versionNote := detectVersion(dir)
	javaVersion := detectJava(dir)
	if overrideLoader != "" {
		loader = normalizeLoader(overrideLoader)
		loaderNote = "Loader selected by explicit owner configuration."
	}
	if overrideVersion != "" {
		version = overrideVersion
		versionNote = "Minecraft version selected by explicit owner configuration."
	}
	p, err := Find(loader, version)
	if err != nil {
		return result, err
	}
	result.Profile = p
	result.Loader = loader
	result.MinecraftVersion = version
	result.JavaVersion = javaVersion
	if loader != "unknown" {
		result.Detected = true
		result.Tier = "aware"
		result.Confidence = loaderNote
		if versionNote != "" {
			result.Confidence += " " + versionNote
		}
		if version == "" && versionNote == "" {
			result.Confidence += " Minecraft version could not be established; version-specific actions remain disabled."
		}
		if javaVersion == "" {
			result.Confidence += " Java runtime version is not exposed by a safe local marker."
		}
		return result, nil
	}
	result.MinecraftVersion = version
	result.JavaVersion = javaVersion
	if versionNote != "" {
		result.Confidence += " " + versionNote
	}
	if javaVersion != "" {
		result.Confidence += " Java runtime marker found in logs."
	}
	return result, nil
}

func safeDirectory(root, rel string) bool {
	clean := filepath.Clean(rel)
	if filepath.IsAbs(rel) || clean != rel || clean == "." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
		return false
	}
	current := root
	for _, part := range strings.Split(clean, string(filepath.Separator)) {
		current = filepath.Join(current, part)
		st, err := os.Lstat(current)
		if err != nil || !st.IsDir() || st.Mode()&os.ModeSymlink != 0 {
			return false
		}
	}
	return true
}

func detectLoader(dir string) (string, string) {
	for _, marker := range []struct{ name, loader string }{
		{"libraries/net/neoforged/neoforge", "neoforge"},
		{"libraries/net/minecraftforge/forge", "forge"},
		{"libraries/org/quiltmc/quilt-loader", "quilt"},
		{"libraries/net/fabricmc/fabric-loader", "fabric"},
	} {
		if safeDirectory(dir, marker.name) {
			return marker.loader, "Recognized from loader library marker " + marker.name + "."
		}
	}
	for _, name := range []string{"neoforge-server.jar", "forge-server.jar", "quilt-server-launch.jar", "fabric-server-launch.jar"} {
		if regularFile(filepath.Join(dir, name)) {
			loader := strings.TrimSuffix(strings.TrimSuffix(name, "-server.jar"), "-server-launch.jar")
			return normalizeLoader(loader), "Recognized from launcher file " + name + "."
		}
	}
	if regularFile(filepath.Join(dir, "folia.jar")) {
		return "folia", "Recognized from the Folia server jar name."
	}
	for _, line := range readLogHead(dir) {
		lower := strings.ToLower(line)
		switch {
		case strings.Contains(lower, "motd") || strings.Contains(lower, "]: <"):
			continue // chat and server messages are not loader markers
		case strings.Contains(lower, "this server is running folia"):
			return "folia", "Recognized from a Folia startup log marker."
		case strings.Contains(lower, "neoforge"):
			return "neoforge", "Recognized from a NeoForge startup log marker."
		case strings.Contains(lower, "forge mod loader") || strings.Contains(lower, "minecraftforge"):
			return "forge", "Recognized from a Forge startup log marker."
		case strings.Contains(lower, "quilt loader"):
			return "quilt", "Recognized from a Quilt startup log marker."
		case strings.Contains(lower, "fabric loader"):
			return "fabric", "Recognized from a Fabric startup log marker."
		case strings.Contains(lower, "paper server") || strings.Contains(lower, "this server is running paper"):
			return "paper", "Recognized from a Paper-family startup log marker."
		}
	}
	if regularFile(filepath.Join(dir, "paper.jar")) || regularFile(filepath.Join(dir, "purpur.jar")) || regularFile(filepath.Join(dir, "server-paper.jar")) {
		return "paper", "Recognized from a Paper-family server jar name."
	}
	metadataLoader := ""
	candidates := 0
	var scanBytes int64
	for _, sub := range []string{"mods", "plugins"} {
		if !safeDirectory(dir, sub) {
			continue
		}
		entries, err := os.ReadDir(filepath.Join(dir, sub))
		if err != nil {
			continue
		}
		for _, entry := range entries {
			if !strings.HasSuffix(strings.ToLower(entry.Name()), ".jar") {
				continue
			}
			candidates++
			if candidates > maxJarCandidates {
				break
			}
			jarPath := filepath.Join(dir, sub, entry.Name())
			info, err := os.Lstat(jarPath)
			if err != nil || !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 || info.Size() < 22 || info.Size() > maxArchiveBytes {
				continue
			}
			scanBytes += info.Size()
			if scanBytes > maxMetadataScanBytes {
				break
			}
			meta, err := ParseJar(jarPath)
			if err != nil {
				continue
			}
			for _, m := range meta {
				if m.Loader == "fabric" || m.Loader == "quilt" || m.Loader == "forge" || m.Loader == "neoforge" {
					return m.Loader, "Recognized from " + m.Parser + " metadata in " + sub + "/" + entry.Name() + "."
				}
				if m.Loader == "paper" {
					metadataLoader = "paper"
				}
			}
		}
	}
	if metadataLoader != "" {
		return metadataLoader, "Recognized Paper-family plugin metadata in plugins/*.jar."
	}
	if regularFile(filepath.Join(dir, "server.jar")) {
		return "vanilla", "A generic server.jar is present and no loader marker was found; treated as Vanilla with low confidence."
	}
	return "unknown", "No recognized loader or server jar marker was found."
}

// detectVersionFiles holds the older file-based fallbacks: version.json, the
// startup log, then a version in a server jar filename.
func detectVersionFiles(dir string) (string, string) {
	if b, ok := readSafeFile(dir, "version.json", 64<<10); ok {
		var v struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		}
		if json.Unmarshal(b, &v) == nil {
			for _, candidate := range []string{v.ID, v.Name} {
				if validVersion(candidate) {
					return candidate, "Minecraft version read from version.json."
				}
			}
		}
	}
	if logs := readLogHead(dir); len(logs) > 0 {
		for _, line := range logs {
			if strings.Contains(strings.ToLower(line), "minecraft server version") {
				if v := firstVersion(line); v != "" {
					return v, "Minecraft version read from the startup log."
				}
			}
		}
	}
	entries, _ := os.ReadDir(dir)
	for _, entry := range entries {
		if !strings.HasSuffix(strings.ToLower(entry.Name()), ".jar") {
			continue
		}
		st, err := os.Lstat(filepath.Join(dir, entry.Name()))
		if err != nil || !st.Mode().IsRegular() {
			continue
		}
		if v := firstVersion(entry.Name()); v != "" {
			return v, "Minecraft version inferred from the server jar filename only; review before version-specific actions."
		}
	}
	return "", ""
}

var versionPattern = regexp.MustCompile(`(?:^|[^0-9a-z])([0-9]+\.[0-9]+(?:\.[0-9]+)?(?:-(?:pre|rc|snapshot)-?[0-9]+)?|[0-9]{2}w[0-9]{2}[a-z])(?:$|[^0-9a-z])`)

func firstVersion(s string) string {
	match := versionPattern.FindStringSubmatch(s)
	if len(match) == 2 && validVersion(match[1]) {
		return match[1]
	}
	return ""
}

func validVersion(v string) bool {
	return regexp.MustCompile(`^([0-9]+(\.[0-9]+){1,2}(-(pre|rc|snapshot)-?[0-9]+)?|[0-9]{2}w[0-9]{2}[a-z])$`).MatchString(v)
}

var javaPathPattern = regexp.MustCompile(`(?i)(?:java|jdk|jre)[-_]?([0-9]{1,2})(?:[.+_-]|$)`)

// JavaMajorFromExecutable extracts a major version only when the executable path
// explicitly contains a versioned Java installation directory.
func JavaMajorFromExecutable(executable string) string {
	for _, part := range strings.Split(filepath.ToSlash(executable), "/") {
		if match := javaPathPattern.FindStringSubmatch(part); len(match) == 2 {
			return match[1]
		}
	}
	return ""
}

// DetectJavaFromPID inspects the executable symlink for a running systemd process.
// It does not execute commands or inspect arbitrary process arguments.
func DetectJavaFromPID(pid int) string {
	if pid <= 0 {
		return ""
	}
	executable, err := os.Readlink(filepath.Join("/proc", strconv.Itoa(pid), "exe"))
	if err != nil || len(executable) > 4096 {
		return ""
	}
	return JavaMajorFromExecutable(executable)
}

func detectJava(dir string) string {
	for _, line := range readLogHead(dir) {
		if !regexp.MustCompile(`(?i)java|jvm`).MatchString(line) {
			continue
		}
		m := regexp.MustCompile(`(?i)(?:java|jvm)[^0-9]{0,20}([0-9]+)(?:\.([0-9]+))?`).FindStringSubmatch(line)
		if len(m) >= 2 {
			major := m[1]
			if major == "1" && len(m) > 2 && m[2] != "" {
				major = m[2]
			}
			return major
		}
	}
	return ""
}

func readLogHead(dir string) []string {
	b, ok := readSafeFile(dir, filepath.Join("logs", "latest.log"), maxLogBytes)
	if !ok {
		return nil
	}
	lines := strings.Split(string(b), "\n")
	if len(lines) > maxLogLines {
		lines = lines[:maxLogLines]
	}
	for i := range lines {
		if len(lines[i]) > 4096 {
			lines[i] = lines[i][:4096]
		}
	}
	return lines
}

func readSafeFile(root, rel string, limit int64) ([]byte, bool) {
	clean := filepath.Clean(rel)
	if filepath.IsAbs(rel) || clean != rel || clean == "." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
		return nil, false
	}
	parts := strings.Split(clean, string(filepath.Separator))
	current := root
	for _, part := range parts[:len(parts)-1] {
		current = filepath.Join(current, part)
		dirInfo, dirErr := os.Lstat(current)
		if dirErr != nil || !dirInfo.IsDir() || dirInfo.Mode()&os.ModeSymlink != 0 {
			return nil, false
		}
	}
	full := filepath.Join(root, clean)
	st, err := os.Lstat(full)
	if err != nil || !st.Mode().IsRegular() || st.Mode()&os.ModeSymlink != 0 || st.Size() > limit {
		return nil, false
	}
	fd, err := syscall.Open(full, syscall.O_RDONLY|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return nil, false
	}
	f := os.NewFile(uintptr(fd), full)
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, limit+1))
	return b, err == nil && int64(len(b)) <= limit
}

func regularFile(p string) bool {
	st, err := os.Lstat(p)
	return err == nil && st.Mode().IsRegular() && st.Mode()&os.ModeSymlink == 0
}

func CompilePatterns(patterns map[string]string) (map[string]*regexp.Regexp, error) {
	out := make(map[string]*regexp.Regexp, len(patterns))
	for name, pattern := range patterns {
		r, err := cached(pattern)
		if err != nil {
			return nil, err
		}
		out[name] = r
	}
	return out, nil
}

func CheckCommand(p Profile, line string) (ok, high bool) {
	line = strings.TrimSpace(line)
	if line == "" || len(line) > 300 || strings.HasPrefix(line, "/") || strings.ContainsAny(line, "\x00\r\n\x7f") {
		return false, false
	}
	for _, rule := range p.ConsoleAllowlist {
		r, err := cached(rule.Pattern)
		if err == nil && r.MatchString(line) {
			return true, rule.HighRisk
		}
	}
	return false, false
}

func ParseLogLine(p Profile, line string) (LogEvent, bool) {
	for kind, pattern := range p.LogPatterns {
		r, err := cached(pattern)
		if err != nil {
			continue
		}
		match := r.FindStringSubmatch(line)
		if len(match) > 0 {
			e := LogEvent{Kind: kind}
			if len(match) > 1 {
				e.Player = match[1]
			}
			if kind == "chat" && len(match) > 2 {
				e.Text = match[2]
			}
			return e, true
		}
	}
	return LogEvent{}, false
}

func ParseRecentPlayers(lines []string, p Profile) []string {
	players := map[string]bool{}
	for _, line := range lines {
		e, ok := ParseLogLine(p, line)
		if !ok || e.Player == "" {
			continue
		}
		switch e.Kind {
		case "join":
			players[e.Player] = true
		case "leave":
			delete(players, e.Player)
		}
	}
	out := make([]string, 0, len(players))
	for name := range players {
		out = append(out, name)
	}
	sort.Strings(out)
	return out
}

// ParseJar extracts known metadata files only. It does not unpack files to disk,
// execute code, follow archive paths, or read arbitrary large entries.
func ParseJar(filePath string) ([]Metadata, error) {
	st, err := os.Lstat(filePath)
	if err != nil || !st.Mode().IsRegular() || st.Mode()&os.ModeSymlink != 0 {
		return nil, errors.New("jar is not a regular file")
	}
	if st.Size() < 22 || st.Size() > maxArchiveBytes {
		return nil, errors.New("jar size is outside safe limits")
	}
	fd, err := syscall.Open(filePath, syscall.O_RDONLY|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return nil, errors.New("jar could not be opened safely")
	}
	f := os.NewFile(uintptr(fd), filePath)
	defer f.Close()
	z, err := zip.NewReader(f, st.Size())
	if err != nil {
		return nil, errors.New("jar archive is corrupt")
	}
	if len(z.File) > maxArchiveFiles {
		return nil, errors.New("jar contains too many entries")
	}
	out := []Metadata{}
	for _, entry := range z.File {
		if !safeArchiveName(entry.Name) {
			return nil, errors.New("jar contains an unsafe archive path")
		}
		parser := ""
		switch entry.Name {
		case "fabric.mod.json":
			parser = "fabric.mod.json"
		case "quilt.mod.json":
			parser = "quilt.mod.json"
		case "META-INF/mods.toml":
			parser = "META-INF/mods.toml"
		case "META-INF/neoforge.mods.toml":
			parser = "META-INF/neoforge.mods.toml"
		case "mcmod.info":
			parser = "mcmod.info"
		case "plugin.yml":
			parser = "plugin.yml"
		case "paper-plugin.yml":
			parser = "paper-plugin.yml"
		}
		if parser == "" {
			continue
		}
		if entry.UncompressedSize64 > maxMetadataBytes {
			return nil, errors.New("jar metadata entry exceeds size limit")
		}
		body, err := readZipEntry(entry)
		if err != nil {
			return nil, err
		}
		metadata, err := parseMetadata(parser, body)
		if err != nil {
			return nil, fmt.Errorf("invalid %s metadata: %w", parser, err)
		}
		out = append(out, metadata...)
	}
	return out, nil
}

func safeArchiveName(name string) bool {
	if name == "" || strings.Contains(name, `\`) || strings.HasPrefix(name, "/") {
		return false
	}
	check := strings.TrimSuffix(name, "/")
	if check == "" {
		return false
	}
	for _, part := range strings.Split(check, "/") {
		if part == ".." || part == "." {
			return false
		}
	}
	return path.Clean(check) == check
}

func readZipEntry(entry *zip.File) ([]byte, error) {
	r, err := entry.Open()
	if err != nil {
		return nil, errors.New("jar metadata could not be read")
	}
	defer r.Close()
	body, err := io.ReadAll(io.LimitReader(r, maxMetadataBytes+1))
	if err != nil || len(body) > maxMetadataBytes {
		return nil, errors.New("jar metadata entry is corrupt or oversized")
	}
	return body, nil
}

func parseMetadata(parser string, body []byte) ([]Metadata, error) {
	switch parser {
	case "fabric.mod.json":
		var v struct{ ID, Name, Version string }
		if err := json.Unmarshal(body, &v); err != nil {
			return nil, err
		}
		if v.ID == "" {
			return nil, errors.New("id is missing")
		}
		return []Metadata{{ID: v.ID, Name: v.Name, Version: v.Version, Loader: "fabric", Parser: parser}}, nil
	case "quilt.mod.json":
		var v struct {
			Loader struct {
				ID      string `json:"id"`
				Version string `json:"version"`
			} `json:"quilt_loader"`
			Metadata struct {
				Name string `json:"name"`
			} `json:"metadata"`
		}
		if err := json.Unmarshal(body, &v); err != nil {
			return nil, err
		}
		if v.Loader.ID == "" {
			return nil, errors.New("quilt_loader.id is missing")
		}
		return []Metadata{{ID: v.Loader.ID, Name: v.Metadata.Name, Version: v.Loader.Version, Loader: "quilt", Parser: parser}}, nil
	case "META-INF/mods.toml":
		return parseModsTOML(body, "forge", parser)
	case "META-INF/neoforge.mods.toml":
		return parseModsTOML(body, "neoforge", parser)
	case "mcmod.info":
		return parseMCModInfo(body, parser)
	case "plugin.yml", "paper-plugin.yml":
		return parsePluginYAML(body, parser)
	}
	return nil, errors.New("unknown metadata parser")
}

func parseModsTOML(body []byte, loader, parser string) ([]Metadata, error) {
	if len(body) > maxMetadataBytes {
		return nil, errors.New("metadata too large")
	}
	lines := strings.Split(string(body), "\n")
	var current Metadata
	out := []Metadata{}
	inMod := false
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "[[mods]]") {
			if inMod && current.ID != "" {
				out = append(out, current)
			}
			current = Metadata{Loader: loader, Parser: parser}
			inMod = true
			continue
		}
		if strings.HasPrefix(line, "[") {
			// another table (such as a dependency) ends this mod's details
			if inMod && current.ID != "" {
				out = append(out, current)
			}
			inMod = false
			continue
		}
		if !inMod {
			continue
		}
		parts := strings.SplitN(line, "=", 2)
		if len(parts) != 2 {
			continue
		}
		key := strings.TrimSpace(parts[0])
		value := strings.TrimSpace(parts[1])
		value = tomlString(value)
		if value == "${file.jarVersion}" {
			value = "" // filled in by the loader; not written in this file
		}
		switch key {
		case "modId":
			current.ID = value
		case "displayName":
			current.Name = value
		case "version":
			current.Version = value
		}
	}
	if inMod && current.ID != "" {
		out = append(out, current)
	}
	if len(out) == 0 {
		return nil, errors.New("no [[mods]] metadata was found")
	}
	return out, nil
}

// tomlString unquotes a one-line value and drops a trailing comment.
func tomlString(v string) string {
	if v != "" && (v[0] == '"' || v[0] == '\'') {
		if end := strings.IndexByte(v[1:], v[0]); end >= 0 {
			return v[1 : end+1]
		}
	}
	v, _, _ = strings.Cut(v, "#")
	return strings.TrimSpace(v)
}

func parseMCModInfo(body []byte, parser string) ([]Metadata, error) {
	var list []map[string]any
	if err := json.Unmarshal(body, &list); err != nil {
		var object struct {
			ModList []map[string]any `json:"modList"`
		}
		if err2 := json.Unmarshal(body, &object); err2 != nil {
			return nil, err
		}
		list = object.ModList
	}
	out := []Metadata{}
	for _, item := range list {
		id := firstString(item, "modid", "modId", "mod_id")
		if id == "" {
			continue
		}
		out = append(out, Metadata{ID: id, Name: firstString(item, "name", "displayName"), Version: firstString(item, "version"), Loader: "forge", Parser: parser})
	}
	if len(out) == 0 {
		return nil, errors.New("no legacy mod entries were found")
	}
	return out, nil
}

func firstString(m map[string]any, keys ...string) string {
	for _, key := range keys {
		if value, ok := m[key].(string); ok {
			return value
		}
	}
	return ""
}

var yamlScalar = regexp.MustCompile(`^([A-Za-z][A-Za-z0-9_-]*)\s*:\s*(.*?)\s*(?:#.*)?$`)

func parsePluginYAML(body []byte, parser string) ([]Metadata, error) {
	if len(body) > maxMetadataBytes {
		return nil, errors.New("metadata too large")
	}
	values := map[string]string{}
	for _, line := range strings.Split(string(body), "\n") {
		if strings.HasPrefix(line, " ") || strings.HasPrefix(line, "\t") {
			continue
		}
		m := yamlScalar.FindStringSubmatch(strings.TrimSpace(line))
		if len(m) != 3 {
			continue
		}
		v := strings.TrimSpace(m[2])
		if len(v) >= 2 && ((v[0] == '\'' && v[len(v)-1] == '\'') || (v[0] == '"' && v[len(v)-1] == '"')) {
			v = v[1 : len(v)-1]
		}
		values[strings.ToLower(m[1])] = v
	}
	name := values["name"]
	if name == "" {
		return nil, errors.New("plugin name is missing")
	}
	id := regexp.MustCompile(`[^a-z0-9]+`).ReplaceAllString(strings.ToLower(name), "-")
	id = strings.Trim(id, "-")
	if id == "" {
		return nil, errors.New("plugin name is invalid")
	}
	return []Metadata{{ID: id, Name: name, Version: values["version"], Loader: "paper", Parser: parser}}, nil
}

var compiled sync.Map

// cached compiles a profile pattern once.
func cached(p string) (*regexp.Regexp, error) {
	if r, ok := compiled.Load(p); ok {
		return r.(*regexp.Regexp), nil
	}
	r, err := regexp.Compile(p)
	if err == nil {
		compiled.Store(p, r)
	}
	return r, err
}
