package updater

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"math/rand"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/thonicdev/kubetower/internal/updater/updatertest"
)

// A release is recognised on every platform, by what its linker recorded, and
// so is a build with its symbols. Another program is not, one of this
// repository's own included, nor a text that names KubeTower's package.
func TestAKubeTowerExecutableIsRecognised(t *testing.T) {
	is := func(content []byte) bool {
		t.Helper()
		path := filepath.Join(t.TempDir(), "kubetower.exe.old")
		if err := os.WriteFile(path, content, 0o600); err != nil {
			t.Fatal(err)
		}
		ours, err := isKubeTower(path)
		if err != nil {
			t.Fatalf("not read: %v", err)
		}
		return ours
	}
	for _, goos := range []string{"windows", "linux", "darwin"} {
		if !is(updatertest.KubeTower(t, goos)) {
			t.Errorf("a %s release is not recognised", goos)
		}
	}
	if !is(updatertest.Build(t, "windows", updatertest.Module, updatertest.Command, "-trimpath")) {
		t.Error("a build with its symbols is not recognised")
	}
	for what, content := range map[string][]byte{
		"another program":                    updatertest.Build(t, "windows", "example.com/other", updatertest.Command),
		"another program of this repository": updatertest.Build(t, "windows", updatertest.Module, "cmd/ktbuild"),
		"a text":                             []byte("my notes on " + mainPackage + "\n"),
		"an empty file":                      nil,
	} {
		if is(content) {
			t.Errorf("%s is taken for a KubeTower executable", what)
		}
	}
}

// The sweep's own case (#781): at one aside name a person's text, at another a
// KubeTower executable. The text stays, the executable goes. A link stays too,
// and what it points at.
func TestTheSweepKeepsAPersonsFile(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "kubetower.exe")
	kubetower := updatertest.KubeTower(t, "windows")
	write := func(name string, content []byte) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), content, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("kubetower.exe.old", []byte("my notes"))
	write("kubetower.exe.1.old", kubetower)
	write("elsewhere.exe", kubetower)
	linked := os.Symlink(filepath.Join(dir, "elsewhere.exe"), filepath.Join(dir, "kubetower.exe.2.old")) == nil
	SweepAside(exe)
	if got, err := os.ReadFile(filepath.Join(dir, "kubetower.exe.old")); err != nil || string(got) != "my notes" {
		t.Errorf("the person's file: %q, %v", got, err)
	}
	if _, err := os.Lstat(filepath.Join(dir, "kubetower.exe.1.old")); !os.IsNotExist(err) {
		t.Errorf("the KubeTower executable set aside is still there: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(dir, "kubetower.exe.2.old")); linked && err != nil {
		t.Errorf("a link is gone: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(dir, "elsewhere.exe")); err != nil {
		t.Errorf("an executable of another name is gone: %v", err)
	}
}

// A file that cannot be opened is not known to be a person's, nor KubeTower's:
// it says so, and stays.
func TestAFileThatCannotBeReadIsNotRecognised(t *testing.T) {
	path := filepath.Join(t.TempDir(), "kubetower.exe.old")
	if err := os.WriteFile(path, updatertest.KubeTower(t, "windows"), 0o200); err != nil {
		t.Fatal(err)
	}
	if f, err := os.Open(path); err == nil {
		_ = f.Close()
		t.Skip("this user reads a file with no read permission (Windows, or root): UNCHECKED here")
	}
	if ours, err := isKubeTower(path); ours || err == nil {
		t.Errorf("got %v, %v; want an error", ours, err)
	}
	RemoveAside(path)
	if _, err := os.Lstat(path); err != nil {
		t.Errorf("the file is gone: %v", err)
	}
}

// carrying is KubeTower's build information as a release holds it, for the
// programs below that hold it as data.
func carrying(t *testing.T, kubetower []byte) []byte {
	t.Helper()
	x := &executable{f: bytes.NewReader(kubetower), size: uint64(len(kubetower))}
	at, ok := x.buildInfoAt()
	if !ok || !x.namesKubeTower(at) {
		t.Fatal("no build information in a release")
	}
	end := bytes.Index(kubetower[at:], []byte(moduleEnd))
	return kubetower[at : at+uint64(end+len(moduleEnd))]
}

// The rule: the build information counts only where the Go linker puts it. A
// Go program that holds KubeTower's as data, in a string and in a variable, an
// archive that holds a whole KubeTower, and an executable whose data section
// holds it further on, are not KubeTower.
func TestKubeTowersBuildInformationHeldAsDataIsNotKubeTower(t *testing.T) {
	for _, goos := range []string{"windows", "linux", "darwin"} {
		kubetower := updatertest.KubeTower(t, goos)
		record := carrying(t, kubetower)
		var literal strings.Builder
		for _, b := range record {
			fmt.Fprintf(&literal, "%d,", b)
		}
		foreign := updatertest.BuildSource(t, goos, "example.com/other", updatertest.Command, fmt.Sprintf(
			"package main\n\nvar held = [...]byte{%s}\n\nvar text = %q\n\nfunc main() { held[0]++; println(held[len(held)-1], text) }\n",
			literal.String(), record))
		if n := bytes.Count(foreign, record); n < 2 {
			t.Fatalf("%s: the foreign program holds the record %d times, want it in a string and in a variable", goos, n)
		}
		x := &executable{f: bytes.NewReader(kubetower), size: uint64(len(kubetower))}
		at, _ := x.buildInfoAt()
		moved := bytes.Clone(kubetower)
		clear(moved[at : at+uint64(len(record))])
		copy(moved[at+uint64(len(record)+15)&^15:], record)
		for what, content := range map[string][]byte{
			"a Go program holding it":       foreign,
			"an archive holding a release":  append(make([]byte, 512), kubetower...),
			"an executable with it further": moved,
			"the record alone":              record,
		} {
			if ours, err := recognise(bytes.NewReader(content), int64(len(content))); ours || err != nil {
				t.Errorf("%s: %s: %v, %v", goos, what, ours, err)
			}
		}
	}
}

// A record that is not whole, or names another package that starts alike, is
// not KubeTower's.
func TestARecordThatIsNotKubeTowersOwnIsRefused(t *testing.T) {
	kubetower := updatertest.KubeTower(t, "windows")
	record := carrying(t, kubetower)
	at := bytes.Index(kubetower, record)
	version := recordHeader + 1 + int(record[recordHeader])
	for what, change := range map[string]func(b []byte){
		"no record":                   func(b []byte) { b[1]++ },
		"32-bit pointers":             func(b []byte) { b[14] = 4 },
		"a big-endian record":         func(b []byte) { b[15] |= 1 },
		"a version past the record":   func(b []byte) { copy(b[recordHeader:], "\xff\xff\xff\xff\xff\xff\xff\xff\xff\x01") },
		"a version with no end":       func(b []byte) { copy(b[recordHeader:], bytes.Repeat([]byte{0xff}, 11)) },
		"a module length of nothing":  func(b []byte) { b[version], b[version+1] = 0x80, 0 },
		"a module length with no end": func(b []byte) { copy(b[version:], bytes.Repeat([]byte{0xff}, 11)) },
		"a module length too long":    func(b []byte) { b[version]++ },
		// The closing mark sits in the version, 26 bytes before the module.
		"a module length that wraps": func(b []byte) {
			made := append([]byte{byte(len(moduleEnd))}, moduleEnd...)
			made = binary.AppendUvarint(made, math.MaxUint64-9)
			copy(b[recordHeader:], append(made, moduleStart+"path\t"+mainPackage+"\n"...))
		},
		"no opening mark":  func(b []byte) { b[bytes.Index(b, []byte(moduleStart))]++ },
		"no closing mark":  func(b []byte) { b[len(record)-1]++ },
		"another package":  func(b []byte) { b[bytes.Index(b, []byte(mainPackage))]++ },
		"a longer package": func(b []byte) { b[bytes.Index(b, []byte(mainPackage+"\n"))+len(mainPackage)] = 'd' },
	} {
		changed := bytes.Clone(kubetower)
		change(changed[at:])
		if ours, err := recognise(bytes.NewReader(changed), int64(len(changed))); ours || err != nil {
			t.Errorf("%s: %v, %v", what, ours, err)
		}
	}
	// 32-bit, and big-endian, ELF files are none of KubeTower's.
	elf := updatertest.KubeTower(t, "linux")
	for at, value := range map[int]byte{4: 1, 5: 2} {
		changed := bytes.Clone(elf)
		changed[at] = value
		if ours, _ := recognise(bytes.NewReader(changed), int64(len(changed))); ours {
			t.Errorf("an ELF file with %d at %d is recognised", value, at)
		}
	}
}

// counted is a file of a declared size, zeros past its content, which counts
// what is read of it.
type counted struct {
	content     []byte
	read, calls int64
}

func (c *counted) ReadAt(p []byte, off int64) (int, error) {
	c.read += int64(len(p))
	c.calls++
	clear(p)
	if off < int64(len(c.content)) {
		copy(p, c.content[off:])
	}
	return len(p), nil
}

// What recognising any file may cost.
const (
	mostReads     = 5
	mostRead      = 32 << 10
	mostAllocated = 64 << 10
)

// cost is recognise over content in a file of size bytes, held to the bounds.
func cost(t *testing.T, what string, content []byte, size int64) bool {
	t.Helper()
	var ours bool
	allocated := uint64(math.MaxUint64)
	// The least of three: another goroutine's allocations count too.
	for range 3 {
		c := &counted{content: content}
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		got, err := recognise(c, size)
		runtime.ReadMemStats(&after)
		ours, allocated = got, min(allocated, after.TotalAlloc-before.TotalAlloc)
		if err != nil {
			t.Errorf("%s: said not to have been read: %v", what, err)
		}
		if c.calls > mostReads || c.read > mostRead {
			t.Errorf("%s: %d bytes in %d reads, want at most %d in %d", what, c.read, c.calls, mostRead, mostReads)
		}
	}
	if allocated > mostAllocated {
		t.Errorf("%s: %d bytes allocated, want at most %d", what, allocated, mostAllocated)
	}
	t.Logf("%s: %d bytes allocated", what, allocated)
	return ours
}

// Files of some 200 KiB whose tables name one long string a thousand times
// over: the standard library's parsers copy it for each entry, 250 MiB in all.
const (
	entries = 2000
	longest = 128 << 10
)

func longNames(b []byte, at int) []byte {
	for i := at; i < len(b)-1; i++ {
		b[i] = 'a'
	}
	return b
}

// manySections is an ELF file: a section header an entry.
func manySections() []byte {
	names := 64 + (entries+2)*64
	b := make([]byte, names+longest)
	copy(b, "\x7fELF\x02\x01\x01")
	le.PutUint16(b[0x10:], 2)
	le.PutUint16(b[0x12:], 62)
	le.PutUint32(b[0x14:], 1)
	le.PutUint64(b[0x28:], 64)
	le.PutUint16(b[0x34:], 64)
	le.PutUint16(b[0x36:], 56)
	le.PutUint16(b[0x3a:], 64)
	le.PutUint16(b[0x3c:], entries+2)
	le.PutUint16(b[0x3e:], 1)
	for i := 1; i < entries+2; i++ {
		le.PutUint32(b[64+64*i+4:], 1)
	}
	le.PutUint32(b[128+4:], 3)
	le.PutUint64(b[128+24:], uint64(names))
	le.PutUint64(b[128+32:], longest)
	return longNames(b, names)
}

// manySymbols is a PE file: a COFF symbol an entry.
func manySymbols() []byte {
	symbols := 64 + 24
	names := symbols + entries*18
	b := make([]byte, names+4+longest)
	copy(b, "MZ")
	le.PutUint32(b[0x3c:], 64)
	copy(b[64:], "PE\x00\x00")
	le.PutUint16(b[64+4:], 0x8664)
	le.PutUint32(b[64+12:], uint32(symbols))
	le.PutUint32(b[64+16:], entries)
	for i := range entries {
		le.PutUint32(b[symbols+18*i+4:], 4)
	}
	le.PutUint32(b[names:], longest+4)
	return longNames(b, names+4)
}

// manyMachSymbols is a Mach-O file: a symbol an entry.
func manyMachSymbols() []byte {
	symbols := 32 + 24
	names := symbols + entries*16
	b := make([]byte, names+longest)
	for i, v := range []uint32{0xfeedfacf, 0x1000007, 0, 2, 1, 24, 0, 0, 2, 24, uint32(symbols), entries, uint32(names), longest} {
		le.PutUint32(b[4*i:], v)
	}
	return longNames(b, names)
}

// Whatever a file's headers claim, recognising it takes a few small reads and
// little memory, and never panics: running out of memory cannot be recovered
// from, and the sweep runs at each start.
func TestRecognisingAnyFileIsBounded(t *testing.T) {
	whole := map[string][]byte{}
	for _, goos := range []string{"windows", "linux", "darwin"} {
		whole[goos] = updatertest.KubeTower(t, goos)
		if !cost(t, "a "+goos+" release", whole[goos], int64(len(whole[goos]))) {
			t.Errorf("a %s release is not recognised", goos)
		}
	}
	for what, content := range map[string][]byte{
		"an ELF file of long section names":  manySections(),
		"a PE file of long symbol names":     manySymbols(),
		"a Mach-O file of long symbol names": manyMachSymbols(),
	} {
		if cost(t, what, content, int64(len(content))) {
			t.Errorf("%s is recognised", what)
		}
	}

	// Tables as large as a header can say, in a file large enough to hold them.
	const huge = int64(1) << 42
	pe, elf, macho := bytes.Clone(whole["windows"]), bytes.Clone(whole["linux"]), bytes.Clone(whole["darwin"])
	le.PutUint16(pe[le.Uint32(pe[0x3c:])+6:], 0xffff)
	le.PutUint16(elf[0x38:], 0xffff)
	le.PutUint32(macho[20:], 1<<24)
	for what, content := range map[string][]byte{"PE": pe, "ELF": elf, "Mach-O": macho} {
		if cost(t, what+" with the largest table", content, huge) {
			t.Errorf("%s with the largest table is recognised", what)
		}
	}

	// Cut short, and with its headers overwritten at random.
	random := rand.New(rand.NewSource(781))
	for goos, content := range whole {
		for cut := 0; cut < 4096; cut += 61 {
			if ours, _ := recognise(bytes.NewReader(content[:cut]), int64(cut)); ours {
				t.Errorf("%s cut at %d bytes is recognised", goos, cut)
			}
		}
		x := &executable{f: bytes.NewReader(content), size: uint64(len(content))}
		record, _ := x.buildInfoAt()
		broken := bytes.Clone(content)
		for range 20000 {
			for range 1 + random.Intn(8) {
				broken[4+random.Intn(1020)] = byte(random.Intn(256))
				broken[record+uint64(random.Intn(128))] = byte(random.Intn(256))
			}
			c := &counted{content: broken}
			if _, err := recognise(c, int64(len(broken))); err != nil || c.calls > mostReads || c.read > mostRead {
				t.Fatalf("%s: %d bytes in %d reads, %v", goos, c.read, c.calls, err)
			}
			copy(broken[:1024], content)
			copy(broken[record:record+128], content[record:])
		}
	}
}

// A disk or a share that fails in the middle of the file is an error, never a
// file known to be somebody else's.
func TestAReadThatFailsMidwayIsAnError(t *testing.T) {
	whole := updatertest.KubeTower(t, "windows")
	for after := range mostReads {
		if ours, err := recognise(&failing{r: bytes.NewReader(whole), left: after}, int64(len(whole))); ours || !errors.Is(err, errDisk) {
			t.Errorf("failing after %d reads: %v, %v; want the disk's error", after, ours, err)
		}
	}
}

var errDisk = errors.New("the disk failed")

type failing struct {
	r    io.ReaderAt
	left int
}

func (f *failing) ReadAt(p []byte, off int64) (int, error) {
	if f.left--; f.left < 0 {
		return 0, errDisk
	}
	return f.r.ReadAt(p, off)
}
