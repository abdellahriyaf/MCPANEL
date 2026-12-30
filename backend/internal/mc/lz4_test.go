package mc

import (
	"bytes"
	"encoding/binary"
	"testing"
)

func TestLZ4Blocks(t *testing.T) {
	block := func(method byte, data []byte, size int) []byte {
		h := append([]byte("LZ4Block"), method)
		for _, n := range []int{len(data), size, 0} {
			h = binary.LittleEndian.AppendUint32(h, uint32(n))
		}
		return append(h, data...)
	}
	// "abcd", then a match copying 8 bytes from 4 back, then the literal "e"
	in := append(block(0x20, []byte{0x44, 'a', 'b', 'c', 'd', 4, 0, 0x10, 'e'}, 13), block(0x10, nil, 0)...)
	got, err := lz4Blocks(bytes.NewReader(in), 100)
	if err != nil || string(got) != "abcdabcdabcde" {
		t.Fatal(string(got), err)
	}
	if _, err := lz4Blocks(bytes.NewReader(in), 5); err == nil {
		t.Fatal("limit ignored")
	}
}
