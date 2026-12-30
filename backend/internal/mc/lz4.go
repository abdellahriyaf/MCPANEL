package mc

import (
	"encoding/binary"
	"io"
)

// lz4Blocks reads Java's LZ4BlockOutputStream format (chunk compression type 4).
// The result is capped at limit bytes; the per-block checksum is not checked.
func lz4Blocks(r io.Reader, limit int) ([]byte, error) {
	var out []byte
	h := make([]byte, 21)
	for {
		if _, err := io.ReadFull(r, h); err != nil || string(h[:8]) != "LZ4Block" {
			return nil, errNBT
		}
		method := h[8] & 0xf0
		n := int(binary.LittleEndian.Uint32(h[9:]))
		size := int(binary.LittleEndian.Uint32(h[13:]))
		if size == 0 {
			return out, nil
		}
		if n <= 0 || n > 1<<25 || size < 0 || size > 1<<25 || len(out)+size > limit {
			return nil, errNBT
		}
		src := make([]byte, n)
		if _, err := io.ReadFull(r, src); err != nil {
			return nil, errNBT
		}
		switch {
		case method == 0x10 && n == size:
			out = append(out, src...)
		case method == 0x20:
			block, ok := lz4Block(src, size)
			if !ok {
				return nil, errNBT
			}
			out = append(out, block...)
		default:
			return nil, errNBT
		}
	}
}

// lz4Block unpacks one raw LZ4 block of a known size.
func lz4Block(src []byte, size int) ([]byte, bool) {
	dst := make([]byte, 0, size)
	i := 0
	length := func(n int) (int, bool) {
		if n != 15 {
			return n, true
		}
		for i < len(src) {
			b := src[i]
			i++
			n += int(b)
			if b != 255 {
				return n, true
			}
		}
		return 0, false
	}
	for i < len(src) {
		token := src[i]
		i++
		lit, ok := length(int(token >> 4))
		if !ok || lit > len(src)-i || len(dst)+lit > size {
			return nil, false
		}
		dst = append(dst, src[i:i+lit]...)
		i += lit
		if i == len(src) {
			break
		}
		if i+2 > len(src) {
			return nil, false
		}
		off := int(src[i]) | int(src[i+1])<<8
		i += 2
		m, ok := length(int(token & 15))
		m += 4
		if !ok || off == 0 || off > len(dst) || len(dst)+m > size {
			return nil, false
		}
		for k := 0; k < m; k++ {
			dst = append(dst, dst[len(dst)-off])
		}
	}
	return dst, len(dst) == size
}
