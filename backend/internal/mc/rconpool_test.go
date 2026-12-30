package mc

import (
	"encoding/binary"
	"io"
	"net"
	"sync/atomic"
	"testing"
)

func TestRCONConnectionIsReused(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	var accepted atomic.Int32
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			accepted.Add(1)
			go func() {
				defer c.Close()
				for {
					var n int32
					if binary.Read(c, binary.LittleEndian, &n) != nil {
						return
					}
					in := make([]byte, n)
					if _, err := io.ReadFull(c, in); err != nil {
						return
					}
					out := make([]byte, 14)
					binary.LittleEndian.PutUint32(out, 10)
					copy(out[4:8], in[:4])
					c.Write(out)
				}
			}()
		}
	}()
	for range 3 {
		c, ok := borrowRCON(l.Addr().String(), "x")
		if !ok {
			t.Fatal("no connection")
		}
		c.Close()
	}
	if n := accepted.Load(); n != 1 {
		t.Fatalf("connections: %d", n)
	}
}
