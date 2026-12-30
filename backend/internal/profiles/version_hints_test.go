package profiles

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Tiny NBT writer used only to build level.dat test fixtures.
type nbtBuf struct{ bytes.Buffer }

func (b *nbtBuf) u16(v uint16) {
	var x [2]byte
	binary.BigEndian.PutUint16(x[:], v)
	b.Write(x[:])
}
func (b *nbtBuf) u32(v uint32) {
	var x [4]byte
	binary.BigEndian.PutUint32(x[:], v)
	b.Write(x[:])
}
func (b *nbtBuf) u64(v uint64) {
	var x [8]byte
	binary.BigEndian.PutUint64(x[:], v)
	b.Write(x[:])
}
func (b *nbtBuf) name(s string) {
	b.u16(uint16(len(s)))
	b.WriteString(s)
}
func (b *nbtBuf) strTag(name, val string) {
	b.WriteByte(8)
	b.name(name)
	b.u16(uint16(len(val)))
	b.WriteString(val)
}
func (b *nbtBuf) intTag(name string, v int32) {
	b.WriteByte(3)
	b.name(name)
	b.u32(uint32(v))
}
func (b *nbtBuf) longTag(name string, v int64) {
	b.WriteByte(4)
	b.name(name)
	b.u64(uint64(v))
}
func (b *nbtBuf) byteTag(name string, v byte) {
	b.WriteByte(1)
	b.name(name)
	b.WriteByte(v)
}
func (b *nbtBuf) shortTag(name string, v uint16) {
	b.WriteByte(2)
	b.name(name)
	b.u16(v)
}
func (b *nbtBuf) floatTag(name string) {
	b.WriteByte(5)
	b.name(name)
	b.u32(0x3f800000)
}
func (b *nbtBuf) doubleTag(name string) {
	b.WriteByte(6)
	b.name(name)
	b.u64(0x3ff0000000000000)
}
func (b *nbtBuf) byteArrayTag(name string, n int) {
	b.WriteByte(7)
	b.name(name)
	b.u32(uint32(n))
	for i := 0; i < n; i++ {
		b.WriteByte(byte(i))
	}
}
func (b *nbtBuf) intArrayTag(name string) {
	b.WriteByte(11)
	b.name(name)
	b.u32(2)
	b.u32(7)
	b.u32(9)
}
func (b *nbtBuf) longArrayTag(name string) {
	b.WriteByte(12)
	b.name(name)
	b.u32(1)
	b.u64(123456789)
}
func (b *nbtBuf) listOfCompounds(name string) {
	b.WriteByte(9)
	b.name(name)
	b.WriteByte(10)
	b.u32(1)
	b.intTag("x", 5)
	b.WriteByte(0)
}
func (b *nbtBuf) nested(name string, body func(*nbtBuf)) {
	b.WriteByte(10)
	b.name(name)
	body(b)
	b.WriteByte(0)
}

func levelDatBytes(dvTag func(*nbtBuf), extraRoot func(*nbtBuf), dataBody func(*nbtBuf)) []byte {
	var b nbtBuf
	b.WriteByte(10)
	b.name("")
	extraRoot(&b)
	b.nested("Data", func(b *nbtBuf) {
		b.longTag("LastPlayed", 1700000000000)
		b.strTag("LevelName", "world")
		b.nested("GameRules", func(b *nbtBuf) {
			b.strTag("doDaylightCycle", "true")
		})
		b.listOfCompounds("Player")
		if dvTag != nil {
			dvTag(b)
		}
		if dataBody != nil {
			dataBody(b)
		}
		b.byteTag("hardcore", 0)
	})
	b.WriteByte(0)
	return b.Bytes()
}

func gzipBytes(t *testing.T, raw []byte) []byte {
	t.Helper()
	var out bytes.Buffer
	zw := gzip.NewWriter(&out)
	if _, err := zw.Write(raw); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func writeFile(t *testing.T, dir, rel string, body []byte) {
	t.Helper()
	full := filepath.Join(dir, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, body, 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestReadLevelDataVersion(t *testing.T) {
	full := func() []byte {
		return levelDatBytes(
			func(b *nbtBuf) {
				b.byteTag("v", 1)
				b.shortTag("s", 2)
				b.intTag("i", 3)
				b.longTag("l", 4)
				b.floatTag("f")
				b.doubleTag("d")
				b.byteArrayTag("ba", 12)
				b.strTag("str", "hello")
				b.listOfCompounds("list")
				b.intArrayTag("ia")
				b.longArrayTag("la")
				b.nested("nest", func(b *nbtBuf) { b.intTag("n", 1) })
			},
			func(b *nbtBuf) {
				b.nested("Other", func(b *nbtBuf) {
					b.intTag("DataVersion", 9999)
					b.nested("Data", func(b *nbtBuf) { b.intTag("DataVersion", 8888) })
				})
			},
			func(b *nbtBuf) {
				// Top-level Data wins over the decoy nested earlier in the file.
				b.intTag("DataVersion", 3465)
			})
	}
	raw := full()
	if dv, ok := readLevelDataVersion(gzipBytes(t, raw)); !ok || dv != 3465 {
		t.Fatalf("gzip level.dat: dv=%d ok=%v, want 3465", dv, ok)
	}
	if dv, ok := readLevelDataVersion(raw); !ok || dv != 3465 {
		t.Fatalf("plain level.dat: dv=%d ok=%v, want 3465", dv, ok)
	}
	cases := map[string][]byte{
		"empty":          nil,
		"garbage":        []byte("not nbt at all"),
		"truncated gzip": gzipBytes(t, raw)[:20],
		"truncated nbt":  raw[:25], // cut before the Data compound is reached
		"wrong root":     {2, 0, 0, 0, 1},
		"root not compound": func() []byte {
			var b nbtBuf
			b.WriteByte(9)
			b.name("")
			b.WriteByte(3)
			b.u32(0)
			return b.Bytes()
		}(),
		"data version wrong type": levelDatBytes(func(b *nbtBuf) { b.strTag("DataVersion", "3465") }, func(*nbtBuf) {}, nil),
		"negative data version":   levelDatBytes(func(b *nbtBuf) { b.intTag("DataVersion", -1) }, func(*nbtBuf) {}, nil),
		"zero data version":       levelDatBytes(func(b *nbtBuf) { b.intTag("DataVersion", 0) }, func(*nbtBuf) {}, nil),
		"missing data version":    levelDatBytes(nil, func(*nbtBuf) {}, nil),
	}
	for name, b := range cases {
		if dv, ok := readLevelDataVersion(b); ok {
			t.Errorf("%s: accepted as DataVersion %d", name, dv)
		}
	}
	// A gzip file that expands beyond the decompressed limit is refused.
	huge := levelDatBytes(func(b *nbtBuf) { b.intTag("DataVersion", 3465) }, func(*nbtBuf) {}, func(b *nbtBuf) {
		b.byteArrayTag("padding", maxLevelNBTBytes+10)
	})
	if dv, ok := readLevelDataVersion(gzipBytes(t, huge)); ok {
		t.Fatalf("oversized level.dat accepted as %d", dv)
	}
}

func TestDetectionTrustOrder(t *testing.T) {
	t.Run("world save wins over folders, version.json, log and jar", func(t *testing.T) {
		dir := t.TempDir()
		writeFile(t, dir, "server.properties", []byte("level-name=myworld\r\nserver-port=25570\n"))
		writeFile(t, dir, "myworld/level.dat", gzipBytes(t, levelDatBytes(func(b *nbtBuf) { b.intTag("DataVersion", 3465) }, func(*nbtBuf) {}, nil)))
		writeFile(t, dir, "world/level.dat", gzipBytes(t, levelDatBytes(func(b *nbtBuf) { b.intTag("DataVersion", 1343) }, func(*nbtBuf) {}, nil)))
		writeFile(t, dir, "version.json", []byte(`{"id":"1.21.4"}`))
		writeFile(t, dir, "logs/latest.log", []byte("[main/INFO]: Starting minecraft server version 1.21.1\n"))
		writeFile(t, dir, "server-1.21.1.jar", []byte("x"))
		writeFile(t, dir, "server.jar", []byte("x"))
		if err := os.MkdirAll(filepath.Join(dir, "versions/1.21.4"), 0o755); err != nil {
			t.Fatal(err)
		}
		got, err := Detect(dir, "", "")
		if err != nil {
			t.Fatal(err)
		}
		if got.MinecraftVersion != "1.20.1" {
			t.Fatalf("version = %q, want 1.20.1; confidence %q", got.MinecraftVersion, got.Confidence)
		}
		if !strings.Contains(got.Confidence, "world save") || !strings.Contains(got.Confidence, "file markers say 1.21.4") {
			t.Fatalf("confidence = %q", got.Confidence)
		}
	})
	t.Run("default world folder when level-name is absent", func(t *testing.T) {
		dir := t.TempDir()
		writeFile(t, dir, "world/level.dat", gzipBytes(t, levelDatBytes(func(b *nbtBuf) { b.intTag("DataVersion", 4671) }, func(*nbtBuf) {}, nil)))
		version, note := detectVersion(dir)
		if version != "1.21.11" || !strings.Contains(note, "world save") {
			t.Fatalf("got %q %q", version, note)
		}
	})
	t.Run("newer save blocks fallback until the owner sets a version", func(t *testing.T) {
		dir := t.TempDir()
		writeFile(t, dir, "world/level.dat", gzipBytes(t, levelDatBytes(func(b *nbtBuf) { b.intTag("DataVersion", 5142) }, func(*nbtBuf) {}, nil)))
		writeFile(t, dir, "version.json", []byte(`{"id":"1.21.4"}`))
		writeFile(t, dir, "server.jar", []byte("x"))
		if err := os.MkdirAll(filepath.Join(dir, "versions/1.21.4"), 0o755); err != nil {
			t.Fatal(err)
		}
		got, err := Detect(dir, "", "")
		if err != nil {
			t.Fatal(err)
		}
		if got.MinecraftVersion != "" || !strings.Contains(got.Confidence, "newer than this panel knows") {
			t.Fatalf("newer save was not blocked: %+v", got)
		}
		if strings.Contains(got.Confidence, "version.json") || strings.Contains(got.Confidence, "folder on disk") {
			t.Fatalf("newer save fell back to a lower clue: %q", got.Confidence)
		}
		over, err := Detect(dir, "", "1.21.1")
		if err != nil {
			t.Fatal(err)
		}
		if over.MinecraftVersion != "1.21.1" || !strings.Contains(over.Confidence, "explicit owner configuration") {
			t.Fatalf("owner override did not win: %+v", over)
		}
	})
	t.Run("unknown save number blocks fallback", func(t *testing.T) {
		dir := t.TempDir()
		writeFile(t, dir, "world/level.dat", gzipBytes(t, levelDatBytes(func(b *nbtBuf) { b.intTag("DataVersion", 4000) }, func(*nbtBuf) {}, nil)))
		writeFile(t, dir, "version.json", []byte(`{"id":"1.21.4"}`))
		got, _ := Detect(dir, "", "")
		if got.MinecraftVersion != "" || !strings.Contains(got.Confidence, "save number 4000") {
			t.Fatalf("unknown save was not blocked: %+v", got)
		}
	})
	t.Run("damaged level.dat falls back to the file table", func(t *testing.T) {
		dir := t.TempDir()
		writeFile(t, dir, "world/level.dat", []byte("broken"))
		writeFile(t, dir, "version.json", []byte(`{"id":"1.20.1"}`))
		got, _ := Detect(dir, "", "")
		if got.MinecraftVersion != "1.20.1" || !strings.Contains(got.Confidence, "version.json") {
			t.Fatalf("damaged save did not fall back: %+v", got)
		}
	})
}

func TestDetectionVersionFileFallbackOrder(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "version.json", []byte(`{"id":"1.20.1"}`))
	writeFile(t, dir, "logs/latest.log", []byte("[main/INFO]: Starting minecraft server version 1.21.1\n"))
	writeFile(t, dir, "server-1.12.2.jar", []byte("x"))
	if v, note := detectVersion(dir); v != "1.20.1" || !strings.Contains(note, "version.json") {
		t.Fatalf("version.json must win: %q %q", v, note)
	}
	dir2 := t.TempDir()
	writeFile(t, dir2, "logs/latest.log", []byte("[main/INFO]: Starting minecraft server version 1.21.1\n"))
	writeFile(t, dir2, "server-1.12.2.jar", []byte("x"))
	if v, note := detectVersion(dir2); v != "1.21.1" || !strings.Contains(note, "startup log") {
		t.Fatalf("log must win over jar name: %q %q", v, note)
	}
	dir3 := t.TempDir()
	writeFile(t, dir3, "server-1.12.2.jar", []byte("x"))
	if v, note := detectVersion(dir3); v != "1.12.2" || !strings.Contains(note, "jar filename") {
		t.Fatalf("jar name fallback: %q %q", v, note)
	}
}

func TestDetectionFolderHints(t *testing.T) {
	t.Run("Paper versions folder", func(t *testing.T) {
		dir := t.TempDir()
		if err := os.MkdirAll(filepath.Join(dir, "versions/1.21.4"), 0o755); err != nil {
			t.Fatal(err)
		}
		writeFile(t, dir, "version.json", []byte(`{"id":"1.12.2"}`))
		writeFile(t, dir, "paper.jar", []byte("x"))
		got, _ := Detect(dir, "", "")
		if got.MinecraftVersion != "1.21.4" || !strings.Contains(got.Confidence, "folder on disk") || got.Profile.ID != "paper" {
			t.Fatalf("folder clue: %+v", got)
		}
	})
	t.Run("Forge library folder", func(t *testing.T) {
		dir := t.TempDir()
		if err := os.MkdirAll(filepath.Join(dir, "libraries/net/minecraftforge/forge/1.20.1-47.2.0"), 0o755); err != nil {
			t.Fatal(err)
		}
		got, _ := Detect(dir, "", "")
		if got.MinecraftVersion != "1.20.1" || got.Profile.ID != "forge" || !strings.Contains(got.Confidence, "libraries/net/minecraftforge/forge/1.20.1-47.2.0") {
			t.Fatalf("forge folder clue: %+v", got)
		}
	})
	t.Run("two different folders are ambiguous", func(t *testing.T) {
		dir := t.TempDir()
		for _, v := range []string{"1.21.4", "1.20.1"} {
			if err := os.MkdirAll(filepath.Join(dir, "versions", v), 0o755); err != nil {
				t.Fatal(err)
			}
		}
		writeFile(t, dir, "version.json", []byte(`{"id":"1.21.1"}`))
		if v, note := detectVersion(dir); v != "1.21.1" || !strings.Contains(note, "version.json") {
			t.Fatalf("ambiguous folders must be ignored: %q %q", v, note)
		}
	})
	t.Run("non-version folder names are ignored", func(t *testing.T) {
		dir := t.TempDir()
		if err := os.MkdirAll(filepath.Join(dir, "versions/paper-tools"), 0o755); err != nil {
			t.Fatal(err)
		}
		if v, _ := detectVersion(dir); v != "" {
			t.Fatalf("got %q", v)
		}
	})
	t.Run("symlinked versions folder is ignored", func(t *testing.T) {
		outside := t.TempDir()
		if err := os.MkdirAll(filepath.Join(outside, "1.21.4"), 0o755); err != nil {
			t.Fatal(err)
		}
		dir := t.TempDir()
		if err := os.Symlink(outside, filepath.Join(dir, "versions")); err != nil {
			t.Skipf("symlinks unavailable: %v", err)
		}
		if v, _ := detectVersion(dir); v != "" {
			t.Fatalf("symlinked folder was followed: %q", v)
		}
	})
}

func TestParseStatusReply(t *testing.T) {
	mk := func(id int, js string) []byte {
		var b bytes.Buffer
		protoVarint(&b, id)
		protoString(&b, js)
		return b.Bytes()
	}
	cases := []struct {
		body []byte
		want string
	}{
		{mk(0, `{"version":{"name":"1.21.4","protocol":769}}`), "1.21.4"},
		{mk(0, `{"version":{"name":"Paper 1.21.4","protocol":769}}`), "1.21.4"},
		{mk(0, `{"version":{"name":"Fabric 1.20.1"}}`), "1.20.1"},
		{mk(0, `{"version":{"name":"26.1.2"}}`), "26.1.2"},
		{mk(0, `{"version":{"name":"1.21.4-pre1"}}`), "1.21.4-pre1"},
		{mk(0, `{"version":{"name":"1.21.4-rc1","protocol":769}}`), "1.21.4-rc1"},
		{mk(0, `{"version":{"name":"24w14a"}}`), "24w14a"},
		{mk(1, `{"version":{"name":"1.21.4"}}`), ""},
		{mk(0, `{"version":{"name":"unknown"}}`), ""},
		{mk(0, `{"version":{"name":""}}`), ""},
		{mk(0, `{"players":{"max":20}}`), ""},
		{mk(0, `not json`), ""},
		{[]byte{0}, ""},
		{nil, ""},
		{[]byte{0, 0x7f, '{'}, ""},
		{[]byte{0x80, 0x80, 0x80, 0x80, 0x80, 0x00}, ""},
	}
	for i, c := range cases {
		if got := parseStatusReply(c.body); got != c.want {
			t.Errorf("case %d: got %q want %q", i, got, c.want)
		}
	}
}

func fakeStatusServer(t *testing.T, versionName string) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				_ = c.SetDeadline(time.Now().Add(2 * time.Second))
				br := bufio.NewReader(c)
				// handshake frame then status request frame
				for i := 0; i < 2; i++ {
					n, err := readProtoVarint(br)
					if err != nil || n < 0 || n > 1<<16 {
						return
					}
					if _, err := io.CopyN(io.Discard, br, int64(n)); err != nil {
						return
					}
				}
				js := fmt.Sprintf(`{"version":{"name":%q,"protocol":769},"players":{"max":20,"online":0},"description":{"text":"test"}}`, versionName)
				var body bytes.Buffer
				protoVarint(&body, 0)
				protoString(&body, js)
				_, _ = c.Write(protoFrame(body.Bytes()))
			}(conn)
		}
	}()
	return ln.Addr().(*net.TCPAddr).Port
}

func TestDetectionServerReplyHint(t *testing.T) {
	port := fakeStatusServer(t, "Paper 1.21.4")
	dir := t.TempDir()
	writeFile(t, dir, "server.properties", []byte(fmt.Sprintf("server-port=%d\n", port)))
	writeFile(t, dir, "server.jar", []byte("x"))
	writeFile(t, dir, "version.json", []byte(`{"id":"1.12.2"}`))
	got, err := Detect(dir, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if got.MinecraftVersion != "1.21.4" || !strings.Contains(got.Confidence, "running server's reply") || !strings.Contains(got.Confidence, "file markers say 1.12.2") {
		t.Fatalf("reply clue: %+v", got)
	}
	// A server-ip that is loopback is used; any other address still only
	// contacts loopback, never the address written in server.properties.
	for _, ip := range []string{"127.0.0.1", "192.0.2.10"} {
		dir = t.TempDir()
		writeFile(t, dir, "server.properties", []byte(fmt.Sprintf("server-port=%d\nserver-ip=%s\n", port, ip)))
		if v, note := detectReplyVersion(dir); v != "1.21.4" || !strings.Contains(note, "reply") {
			t.Fatalf("server-ip %s: got %q %q", ip, v, note)
		}
	}
	// Port 25565 belongs to a live server outside the panel and is never contacted.
	dir = t.TempDir()
	writeFile(t, dir, "server.properties", []byte("server-port=25565\n"))
	if v, note := detectReplyVersion(dir); v != "" || note != "" {
		t.Fatalf("port 25565 contacted: %q %q", v, note)
	}
	// A closed port simply gives no clue and the file table still works.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	closed := ln.Addr().(*net.TCPAddr).Port
	ln.Close()
	dir = t.TempDir()
	writeFile(t, dir, "server.properties", []byte(fmt.Sprintf("server-port=%d\n", closed)))
	writeFile(t, dir, "version.json", []byte(`{"id":"1.20.1"}`))
	if v, _ := detectVersion(dir); v != "1.20.1" {
		t.Fatalf("closed port blocked fallback: %q", v)
	}
}
