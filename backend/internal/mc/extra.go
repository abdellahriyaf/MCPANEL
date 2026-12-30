package mc

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// ---- mods on disk ----

type ModFile struct {
	Name string `json:"name"`
	Size int64  `json:"size"`
}

var jarRe = regexp.MustCompile(`^[A-Za-z0-9_+(\[][A-Za-z0-9._+()\[\]@ -]{0,119}\.jar$`)

func ValidJarName(n string) bool { return jarRe.MatchString(n) }

func ListMods(dir string) ([]ModFile, error) { return ListJars(dir, "mods") }

// ListJars lists only regular .jar files in a known profile directory.
func ListJars(dir, subdir string) ([]ModFile, error) {
	if subdir == "" {
		return nil, errors.New("profile does not define a mod or plugin directory")
	}
	p, err := SafeJoin(dir, subdir)
	if err != nil {
		return nil, err
	}
	es, err := os.ReadDir(p)
	if err != nil {
		if os.IsNotExist(err) {
			return []ModFile{}, nil
		}
		return nil, err
	}
	out := []ModFile{}
	for _, e := range es {
		fi, err := e.Info()
		if err == nil && fi.Mode().IsRegular() && ValidJarName(strings.TrimSuffix(e.Name(), ".disabled")) {
			out = append(out, ModFile{e.Name(), fi.Size()})
		}
	}
	sort.Slice(out, func(i, j int) bool { return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name) })
	return out, nil
}

func RemoveMod(dir, name string) error { return RemoveJarFrom(dir, "mods", name) }

// RemoveJarFrom removes one strictly named jar from a profile-selected directory.
func RemoveJarFrom(dir, subdir, name string) error {
	if subdir == "" || !ValidJarName(strings.TrimSuffix(name, ".disabled")) {
		return errors.New("invalid jar file name or unsupported directory")
	}
	p, err := SafeJoin(dir, filepath.Join(subdir, name))
	if err != nil {
		return err
	}
	parent, err := filepath.EvalSymlinks(filepath.Dir(p))
	if err != nil {
		return errors.New("mod or plugin file not found")
	}
	d, err := OpenDir(parent)
	if err != nil {
		return err
	}
	defer d.Close()
	p = d.Name() + "/" + name
	fi, err := os.Lstat(p)
	if err != nil || !fi.Mode().IsRegular() {
		return errors.New("mod or plugin file not found")
	}
	return os.Remove(p)
}

// ToggleJar turns a mod or plugin off (adds ".disabled") or on again. It never replaces a file.
func ToggleJar(dir, subdir, name string) error {
	if subdir == "" || !ValidJarName(strings.TrimSuffix(name, ".disabled")) {
		return errors.New("invalid jar file name or unsupported directory")
	}
	p, err := SafeJoin(dir, subdir)
	if err != nil {
		return err
	}
	parent, err := filepath.EvalSymlinks(p)
	if err != nil {
		return errors.New("mod or plugin file not found")
	}
	d, err := OpenDir(parent)
	if err != nil {
		return err
	}
	defer d.Close()
	from := d.Name() + "/" + name
	to := d.Name() + "/" + strings.TrimSuffix(name, ".disabled")
	if to == from {
		to += ".disabled"
	}
	if fi, err := os.Lstat(from); err != nil || !fi.Mode().IsRegular() {
		return errors.New("mod or plugin file not found")
	}
	if _, err := os.Lstat(to); !os.IsNotExist(err) {
		return errors.New("a file with the other name already exists")
	}
	return os.Rename(from, to)
}

// ModsDir returns the confined mods directory path.
func ModsDir(dir string) (string, error) { return ModsDirAt(dir, "mods") }

// ModsDirAt returns a confined profile-selected mods or plugins directory path.
func ModsDirAt(dir, subdir string) (string, error) {
	if subdir == "" {
		return "", errors.New("profile does not define a mod or plugin directory")
	}
	return SafeJoin(dir, subdir)
}

// ---- players ----

type Ping struct {
	Online  int      `json:"online"`
	Max     int      `json:"max"`
	Version string   `json:"version"`
	Sample  []string `json:"sample"`
	MOTD    string   `json:"motd"`
}

func putVarint(b *bytes.Buffer, v int) {
	u := uint32(v)
	for u >= 0x80 {
		b.WriteByte(byte(u) | 0x80)
		u >>= 7
	}
	b.WriteByte(byte(u))
}

func readVarint(r io.ByteReader) (int, error) {
	var n, shift uint
	for i := 0; i < 5; i++ {
		c, err := r.ReadByte()
		if err != nil {
			return 0, err
		}
		n |= uint(c&0x7f) << shift
		if c&0x80 == 0 {
			return int(n), nil
		}
		shift += 7
	}
	return 0, errors.New("varint too long")
}

func packet(id int, body []byte) []byte {
	var in bytes.Buffer
	putVarint(&in, id)
	in.Write(body)
	var out bytes.Buffer
	putVarint(&out, in.Len())
	out.Write(in.Bytes())
	return out.Bytes()
}

// PingServer speaks the Minecraft Server List Ping protocol (read-only, no login).
func PingServer(ctx context.Context, host string, port int) (*Ping, error) {
	d := net.Dialer{Timeout: 3 * time.Second}
	c, err := d.DialContext(ctx, "tcp", net.JoinHostPort(host, strconv.Itoa(port)))
	if err != nil {
		return nil, err
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(4 * time.Second))
	var hs bytes.Buffer
	putVarint(&hs, 767)
	putVarint(&hs, len(host))
	hs.WriteString(host)
	hs.Write([]byte{byte(port >> 8), byte(port)})
	putVarint(&hs, 1)
	if _, err := c.Write(append(packet(0, hs.Bytes()), packet(0, nil)...)); err != nil {
		return nil, err
	}
	br := &byteReader{c}
	ln, err := readVarint(br)
	if err != nil || ln < 2 || ln > 1<<20 {
		return nil, errors.New("bad status reply")
	}
	buf := make([]byte, ln)
	if _, err := io.ReadFull(c, buf); err != nil {
		return nil, err
	}
	r := bytes.NewReader(buf)
	if id, err := readVarint(r); err != nil || id != 0 {
		return nil, errors.New("bad status reply")
	}
	sl, err := readVarint(r)
	if err != nil || sl < 0 || sl > r.Len() {
		return nil, errors.New("bad status reply")
	}
	js := make([]byte, sl)
	io.ReadFull(r, js)
	return ParseStatus(js)
}

type byteReader struct{ c net.Conn }

func (b *byteReader) ReadByte() (byte, error) {
	var x [1]byte
	_, err := io.ReadFull(b.c, x[:])
	return x[0], err
}

func ParseStatus(js []byte) (*Ping, error) {
	var s struct {
		Version struct{ Name string } `json:"version"`
		Players struct {
			Max, Online int
			Sample      []struct{ Name string }
		} `json:"players"`
		Description json.RawMessage `json:"description"`
	}
	if err := json.Unmarshal(js, &s); err != nil {
		return nil, err
	}
	p := &Ping{Online: s.Players.Online, Max: s.Players.Max, Version: s.Version.Name, Sample: []string{}}
	for _, x := range s.Players.Sample {
		p.Sample = append(p.Sample, x.Name)
	}
	var str string
	if json.Unmarshal(s.Description, &str) == nil {
		p.MOTD = str
	} else {
		var o struct{ Text string }
		json.Unmarshal(s.Description, &o)
		p.MOTD = o.Text
	}
	return p, nil
}

// ServerPort reads server-port from server.properties (default 25565).
func ServerPort(dir string) int {
	if m, err := ReadProperties(dir); err == nil {
		if n, err := strconv.Atoi(m["server-port"]); err == nil && n > 0 && n < 65536 {
			return n
		}
	}
	return 25565
}

type Person struct {
	Name string `json:"name"`
	UUID string `json:"uuid,omitempty"`
}

// NamedList reads the names out of whitelist.json / ops.json / usercache.json (read-only).
func NamedList(dir, file string) []Person {
	out := []Person{}
	f, _, err := openRegular(dir, file, os.O_RDONLY)
	if err != nil {
		return out
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, (4<<20)+1))
	if err != nil || len(b) > 4<<20 {
		return out
	}
	var l []Person
	if json.Unmarshal(b, &l) != nil {
		return out
	}
	seen := map[string]bool{}
	for _, x := range l {
		if x.Name != "" && len(x.Name) <= 32 && !seen[x.Name] {
			seen[x.Name] = true
			if !UUIDRe.MatchString(x.UUID) {
				x.UUID = ""
			}
			out = append(out, x)
		}
	}
	sort.Slice(out, func(i, j int) bool { return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name) })
	return out
}

// ---- live log ----

// Follow polls the log file once per second and calls emit with new lines until ctx ends.
// Nothing runs unless a viewer is connected.
func Follow(ctx context.Context, root, rel string, emit func([]string) bool) error {
	p, err := SafeJoin(root, rel)
	if err != nil {
		return err
	}
	f, _, err := openRegular(root, rel, os.O_RDONLY)
	if err != nil {
		return err
	}
	defer func() { f.Close() }()
	pos, _ := f.Seek(0, io.SeekEnd)
	var partial string
	t := time.NewTicker(time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-t.C:
		}
		fi, err := os.Stat(p)
		if err != nil {
			continue
		}
		if fi.Size() < pos { // rotated or truncated: reopen without following a replacement symlink
			f.Close()
			if f, _, err = openRegular(root, rel, os.O_RDONLY); err != nil {
				return err
			}
			pos, partial = 0, ""
		}
		if fi.Size() == pos {
			continue
		}
		n := fi.Size() - pos
		if n > 256<<10 {
			f.Seek(fi.Size()-256<<10, io.SeekStart)
			n = 256 << 10
		} else {
			f.Seek(pos, io.SeekStart)
		}
		buf := make([]byte, n)
		m, _ := io.ReadFull(f, buf)
		pos = fi.Size()
		parts := strings.Split(partial+string(buf[:m]), "\n")
		partial = parts[len(parts)-1]
		if len(partial) > 64<<10 {
			partial = ""
		}
		var lines []string
		for _, l := range parts[:len(parts)-1] {
			lines = append(lines, strings.TrimRight(l, "\r"))
		}
		if len(lines) > 0 && !emit(lines) {
			return nil
		}
	}
}

var _ = filepath.Join
