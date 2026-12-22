package updater

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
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

// recognise is isKubeTower over the size bytes of f.
//
// debug/buildinfo is not used: the parsers under it copy a name for every
// entry of a file's tables, so a file of 200 KiB can have them allocate
// hundreds of MiB, and running out of memory cannot be recovered from. This
// makes at most five reads of at most maxPiece bytes, whatever the file says.
//
// The build information counts only at the very start of the one place the Go
// linker writes it (buildInfoAt), never where it is merely found: a program
// or an archive that holds a KubeTower executable, or this text, as data is
// not one. A linker that moved it would have the file kept, not removed.
func recognise(f io.ReaderAt, size int64) (bool, error) {
	x := &executable{f: f, size: uint64(max(size, 0))}
	at, ok := x.buildInfoAt()
	ours := ok && x.namesKubeTower(at)
	return ours && x.err == nil, x.err
}

// maxPiece is the most read at once: the headers of a release take 2.3 KiB.
const maxPiece = 16 << 10

// executable reads pieces of a file that may be anything.
type executable struct {
	f    io.ReaderAt
	size uint64
	// err is the first read that failed: the file's, not its content's.
	err error
}

// piece is the n bytes at off, or nil when they are not all in the file, are
// more than maxPiece, or cannot be read.
func (x *executable) piece(off, n uint64) []byte {
	if n > maxPiece || n > x.size || off > x.size-n {
		return nil
	}
	b := make([]byte, n)
	if got, err := x.f.ReadAt(b, int64(off)); got < len(b) {
		// Shorter than it was a moment ago is no failure to read.
		if err != nil && !errors.Is(err, io.EOF) {
			x.err = err
		}
		return nil
	}
	return b
}

var le = binary.LittleEndian

// buildInfoAt is where the Go linker puts the build information in the three
// formats KubeTower is released in, all 64-bit and little-endian: the start
// of an ELF file's first writable segment, of a PE file's first writable data
// section, and of a Mach-O file's `__go_buildinfo` section.
func (x *executable) buildInfoAt() (uint64, bool) {
	head := x.piece(0, 64)
	switch {
	case head == nil:
		return 0, false
	case string(head[:6]) == "\x7fELF\x02\x01":
		return x.elfData(head)
	case string(head[:2]) == "MZ":
		return x.peData(head)
	case le.Uint32(head) == 0xfeedfacf:
		return x.machoBuildInfo(head)
	}
	return 0, false
}

func (x *executable) elfData(head []byte) (uint64, bool) {
	const entry, load, writable = 56, 1, 2
	if le.Uint16(head[0x36:]) != entry {
		return 0, false
	}
	table := x.piece(le.Uint64(head[0x20:]), uint64(le.Uint16(head[0x38:]))*entry)
	for ; len(table) >= entry; table = table[entry:] {
		if le.Uint32(table) == load && le.Uint32(table[4:])&writable != 0 {
			return le.Uint64(table[8:]), true
		}
	}
	return 0, false
}

func (x *executable) peData(head []byte) (uint64, bool) {
	const signature, entry, writableData = 24, 40, 0xc0000040
	at := uint64(le.Uint32(head[0x3c:]))
	coff := x.piece(at, signature)
	if coff == nil || string(coff[:4]) != "PE\x00\x00" {
		return 0, false
	}
	table := x.piece(at+signature+uint64(le.Uint16(coff[20:])), uint64(le.Uint16(coff[6:]))*entry)
	for ; len(table) >= entry; table = table[entry:] {
		if le.Uint32(table[36:]) == writableData {
			return uint64(le.Uint32(table[20:])), true
		}
	}
	return 0, false
}

func (x *executable) machoBuildInfo(head []byte) (uint64, bool) {
	const header, segment64, segment, section = 32, 0x19, 72, 80
	commands := x.piece(header, uint64(le.Uint32(head[20:])))
	for len(commands) >= 8 {
		length := uint64(le.Uint32(commands[4:]))
		if length < 8 || length > uint64(len(commands)) {
			return 0, false
		}
		command := commands[:length]
		commands = commands[length:]
		if le.Uint32(command) != segment64 || length < segment {
			continue
		}
		for sections := command[segment:]; len(sections) >= section; sections = sections[section:] {
			if string(sections[:16]) == "__go_buildinfo\x00\x00" {
				return uint64(le.Uint32(sections[48:])), true
			}
		}
	}
	return 0, false
}

// The record itself (cmd/link, buildinfo; cmd/go, ModInfoData): a 32-byte
// header, the Go version, then the module information between two marks, each
// of the two strings after its length. The module information's first line is
// the main package's path.
const (
	recordStart  = "\xff Go buildinf:\x08\x02"
	recordHeader = 32
	moduleStart  = "\x30\x77\xaf\x0c\x92\x74\x08\x02\x41\xe1\xc1\x07\xe6\xd6\x18\xe6"
	moduleEnd    = "\xf9\x32\x43\x31\x86\x18\x20\x72\x00\x82\x42\x10\x41\x16\xd8\xf2"
)

// namesKubeTower says whether the record that starts at off is whole and
// names KubeTower's main package.
func (x *executable) namesKubeTower(off uint64) bool {
	if off >= x.size {
		return false
	}
	record := x.piece(off, min(1<<10, x.size-off))
	if len(record) < recordHeader || string(record[:len(recordStart)]) != recordStart {
		return false
	}
	rest := record[recordHeader:]
	version, n := binary.Uvarint(rest)
	if n <= 0 || version > uint64(len(rest)-n) {
		return false
	}
	rest = rest[uint64(n)+version:]
	module, n := binary.Uvarint(rest)
	// Past the file, a length could wrap round to a mark before it.
	if n <= 0 || module > x.size {
		return false
	}
	rest = rest[n:]
	if !strings.HasPrefix(string(rest), moduleStart+"path\t"+mainPackage+"\n") {
		return false
	}
	begins := off + uint64(len(record)-len(rest))
	return string(x.piece(begins+module-uint64(len(moduleEnd)), uint64(len(moduleEnd)))) == moduleEnd
}
