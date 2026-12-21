package updater

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"math/rand"
	"os"
	"path/filepath"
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

// counted is a file of a declared size, zeros past its content, which counts
// what is read of it.
type counted struct {
	content     []byte
	size        int64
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

// Whatever a file's headers claim, recognising it reads a bounded amount and
// never panics.
func TestRecognisingAMalformedFileIsBounded(t *testing.T) {
	try := func(content []byte, size int64) (*counted, bool) {
		c := &counted{content: content, size: size}
		ours, err := recognise(c, size)
		if err != nil {
			t.Fatalf("a malformed file is said not to have been read: %v", err)
		}
		if c.read > recogniseBytes || c.calls > recogniseReads {
			t.Fatalf("read %d bytes in %d calls", c.read, c.calls)
		}
		return c, ours
	}
	const huge = int64(1) << 42

	// A PE whose data sections claim 1.75 GiB of a file of 4 TiB: the search for
	// the build information stops at the bound.
	pe := bytes.Clone(updatertest.KubeTower(t, "windows"))
	header := int(binary.LittleEndian.Uint32(pe[0x3c:]))
	sections := header + 24 + int(binary.LittleEndian.Uint16(pe[header+20:]))
	for i := range int(binary.LittleEndian.Uint16(pe[header+6:])) {
		s := pe[sections+40*i:]
		if binary.LittleEndian.Uint32(s[36:])&0x80000000 == 0 {
			continue
		}
		binary.LittleEndian.PutUint32(s[8:], 0x70000000)
		binary.LittleEndian.PutUint32(s[16:], 0x70000000)
		binary.LittleEndian.PutUint32(s[20:], 0x80000000)
	}
	c, ours := try(pe, huge)
	if ours {
		t.Error("a file with no build information is recognised")
	}
	if c.read < recogniseBytes/2 {
		t.Errorf("only %d bytes were read: the bound was not reached, so not tested", c.read)
	}

	// An ELF whose section names are compressed is refused before debug/elf
	// unpacks them; so is one that hides which section holds them.
	elf := updatertest.KubeTower(t, "linux")
	packed := bytes.Clone(elf)
	table, size, names := binary.LittleEndian.Uint64(packed[0x28:]), binary.LittleEndian.Uint16(packed[0x3a:]), binary.LittleEndian.Uint16(packed[0x3e:])
	packed[table+uint64(names)*uint64(size)+9] |= 0x08
	hidden := bytes.Clone(elf)
	binary.LittleEndian.PutUint16(hidden[0x3e:], 0xffff)
	for what, content := range map[string][]byte{"compressed": packed, "hidden": hidden} {
		c, ours := try(content, int64(len(content)))
		if ours || c.calls > 2 {
			t.Errorf("section names %s: recognised %v, %d reads", what, ours, c.calls)
		}
	}

	// Cut short, and with its headers overwritten at random.
	random := rand.New(rand.NewSource(781))
	for _, goos := range []string{"windows", "linux", "darwin"} {
		whole := updatertest.KubeTower(t, goos)
		for cut := 0; cut < 4096; cut += 61 {
			if _, ours := try(whole[:cut], int64(cut)); ours {
				t.Errorf("%s cut at %d bytes is recognised", goos, cut)
			}
		}
		for range 2000 {
			broken := bytes.Clone(whole[:4096])
			for range 1 + random.Intn(8) {
				broken[4+random.Intn(1020)] = byte(random.Intn(256))
			}
			try(append(broken, whole[4096:]...), int64(len(whole)))
		}
	}
}

// A disk or a share that fails in the middle of the file is an error, never a
// file known to be somebody else's.
func TestAReadThatFailsMidwayIsAnError(t *testing.T) {
	whole := updatertest.KubeTower(t, "windows")
	for after := range 3 {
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

// A panic while reading is a file not recognised, never a console that stops.
func TestAPanicWhileRecognisingIsContained(t *testing.T) {
	if builtFromKubeTower(panics{}) {
		t.Error("recognised")
	}
}

type panics struct{}

func (panics) ReadAt([]byte, int64) (int, error) { panic("a malformed file") }
