package updater

import (
	"debug/buildinfo"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"syscall"
)

// asideSlots is how many names an update or the setup may rename a running
// executable to; packaging/windows/kubetower.nsi's ASIDE_SLOTS is the same.
const asideSlots = 10

// AsideNames are those names, beside exe: `kubetower.exe.old`, then
// `kubetower.exe.1.old` to `kubetower.exe.9.old` where the first is taken.
// Exact names, never a pattern: a user's file that merely looks alike is not
// KubeTower's to remove.
func AsideNames(exe string) []string {
	names := []string{exe + ".old"}
	for i := 1; i < asideSlots; i++ {
		names = append(names, fmt.Sprintf("%s.%d.old", exe, i))
	}
	return names
}

// SweepAside removes the executables an update, the setup or `--install` set
// aside beside exe (AsideNames), once nothing holds them. One still running
// fails to go, and is tried again at the next sweep.
func SweepAside(exe string) {
	for _, name := range AsideNames(exe) {
		RemoveAside(name)
	}
}

// RemoveAside removes name if it is a KubeTower executable, and nothing else:
// a folder, a link, a person's own file of that name, and a file that cannot
// be recognised for certain all stay.
func RemoveAside(name string) {
	if ours, err := isKubeTower(name); err == nil && ours {
		_ = os.Remove(name)
	}
}

// NotThere says err reports a path that does not exist, a parent that is a
// file included: Windows reports that one as not found, Unix as ENOTDIR.
func NotThere(err error) bool {
	return os.IsNotExist(err) || errors.Is(err, syscall.ENOTDIR)
}

// mainPackage is what the Go linker records in every KubeTower executable as
// the package it was built from. `-trimpath` and `-ldflags "-s -w"` keep it,
// and every release since 0.1.0 carries it, on each platform.
const mainPackage = "github.com/thonicdev/kubetower/cmd/kubetower"

// What recognising a file may read. A release takes about 1 MiB in 50 reads;
// one built with its symbols, more.
const (
	recogniseBytes = 64 << 20
	recogniseReads = 1 << 20
)

// isKubeTower says whether path is a KubeTower executable, by the build
// information it carries; the file is never run. False with no error is a
// file known not to be recognised as one. An error is a file that could not
// be read now, which says nothing of what it is.
func isKubeTower(path string) (bool, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return false, err
	}
	if !info.Mode().IsRegular() {
		return false, nil
	}
	f, err := os.Open(path)
	if err != nil {
		return false, err
	}
	// Closed before the caller removes it: Windows keeps an open file.
	defer f.Close()
	return recognise(f, info.Size())
}

// recognise is isKubeTower over the size bytes of f, within its bounds.
func recognise(f io.ReaderAt, size int64) (bool, error) {
	r := &boundedReader{r: f, size: size, bytes: recogniseBytes, reads: recogniseReads}
	ours := builtFromKubeTower(r)
	return ours && r.err == nil, r.err
}

// builtFromKubeTower reads the build information in r. The debug packages are
// not hardened against a hostile file: a panic there is a file not recognised.
func builtFromKubeTower(r io.ReaderAt) (ours bool) {
	defer func() {
		if recover() != nil {
			ours = false
		}
	}()
	if packedNames(r) {
		return false
	}
	info, err := buildinfo.Read(r)
	return err == nil && info.Path == mainPackage
}

// packedNames says whether r is an ELF file whose section names are
// compressed, or that hides which section holds them. debug/elf would unpack
// them whole, however large, and the Go linker never writes them so.
func packedNames(r io.ReaderAt) bool {
	head := make([]byte, 64)
	if n, _ := r.ReadAt(head, 0); n < len(head) || string(head[:4]) != "\x7fELF" {
		return false
	}
	// 64-bit, little-endian: every Linux build of KubeTower is.
	if head[4] != 2 || head[5] != 1 {
		return true
	}
	table, size, names := binary.LittleEndian.Uint64(head[0x28:]), binary.LittleEndian.Uint16(head[0x3a:]), binary.LittleEndian.Uint16(head[0x3e:])
	if names == 0 {
		return false
	}
	const extended, compressed = 0xffff, 0x800
	if names == extended || table > 1<<40 {
		return true
	}
	flags := make([]byte, 8)
	if n, _ := r.ReadAt(flags, int64(table)+int64(names)*int64(size)+8); n < len(flags) {
		return true
	}
	return binary.LittleEndian.Uint64(flags)&compressed != 0
}

// errTooMuch ends the reading of a file that asks for more than its bounds.
var errTooMuch = errors.New("more to read than a KubeTower executable has")

// boundedReader reads r until its bounds are spent, and keeps the first error
// that is the file's rather than its content's.
type boundedReader struct {
	r            io.ReaderAt
	size         int64
	bytes, reads int64
	err          error
}

func (b *boundedReader) ReadAt(p []byte, off int64) (int, error) {
	b.bytes -= int64(len(p))
	b.reads--
	if b.bytes < 0 || b.reads < 0 {
		return 0, errTooMuch
	}
	// An offset outside the file is a malformed header's.
	if off < 0 || off >= b.size {
		return 0, io.EOF
	}
	n, err := b.r.ReadAt(p, off)
	if err != nil && !errors.Is(err, io.EOF) && b.err == nil {
		b.err = err
	}
	return n, err
}
