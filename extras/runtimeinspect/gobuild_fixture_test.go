package runtimeinspect

import (
	"bytes"
	"compress/gzip"
	"encoding/binary"
	"errors"
	"io"
	"os"
	"path/filepath"
	"sort"
	"testing"
)

// The fixtures of testdata/gobuild are the 4 KiB blocks of a Go binary that
// readGoBuild asked for, and nothing else: the ELF header, the headers, the
// section names and .go.buildinfo. Each is the gzip of records, a block's
// index (8 bytes, big-endian), its length (4 bytes) and its bytes. README.md
// there says how the binaries were built.

// writeBlocks writes the blocks a read kept.
func writeBlocks(path string, blocks map[int64][]byte) error {
	var raw bytes.Buffer
	keys := make([]int64, 0, len(blocks))
	for k := range blocks {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool { return keys[i] < keys[j] })
	for _, k := range keys {
		var head [12]byte
		binary.BigEndian.PutUint64(head[:8], uint64(k))
		binary.BigEndian.PutUint32(head[8:], uint32(len(blocks[k])))
		raw.Write(head[:])
		raw.Write(blocks[k])
	}
	var out bytes.Buffer
	z := gzip.NewWriter(&out)
	if _, err := z.Write(raw.Bytes()); err != nil {
		return err
	}
	if err := z.Close(); err != nil {
		return err
	}
	return os.WriteFile(path, out.Bytes(), 0o644)
}

// readBlocks reads a fixture back.
func readBlocks(t *testing.T, name string) map[int64][]byte {
	t.Helper()
	f, err := os.Open(filepath.Join("testdata", "gobuild", name+".blocks.gz"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	z, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := io.ReadAll(z)
	if err != nil {
		t.Fatal(err)
	}
	blocks := map[int64][]byte{}
	for len(raw) > 0 {
		if len(raw) < 12 {
			t.Fatal("a cut fixture")
		}
		k, n := int64(binary.BigEndian.Uint64(raw[:8])), int(binary.BigEndian.Uint32(raw[8:12]))
		raw = raw[12:]
		if n > len(raw) {
			t.Fatal("a cut fixture")
		}
		blocks[k] = raw[:n]
		raw = raw[n:]
	}
	return blocks
}

// fetchFrom answers a read of the blocks a fixture holds, and fails a read
// of any other: the test then proves the reader asks for nothing else.
func fetchFrom(blocks map[int64][]byte, asked *[][2]int64) func(first, count int64) ([]byte, error) {
	return func(first, count int64) ([]byte, error) {
		*asked = append(*asked, [2]int64{first, count})
		var out []byte
		for i := first; i < first+count; i++ {
			b, ok := blocks[i]
			if !ok {
				return nil, errors.New("a block the fixture does not hold")
			}
			out = append(out, b...)
			if int64(len(b)) < elfBlock {
				break
			}
		}
		return out, nil
	}
}

// fetchFile answers from a whole file, as dd would.
func fetchFile(raw []byte) func(first, count int64) ([]byte, error) {
	return func(first, count int64) ([]byte, error) {
		lo := first * elfBlock
		if lo >= int64(len(raw)) {
			return nil, nil
		}
		return raw[lo:min(lo+count*elfBlock, int64(len(raw)))], nil
	}
}

// TestGenerateGoBuildFixtures writes the fixtures from the binaries in
// $KT_GOBUILD_BINARIES; it is skipped otherwise.
func TestGenerateGoBuildFixtures(t *testing.T) {
	dir := os.Getenv("KT_GOBUILD_BINARIES")
	if dir == "" {
		t.Skip("KT_GOBUILD_BINARIES names no directory of binaries")
	}
	names, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range names {
		raw, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			t.Fatal(err)
		}
		r := &blockReader{fetch: fetchFile(raw), blocks: map[int64][]byte{}}
		build := readGoBuildFrom(r)
		if build.State != "read" {
			t.Fatalf("%s: %+v", e.Name(), build)
		}
		if err := writeBlocks(filepath.Join("testdata", "gobuild", e.Name()+".blocks.gz"), r.blocks); err != nil {
			t.Fatal(err)
		}
		t.Logf("%s: %d blocks, %s", e.Name(), len(r.blocks), build.Version)
	}
}
