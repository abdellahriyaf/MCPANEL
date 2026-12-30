package mc

import (
	"bytes"
	"context"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestParseStatus(t *testing.T) {
	p, err := ParseStatus([]byte(`{"version":{"name":"1.21.1"},"players":{"max":20,"online":2,"sample":[{"name":"A"},{"name":"B"}]},"description":{"text":"hi"}}`))
	if err != nil || p.Online != 2 || p.Sample[1] != "B" || p.MOTD != "hi" {
		t.Fatal(err, p)
	}
	p, _ = ParseStatus([]byte(`{"players":{"max":1,"online":0},"description":"plain"}`))
	if p.MOTD != "plain" {
		t.Fatal("string motd")
	}
}

func TestVarint(t *testing.T) {
	var b bytes.Buffer
	putVarint(&b, 300)
	n, err := readVarint(bytes.NewReader(b.Bytes()))
	if err != nil || n != 300 {
		t.Fatal(n, err)
	}
}

func TestModsFiles(t *testing.T) {
	d := t.TempDir()
	os.MkdirAll(filepath.Join(d, "mods"), 0o755)
	os.WriteFile(filepath.Join(d, "mods/a.jar"), []byte("x"), 0o644)
	os.WriteFile(filepath.Join(d, "mods/note.txt"), []byte("x"), 0o644)
	l, _ := ListMods(d)
	if len(l) != 1 {
		t.Fatal(l)
	}
	for _, bad := range []string{"../server.properties", "a/b.jar", "note.txt"} {
		if RemoveMod(d, bad) == nil {
			t.Fatal("accepted", bad)
		}
	}
	if err := RemoveMod(d, "a.jar"); err != nil {
		t.Fatal(err)
	}
}

func TestFollow(t *testing.T) {
	d := t.TempDir()
	p := filepath.Join(d, "l.log")
	os.WriteFile(p, []byte("old\n"), 0o644)
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	got := make(chan string, 4)
	go Follow(ctx, d, "l.log", func(ls []string) bool { got <- ls[0]; return false })
	time.Sleep(300 * time.Millisecond)
	f, _ := os.OpenFile(p, os.O_APPEND|os.O_WRONLY, 0)
	f.WriteString("new line\n")
	f.Close()
	select {
	case s := <-got:
		if s != "new line" {
			t.Fatal(s)
		}
	case <-ctx.Done():
		t.Fatal("no line")
	}
}

func TestPingServerAgainstFake(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Skip("no loopback")
	}
	defer ln.Close()
	go func() {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		buf := make([]byte, 512)
		c.Read(buf) // handshake + status request
		js := `{"version":{"name":"1.21.1"},"players":{"max":8,"online":3,"sample":[{"name":"Zed"}]},"description":"fake"}`
		var body bytes.Buffer
		putVarint(&body, len(js))
		body.WriteString(js)
		c.Write(packet(0, body.Bytes()))
	}()
	port := ln.Addr().(*net.TCPAddr).Port
	p, err := PingServer(context.Background(), "127.0.0.1", port)
	if err != nil || p.Online != 3 || p.Max != 8 || p.Sample[0] != "Zed" {
		t.Fatal(err, p)
	}
}
