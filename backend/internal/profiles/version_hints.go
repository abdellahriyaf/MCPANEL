package profiles

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"mcpanel/internal/mcversion"
)

// How the Minecraft version is chosen, most trusted first:
//  1. the active world's level.dat DataVersion (the save itself);
//  2. version folders on disk (Paper's versions/<v>/ and Forge's library folder);
//  3. the running server's reply to a server-list ping, never on port 25565;
//  4. version.json, a startup log line, then a server jar filename.
// An owner override is applied after this and always wins.

func detectVersion(dir string) (string, string) {
	if version, note, found := detectWorldVersion(dir); found {
		if version == "" {
			return "", note // save number unknown or newer: do not fall back to guesses
		}
		if other, _ := detectVersionFiles(dir); other != "" && other != version {
			note += " The file markers say " + other + ", but the world save wins."
		}
		return version, note
	}
	if version, note := detectFolderVersion(dir); version != "" {
		if other, _ := detectVersionFiles(dir); other != "" && other != version {
			note += " The file markers say " + other + ", but the folder name wins."
		}
		return version, note
	}
	if version, note := detectReplyVersion(dir); version != "" {
		if other, _ := detectVersionFiles(dir); other != "" && other != version {
			note += " The file markers say " + other + ", but the server's reply wins."
		}
		return version, note
	}
	return detectVersionFiles(dir)
}

func propertyValue(b []byte, key string) string {
	for _, line := range strings.Split(string(b), "\n") {
		line = strings.TrimRight(line, "\r")
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if ok && strings.TrimSpace(k) == key {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func activeLevelName(dir string) string {
	if b, ok := readSafeFile(dir, "server.properties", 256<<10); ok {
		if name := propertyValue(b, "level-name"); name != "" {
			return name
		}
	}
	return "world"
}

// detectWorldVersion reads DataVersion from the active world's level.dat.
func detectWorldVersion(dir string) (string, string, bool) {
	rel := filepath.Join(activeLevelName(dir), "level.dat")
	b, ok := readSafeFile(dir, rel, maxLevelDatBytes)
	if !ok {
		return "", "", false
	}
	dv, ok := readLevelDataVersion(b)
	if !ok || dv <= 0 {
		return "", "", false
	}
	if version, known := mcversion.FromDataVersion(dv); known {
		return version, fmt.Sprintf("Minecraft version read from the world save (save number %d).", dv), true
	}
	if mcversion.NewerDataVersion(dv) {
		return "", fmt.Sprintf("The world save was made by a Minecraft version newer than this panel knows (save number %d); set the server's Minecraft version before changing version-specific things.", dv), true
	}
	return "", fmt.Sprintf("The panel does not know what Minecraft version made this world save (save number %d; it may be a snapshot, pre-release or a release outside 1.12 to 26.4.1); set the server's Minecraft version before changing version-specific things.", dv), true
}

// detectFolderVersion looks for version names in folders that loaders and
// server software keep on disk. Two different versions there are ambiguous.
func detectFolderVersion(dir string) (string, string) {
	found := map[string]string{}
	add := func(v, where string) {
		if validVersion(v) {
			if _, ok := found[v]; !ok {
				found[v] = where
			}
		}
	}
	// Lstat rather than the directory entry type: a symlinked folder is skipped.
	realDir := func(parent, name string) bool {
		st, err := os.Lstat(filepath.Join(parent, name))
		return err == nil && st.IsDir() && st.Mode()&os.ModeSymlink == 0
	}
	if safeDirectory(dir, "versions") {
		versionsDir := filepath.Join(dir, "versions")
		entries, _ := os.ReadDir(versionsDir)
		for _, e := range entries {
			if realDir(versionsDir, e.Name()) {
				add(e.Name(), "versions/"+e.Name())
			}
		}
	}
	if safeDirectory(dir, "libraries/net/minecraftforge/forge") {
		forgeDir := filepath.Join(dir, "libraries/net/minecraftforge/forge")
		entries, _ := os.ReadDir(forgeDir)
		for _, e := range entries {
			if !realDir(forgeDir, e.Name()) {
				continue
			}
			if i := strings.IndexByte(e.Name(), '-'); i > 0 {
				add(e.Name()[:i], "libraries/net/minecraftforge/forge/"+e.Name())
			}
		}
	}
	if len(found) == 1 {
		for v, where := range found {
			return v, "Minecraft version read from a folder on disk (" + where + ")."
		}
	}
	return "", ""
}

// detectReplyVersion asks a running server on loopback what version it reports.
// It never contacts port 25565, which belongs to a live server outside the panel.
func detectReplyVersion(dir string) (string, string) {
	b, ok := readSafeFile(dir, "server.properties", 256<<10)
	if !ok {
		return "", ""
	}
	port, err := strconv.Atoi(propertyValue(b, "server-port"))
	if err != nil || port < 1 || port > 65535 || port == 25565 {
		return "", ""
	}
	host := "127.0.0.1"
	if ip := net.ParseIP(propertyValue(b, "server-ip")); ip != nil && ip.IsLoopback() {
		host = ip.String()
	}
	version := pingServerVersion(host, port)
	if version == "" {
		return "", ""
	}
	return version, "Minecraft version read from the running server's reply."
}

func protoVarint(b *bytes.Buffer, v int) {
	u := uint32(v)
	for u >= 0x80 {
		b.WriteByte(byte(u) | 0x80)
		u >>= 7
	}
	b.WriteByte(byte(u))
}

func protoString(b *bytes.Buffer, s string) {
	protoVarint(b, len(s))
	b.WriteString(s)
}

func protoFrame(body []byte) []byte {
	var out bytes.Buffer
	protoVarint(&out, len(body))
	out.Write(body)
	return out.Bytes()
}

func readProtoVarint(r io.ByteReader) (int, error) {
	var n uint
	for i := 0; i < 5; i++ {
		c, err := r.ReadByte()
		if err != nil {
			return 0, err
		}
		n |= uint(c&0x7f) << (7 * i)
		if c&0x80 == 0 {
			return int(n), nil
		}
	}
	return 0, fmt.Errorf("varint too long")
}

func pingServerVersion(host string, port int) string {
	conn, err := net.DialTimeout("tcp", net.JoinHostPort(host, strconv.Itoa(port)), 200*time.Millisecond)
	if err != nil {
		return ""
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(600 * time.Millisecond))
	var hs bytes.Buffer
	protoVarint(&hs, 0x00)
	protoVarint(&hs, 767)
	protoString(&hs, host)
	hs.WriteByte(byte(port >> 8))
	hs.WriteByte(byte(port))
	protoVarint(&hs, 1)
	req := append(protoFrame(hs.Bytes()), protoFrame([]byte{0x00})...)
	if _, err := conn.Write(req); err != nil {
		return ""
	}
	br := bufio.NewReader(io.LimitReader(conn, 1<<20))
	ln, err := readProtoVarint(br)
	if err != nil || ln < 2 || ln > 1<<20 {
		return ""
	}
	body := make([]byte, ln)
	if _, err := io.ReadFull(br, body); err != nil {
		return ""
	}
	return parseStatusReply(body)
}

// parseStatusReply reads a Minecraft server-list status packet body
// (packet id 0, then a JSON string) and returns the version name found in it.
func parseStatusReply(body []byte) string {
	r := bytes.NewReader(body)
	if id, err := readProtoVarint(r); err != nil || id != 0 {
		return ""
	}
	sl, err := readProtoVarint(r)
	if err != nil || sl < 0 || sl > r.Len() {
		return ""
	}
	js := make([]byte, sl)
	if _, err := io.ReadFull(r, js); err != nil {
		return ""
	}
	var status struct {
		Version struct {
			Name string `json:"name"`
		} `json:"version"`
	}
	if json.Unmarshal(js, &status) != nil {
		return ""
	}
	return firstVersion(status.Version.Name)
}
