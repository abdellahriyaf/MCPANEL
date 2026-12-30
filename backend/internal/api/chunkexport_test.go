package api

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"
)

// testRegionFile makes a region with raw record payloads (compression type 3) at the given header slots.
func testRegionFile(chunks map[int]string) []byte {
	file := make([]byte, 8192)
	slots := make([]int, 0, len(chunks))
	for idx := range chunks {
		slots = append(slots, idx)
	}
	for i := 1; i < len(slots); i++ {
		for j := i; j > 0 && slots[j] < slots[j-1]; j-- {
			slots[j], slots[j-1] = slots[j-1], slots[j]
		}
	}
	next := uint32(2)
	for n, idx := range slots {
		body := chunks[idx]
		need := uint32((4 + 1 + len(body) + 4095) / 4096)
		binary.BigEndian.PutUint32(file[idx*4:], next<<8|need)
		binary.BigEndian.PutUint32(file[4096+idx*4:], uint32(1000+n))
		rec := make([]byte, need*4096)
		binary.BigEndian.PutUint32(rec, uint32(1+len(body)))
		rec[4] = 3
		copy(rec[5:], body)
		file = append(file, rec...)
		next += need
	}
	return file
}

func TestMapExport(t *testing.T) {
	e := setup(t)
	region := filepath.Join(e.dir, "world", "region")
	os.MkdirAll(region, 0o755)
	src := testRegionFile(map[int]string{0: "chunk-a", 33: "chunk-b", 34: "not-selected"})
	os.WriteFile(filepath.Join(region, "r.0.0.mca"), src, 0o644)

	if r := e.do("POST", "/api/instances/s1/map/export", map[string]any{"chunks": [][2]int{{0, 0}}}, nil, ""); r.Code != 401 {
		t.Fatal("login required", r.Code)
	}
	viewer, vc := e.login(t, "viewer")
	if r := e.do("POST", "/api/instances/s1/map/export", map[string]any{"chunks": [][2]int{{0, 0}}}, viewer, vc); r.Code != 403 {
		t.Fatal("viewer must not export world data", r.Code)
	}
	c, csrf := e.login(t, "owner")
	if r := e.do("POST", "/api/instances/s1/map/export", map[string]any{"chunks": [][2]int{{0, 0}}}, c, "wrong"); r.Code != 403 {
		t.Fatal("CSRF required", r.Code)
	}
	if r := e.do("POST", "/api/instances/s1/map/export", map[string]any{"chunks": [][2]int{}}, c, csrf); r.Code != 400 {
		t.Fatal("empty selection", r.Code)
	}
	if r := e.do("POST", "/api/instances/s1/map/export", map[string]any{"dim": "moon", "chunks": [][2]int{{0, 0}}}, c, csrf); r.Code != 400 {
		t.Fatal("bad dimension", r.Code)
	}
	if r := e.do("POST", "/api/instances/s1/map/export", map[string]any{"chunks": [][2]int{{5, 5}}}, c, csrf); r.Code != 404 {
		t.Fatal("nothing found", r.Code)
	}

	// Chunk 1,1 is at header slot 33 (z*32+x). Chunk 5,5 is not in the file. (0,0) is listed twice.
	r := e.do("POST", "/api/instances/s1/map/export", map[string]any{"dim": "overworld", "chunks": [][2]int{{0, 0}, {1, 1}, {5, 5}, {0, 0}}}, c, csrf)
	if r.Code != 200 || r.Header().Get("Content-Type") != "application/zip" {
		t.Fatal(r.Code, r.Header().Get("Content-Type"), r.Body.String())
	}
	if r.Header().Get("X-Chunks-Exported") != "2" || r.Header().Get("X-Chunks-Missing") != "1" {
		t.Fatal("counts", r.Header().Get("X-Chunks-Exported"), r.Header().Get("X-Chunks-Missing"))
	}
	z, err := zip.NewReader(bytes.NewReader(r.Body.Bytes()), int64(r.Body.Len()))
	if err != nil {
		t.Fatal(err)
	}
	files := map[string][]byte{}
	for _, f := range z.File {
		rc, _ := f.Open()
		var b bytes.Buffer
		b.ReadFrom(rc)
		rc.Close()
		files[f.Name] = b.Bytes()
	}
	if len(files["README.txt"]) == 0 || !bytes.Contains(files["missing-chunks.txt"], []byte("5, 5")) {
		t.Fatal("notes missing", len(files["README.txt"]), string(files["missing-chunks.txt"]))
	}
	out := files["r.0.0.mca"]
	if len(out) != 8192+2*4096 {
		t.Fatal("region size", len(out))
	}
	if loc := binary.BigEndian.Uint32(out); loc != 2<<8|1 {
		t.Fatal("chunk 0,0 location", loc)
	}
	if loc := binary.BigEndian.Uint32(out[33*4:]); loc != 3<<8|1 {
		t.Fatal("chunk 1,1 location", loc)
	}
	if loc := binary.BigEndian.Uint32(out[34*4:]); loc != 0 {
		t.Fatal("unselected chunk must be left out", loc)
	}
	if ts := binary.BigEndian.Uint32(out[4096:]); ts != 1000 {
		t.Fatal("timestamp", ts)
	}
	for i, want := range []struct {
		at   int
		body string
	}{{2, "chunk-a"}, {3, "chunk-b"}} {
		rec := out[want.at*4096:]
		if binary.BigEndian.Uint32(rec) != uint32(1+len(want.body)) || rec[4] != 3 || string(rec[5:5+len(want.body)]) != want.body {
			t.Fatal("chunk data", i)
		}
	}
}
