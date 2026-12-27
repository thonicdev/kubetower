package cluster

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"testing"
	"time"

	"k8s.io/client-go/rest"
	clientcmdapi "k8s.io/client-go/tools/clientcmd/api"
)

// The AWS homes' base on a shared host. Another account that made the base
// first, or a base that is a link, must never be written to or swept: the
// marker would land where that account chose, and the sweep would remove what
// the link points at.

// badBase is a base that fails its check against uid, and the directory its
// week-old home is really in.
type badBase struct {
	base, real string
	uid        int
}

// badBases is one base per way a base can fail its check.
func badBases(t *testing.T) map[string]badBase {
	t.Helper()
	old := time.Now().Add(-30 * 24 * time.Hour)
	withOldHome := func(dir string) {
		home := filepath.Join(dir, "SHOP-EKS-1-0123456789ab")
		if err := os.MkdirAll(filepath.Join(home, ".aws"), 0o700); err != nil {
			t.Fatal(err)
		}
		for _, p := range []string{filepath.Join(home, ".aws"), home} {
			if err := os.Chtimes(p, old, old); err != nil {
				t.Fatal(err)
			}
		}
	}
	out := map[string]badBase{}

	open := filepath.Join(t.TempDir(), "open")
	if err := os.Mkdir(open, 0o700); err != nil {
		t.Fatal(err)
	}
	withOldHome(open)
	// Chmod rather than a mode on Mkdir: the umask would clear the bits.
	if err := os.Chmod(open, 0o755); err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" {
		out["mode 0755"] = badBase{base: open, real: open, uid: os.Getuid()}
	}

	theirs := filepath.Join(t.TempDir(), "theirs")
	if err := os.Mkdir(theirs, 0o700); err != nil {
		t.Fatal(err)
	}
	withOldHome(theirs)
	if runtime.GOOS != "windows" {
		out["another account's"] = badBase{base: theirs, real: theirs, uid: os.Getuid() + 1}
	}

	if symlinksWork(t) {
		target := filepath.Join(t.TempDir(), "target")
		if err := os.Mkdir(target, 0o700); err != nil {
			t.Fatal(err)
		}
		withOldHome(target)
		link := filepath.Join(t.TempDir(), "link")
		if err := os.Symlink(target, link); err != nil {
			t.Fatal(err)
		}
		out["a symbolic link"] = badBase{base: link, real: target, uid: os.Getuid()}
	}
	if len(out) == 0 {
		t.Skip("no bad base can be made on this host")
	}
	return out
}

// privateTempDir is a t.TempDir that passes checkPrivateDir: the testing
// package makes it 0755 under the umask, and a base must be 0700.
func privateTempDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.Chmod(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	return dir
}

// cacheTempDir is privateTempDir where a cache directory can be: one no other
// account can change, above it included (trustedCacheDir). A temporary root
// under a directory open to the group, as a umask of 002 makes, is none: the
// directory is then made under the system's own temporary directory (`/tmp`,
// sticky), and where that does not qualify either the test fails and says
// why. It never skips: a skipped test reports `ok` without having run.
//
// Read here on its own rather than through trustedCacheDir, so a mutation of
// the check skips nothing.
func cacheTempDir(t *testing.T) string {
	t.Helper()
	dir := privateTempDir(t)
	open := openAbove(t, dir)
	if open == "" {
		return dir
	}
	if runtime.GOOS == "windows" {
		t.Fatalf("the temporary directory is under %s, which others can change: no cache directory can be here", open)
	}
	root, err := os.MkdirTemp("/tmp", "kubetower-cache-test-")
	if err != nil {
		t.Fatalf("the temporary directory is under %s, which others can change, and /tmp takes none: %v", open, err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(root) })
	if err := os.Chmod(root, 0o700); err != nil {
		t.Fatal(err)
	}
	if other := openAbove(t, root); other != "" {
		t.Fatalf("the temporary directory is under %s and /tmp under %s, which others can change: no cache directory can be made", open, other)
	}
	return root
}

// openAbove is the first directory above dir that the group or others may
// write to without the sticky bit, or "" when there is none.
func openAbove(t *testing.T, dir string) string {
	t.Helper()
	for p := filepath.Dir(dir); ; p = filepath.Dir(p) {
		info, err := os.Stat(p)
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm()&0o022 != 0 && info.Mode()&os.ModeSticky == 0 {
			return fmt.Sprintf("%s, mode %#o", p, info.Mode().Perm())
		}
		if filepath.Dir(p) == p {
			return ""
		}
	}
}

func entries(t *testing.T, dir string) []string {
	t.Helper()
	list, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range list {
		names = append(names, e.Name())
	}
	return names
}

func TestARefusedBaseIsNeitherSweptNorMarked(t *testing.T) {
	for name, b := range badBases(t) {
		t.Run(name, func(t *testing.T) {
			removed, err := sweepAWSHomesAs(b.base, b.uid, time.Now(), 7, nobodyElse)
			if err == nil || removed != 0 {
				t.Fatalf("the sweep accepted %s: removed=%d err=%v", name, removed, err)
			}
			if got := entries(t, b.real); len(got) != 1 || got[0] != "SHOP-EKS-1-0123456789ab" {
				t.Errorf("the refused base was changed: it now holds %v", got)
			}
		})
	}
}

func TestARefusedBaseGetsNoHome(t *testing.T) {
	for name, b := range badBases(t) {
		if b.uid != os.Getuid() {
			// separate checks against this account; its owner refusal is
			// checkPrivateDir's, covered by the sweep above.
			continue
		}
		t.Run(name, func(t *testing.T) {
			home := awsHome{Base: b.base, Getenv: func(string) string { return "" }}
			cfg := &rest.Config{ExecProvider: execConfig(clientcmdapi.ExecEnvVar{Name: "AWS_PROFILE", Value: "plain"})}
			dir, changed, err := home.separate(cfg, "SHOP-EKS-2")
			if err == nil || changed || dir != "" {
				t.Fatalf("separate used %s: dir=%q changed=%v err=%v", name, dir, changed, err)
			}
			if hasEnv(cfg.ExecProvider.Env, "HOME") {
				t.Error("the exec block was redirected into a refused base")
			}
			if got := entries(t, b.real); len(got) != 1 || got[0] != "SHOP-EKS-1-0123456789ab" {
				t.Errorf("the refused base was written to: it now holds %v", got)
			}
		})
	}
}

// A `.live-<pid>` link planted in a good base is replaced, never written
// through: its target keeps its content.
func TestTheLiveMarkerDoesNotFollowALink(t *testing.T) {
	requireSymlinks(t)
	victim := filepath.Join(t.TempDir(), "victim")
	if err := os.WriteFile(victim, []byte("precious"), 0o600); err != nil {
		t.Fatal(err)
	}
	base := privateTempDir(t)
	const self = 7
	marker := filepath.Join(base, liveMarkerPrefix+strconv.Itoa(self))
	if err := os.Symlink(victim, marker); err != nil {
		t.Fatal(err)
	}

	if _, err := sweepAWSHomes(base, time.Now(), self, nobodyElse); err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(victim); err != nil || string(got) != "precious" {
		t.Fatalf("the marker was written through the link: the target now reads %q (%v)", got, err)
	}
	info, err := os.Lstat(marker)
	if err != nil {
		t.Fatalf("no marker for this console: %v", err)
	}
	if !info.Mode().IsRegular() {
		t.Errorf("the marker is %v, want a regular file", info.Mode())
	}
}

func TestCheckPrivateDir(t *testing.T) {
	good := privateTempDir(t)
	if err := checkPrivateDir(good, os.Getuid()); err != nil {
		t.Fatalf("a private directory of this account's was refused: %v", err)
	}
	for name, b := range badBases(t) {
		if err := checkPrivateDir(b.base, b.uid); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
}

// pointCacheDir points os.UserCacheDir at dir on whichever system this runs:
// $XDG_CACHE_HOME on Linux and the BSDs, $HOME/Library/Caches on macOS,
// %LocalAppData% on Windows. It answers what os.UserCacheDir now says.
func pointCacheDir(t *testing.T, dir string) string {
	t.Helper()
	t.Setenv("XDG_CACHE_HOME", dir)
	t.Setenv("LocalAppData", dir)
	if runtime.GOOS == "darwin" || runtime.GOOS == "ios" {
		t.Setenv("HOME", dir)
		if err := os.MkdirAll(filepath.Join(dir, "Library", "Caches"), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	got, err := os.UserCacheDir()
	if err != nil {
		t.Fatal(err)
	}
	return got
}

// The homes and the markers live in the cache directory, out of reach of the
// temp cleaners, on every system.
func TestTheAWSBaseIsInTheUserCacheDirectory(t *testing.T) {
	cache := pointCacheDir(t, cacheTempDir(t))
	if got, want := awsHomeBase(), filepath.Join(cache, "kubetower", "aws"); got != want {
		t.Errorf("the base is %q, want %q under the cache directory", got, want)
	}
}

// With no cache directory to use, the per-user temporary base, as before.
func TestTheAWSBaseIsPerUserWithNoCacheDirectory(t *testing.T) {
	if runtime.GOOS == "windows" || runtime.GOOS == "darwin" {
		t.Skip("the cache directory follows XDG_CACHE_HOME on Linux only")
	}
	t.Setenv("XDG_CACHE_HOME", filepath.Join(t.TempDir(), "none"))
	t.Setenv("XDG_RUNTIME_DIR", "")
	if got, want := awsHomeBase(), filepath.Join(os.TempDir(), fmt.Sprintf("kubetower-aws-%d", os.Getuid())); got != want {
		t.Errorf("with no cache or runtime directory the base is %q, want %q", got, want)
	}
	dir := privateTempDir(t)
	t.Setenv("XDG_RUNTIME_DIR", dir)
	if got, want := awsHomeBase(), filepath.Join(dir, "kubetower", "aws"); got != want {
		t.Errorf("the base is %q, want %q under $XDG_RUNTIME_DIR", got, want)
	}
	// A relative XDG_CACHE_HOME is no cache directory either.
	t.Setenv("XDG_CACHE_HOME", "relative")
	if got := awsHomeBase(); got != filepath.Join(dir, "kubetower", "aws") {
		t.Errorf("a relative cache directory was used: %q", got)
	}
}

// A base in the cache directory that another account could reach into is
// refused as one in the temporary directory is: not swept, not marked.
func TestABaseInTheCacheDirectoryThatIsOpenIsRefused(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the mode check is Unix-only")
	}
	cache := pointCacheDir(t, cacheTempDir(t))
	base := filepath.Join(cache, "kubetower", "aws")
	if err := os.MkdirAll(base, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(base, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := SweepAWSHomes(); err == nil {
		t.Error("a base of mode 0755 in the cache directory was swept")
	}
	if got := entries(t, base); len(got) != 0 {
		t.Errorf("the refused base was marked: %v", got)
	}
}

// createNoFollow never writes through what is already at its path: a link to
// a file, a link to nowhere, or a file. The marker's remove-first is one layer;
// this is the other, and it holds alone.
func TestCreateNoFollowRefusesWhatIsAlreadyThere(t *testing.T) {
	dir := privateTempDir(t)
	// A plain file and a free path first: where no link can be made (Windows
	// without the privilege), O_EXCL alone does the work, and these still run.
	plain := filepath.Join(dir, "plain")
	if err := os.WriteFile(plain, []byte("kept"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := createNoFollow(plain, "", 0o600); err == nil {
		t.Error("createNoFollow(plain) succeeded over what was there")
	}
	if got, _ := os.ReadFile(plain); string(got) != "kept" {
		t.Errorf("the existing file reads %q, want it untouched", got)
	}
	fresh := filepath.Join(dir, "fresh")
	if err := createNoFollow(fresh, "", 0o600); err != nil {
		t.Fatalf("createNoFollow on a free path: %v", err)
	}

	target := filepath.Join(t.TempDir(), "precious")
	if err := os.WriteFile(target, []byte("precious"), 0o600); err != nil {
		t.Fatal(err)
	}
	nowhere := filepath.Join(t.TempDir(), "nowhere")
	linked, dangling := filepath.Join(dir, "linked"), filepath.Join(dir, "dangling")
	if err := os.Symlink(target, linked); err != nil {
		t.Skipf("no symbolic links here: %v", err)
	}
	if err := os.Symlink(nowhere, dangling); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{linked, dangling} {
		if err := createNoFollow(path, "", 0o600); err == nil {
			t.Errorf("createNoFollow(%s) succeeded over what was there", filepath.Base(path))
		}
	}
	if got, err := os.ReadFile(target); err != nil || string(got) != "precious" {
		t.Errorf("the link's target reads %q, %v; want it untouched", got, err)
	}
	if _, err := os.Lstat(nowhere); !os.IsNotExist(err) {
		t.Errorf("the dangling link's target was created: %v", err)
	}
}

// A link planted between markLive's remove and its create is refused, and
// what it points at is left as it was.
func TestMarkLiveRefusesALinkPlantedAfterItsRemove(t *testing.T) {
	base := privateTempDir(t)
	target := filepath.Join(t.TempDir(), "precious")
	if err := os.WriteFile(target, []byte("precious"), 0o600); err != nil {
		t.Fatal(err)
	}
	probe := filepath.Join(t.TempDir(), "probe")
	if err := os.Symlink(target, probe); err != nil {
		t.Skipf("no symbolic links here: %v", err)
	}
	was := removeLiveMarker
	t.Cleanup(func() { removeLiveMarker = was })
	removeLiveMarker = func(path string) error {
		if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
			t.Fatalf("the stub's remove: %v", err)
		}
		if err := os.Symlink(target, path); err != nil {
			t.Fatalf("the stub could not plant its link: %v", err)
		}
		return nil
	}
	// Refused because something is there, and for no other reason.
	if err := markLive(base, 4242); !errors.Is(err, fs.ErrExist) {
		t.Errorf("markLive over a link planted after its remove: %v, want an error that something exists", err)
	}
	if got, err := os.ReadFile(target); err != nil || string(got) != "precious" {
		t.Errorf("the link's target reads %q, %v; want it untouched", got, err)
	}
}

// With no cache directory the homes fall back to the per-user temporary base,
// and that base gets the same control as the cache one: made 0700, read back
// before a home is put in it, refused once another account could reach in.
func TestWithNoCacheDirectoryTheFallbackBaseIsStillChecked(t *testing.T) {
	if runtime.GOOS == "windows" || runtime.GOOS == "darwin" {
		t.Skip("the cache directory follows XDG_CACHE_HOME on Linux only, and the mode check is Unix-only")
	}
	t.Setenv("XDG_CACHE_HOME", filepath.Join(t.TempDir(), "none"))
	run := privateTempDir(t)
	t.Setenv("XDG_RUNTIME_DIR", run)
	base := awsHomeBase()
	if want := filepath.Join(run, "kubetower", "aws"); base != want {
		t.Fatalf("with no cache directory the base is %q, want the per-user %q", base, want)
	}

	h := awsHome{Base: base, Getenv: func(string) string { return "" }}
	cfg := &rest.Config{ExecProvider: execConfig(clientcmdapi.ExecEnvVar{Name: "AWS_PROFILE", Value: "plain"})}
	if _, changed, err := h.separate(cfg, "SHOP-EKS-1"); err != nil || !changed {
		t.Fatalf("the fallback base was not used: changed=%v err=%v", changed, err)
	}
	info, err := os.Lstat(base)
	if err != nil {
		t.Fatal(err)
	}
	if perm := info.Mode().Perm(); perm != 0o700 {
		t.Errorf("the fallback base is mode %#o, want 0700", perm)
	}
	if err := checkPrivateDir(base, os.Getuid()); err != nil {
		t.Errorf("the fallback base fails its own check: %v", err)
	}

	// Opened to the group and others: refused for a new home, and not swept.
	if err := os.Chmod(base, 0o755); err != nil {
		t.Fatal(err)
	}
	cfg = &rest.Config{ExecProvider: execConfig(clientcmdapi.ExecEnvVar{Name: "AWS_PROFILE", Value: "plain"})}
	if _, changed, err := h.separate(cfg, "SHOP-EKS-2"); err == nil || changed {
		t.Errorf("a fallback base of mode 0755 was used: changed=%v err=%v", changed, err)
	}
	if _, err := SweepAWSHomes(); err == nil {
		t.Error("a fallback base of mode 0755 was swept")
	}
}

// A cache directory another account could change is no cache directory: the
// base falls back to the per-user temporary one. Open to others, a link, or
// under a directory others may write to without the sticky bit. Each case is
// built where a cache directory can be (cacheTempDir), so the fallback comes
// from the case and never from the host's temporary root.
func TestACacheDirectoryOthersCanChangeIsNotUsed(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("the cache directory follows XDG_CACHE_HOME on Linux only")
	}
	t.Setenv("XDG_RUNTIME_DIR", "")
	fallback := filepath.Join(os.TempDir(), fmt.Sprintf("kubetower-aws-%d", os.Getuid()))
	cases := map[string]func(t *testing.T) string{
		"open to others": func(t *testing.T) string {
			dir := cacheTempDir(t)
			if err := os.Chmod(dir, 0o777); err != nil {
				t.Fatal(err)
			}
			return dir
		},
		"a symbolic link": func(t *testing.T) string {
			link := filepath.Join(cacheTempDir(t), "cache")
			if err := os.Symlink(cacheTempDir(t), link); err != nil {
				t.Fatal(err)
			}
			return link
		},
		"under a directory others may write to": func(t *testing.T) string {
			open := cacheTempDir(t)
			if err := os.Chmod(open, 0o777); err != nil {
				t.Fatal(err)
			}
			dir := filepath.Join(open, "cache")
			if err := os.Mkdir(dir, 0o700); err != nil {
				t.Fatal(err)
			}
			return dir
		},
	}
	cases["through a link into a directory others may write to"] = func(t *testing.T) string {
		// Every directory on the path as written passes: the link's target
		// is private. The one above that target is open to all.
		open := cacheTempDir(t)
		if err := os.Chmod(open, 0o777); err != nil {
			t.Fatal(err)
		}
		target := filepath.Join(open, "home")
		if err := os.Mkdir(target, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.Mkdir(filepath.Join(target, "cache"), 0o700); err != nil {
			t.Fatal(err)
		}
		link := filepath.Join(cacheTempDir(t), "home")
		if err := os.Symlink(target, link); err != nil {
			t.Fatal(err)
		}
		return filepath.Join(link, "cache")
	}
	cases["open to the group"] = func(t *testing.T) string {
		dir := cacheTempDir(t)
		if err := os.Chmod(dir, 0o775); err != nil {
			t.Fatal(err)
		}
		return dir
	}
	if os.Getuid() != 0 {
		// Root's own directories are trusted above a cache directory, never as
		// one: /usr belongs to root, not to this account.
		cases["owned by root"] = func(*testing.T) string { return "/usr" }
	}
	for name, dirFor := range cases {
		t.Run(name, func(t *testing.T) {
			t.Setenv("XDG_CACHE_HOME", dirFor(t))
			if got := awsHomeBase(); got != fallback {
				t.Errorf("the base is %q, want the per-user temporary %q", got, fallback)
			}
		})
	}
}

// The usual cache directories pass: 0755 (readable, not writable, by others),
// and one under a sticky directory others may write to, as /tmp is.
func TestACacheDirectoryOnlyThisAccountCanChangeIsUsed(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("the cache directory follows XDG_CACHE_HOME on Linux only")
	}
	dir := cacheTempDir(t)
	if err := os.Chmod(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("XDG_CACHE_HOME", dir)
	if got, want := awsHomeBase(), filepath.Join(dir, "kubetower", "aws"); got != want {
		t.Errorf("a 0755 cache directory gave %q, want %q", got, want)
	}
	sticky := cacheTempDir(t)
	if err := os.Chmod(sticky, 0o777|os.ModeSticky); err != nil {
		t.Fatal(err)
	}
	under := filepath.Join(sticky, "cache")
	if err := os.Mkdir(under, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("XDG_CACHE_HOME", under)
	if got, want := awsHomeBase(), filepath.Join(under, "kubetower", "aws"); got != want {
		t.Errorf("a cache directory under a sticky one gave %q, want %q", got, want)
	}
}

// The kubetower directory between the cache one and aws is read back when it
// is there: a link, or one open to others, sends the base to the fallback.
func TestALooseKubetowerDirectoryInTheCacheIsNotUsed(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("the cache directory follows XDG_CACHE_HOME on Linux only")
	}
	t.Setenv("XDG_RUNTIME_DIR", "")
	fallback := filepath.Join(os.TempDir(), fmt.Sprintf("kubetower-aws-%d", os.Getuid()))
	t.Run("open to others", func(t *testing.T) {
		cache := cacheTempDir(t)
		t.Setenv("XDG_CACHE_HOME", cache)
		if err := os.Mkdir(filepath.Join(cache, "kubetower"), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(filepath.Join(cache, "kubetower"), 0o777); err != nil {
			t.Fatal(err)
		}
		if got := awsHomeBase(); got != fallback {
			t.Errorf("the base is %q, want %q", got, fallback)
		}
	})
	t.Run("a symbolic link", func(t *testing.T) {
		cache := cacheTempDir(t)
		t.Setenv("XDG_CACHE_HOME", cache)
		if err := os.Symlink(privateTempDir(t), filepath.Join(cache, "kubetower")); err != nil {
			t.Fatal(err)
		}
		if got := awsHomeBase(); got != fallback {
			t.Errorf("the base is %q, want %q", got, fallback)
		}
	})
	t.Run("private", func(t *testing.T) {
		cache := cacheTempDir(t)
		t.Setenv("XDG_CACHE_HOME", cache)
		if err := os.Mkdir(filepath.Join(cache, "kubetower"), 0o700); err != nil {
			t.Fatal(err)
		}
		if got, want := awsHomeBase(), filepath.Join(cache, "kubetower", "aws"); got != want {
			t.Errorf("the base is %q, want %q", got, want)
		}
	})
}

// %LocalAppData% is taken as written by os.UserCacheDir, so a relative one is
// refused here rather than resolved against the working directory.
func TestARelativeLocalAppDataIsNoCacheDirectory(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("os.UserCacheDir refuses a relative directory itself elsewhere")
	}
	t.Setenv("LocalAppData", "relative")
	if got := PerUserCacheDir(); got != "" {
		t.Errorf("a relative %%LocalAppData%% gave %q", got)
	}
}
