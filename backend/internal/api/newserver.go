package api

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"mcpanel/internal/mc"

	"mcpanel/internal/config"
)

// One-click server. The panel only writes files into a new folder; the service
// template and the permission to start it are installed once by root (scripts/setup-new-servers.sh).
var (
	templateUnit = "/etc/systemd/system/mcserver@.service"
	fabricMeta   = "https://meta.fabricmc.net/v2/versions"
	mojangList   = "https://piston-meta.mojang.com/mc/game/version_manifest_v2.json"
	javaList     = installedJava
	paperAPI     = "https://fill.papermc.io/v3/projects/paper"
	quiltMeta    = "https://meta.quiltmc.org/v3/versions"
	forgePromos  = "https://files.minecraftforge.net/net/minecraftforge/forge/promotions_slim.json"
	forgeMaven   = "https://maven.minecraftforge.net/net/minecraftforge/forge"
	neoList      = "https://maven.neoforged.net/api/maven/versions/releases/net/neoforged/neoforge"
	neoMaven     = "https://maven.neoforged.net/releases/net/neoforged/neoforge"
)

type installReq struct {
	Type       string `json:"type"` // vanilla, fabric, paper, quilt, forge, neoforge; empty = fabric
	Port       int    `json:"port"`
	MemoryGB   int    `json:"memoryGB"`
	Java       int    `json:"java"` // 0 = automatic
	AcceptEULA bool   `json:"acceptEula"`
}

func installReady() bool { _, err := os.Stat(templateUnit); return err == nil }

// installedJava maps each installed Java major version to its program.
func installedJava() map[int]string {
	out := map[int]string{}
	found, _ := filepath.Glob("/usr/lib/jvm/java-*-openjdk-*/bin/java")
	more, _ := filepath.Glob("/usr/lib/jvm/java-*-openjdk-*/jre/bin/java")
	re := regexp.MustCompile(`/java-(?:1\.)?(\d+)(?:\.0)?-openjdk`)
	for _, p := range append(found, more...) {
		if m := re.FindStringSubmatch(p); m != nil {
			n, _ := strconv.Atoi(m[1])
			out[n] = p
		}
	}
	// other Java builds (Temurin, Corretto, Zulu, GraalVM) name their version in "release"
	releases, _ := filepath.Glob("/usr/lib/jvm/*/release")
	for _, r := range releases {
		b, err := os.ReadFile(r)
		m := javaRelease.FindSubmatch(b)
		p := filepath.Join(filepath.Dir(r), "bin", "java")
		if _, statErr := os.Stat(p); err != nil || m == nil || statErr != nil {
			continue
		}
		if n, _ := strconv.Atoi(string(m[1])); out[n] == "" {
			out[n] = p
		}
	}
	return out
}

var javaRelease = regexp.MustCompile(`(?m)^JAVA_VERSION="(?:1\.)?(\d+)`)

// maxMemoryGB leaves 2 GB for the system and never goes below the old limit of 4.
func maxMemoryGB() int {
	b, _ := os.ReadFile("/proc/meminfo")
	var kb int
	if _, rest, ok := strings.Cut(string(b), "MemTotal:"); ok {
		fmt.Sscan(rest, &kb)
	}
	return max(4, kb/(1<<20)-2)
}

// pickJava: versions made for Java 8 need exactly 8; newer ones take the closest newer Java.
func pickJava(need int) (string, error) {
	have := javaList()
	if need <= 8 {
		if p := have[8]; p != "" {
			return p, nil
		}
		return "", errors.New("this version needs Java 8, which is not installed (run scripts/setup-new-servers.sh)")
	}
	best := 0
	for n := range have {
		if n >= need && (best == 0 || n < best) {
			best = n
		}
	}
	if best == 0 {
		return "", fmt.Errorf("this version needs Java %d, which is not installed (run scripts/setup-new-servers.sh)", need)
	}
	return have[best], nil
}

func fetch(ctx context.Context, agent, address string, limit int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", address, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", agent)
	res, err := (&http.Client{Timeout: 60 * time.Second, CheckRedirect: checkRedirect}).Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return nil, fmt.Errorf("download answered %d", res.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if err == nil && int64(len(b)) > limit {
		err = errors.New("download is too large")
	}
	return b, err
}

// fetchToFile streams a large download into a private temporary file under dir,
// so a big jar is never held in memory. It returns the file path and its size.
func fetchToFile(ctx context.Context, agent, address, dir string, limit int64, check hash.Hash) (string, int64, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", address, nil)
	if err != nil {
		return "", 0, err
	}
	req.Header.Set("User-Agent", agent)
	client := &http.Client{Timeout: 10 * time.Minute, CheckRedirect: checkRedirect}
	res, err := client.Do(req)
	if err != nil {
		return "", 0, err
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return "", 0, fmt.Errorf("download answered %d", res.StatusCode)
	}
	f, err := os.CreateTemp(dir, ".download-*")
	if err != nil {
		return "", 0, err
	}
	tmp := f.Name()
	fail := func(err error) (string, int64, error) {
		_ = f.Close()
		_ = os.Remove(tmp)
		return "", 0, err
	}
	var w io.Writer = f
	if check != nil {
		w = io.MultiWriter(f, check)
	}
	n, err := io.Copy(w, io.LimitReader(res.Body, limit+1))
	if err != nil {
		return fail(err)
	}
	if n > limit {
		return fail(errors.New("download is too large"))
	}
	if err := f.Sync(); err != nil {
		return fail(err)
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(tmp)
		return "", 0, err
	}
	return tmp, n, nil
}

// hashFile feeds an on-disk download to a hash that was not built while streaming.
func hashFile(path string, h hash.Hash) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = io.Copy(h, f)
	return err
}

// copyFile660 copies a verified download to its final name with group read/write,
// keeping the panel's umask from taking away group write.
func copyFile660(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o660)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	if err == nil {
		err = out.Sync()
	}
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Chmod(dst, 0o660)
	}
	return err
}

// probePort checks that a game port is free on this machine. Tests replace it so
// they do not depend on which ports happen to be free on the test host.
var probePort = func(port int) error {
	probe, err := net.Listen("tcp", ":"+strconv.Itoa(port))
	if err != nil {
		return fmt.Errorf("port %d is already in use on this machine", port)
	}
	_ = probe.Close()
	return nil
}

// checkInstall validates the request before anything is downloaded or written.
// selfID is the server being rebuilt (empty when adding a new one), so it may keep its own port.
func (s *Server) checkInstall(version string, in installReq, selfID string) error {
	switch {
	case !serverTypes[in.Type]:
		return errors.New("unknown server type")
	case !installReady():
		return errors.New("one-click setup is not installed on this machine")
	case !in.AcceptEULA:
		return errors.New("you must accept the Minecraft EULA")
	case in.Port < 1024 || in.Port > 65535 || in.Port == 25565 || in.Port == 25575:
		return errors.New("pick a port from 1024 to 65535, not 25565 (live server) or 25575")
	case in.MemoryGB < 1 || in.MemoryGB > maxMemoryGB():
		return fmt.Errorf("memory must be 1 to %d GB on this machine", maxMemoryGB())
	case version == "":
		return errors.New("choose a Minecraft version")
	}
	for _, other := range s.instances() {
		if other.ID == selfID || other.Dir == "" {
			continue
		}
		if mc.ServerPort(other.Dir) == in.Port {
			return fmt.Errorf("port %d is already used by server %q", in.Port, other.Name)
		}
	}
	return probePort(in.Port)
}

var serverTypes = map[string]bool{"vanilla": true, "fabric": true, "paper": true, "quilt": true, "forge": true, "neoforge": true}

type serverFile struct {
	name, java string
	path       string // downloaded server jar or installer in a temporary file
	extraName  string // Log4Shell config for old Vanilla
	extra      []byte
}

// cleanup removes the temporary download. It is safe to call more than once.
func (d *serverFile) cleanup() {
	if d.path != "" {
		_ = os.Remove(d.path)
		d.path = ""
	}
}

// startScript is what the service runs. Quilt, Forge and NeoForge install themselves
// on the first start, so their installer runs as the servers' user, never as the panel.
// version has passed config.ValidateInstance (digits and dots only).
func startScript(in installReq, version, java string) string {
	fix := ""
	if in.Type == "vanilla" {
		if arg, _ := log4jFix(version); arg != "" {
			fix = " " + arg
		}
	}
	run := fmt.Sprintf("J=%s\nM=\"-Xms1G -Xmx%dG%s\"\n", java, in.MemoryGB, fix)
	switch in.Type {
	case "quilt":
		return run + "[ -f quilt-server-launch.jar ] || \"$J\" -jar installer.jar install server " + version +
			" --download-server --install-dir=. || exit 1\nexec \"$J\" $M -jar quilt-server-launch.jar nogui\n"
	case "forge", "neoforge":
		return run + `if [ ! -f .installed ]; then "$J" -jar installer.jar --installServer || exit 1; touch .installed; fi
A=$(find libraries/net -name unix_args.txt 2>/dev/null | head -n 1)
[ -z "$A" ] || exec "$J" $M "@$A" nogui
F=$(ls forge-*.jar 2>/dev/null | grep -v installer | head -n 1)
[ -n "$F" ] || { echo "installation produced no server file"; exit 1; }
exec "$J" $M -jar "$F" nogui
`
	}
	return run + "exec \"$J\" $M -jar server.jar nogui\n"
}

func getJSON(ctx context.Context, agent, address string, v any) error {
	b, err := fetch(ctx, agent, address, 8<<20)
	if err == nil {
		err = json.Unmarshal(b, v)
	}
	return err
}

type mojangVersions struct {
	Versions []struct{ ID, Type, URL string }
}

// versions lists Minecraft releases for the version box.
func (s *Server) versions(w http.ResponseWriter, r *http.Request, _ ctx) {
	var list mojangVersions
	if err := getJSON(r.Context(), s.Cfg.UserAgent, mojangList, &list); err != nil {
		writeErr(w, 502, "could not read Mojang's version list")
		return
	}
	out := []string{}
	newer := true
	for _, v := range list.Versions {
		// releases, plus the test versions newer than the latest release
		if v.Type == "release" || v.Type == "snapshot" && newer {
			newer = newer && v.Type != "release"
			out = append(out, v.ID)
		}
	}
	writeJSON(w, 200, out)
}

// Fabric Meta publishes no checksum for its generated server launcher jar
// (checked December 2026: /server/jar has no digest header, and .sha1, .sha256,
// .md5 and .asc next to it answer 404). The jar itself records what it was built
// for, so check that it is a readable zip with the expected main class and the
// requested game version, loader version and installer version inside it.
func verifyFabricJar(data []byte, version, loader, installer string) error {
	z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return err
	}
	read := func(name string) (string, error) {
		f, err := z.Open(name)
		if err != nil {
			return "", err
		}
		defer f.Close()
		b, err := io.ReadAll(io.LimitReader(f, 64<<10))
		return string(b), err
	}
	manifest, err := read("META-INF/MANIFEST.MF")
	if err != nil {
		return err
	}
	mainClass, title, implVersion := "", "", ""
	for _, line := range strings.Split(strings.ReplaceAll(manifest, "\r\n", "\n"), "\n") {
		key, value, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		switch strings.TrimSpace(key) {
		case "Main-Class":
			mainClass = strings.TrimSpace(value)
		case "Implementation-Title":
			title = strings.TrimSpace(value)
		case "Implementation-Version":
			implVersion = strings.TrimSpace(value)
		}
	}
	if mainClass != "net.fabricmc.installer.ServerLauncher" || title != "FabricInstaller" || implVersion != installer {
		return errors.New("unexpected Fabric manifest")
	}
	props, err := read("install.properties")
	if err != nil {
		return err
	}
	got := map[string]string{}
	for _, line := range strings.Split(strings.ReplaceAll(props, "\r\n", "\n"), "\n") {
		if k, v, ok := strings.Cut(strings.TrimSpace(line), "="); ok {
			got[k] = v
		}
	}
	if got["game-version"] != version || got["fabric-loader-version"] != loader {
		return errors.New("unexpected Fabric install.properties")
	}
	return nil
}

// prepare finds the Java to use and downloads the server (or its installer) from the official source.
func (s *Server) prepare(ctx context.Context, kind, version string) (serverFile, error) {
	var none serverFile
	agent := s.Cfg.UserAgent
	var list mojangVersions
	if getJSON(ctx, agent, mojangList, &list) != nil {
		return none, errors.New("could not read Mojang's version list")
	}
	address := ""
	for _, v := range list.Versions {
		if v.ID == version {
			address = v.URL
		}
	}
	if address == "" {
		return none, fmt.Errorf("Minecraft %s does not exist", version)
	}
	var info struct {
		JavaVersion struct{ MajorVersion int }
		Downloads   struct{ Server struct{ URL, SHA1 string } }
	}
	if getJSON(ctx, agent, address, &info) != nil {
		return none, errors.New("could not read the version details")
	}
	java, err := pickJava(info.JavaVersion.MajorVersion)
	if err != nil {
		return none, err
	}
	no := fmt.Errorf("%s has no release for Minecraft %s", kind, version)
	d := serverFile{name: "server.jar", java: java}
	link, sum := "", ""
	fabricLoader, fabricInstaller := "", ""
	var check hash.Hash
	switch kind {
	case "vanilla":
		link, sum, check = info.Downloads.Server.URL, info.Downloads.Server.SHA1, sha1.New()
	case "paper":
		var builds []struct {
			Channel   string
			Downloads map[string]struct {
				URL       string
				Checksums struct{ SHA256 string }
			}
		}
		if getJSON(ctx, agent, paperAPI+"/versions/"+url.PathEscape(version)+"/builds", &builds) != nil {
			return none, no
		}
		for _, b := range builds { // newest first
			if f, ok := b.Downloads["server:default"]; ok && b.Channel == "STABLE" {
				link, sum, check = f.URL, f.Checksums.SHA256, sha256.New()
				break
			}
		}
	case "fabric":
		var loaders []struct {
			Loader struct {
				Version string
				Stable  bool
			}
		}
		var installers []struct {
			Version string
			Stable  bool
		}
		if getJSON(ctx, agent, fabricMeta+"/loader/"+url.PathEscape(version), &loaders) != nil || getJSON(ctx, agent, fabricMeta+"/installer", &installers) != nil {
			return none, no
		}
		loader, installer := "", ""
		for _, l := range loaders {
			if l.Loader.Stable && loader == "" {
				loader = l.Loader.Version
			}
		}
		for _, i := range installers {
			if i.Stable && installer == "" {
				installer = i.Version
			}
		}
		if loader != "" && installer != "" {
			link = fabricMeta + "/loader/" + url.PathEscape(version) + "/" + url.PathEscape(loader) + "/" + url.PathEscape(installer) + "/server/jar"
			fabricLoader, fabricInstaller = loader, installer
		}
	case "quilt":
		var loaders []any
		var installers []struct{ URL string }
		if getJSON(ctx, agent, quiltMeta+"/loader/"+url.PathEscape(version), &loaders) != nil || len(loaders) == 0 ||
			getJSON(ctx, agent, quiltMeta+"/installer", &installers) != nil || len(installers) == 0 {
			return none, no
		}
		d.name, link = "installer.jar", installers[0].URL
	case "forge":
		var promos struct{ Promos map[string]string }
		if getJSON(ctx, agent, forgePromos, &promos) != nil {
			return none, no
		}
		build := promos.Promos[version+"-recommended"]
		if build == "" {
			build = promos.Promos[version+"-latest"]
		}
		if build != "" {
			d.name = "installer.jar"
			full := url.PathEscape(version + "-" + build)
			link = forgeMaven + "/" + full + "/forge-" + full + "-installer.jar"
			// Some old releases repeat the Minecraft version at the end.
			if d.path, _, err = fetchToFile(ctx, agent, link, s.Cfg.DataDir, 128<<20, nil); err != nil {
				d.path = ""
				full += "-" + url.PathEscape(version)
				link = forgeMaven + "/" + full + "/forge-" + full + "-installer.jar"
			}
		}
	case "neoforge":
		var all struct{ Versions []string }
		if getJSON(ctx, agent, neoList, &all) != nil {
			return none, no
		}
		if v := neoVersion(version, all.Versions); v != "" {
			d.name, link = "installer.jar", neoMaven+"/"+url.PathEscape(v)+"/neoforge-"+url.PathEscape(v)+"-installer.jar"
		}
	}
	if link == "" {
		return none, no
	}
	if !trustedLink(link) {
		d.cleanup()
		return none, fmt.Errorf("refusing to download %s from an unknown address", kind)
	}
	if d.path == "" {
		if d.path, _, err = fetchToFile(ctx, agent, link, s.Cfg.DataDir, 128<<20, check); err != nil {
			return none, fmt.Errorf("could not download %s", kind)
		}
	}
	sig := make([]byte, 4)
	f, err := os.Open(d.path)
	if err != nil {
		d.cleanup()
		return none, fmt.Errorf("could not download %s", kind)
	}
	n, _ := io.ReadFull(f, sig)
	f.Close()
	if n < 4 || string(sig[:2]) != "PK" {
		d.cleanup()
		return none, fmt.Errorf("could not download %s", kind)
	}
	if kind == "fabric" {
		f, ferr := os.Open(d.path)
		var b []byte
		if ferr == nil {
			b, ferr = io.ReadAll(io.LimitReader(f, 16<<20))
			f.Close()
		}
		if ferr != nil || verifyFabricJar(b, version, fabricLoader, fabricInstaller) != nil {
			d.cleanup()
			return none, errors.New("could not verify the Fabric download")
		}
	}
	// These publish a checksum file next to each installer. Fabric Meta builds
	// its launcher jar on request and publishes no checksum, so verifyFabricJar
	// checks the requested game, loader and installer inside the jar instead.
	if kind == "quilt" || kind == "forge" || kind == "neoforge" {
		b, ferr := fetch(ctx, agent, link+".sha1", 1<<10)
		f := strings.Fields(string(b))
		if ferr != nil || len(f) == 0 {
			d.cleanup()
			return none, fmt.Errorf("could not verify the %s download", kind)
		}
		sum, check = f[0], sha1.New()
		if err := hashFile(d.path, check); err != nil {
			d.cleanup()
			return none, fmt.Errorf("could not verify the %s download", kind)
		}
	}
	if check != nil && !strings.EqualFold(hex.EncodeToString(check.Sum(nil)), sum) {
		d.cleanup()
		return none, errors.New("the download is damaged (checksum does not match)")
	}
	if kind == "vanilla" {
		if _, fix := log4jFix(version); fix != "" {
			if d.extraName, d.extra, err = log4jFile(ctx, agent, fix); err != nil {
				d.cleanup()
				return none, err
			}
		}
	}
	return d, nil
}

// neoVersion picks the newest NeoForge build for a Minecraft version, preferring stable ones.
// 1.21.1 -> 21.1.x, 1.21 -> 21.0.x, 26.1 -> 26.1.0.x, 26.1.2 -> 26.1.2.x.
func neoVersion(mcVersion string, all []string) string {
	parts := strings.Split(mcVersion, ".")
	if parts[0] == "1" {
		parts = parts[1:]
		if len(parts) == 1 {
			parts = append(parts, "0")
		}
	} else if len(parts) == 2 {
		parts = append(parts, "0")
	}
	prefix := strings.Join(parts, ".") + "."
	stable, beta := "", ""
	for _, v := range all { // oldest first
		switch {
		case !strings.HasPrefix(v, prefix) || strings.Contains(v, "alpha") || strings.Contains(v, "+"):
		case strings.Contains(v, "-"):
			beta = v
		default:
			stable = v
		}
	}
	if stable != "" {
		return stable
	}
	return beta
}

// chooseJava replaces the automatic Java with one the owner picked.
func chooseJava(d serverFile, major int) (serverFile, error) {
	if major == 0 {
		return d, nil
	}
	p := javaList()[major]
	if p == "" {
		return d, fmt.Errorf("Java %d is not installed", major)
	}
	d.java = p
	return d, nil
}

// ensureRCON turns RCON on so the panel can read TPS, players and inventories. The game
// port's firewall rules do not include the RCON port, so it stays closed to the internet.
// The RCON port is chosen from the game port plus 10000, skipping ports already used by
// another panel server or another program on this machine.
func (s *Server) ensureRCON(dir string, all []config.Instance, extra ...int) error {
	props, err := mc.ReadProperties(dir)
	if err != nil {
		return err
	}
	if props["enable-rcon"] == "true" && props["rcon.password"] != "" {
		return nil
	}
	path := filepath.Join(dir, "server.properties")
	if st, err := os.Lstat(path); err != nil || !st.Mode().IsRegular() {
		return errors.New("server.properties is not a regular file")
	}
	old, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	secret := make([]byte, 24)
	if _, err := rand.Read(secret); err != nil {
		return err
	}
	avoid := map[int]bool{25565: true}
	for _, p := range extra {
		avoid[p] = true
	}
	own, _ := filepath.Abs(dir)
	for _, other := range all {
		otherDir, _ := filepath.Abs(other.Dir)
		if otherDir == own {
			continue
		}
		avoid[mc.ServerPort(other.Dir)] = true
		if op, err := mc.ReadProperties(other.Dir); err == nil {
			if n, err := strconv.Atoi(op["rcon.port"]); err == nil && n > 0 {
				avoid[n] = true
			}
		}
	}
	preferred := mc.ServerPort(dir) + 10000
	if preferred > 65535 {
		preferred -= 20000
	}
	if preferred < 1024 {
		preferred = 25575
	}
	port := 0
	for off := 0; off < 20000; off++ {
		p := preferred + off
		if p > 65535 {
			p = 1024 + (p-65536)%(65535-1024+1)
		}
		if avoid[p] {
			continue
		}
		ln, err := net.Listen("tcp", "127.0.0.1:"+strconv.Itoa(p))
		if err != nil {
			continue
		}
		_ = ln.Close()
		port = p
		break
	}
	if port == 0 {
		return errors.New("could not find a free RCON port")
	}
	keep := []string{}
	for _, line := range strings.Split(strings.TrimRight(string(old), "\n"), "\n") {
		key, _, _ := strings.Cut(line, "=")
		switch strings.TrimSpace(key) {
		case "enable-rcon", "rcon.password", "rcon.port", "broadcast-rcon-to-ops":
		default:
			keep = append(keep, line)
		}
	}
	keep = append(keep, "enable-rcon=true", "rcon.password="+hex.EncodeToString(secret), "rcon.port="+strconv.Itoa(port), "broadcast-rcon-to-ops=false")
	tmp, err := os.CreateTemp(dir, ".properties-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.WriteString(strings.Join(keep, "\n") + "\n")
	if err == nil {
		err = tmp.Chmod(0o660)
	}
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

// writeServerFiles fills a folder that was just created, so no file can already exist.
func (s *Server) writeServerFiles(i config.Instance, in installReq, d serverFile) error {
	defer d.cleanup()
	if d.path == "" {
		return errors.New("the server download is missing")
	}
	// The server runs as another user in the folder's group, so it needs group write.
	addons := "mods"
	if in.Type == "paper" {
		addons = "plugins"
	}
	for _, dir := range []string{i.Dir, filepath.Join(i.Dir, "logs"), filepath.Join(i.Dir, addons)} {
		if err := os.Mkdir(dir, 0o770); err != nil && !os.IsExist(err) {
			return err
		}
		if err := os.Chmod(dir, 0o770|os.ModeSetgid); err != nil {
			return err
		}
	}
	if err := copyFile660(d.path, filepath.Join(i.Dir, d.name)); err != nil {
		return err
	}
	files := map[string][]byte{
		"eula.txt":          []byte("# Accepted by the owner in mcpanel\neula=true\n"),
		"server.properties": []byte(fmt.Sprintf("server-port=%d\nmotd=A new mcpanel server\nwhite-list=true\nenforce-whitelist=true\n", in.Port)),
		"start.sh":          []byte(startScript(in, i.MCVersion, d.java)),
	}
	if d.extraName != "" {
		files[d.extraName] = d.extra
	}
	for name, content := range files {
		p := filepath.Join(i.Dir, name)
		if err := os.WriteFile(p, content, 0o660); err != nil {
			return err
		}
		if err := os.Chmod(p, 0o660); err != nil {
			return err
		}
	}
	return s.ensureRCON(i.Dir, append(append([]config.Instance{}, s.Cfg.Instances...), s.managed...), in.Port)
}
