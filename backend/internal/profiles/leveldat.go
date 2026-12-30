package profiles

import (
	"bytes"
	"compress/gzip"
	"encoding/binary"
	"errors"
	"io"
)

// Reading only the DataVersion of the active world's level.dat. The file is
// gzip-compressed NBT (sometimes uncompressed); everything is bounded so a
// damaged or hostile file cannot waste memory or time.

const (
	maxLevelDatBytes = 1 << 20 // compressed file
	maxLevelNBTBytes = 4 << 20 // decompressed NBT
	maxLevelNBTDepth = 24
	maxLevelNBTNodes = 200000
)

var errLevelNBT = errors.New("invalid level.dat NBT")

type levelNBT struct {
	r     *bytes.Reader
	nodes int
}

func (n *levelNBT) b() (byte, error) { return n.r.ReadByte() }

func (n *levelNBT) full(p []byte) error {
	_, err := io.ReadFull(n.r, p)
	return err
}

func (n *levelNBT) u16() (uint16, error) {
	var x [2]byte
	if err := n.full(x[:]); err != nil {
		return 0, err
	}
	return binary.BigEndian.Uint16(x[:]), nil
}

func (n *levelNBT) u32() (uint32, error) {
	var x [4]byte
	if err := n.full(x[:]); err != nil {
		return 0, err
	}
	return binary.BigEndian.Uint32(x[:]), nil
}

func (n *levelNBT) u64() (uint64, error) {
	var x [8]byte
	if err := n.full(x[:]); err != nil {
		return 0, err
	}
	return binary.BigEndian.Uint64(x[:]), nil
}

func (n *levelNBT) str() (string, error) {
	l, err := n.u16()
	if err != nil {
		return "", err
	}
	if int(l) > n.r.Len() {
		return "", errLevelNBT
	}
	b := make([]byte, l)
	return string(b), n.full(b)
}

func (n *levelNBT) skipN(k int64) error {
	if k < 0 || k > int64(n.r.Len()) {
		return errLevelNBT
	}
	_, err := n.r.Seek(k, io.SeekCurrent)
	return err
}

// skip steps over one payload of the given tag type without keeping it.
func (n *levelNBT) skip(t byte, depth int) error {
	if depth > maxLevelNBTDepth {
		return errLevelNBT
	}
	n.nodes--
	if n.nodes < 0 {
		return errLevelNBT
	}
	switch t {
	case 1:
		_, err := n.b()
		return err
	case 2:
		_, err := n.u16()
		return err
	case 3, 5:
		_, err := n.u32()
		return err
	case 4, 6:
		_, err := n.u64()
		return err
	case 7:
		l, err := n.u32()
		if err != nil {
			return err
		}
		return n.skipN(int64(l))
	case 8:
		_, err := n.str()
		return err
	case 9:
		et, err := n.b()
		if err != nil {
			return err
		}
		l, err := n.u32()
		if err != nil || l > 1<<20 {
			return errLevelNBT
		}
		for i := uint32(0); i < l; i++ {
			if err := n.skip(et, depth+1); err != nil {
				return err
			}
		}
		return nil
	case 10:
		for {
			tt, err := n.b()
			if err != nil {
				return err
			}
			if tt == 0 {
				return nil
			}
			if _, err := n.str(); err != nil {
				return err
			}
			if err := n.skip(tt, depth+1); err != nil {
				return err
			}
		}
	case 11:
		l, err := n.u32()
		if err != nil {
			return err
		}
		return n.skipN(int64(l) * 4)
	case 12:
		l, err := n.u32()
		if err != nil {
			return err
		}
		return n.skipN(int64(l) * 8)
	}
	return errLevelNBT
}

// dataVersion reads entries of the Data compound until DataVersion (an Int) is found.
func (n *levelNBT) dataVersion() (int64, bool) {
	for {
		t, err := n.b()
		if err != nil {
			return 0, false
		}
		if t == 0 {
			return 0, false
		}
		name, err := n.str()
		if err != nil {
			return 0, false
		}
		if name == "DataVersion" && t == 3 {
			v, err := n.u32()
			if err != nil {
				return 0, false
			}
			return int64(int32(v)), true
		}
		if err := n.skip(t, 1); err != nil {
			return 0, false
		}
	}
}

// root reads entries of the root compound looking for the Data compound.
func (n *levelNBT) root() (int64, bool) {
	for {
		t, err := n.b()
		if err != nil {
			return 0, false
		}
		if t == 0 {
			return 0, false
		}
		name, err := n.str()
		if err != nil {
			return 0, false
		}
		if name == "Data" && t == 10 {
			return n.dataVersion()
		}
		if err := n.skip(t, 1); err != nil {
			return 0, false
		}
	}
}

// readLevelDataVersion returns Data/DataVersion from level.dat bytes.
func readLevelDataVersion(b []byte) (int, bool) {
	var raw []byte
	if zr, err := gzip.NewReader(bytes.NewReader(b)); err == nil {
		raw, _ = io.ReadAll(io.LimitReader(zr, maxLevelNBTBytes+1))
		zr.Close()
	} else {
		raw = b // some tools write level.dat without gzip
	}
	if len(raw) == 0 || len(raw) > maxLevelNBTBytes {
		return 0, false
	}
	n := &levelNBT{r: bytes.NewReader(raw), nodes: maxLevelNBTNodes}
	t, err := n.b()
	if err != nil || t != 10 {
		return 0, false
	}
	if _, err := n.str(); err != nil { // root compound name, usually empty
		return 0, false
	}
	dv, ok := n.root()
	if !ok || dv <= 0 || dv > 1<<31-1 {
		return 0, false
	}
	return int(dv), true
}
