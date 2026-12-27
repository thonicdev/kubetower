package cluster

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"sync"
	"syscall"
	"testing"
	"time"

	"k8s.io/client-go/rest"
	clientcmdapi "k8s.io/client-go/tools/clientcmd/api"

	"github.com/thonicdev/kubetower/internal/cluster/execenv"
	"github.com/thonicdev/kubetower/internal/cluster/procstart"
)

func TestWhetherAProfileUsesSSO(t *testing.T) {
	dir := t.TempDir()
	config := filepath.Join(dir, "config")
	body := testAWSConfig + `
[profile role-on-sso]
role_arn = arn:aws:iam::123456789012:role/Deploy
source_profile = prodDevOps

[profile role-on-keys]
role_arn = arn:aws:iam::123456789012:role/Deploy
source_profile = plain

[profile loop-a]
source_profile = loop-b

[profile loop-b]
source_profile = loop-a

[profile Upper]
SSO_Start_URL = https://example.awsapps.com/start
`
	if err := os.WriteFile(config, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		file, profile string
		want          bool
	}{
		{config, "default", true},
		{config, "prodDevOps", true},
		{config, "plain", false},
		{config, "role-on-sso", true},
		{config, "role-on-keys", false},
		{config, "loop-a", true},
		{config, "Upper", true},
		{config, "corp", false},
		{config, "undefined", false},
		{filepath.Join(dir, "absent"), "default", false},
		{dir, "default", true},
		{"", "default", true},
	}
	for _, tc := range cases {
		if got := ProfileUsesSSO(tc.file, tc.profile); got != tc.want {
			t.Errorf("ProfileUsesSSO(%s, %q) = %v, want %v", filepath.Base(tc.file), tc.profile, got, tc.want)
		}
	}
}

// #174 item 6: an SSO profile on a machine that has never signed in (no
// ~/.aws/sso), where the link cannot be made, keeps the shared cache: its
// first `aws sso login` must be seen without a restart.
func TestAnSSOProfileKeepsTheSharedCacheWhenTheLinkFails(t *testing.T) {
	home, root := awsHomeForTest(t)
	home.SSODir = filepath.Join(root, "user", ".aws", "sso")
	if err := os.MkdirAll(filepath.Dir(filepath.Dir(home.SSODir)), 0o700); err != nil {
		t.Fatal(err)
	}
	// A real directory where the link belongs: the link fails on every platform.
	if err := os.MkdirAll(filepath.Join(homeFor(home.Base, "SHOP-EKS-1"), ".aws", "sso"), 0o700); err != nil {
		t.Fatal(err)
	}

	cfg := &rest.Config{ExecProvider: execConfig(clientcmdapi.ExecEnvVar{Name: "AWS_PROFILE", Value: "prodDevOps"})}
	_, changed, err := home.separate(cfg, "SHOP-EKS-1")
	if err == nil || changed {
		t.Fatalf("changed=%v err=%v", changed, err)
	}
	if got := envOf(cfg)["HOME"]; got != "" {
		t.Errorf("HOME was set to %q on an SSO profile without the link", got)
	}
	if _, err := os.Stat(filepath.Join(root, "user", ".aws")); err == nil {
		t.Error("~/.aws was left behind by a link that could not be made")
	}
}

// On a host that cannot link at all, a profile that does not use SSO still
// gets its own home, and the missing link is reported for that context.
func TestAProfileWithoutSSOGetsItsHomeWhereNoLinkCanBeMade(t *testing.T) {
	home, _ := awsHomeForTest(t)
	home.NoLink = errors.New("symlink: A required privilege is not held by the client")
	var told []string
	home.OnNoLink = func(context string, why error) {
		told = append(told, context+": "+why.Error())
	}

	cfg := &rest.Config{ExecProvider: execConfig(clientcmdapi.ExecEnvVar{Name: "AWS_PROFILE", Value: "plain"})}
	dir, changed, err := home.separate(cfg, "SHOP-EKS-1")
	if err != nil || !changed {
		t.Fatalf("changed=%v err=%v", changed, err)
	}
	if got := envOf(cfg)["HOME"]; got != dir {
		t.Errorf("HOME is %q, want %q", got, dir)
	}
	if _, err := os.Lstat(filepath.Join(dir, ".aws", "sso")); err == nil {
		t.Error("a link was attempted on a host that cannot make one")
	}
	if len(told) != 1 || told[0] != "SHOP-EKS-1: symlink: A required privilege is not held by the client" {
		t.Errorf("the missing link was reported as %q", told)
	}
}

// #174 item 8: a link that fails on one context is reported, with its reason.
func TestALinkThatFailsIsReported(t *testing.T) {
	home, _ := awsHomeForTest(t)
	if home.SSODir == "" {
		t.Skip("no directory symlinks on this host")
	}
	var told []error
	home.OnNoLink = func(_ string, why error) { told = append(told, why) }
	if err := os.MkdirAll(filepath.Join(homeFor(home.Base, "SHOP-EKS-1"), ".aws", "sso"), 0o700); err != nil {
		t.Fatal(err)
	}
	cfg := &rest.Config{ExecProvider: execConfig(clientcmdapi.ExecEnvVar{Name: "AWS_PROFILE", Value: "plain"})}
	if _, changed, err := home.separate(cfg, "SHOP-EKS-1"); err != nil || !changed {
		t.Fatalf("changed=%v err=%v", changed, err)
	}
	if len(told) != 1 || told[0] == nil {
		t.Fatalf("reported %v, want one reason", told)
	}
}

// #174 item 10: two homes linked at once, one of which cannot be, never leave
// the other with a dangling link. Without the lock, the failing one removes
// the ~/.aws/sso it created after the other linked it.
func TestTwoLinksAtOnceLeaveNoDanglingLink(t *testing.T) {
	requireSymlinks(t)
	for i := 0; i < 300; i++ {
		root := t.TempDir()
		sso := filepath.Join(root, "user", ".aws", "sso")
		good := filepath.Join(root, "good", "sso")
		bad := filepath.Join(root, "bad", "sso")
		for _, d := range []string{filepath.Dir(good), bad} {
			if err := os.MkdirAll(d, 0o700); err != nil {
				t.Fatal(err)
			}
		}
		var wg sync.WaitGroup
		var goodErr error
		wg.Add(2)
		go func() { defer wg.Done(); _ = ShareSSO(sso, bad) }()
		go func() { defer wg.Done(); goodErr = ShareSSO(sso, good) }()
		wg.Wait()
		if goodErr != nil {
			t.Fatalf("round %d: the link that can be made failed: %v", i, goodErr)
		}
		if _, err := os.Stat(good); err != nil {
			t.Fatalf("round %d: the link was left dangling: %v", i, err)
		}
	}
}

func TestStaleAWSHomesAreSweptAtStartUp(t *testing.T) {
	requireSymlinks(t)
	base := privateTempDir(t)
	now := time.Now()
	shared := filepath.Join(t.TempDir(), "sso")
	if err := os.MkdirAll(filepath.Join(shared, "cache"), 0o700); err != nil {
		t.Fatal(err)
	}
	token := filepath.Join(shared, "cache", "token.json")
	if err := os.WriteFile(token, []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}

	mk := func(name string, age time.Duration, withLink bool) string {
		dir := filepath.Join(base, name)
		cache := filepath.Join(dir, ".aws", "cli", "cache")
		if err := os.MkdirAll(cache, 0o700); err != nil {
			t.Fatal(err)
		}
		if withLink {
			if err := os.Symlink(shared, filepath.Join(dir, ".aws", "sso")); err != nil {
				t.Fatal(err)
			}
		}
		when := now.Add(-age)
		for _, p := range []string{cache, filepath.Dir(cache), filepath.Join(dir, ".aws"), dir} {
			if err := os.Chtimes(p, when, when); err != nil {
				t.Fatal(err)
			}
		}
		return dir
	}
	oldGKE := mk("gke_example_europe-west1_shop-0123456789ab", 30*24*time.Hour, false)
	oldEKS := mk("SHOP-EKS-1-0123456789ab", 8*24*time.Hour, false)
	recent := mk("SHOP-EKS-2-0123456789ab", time.Hour, false)
	// A home whose files are old but whose cache was refreshed an hour ago.
	refreshed := mk("SHOP-EKS-3-0123456789ab", 30*24*time.Hour, false)
	entry := filepath.Join(refreshed, ".aws", "cli", "cache", "entry.json")
	if err := os.WriteFile(entry, []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	probe := mk("symlink-probe-123", 2*time.Hour, false)
	freshProbe := mk("symlink-probe-456", time.Minute, false)

	removed, err := sweepAWSHomes(base, now, 1, nobodyElse)
	if err != nil {
		t.Fatal(err)
	}
	if removed != 3 {
		t.Errorf("removed %d, want 3", removed)
	}
	for _, gone := range []string{oldGKE, oldEKS, probe} {
		if _, err := os.Stat(gone); err == nil {
			t.Errorf("%s was kept", filepath.Base(gone))
		}
	}
	for _, kept := range []string{recent, refreshed, freshProbe} {
		if _, err := os.Stat(kept); err != nil {
			t.Errorf("%s was removed", filepath.Base(kept))
		}
	}

	if n, err := sweepAWSHomes(filepath.Join(base, "absent"), now, 1, nobodyElse); n != 0 || err != nil {
		t.Errorf("an absent base: %d, %v", n, err)
	}
}

// The sweep removes a home's link to the shared SSO cache, never the cache.
func TestTheSweepNeverFollowsTheSSOLink(t *testing.T) {
	requireSymlinks(t)
	base := privateTempDir(t)
	shared := filepath.Join(t.TempDir(), "sso")
	token := filepath.Join(shared, "cache", "token.json")
	if err := os.MkdirAll(filepath.Dir(token), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(token, []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(base, "SHOP-EKS-1-0123456789ab")
	if err := os.MkdirAll(filepath.Join(dir, ".aws"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(shared, filepath.Join(dir, ".aws", "sso")); err != nil {
		t.Fatal(err)
	}
	if removed, err := sweepAWSHomes(base, time.Now().Add(30*24*time.Hour), 1, nobodyElse); err != nil || removed != 1 {
		t.Fatalf("removed=%d err=%v", removed, err)
	}
	if _, err := os.Stat(token); err != nil {
		t.Fatalf("the shared SSO token went with the home: %v", err)
	}
}

// #174 item 6: the probe runs whether or not ~/.aws/sso exists yet, so a host
// that cannot link is known before its first `aws sso login`.
func TestTheLinkIsProbedBeforeTheFirstSSOLogin(t *testing.T) {
	user := t.TempDir()
	if err := os.MkdirAll(filepath.Join(user, ".aws"), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", user)
	t.Setenv("USERPROFILE", user)
	t.Setenv("AWS_CONFIG_FILE", "")
	probe := symlinkProbe
	t.Cleanup(func() { symlinkProbe = probe })
	symlinkProbe = func(string) error { return errors.New("symlink: A required privilege is not held by the client") }

	if home := defaultAWSHome(); home.NoLink == nil {
		t.Fatal("a host that cannot link was not noticed while ~/.aws/sso does not exist")
	}
	if _, err := os.Stat(filepath.Join(user, ".aws", "sso")); err == nil {
		t.Error("the probe created ~/.aws/sso")
	}

	// With no AWS configuration at all, nothing is probed, so nothing is made.
	bare := t.TempDir()
	t.Setenv("HOME", bare)
	t.Setenv("USERPROFILE", bare)
	probed := false
	symlinkProbe = func(string) error { probed = true; return nil }
	if home := defaultAWSHome(); probed || home.NoLink != nil {
		t.Errorf("probed %v with no ~/.aws: %v", probed, home.NoLink)
	}
}

func nobodyElse(int) bool { return false }

// Another console running keeps every home: it may hold a client whose home
// nothing has touched for a week. A marker of a process that is gone is
// removed, and this console writes its own.
func TestNoHomeIsSweptWhileAnotherConsoleRuns(t *testing.T) {
	base := privateTempDir(t)
	old := filepath.Join(base, "SHOP-EKS-1-0123456789ab")
	if err := os.MkdirAll(filepath.Join(old, ".aws"), 0o700); err != nil {
		t.Fatal(err)
	}
	when := time.Now().Add(-30 * 24 * time.Hour)
	for _, p := range []string{filepath.Join(old, ".aws"), old} {
		if err := os.Chtimes(p, when, when); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{".live-41", ".live-42", ".live-junk"} {
		if err := os.WriteFile(filepath.Join(base, name), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	running := func(pid int) bool { return pid == 41 }

	if removed, err := sweepAWSHomes(base, time.Now(), 7, running); err != nil || removed != 0 {
		t.Fatalf("removed=%d err=%v while 41 runs", removed, err)
	}
	if _, err := os.Stat(old); err != nil {
		t.Error("the home was removed while another console runs")
	}
	for name, want := range map[string]bool{".live-41": true, ".live-42": false, ".live-junk": false, ".live-7": true} {
		if _, err := os.Stat(filepath.Join(base, name)); (err == nil) != want {
			t.Errorf("%s present=%v, want %v", name, err == nil, want)
		}
	}

	// 41 gone: the next start sweeps.
	if removed, err := sweepAWSHomes(base, time.Now(), 8, nobodyElse); err != nil || removed != 1 {
		t.Fatalf("removed=%d err=%v once 41 is gone", removed, err)
	}
	if _, err := os.Stat(old); err == nil {
		t.Error("the stale home was kept with no other console")
	}
}

// takenOver checks, for a running process, that a marker with another start
// time is no console's, and that one with its own, or with none, is.
func takenOver(t *testing.T, pid int) {
	t.Helper()
	_, start := procstart.Of(pid)
	if start == "" && runtime.GOOS == "windows" {
		t.Fatalf("no start time can be read for process %d", pid)
	}
	if start == "" {
		t.Skipf("no start time can be read for process %d here", pid)
	}
	for text, swept := range map[string]bool{"0": true, start: false, "": false} {
		base := privateTempDir(t)
		old := filepath.Join(base, "SHOP-EKS-1-0123456789ab")
		if err := os.Mkdir(old, 0o700); err != nil {
			t.Fatal(err)
		}
		marker := liveMarker(base, pid)
		if err := os.WriteFile(marker, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := sweepAWSHomes(base, time.Now().Add(30*24*time.Hour), pid+1, processAlive); err != nil {
			t.Fatal(err)
		}
		for _, path := range []string{old, marker} {
			if _, err := os.Stat(path); (err != nil) != swept {
				t.Errorf("a marker holding %q for a process started at %q: %s removed=%v, want %v",
					text, start, filepath.Base(path), err != nil, swept)
			}
		}
	}
}

// unreadableStart checks that a marker is a console's while the start time of
// its process cannot be read. Nothing can read the one of pid, which is gone:
// the sweep is told that it runs.
func unreadableStart(t *testing.T, pid int) {
	t.Helper()
	if _, start := procstart.Of(pid); start != "" {
		t.Fatalf("process %d, gone, started at %q", pid, start)
	}
	base := privateTempDir(t)
	old := filepath.Join(base, "SHOP-EKS-1-0123456789ab")
	if err := os.Mkdir(old, 0o700); err != nil {
		t.Fatal(err)
	}
	marker := liveMarker(base, pid)
	if err := os.WriteFile(marker, []byte("1"), 0o600); err != nil {
		t.Fatal(err)
	}
	runs := func(int) bool { return true }
	if _, err := sweepAWSHomes(base, time.Now().Add(30*24*time.Hour), pid+1, runs); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{old, marker} {
		if _, err := os.Stat(path); err != nil {
			t.Errorf("%s was removed: %v", filepath.Base(path), err)
		}
	}
}

// ownMarker checks that the marker a console writes holds when it started, and
// is read back as its own.
func ownMarker(t *testing.T) {
	t.Helper()
	base := privateTempDir(t)
	if err := markLive(base, os.Getpid()); err != nil {
		t.Fatal(err)
	}
	written, err := os.ReadFile(liveMarker(base, os.Getpid()))
	_, start := procstart.Of(os.Getpid())
	if start == "" && runtime.GOOS == "windows" {
		t.Fatal("no start time can be read for this process")
	}
	if err != nil || string(written) != start {
		t.Errorf("the marker holds %q (%v), want %q", written, err, start)
	}
	if !sameStart(liveMarker(base, os.Getpid()), os.Getpid()) {
		t.Error("this console's own marker reads as another program's")
	}
}

// A home handed out again is touched, so the sweep reads it as in use.
func TestAHomeHandedOutIsTouched(t *testing.T) {
	home, _ := awsHomeForTest(t)
	// No SSO link: its own time, set when it was made, would read as recent.
	home.SSODir = ""
	cfg := &rest.Config{ExecProvider: execConfig(clientcmdapi.ExecEnvVar{Name: "AWS_PROFILE", Value: "plain"})}
	dir, _, err := home.separate(cfg, "SHOP-EKS-1")
	if err != nil {
		t.Fatal(err)
	}
	when := time.Now().Add(-30 * 24 * time.Hour)
	_ = filepath.WalkDir(dir, func(p string, d os.DirEntry, _ error) error {
		if d != nil && d.Type()&os.ModeSymlink == 0 {
			_ = os.Chtimes(p, when, when)
		}
		return nil
	})
	if newestIn(dir).After(when.Add(time.Minute)) {
		t.Fatalf("setup: the home still reads as recent (%v)", newestIn(dir))
	}
	cfg = &rest.Config{ExecProvider: execConfig(clientcmdapi.ExecEnvVar{Name: "AWS_PROFILE", Value: "plain"})}
	if _, _, err := home.separate(cfg, "SHOP-EKS-1"); err != nil {
		t.Fatal(err)
	}
	if removed, err := sweepAWSHomes(home.Base, time.Now(), 1, nobodyElse); err != nil || removed != 0 {
		t.Errorf("a home just handed out was swept: removed=%d err=%v", removed, err)
	}
}

// A console that made the base after its own start-up sweep still marks it,
// so another console's sweep keeps its homes.
func TestAHomeHandedOutMarksItsConsole(t *testing.T) {
	home, _ := awsHomeForTest(t)
	home.SSODir = ""
	cfg := &rest.Config{ExecProvider: execConfig(clientcmdapi.ExecEnvVar{Name: "AWS_PROFILE", Value: "plain"})}
	if _, _, err := home.separate(cfg, "SHOP-EKS-1"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(home.Base, liveMarkerPrefix+strconv.Itoa(os.Getpid()))); err != nil {
		t.Fatalf("no marker for this console: %v", err)
	}
}

func TestAConfigFileUnderTildeIsReadInTheOperatorsHome(t *testing.T) {
	user := t.TempDir()
	t.Setenv("HOME", user)
	t.Setenv("USERPROFILE", user)
	if err := os.MkdirAll(filepath.Join(user, ".aws"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(user, ".aws", "config"), []byte(testAWSConfig), 0o600); err != nil {
		t.Fatal(err)
	}
	block := []clientcmdapi.ExecEnvVar{{Name: "AWS_CONFIG_FILE", Value: "~/.aws/config"}}
	if file := ExecConfigFile(block, "", os.Getenv); !ProfileUsesSSO(file, "prodDevOps") || ProfileUsesSSO(file, "plain") {
		t.Error("~/.aws/config was not read in the operator's home")
	}
}

// AWS_PROFILE and AWS_DEFAULT_PROFILE naming different profiles: the CLI v2
// runs the first, v1 the second, so where no link can be made the redirect
// is refused when either one uses SSO, in whichever variable it sits.
func TestEitherProfileVariableUsingSSOKeepsTheSharedCache(t *testing.T) {
	for _, c := range []struct{ profile, dflt string }{{"prodDevOps", "plain"}, {"plain", "prodDevOps"}} {
		home, _ := awsHomeForTest(t)
		home.NoLink = errors.New("symlink: A required privilege is not held by the client")
		home.Getenv = func(name string) string {
			if name == "AWS_DEFAULT_PROFILE" {
				return c.dflt
			}
			return ""
		}
		cfg := &rest.Config{ExecProvider: execConfig(clientcmdapi.ExecEnvVar{Name: "AWS_PROFILE", Value: c.profile})}
		_, changed, err := home.separate(cfg, "SHOP-EKS-1")
		if err == nil || changed || envOf(cfg)["HOME"] != "" {
			t.Errorf("AWS_PROFILE=%s AWS_DEFAULT_PROFILE=%s: changed=%v err=%v HOME=%q", c.profile, c.dflt, changed, err, envOf(cfg)["HOME"])
		}
	}
	// Both plain: the home is made.
	home, _ := awsHomeForTest(t)
	home.NoLink = errors.New("no symlinks")
	home.Getenv = func(name string) string {
		if name == "AWS_DEFAULT_PROFILE" {
			return "plain"
		}
		return ""
	}
	cfg := &rest.Config{ExecProvider: execConfig(clientcmdapi.ExecEnvVar{Name: "AWS_PROFILE", Value: "plain"})}
	if _, changed, err := home.separate(cfg, "SHOP-EKS-1"); err != nil || !changed {
		t.Errorf("two plain profiles: changed=%v err=%v", changed, err)
	}
}

// A `~` in the environment the plugin inherits is the operator's home, not the
// private one the plugin runs with: the exec environment carries it expanded.
// One in the exec block's own value is expanded in place; any other value is
// left as written.
func TestATildeInTheInheritedConfigPathsIsExpandedInTheOperatorsHome(t *testing.T) {
	user := t.TempDir()
	t.Setenv("HOME", user)
	t.Setenv("USERPROFILE", user)
	t.Setenv("AWS_CONFIG_FILE", "~/x")
	t.Setenv("AWS_SHARED_CREDENTIALS_FILE", "~/y")

	home := defaultAWSHome()
	home.Base = filepath.Join(privateTempDir(t), "homes")
	home.SSODir = ""
	cfg := &rest.Config{ExecProvider: execConfig(clientcmdapi.ExecEnvVar{Name: "AWS_PROFILE", Value: "plain"})}
	if _, changed, err := home.separate(cfg, "SHOP-EKS-1"); err != nil || !changed {
		t.Fatalf("changed=%v err=%v", changed, err)
	}
	env := envOf(cfg)
	if got, want := env["AWS_CONFIG_FILE"], user+"/x"; got != want {
		t.Errorf("AWS_CONFIG_FILE = %q, want %q", got, want)
	}
	if got, want := env["AWS_SHARED_CREDENTIALS_FILE"], user+"/y"; got != want {
		t.Errorf("AWS_SHARED_CREDENTIALS_FILE = %q, want %q", got, want)
	}

	// A value set without `~` is inherited as it is: nothing is added.
	t.Setenv("AWS_CONFIG_FILE", "/etc/aws/config")
	if got := defaultAWSHome().ConfigFile; got != "" {
		t.Errorf("an absolute AWS_CONFIG_FILE was second-guessed: %q", got)
	}

	// The exec block's own: `~` expanded, anything else untouched.
	cfg = &rest.Config{ExecProvider: execConfig(
		clientcmdapi.ExecEnvVar{Name: "AWS_CONFIG_FILE", Value: "~/.aws/team"},
		clientcmdapi.ExecEnvVar{Name: "AWS_SHARED_CREDENTIALS_FILE", Value: "/srv/aws/credentials"})}
	if _, _, err := home.separate(cfg, "SHOP-EKS-2"); err != nil {
		t.Fatal(err)
	}
	env = envOf(cfg)
	if got, want := env["AWS_CONFIG_FILE"], user+"/.aws/team"; got != want {
		t.Errorf("the exec block's AWS_CONFIG_FILE = %q, want %q", got, want)
	}
	if got := env["AWS_SHARED_CREDENTIALS_FILE"]; got != "/srv/aws/credentials" {
		t.Errorf("the exec block's AWS_SHARED_CREDENTIALS_FILE was changed to %q", got)
	}
}

// At shutdown the console takes its own marker back out, and only its own.
func TestTheConsoleRemovesItsMarkerAtShutdown(t *testing.T) {
	base := privateTempDir(t)
	self := os.Getpid()
	if _, err := sweepAWSHomes(base, time.Now(), self, nobodyElse); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(base, ".live-41"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(liveMarker(base, self)); err != nil {
		t.Fatalf("setup: no marker for this console: %v", err)
	}
	if err := unmarkLive(base, self); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(liveMarker(base, self)); err == nil {
		t.Error("this console's marker is left after shutdown")
	}
	if _, err := os.Stat(filepath.Join(base, ".live-41")); err != nil {
		t.Errorf("another console's marker was removed: %v", err)
	}
	// Twice, or with no base at all: nothing to remove is no error.
	if err := unmarkLive(base, self); err != nil {
		t.Errorf("a second removal: %v", err)
	}
	if err := unmarkLive(filepath.Join(base, "none"), self); err != nil {
		t.Errorf("no base: %v", err)
	}
}

// processAlive itself, which the sweep tests replace: this process is alive,
// a child is while it runs, and is not once it has exited and been waited for,
// even while a handle on it is still open. On Windows such a handle, an
// antivirus's say, keeps the pid of an exited process one that can be opened;
// os.FindProcess holds one there until it is released. The Windows job of CI
// runs this test by its name.
func TestProcessAliveTellsARunningProcessFromAReapedOne(t *testing.T) {
	if !processAlive(os.Getpid()) {
		t.Error("this process reads as gone")
	}
	t.Run("its own marker", ownMarker)
	if processAlive(0) || processAlive(-1) {
		t.Error("a pid that names no process reads as alive")
	}
	// The System process, always there, which an account that is not an
	// administrator may not open: alive either way.
	if runtime.GOOS == "windows" && !processAlive(4) {
		t.Error("the System process reads as gone")
	}

	// What opening a process answers on Windows, by its number: 87, no process
	// has the pid; 5, access refused.
	if !saysNoProcess(os.NewSyscallError("OpenProcess", syscall.Errno(87))) {
		t.Error("a pid no process has does not read as gone")
	}
	if saysNoProcess(syscall.Errno(5)) {
		t.Error("a process that may not be opened reads as gone")
	}

	// The child runs until its input is closed.
	child := exec.Command(os.Args[0], "-test.run=^TestAChildThatWaitsForItsInput$")
	child.Env = append(os.Environ(), childWaitsEnv+"=1")
	input, err := child.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := child.Start(); err != nil {
		t.Fatalf("starting a child: %v", err)
	}
	pid := child.Process.Pid
	held, err := os.FindProcess(pid)
	if err != nil {
		t.Errorf("holding the child: %v", err)
	} else {
		defer func() { _ = held.Release() }()
	}
	if !processAlive(pid) {
		t.Errorf("child %d, running, reads as gone", pid)
	}
	t.Run("its pid taken over", func(t *testing.T) { takenOver(t, pid) })
	if err := input.Close(); err != nil {
		t.Errorf("closing the child's input: %v", err)
	}
	if err := child.Wait(); err != nil {
		t.Fatalf("the child: %v", err)
	}
	if processAlive(pid) {
		t.Errorf("child %d, exited and reaped, reads as alive while a handle on it is open", pid)
	}
	t.Run("its start time unreadable", func(t *testing.T) { unreadableStart(t, pid) })
}

// childWaitsEnv makes TestAChildThatWaitsForItsInput the child of the test above.
const childWaitsEnv = "KT_TEST_CHILD_WAITS"

func TestAChildThatWaitsForItsInput(t *testing.T) {
	if os.Getenv(childWaitsEnv) == "" {
		t.Skip("only as the child of TestProcessAliveTellsARunningProcessFromAReapedOne")
	}
	_, _ = io.Copy(io.Discard, os.Stdin)
}

// ExpandHome expands only the operator's own `~`: alone, or followed by a
// separator. `~user`, and a `~` anywhere but first, are left as written.
func TestExpandHomeExpandsOnlyTheOperatorsOwnTilde(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	for path, want := range map[string]string{
		"~":        home,
		"~/x":      home + "/x",
		`~\x`:      home + `\x`,
		"~user/x":  "~user/x",
		"~user":    "~user",
		"a/~/b":    "a/~/b",
		"/etc/aws": "/etc/aws",
		"":         "",
	} {
		got, ok := ExpandHome(path)
		if !ok || got != want {
			t.Errorf("ExpandHome(%q) = %q, %v; want %q", path, got, ok, want)
		}
	}
}

// A reference to the home the operator wrote as a variable, HOME or
// USERPROFILE, is their own home too: the CLI expands variables before `~`,
// and the private environment sets both. Any other variable, and a longer
// name, are left to the CLI; `%USERPROFILE%` is a variable on Windows only.
func TestExpandHomeExpandsAVariableNamingTheHome(t *testing.T) {
	env := map[string]string{"HOME": "/home/op", "USERPROFILE": `C:\Users\op`}
	getenv := func(name string) string { return env[name] }
	for _, c := range []struct {
		path    string
		windows bool
		want    string
	}{
		{"$HOME/.aws/config", false, "/home/op/.aws/config"},
		{"${HOME}/.aws/config", false, "/home/op/.aws/config"},
		{"$HOME", false, "/home/op"},
		{"$USERPROFILE/.aws/config", false, `C:\Users\op/.aws/config`},
		{`%USERPROFILE%\.aws\config`, true, `C:\Users\op\.aws\config`},
		{`%userprofile%\.aws\config`, true, `C:\Users\op\.aws\config`},
		{`${home}\x`, true, `/home/op\x`},
		{`%USERPROFILE%/x`, false, `%USERPROFILE%/x`},
		{"${home}/x", false, "${home}/x"},
		{"$HOMEDIR/x", false, "$HOMEDIR/x"},
		{"$HOME_X", false, "$HOME_X"},
		{"$XDG_CONFIG_HOME/aws", false, "$XDG_CONFIG_HOME/aws"},
		{"/etc/$HOME/x", false, "/etc/$HOME/x"},
		{"${HOME", false, "${HOME"},
		{"${HOME/x", false, "${HOME/x"},
		{`%USERPROFILE\x`, true, `%USERPROFILE\x`},
		{"%USERPROFILE", true, "%USERPROFILE"},
		// A name goes on through an ASCII letter, digit or `_`, and on
		// Windows a `-` (ntpath): the CLI reads `$HOME2` and `$HOME-x` as other
		// variables there. A non-ASCII byte ends it, as Python's expandvars.
		{"$HOME2/x", false, "$HOME2/x"},
		{"$HOME-x/y", false, "/home/op-x/y"},
		{"$HOME-x/y", true, "$HOME-x/y"},
		{"$HOMEé/x", false, "/home/opé/x"},
	} {
		got, ok := expandHome(c.path, c.windows, getenv)
		if !ok || got != c.want {
			t.Errorf("expandHome(%q, windows %v) = %q, %v; want %q", c.path, c.windows, got, ok, c.want)
		}
	}
}

// Inherited by the console, or written in the exec block itself, a value
// that starts with $HOME reaches the plugin as the operator's path.
func TestAnAWSFileWrittenWithTheHomeVariableIsTheOperators(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	for _, v := range []string{"$HOME/.aws/config", "${HOME}/.aws/config", "~/.aws/config"} {
		getenv := func(name string) string {
			if name == "AWS_CONFIG_FILE" {
				return v
			}
			return ""
		}
		if got := AWSFileFor("AWS_CONFIG_FILE", "/shared/config", getenv); got != home+"/.aws/config" {
			t.Errorf("inherited %q reaches the plugin as %q", v, got)
		}
		env := []clientcmdapi.ExecEnvVar{{Name: "AWS_SHARED_CREDENTIALS_FILE", Value: v}, {Name: "OTHER", Value: v}}
		ExpandExecHomes(env)
		if env[0].Value != home+"/.aws/config" || env[1].Value != v {
			t.Errorf("in the exec block, %q became %+v", v, env)
		}
	}
	if got := AWSFileFor("AWS_CONFIG_FILE", "/shared/config", func(string) string { return "$AWS_DIR/config" }); got != "" {
		t.Errorf("another variable is the CLI's to expand, got %q", got)
	}
}

// A home variable that is not set is the process's own home: os.UserHomeDir.
func TestAnUnsetHomeVariableIsThisProcesssHome(t *testing.T) {
	home, err := os.UserHomeDir()
	if err != nil {
		t.Skip("this process has no home")
	}
	got, ok := expandHome("$USERPROFILE/.aws/config", false, func(string) string { return "" })
	if !ok || got != home+"/.aws/config" {
		t.Errorf("an unset USERPROFILE gave %q, %v; want %q", got, ok, home+"/.aws/config")
	}
}

// A variable the exec block sets itself is the block's: the plugin keeps it,
// so the value is left for the CLI to expand, written in the block or
// inherited from this process. A `~` follows HOME, and on Windows USERPROFILE.
func TestAHomeTheExecBlockSetsIsLeftToTheCLI(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	block := func(extra ...clientcmdapi.ExecEnvVar) []clientcmdapi.ExecEnvVar {
		return append([]clientcmdapi.ExecEnvVar{{Name: "USERPROFILE", Value: "/custom"}}, extra...)
	}
	env := block(clientcmdapi.ExecEnvVar{Name: "AWS_CONFIG_FILE", Value: "$USERPROFILE/.aws/config"},
		clientcmdapi.ExecEnvVar{Name: "AWS_SHARED_CREDENTIALS_FILE", Value: "$HOME/.aws/credentials"})
	ExpandExecHomes(env)
	if env[1].Value != "$USERPROFILE/.aws/config" || env[2].Value != home+"/.aws/credentials" {
		t.Errorf("in a block setting USERPROFILE: %+v", env)
	}
	inherited := func(name string) string {
		if name == "AWS_CONFIG_FILE" {
			return "${USERPROFILE}/.aws/config"
		}
		return ""
	}
	if got := ExecAWSFile(block(), "AWS_CONFIG_FILE", home+"/.aws/config", inherited); got != "" {
		t.Errorf("an inherited $USERPROFILE path, in a block setting USERPROFILE, is given %q; want it inherited as written", got)
	}
	if got := ExecAWSFile(nil, "AWS_CONFIG_FILE", home+"/.aws/config", inherited); got != home+"/.aws/config" {
		t.Errorf("in a block setting nothing it is given %q", got)
	}
	for _, c := range []struct {
		env     []clientcmdapi.ExecEnvVar
		path    string
		windows bool
		want    bool
	}{
		{block(), "%userprofile%/x", true, true},
		{block(), "%USERPROFILE%/x", false, false},
		{block(), "~/x", true, true},
		{block(), "~/x", false, false},
		{[]clientcmdapi.ExecEnvVar{{Name: "HOME", Value: "/h"}}, "~/x", false, true},
		{block(), "/etc/x", false, false},
	} {
		if got := BlockSetsHome(c.env, c.path, c.windows); got != c.want {
			t.Errorf("BlockSetsHome(%v, %q, windows %v) = %v", c.env, c.path, c.windows, got)
		}
	}
}

// An empty profile list names no profile, and does not panic.
func TestAnyProfileUsesSSOWithNoProfile(t *testing.T) {
	if sso, profile := AnyProfileUsesSSO("", nil); sso || profile != "" {
		t.Errorf("AnyProfileUsesSSO with no profile = %v, %q; want false and none", sso, profile)
	}
}

// On Windows a variable's name is read in any case, and os/exec keeps the
// last of two names that differ only in case: a block's `UserProfile` is its
// USERPROFILE. The check that leaves `~` to the block and the one that adds
// the private USERPROFILE read the name alike, so the block's value is never
// replaced behind a path left for it. Exact elsewhere.
func TestABlocksHomeIsNamedInAnyCaseOnWindows(t *testing.T) {
	block := []clientcmdapi.ExecEnvVar{{Name: "UserProfile", Value: `C:\custom`}, {Name: "AWS_CONFIG_FILE", Value: `~\.aws\config`}}
	was := execenv.Windows
	t.Cleanup(func() { execenv.Windows = was })
	for _, windows := range []bool{true, false} {
		execenv.Windows = windows
		leftToBlock := BlockSetsHome(block, `~\.aws\config`, windows)
		named := EnvNamed(block, "USERPROFILE")
		if named != windows {
			t.Errorf("windows %v: USERPROFILE named by `UserProfile`: %v", windows, named)
		}
		if leftToBlock && !named {
			t.Errorf("windows %v: the path is left to the block's home, and USERPROFILE would be added over it", windows)
		}
	}
	execenv.Windows = false
	if !EnvNamed(block, "UserProfile") {
		t.Error("an exact name is not read")
	}
	execenv.Windows = true
	if EnvNamed(block, "HOME") {
		t.Error("another name is read as HOME")
	}
}

// On Windows a block's `Aws_Config_File` is AWS_CONFIG_FILE, the plugin's
// own: its home reference is expanded like the upper-case name's, the block
// is given nothing over it, and its value is the config read. Elsewhere it is
// another variable, left alone.
func TestABlocksAWSFileInAnyCaseIsReadOnWindows(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	was := execenv.Windows
	t.Cleanup(func() { execenv.Windows = was })

	execenv.Windows = true
	env := []clientcmdapi.ExecEnvVar{
		{Name: "Aws_Config_File", Value: "~/.aws/config"},
		{Name: "aws_shared_credentials_file", Value: "$HOME/.aws/credentials"},
	}
	ExpandExecHomes(env)
	if env[0].Value != home+"/.aws/config" || env[1].Value != home+"/.aws/credentials" {
		t.Errorf("on Windows the block's files became %+v", env)
	}
	if got := ExecAWSFile(env, "AWS_CONFIG_FILE", "/shared/config", func(string) string { return "" }); got != "" {
		t.Errorf("a block naming Aws_Config_File is given AWS_CONFIG_FILE=%q", got)
	}
	h := awsHome{ConfigFile: "/shared/config"}
	if got := h.configFile(env); got != home+"/.aws/config" {
		t.Errorf("the config read is %q, want the block's", got)
	}

	execenv.Windows = false
	env = []clientcmdapi.ExecEnvVar{{Name: "Aws_Config_File", Value: "~/.aws/config"}}
	ExpandExecHomes(env)
	if env[0].Value != "~/.aws/config" {
		t.Errorf("elsewhere Aws_Config_File became %q", env[0].Value)
	}
	if got := h.configFile(env); got != "/shared/config" {
		t.Errorf("elsewhere the config read is %q, want the shared one", got)
	}
}

// The names and the paths are read as the platform's: each reader of an exec
// block, through the setting the console runs with, on both.
func TestTheReadersOfAnExecBlockFollowThePlatform(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	was := execenv.Windows
	t.Cleanup(func() { execenv.Windows = was })
	block := []clientcmdapi.ExecEnvVar{{Name: "UserProfile", Value: `C:\custom`}}
	const written = `%USERPROFILE%\.aws\config`
	inherited := func(string) string { return written }

	for _, windows := range []bool{true, false} {
		execenv.Windows = windows
		if got := EnvNamed(block, "USERPROFILE"); got != windows {
			t.Errorf("windows %v: `UserProfile` names USERPROFILE: %v", windows, got)
		}
		if !EnvNamed(block, "UserProfile") {
			t.Errorf("windows %v: the exact name is not read", windows)
		}
		// Left to the block's own home on Windows; no reference to it elsewhere.
		want := "/given"
		if windows {
			want = ""
		}
		if got := ExecAWSFile(block, "AWS_CONFIG_FILE", "/given", inherited); got != want {
			t.Errorf("windows %v: an inherited %s is given as %q, want %q", windows, written, got, want)
		}
		want = written
		if windows {
			want = home + `\.aws\config`
		}
		if got, ok := ExpandHome(written); !ok || got != want {
			t.Errorf("windows %v: ExpandHome(%s) = %q, %v; want %q", windows, written, got, ok, want)
		}
	}
}

// In the config read for the SSO decision, a reference to a home variable the
// block sets is the block's, on the platform the plugin runs on. Any other
// path is as it was.
func TestTheConfigReadIsTheOneTheBlocksHomeNames(t *testing.T) {
	was, wasHome := execenv.Windows, lookupHome
	t.Cleanup(func() { execenv.Windows, lookupHome = was, wasHome })
	lookupHome = func(name string) (string, bool) { return "/home/" + name, name == "ana" }
	t.Setenv("HOME", "/operator")
	t.Setenv("USERPROFILE", "/operator")
	console := map[string]string{"HOME": "/operator", "USERPROFILE": "/operator", "THEIRS": "/theirs"}
	const shared = "/shared/config"
	profile := clientcmdapi.ExecEnvVar{Name: "USERPROFILE", Value: "/custom"}
	named := func(path string) clientcmdapi.ExecEnvVar {
		return clientcmdapi.ExecEnvVar{Name: "AWS_CONFIG_FILE", Value: path}
	}
	for _, c := range []struct {
		name      string
		windows   bool
		env       []clientcmdapi.ExecEnvVar
		inherited string
		want      string
	}{
		{"written in the block", false, []clientcmdapi.ExecEnvVar{profile, named("$USERPROFILE/.aws/config")}, "", "/custom/.aws/config"},
		{"in braces", false, []clientcmdapi.ExecEnvVar{profile, named("${USERPROFILE}/.aws/config")}, "", "/custom/.aws/config"},
		{"inherited", false, []clientcmdapi.ExecEnvVar{profile}, "$USERPROFILE/.aws/config", "/custom/.aws/config"},
		{"the last of two values", false, []clientcmdapi.ExecEnvVar{{Name: "USERPROFILE", Value: "/first"}, profile, named("$USERPROFILE/c")}, "", "/custom/c"},
		{"the block's file over the inherited one", false, []clientcmdapi.ExecEnvVar{profile, named("/srv/config")}, "$USERPROFILE/c", "/srv/config"},
		{"a home the block does not set", false, []clientcmdapi.ExecEnvVar{profile, named("$HOME/c")}, "", "/operator/c"},
		{"a tilde follows HOME", false, []clientcmdapi.ExecEnvVar{profile, named("~/c")}, "", "/operator/c"},
		{"another case is another variable", false, []clientcmdapi.ExecEnvVar{{Name: "UserProfile", Value: "/custom"}, named("$USERPROFILE/c")}, "", "/operator/c"},
		{"nothing of the block's", false, nil, "$USERPROFILE/c", shared},
		{"a percent form on Windows", true, []clientcmdapi.ExecEnvVar{{Name: "UserProfile", Value: `C:\custom`}, named(`%USERPROFILE%\c`)}, "", `C:\custom\c`},
		{"a tilde follows USERPROFILE on Windows", true, []clientcmdapi.ExecEnvVar{profile, named("~/c")}, "", "/custom/c"},
		{"inherited on Windows", true, []clientcmdapi.ExecEnvVar{{Name: "UserProfile", Value: `C:\custom`}}, `%userprofile%\c`, `C:\custom\c`},
		{"HOMEPATH on Windows", true, []clientcmdapi.ExecEnvVar{profile, {Name: "HOMEPATH", Value: `\h`}, named(`$HOMEPATH\c`)}, "", `\h\c`},
		{"another variable of the block", false, []clientcmdapi.ExecEnvVar{{Name: "OTHER", Value: "/other"}, named("$OTHER/c")}, "", "/other/c"},
		{"the block's variable over the console's", false, []clientcmdapi.ExecEnvVar{{Name: "THEIRS", Value: "/other"}, named("${THEIRS}/c")}, "", "/other/c"},
		{"a variable of the console", false, []clientcmdapi.ExecEnvVar{named("/srv/$THEIRS/c")}, "", "/srv//theirs/c"},
		{"a variable set nowhere", false, []clientcmdapi.ExecEnvVar{named("$NOWHERE/c")}, "", ""},
		{"an empty value", false, []clientcmdapi.ExecEnvVar{named("")}, "/inherited", os.DevNull},
		{"a reference in the value is left", false, []clientcmdapi.ExecEnvVar{{Name: "USERPROFILE", Value: "$HOME/x"}, named("$USERPROFILE/c")}, "", "$HOME/x/c"},
		{"a tilde in the value", false, []clientcmdapi.ExecEnvVar{{Name: "OTHER", Value: "~/x"}, named("$OTHER/c")}, "", "/operator/x/c"},
		{"another account's home", false, []clientcmdapi.ExecEnvVar{named("~ana/c")}, "", "/home/ana/c"},
		{"an account there is not", false, []clientcmdapi.ExecEnvVar{named("~nobody-here/c")}, "", ""},
		{"another account on Windows", true, []clientcmdapi.ExecEnvVar{named(`~ana\c`)}, "", ""},
		{"a percent form elsewhere", false, []clientcmdapi.ExecEnvVar{{Name: "OTHER", Value: "/other"}, named("%OTHER%/c")}, "", "%OTHER%/c"},
		{"another percent form on Windows", true, []clientcmdapi.ExecEnvVar{{Name: "Other", Value: `D:\o`}, named(`%OTHER%\c`)}, "", `D:\o\c`},
		{"a brace never closed, elsewhere", false, []clientcmdapi.ExecEnvVar{named("/srv/${$THEIRS/c")}, "", "/srv/${$THEIRS/c"},
		{"a brace never closed", true, []clientcmdapi.ExecEnvVar{named(`C:\${THEIRS\c`)}, "", `C:\${THEIRS\c`},
		{"a percent never closed", true, []clientcmdapi.ExecEnvVar{named(`C:\100%\c`)}, "", `C:\100%\c`},
		{"quotes and doubled signs on Windows", true, []clientcmdapi.ExecEnvVar{named(`C:\%%$$\'$THEIRS'\c`)}, "", `C:\%$\'$THEIRS'\c`},
	} {
		execenv.Windows = c.windows
		getenv := func(name string) string {
			if name == "AWS_CONFIG_FILE" {
				return c.inherited
			}
			return console[name]
		}
		if got := ExecConfigFile(c.env, shared, getenv); got != c.want {
			t.Errorf("%s: the config read is %q, want %q", c.name, got, c.want)
		}
	}
}

// Where the SSO token cache cannot be linked, an SSO profile defined only in
// the config of the home the block sets keeps the shared cache: the console's
// own config, which does not define it, is not the one the CLI reads.
func TestAnSSOProfileInTheBlocksOwnHomeKeepsTheSharedCache(t *testing.T) {
	custom := t.TempDir()
	if err := os.MkdirAll(filepath.Join(custom, ".aws"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(custom, ".aws", "config"),
		[]byte("[profile theirs]\nsso_session = corp\n\n[profile keys]\nregion = eu-west-1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	const path = "$USERPROFILE/.aws/config"
	for _, c := range []struct {
		name, profile string
		inherited     bool
		redirected    bool
	}{
		{"written in the block", "theirs", false, false},
		{"inherited", "theirs", true, false},
		{"a profile without SSO", "keys", false, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			home, _ := awsHomeForTest(t)
			t.Setenv("HOME", filepath.Dir(filepath.Dir(home.ConfigFile)))
			t.Setenv("USERPROFILE", filepath.Dir(filepath.Dir(home.ConfigFile)))
			home.NoLink = errors.New("no symlinks")
			env := []clientcmdapi.ExecEnvVar{{Name: "AWS_PROFILE", Value: c.profile}, {Name: "USERPROFILE", Value: custom}}
			if c.inherited {
				home.Getenv = func(name string) string {
					if name == "AWS_CONFIG_FILE" {
						return path
					}
					return ""
				}
			} else {
				env = append(env, clientcmdapi.ExecEnvVar{Name: "AWS_CONFIG_FILE", Value: path})
			}
			cfg := &rest.Config{ExecProvider: execConfig(env...)}
			_, changed, err := home.separate(cfg, "SHOP-EKS-1")
			if changed != c.redirected || (err == nil) != c.redirected || (envOf(cfg)["HOME"] != "") != c.redirected {
				t.Errorf("changed=%v err=%v HOME=%q, want redirected %v", changed, err, envOf(cfg)["HOME"], c.redirected)
			}
		})
	}
}

// Where the SSO token cache cannot be linked, the profile is looked up in the
// config the CLI reads: each variable expanded once, no config for an empty
// path, and the shared cache kept where the file is not known.
func TestTheSSODecisionReadsTheFileTheCLIReads(t *testing.T) {
	const theirs = "[profile theirs]\nsso_session = corp\n"
	other := t.TempDir()
	if err := os.WriteFile(filepath.Join(other, "config"), []byte(theirs), 0o600); err != nil {
		t.Fatal(err)
	}
	wasHome := lookupHome
	t.Cleanup(func() { lookupHome = wasHome })
	lookupHome = func(name string) (string, bool) { return other, name == "ana" }

	for _, c := range []struct {
		name, profile, path string
		variable, value     string
		redirected          bool
	}{
		{"another variable", "theirs", "$OTHER/config", "OTHER", other, false},
		{"another variable, a profile without SSO", "keys", "$OTHER/config", "OTHER", other, true},
		{"a variable set nowhere", "theirs", "$NOWHERE/config", "OTHER", other, false},
		{"an empty path", "prodDevOps", "", "OTHER", other, true},
		{"a home that is a reference", "theirs", "$USERPROFILE/config", "USERPROFILE", "$HOME/x", true},
	} {
		for _, inherited := range []bool{false, true} {
			if inherited && (c.path == "" || c.variable == "USERPROFILE") {
				// An empty path in the console's own environment is no path, and
				// a home it sets is the operator's.
				continue
			}
			t.Run(fmt.Sprintf("%s, inherited %v", c.name, inherited), func(t *testing.T) {
				home, _ := awsHomeForTest(t)
				operator := filepath.Dir(filepath.Dir(home.ConfigFile))
				t.Setenv("HOME", operator)
				t.Setenv("USERPROFILE", operator)
				if err := os.MkdirAll(filepath.Join(operator, "x"), 0o700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(operator, "x", "config"), []byte(theirs), 0o600); err != nil {
					t.Fatal(err)
				}
				home.NoLink = errors.New("no symlinks")
				env := []clientcmdapi.ExecEnvVar{{Name: "AWS_PROFILE", Value: c.profile}}
				if inherited {
					// AWSFileFor gives nothing for a path that names no home.
					home.ConfigFile = ""
					home.Getenv = func(name string) string {
						return map[string]string{"AWS_CONFIG_FILE": c.path, c.variable: c.value}[name]
					}
				} else {
					env = append(env, clientcmdapi.ExecEnvVar{Name: c.variable, Value: c.value},
						clientcmdapi.ExecEnvVar{Name: "AWS_CONFIG_FILE", Value: c.path})
				}
				cfg := &rest.Config{ExecProvider: execConfig(env...)}
				_, changed, err := home.separate(cfg, "SHOP-EKS-1")
				if changed != c.redirected || (err == nil) != c.redirected {
					t.Errorf("changed=%v err=%v, want redirected %v", changed, err, c.redirected)
				}
			})
		}
	}

	t.Run("another account's home", func(t *testing.T) {
		home, _ := awsHomeForTest(t)
		home.NoLink = errors.New("no symlinks")
		cfg := &rest.Config{ExecProvider: execConfig(clientcmdapi.ExecEnvVar{Name: "AWS_PROFILE", Value: "theirs"},
			clientcmdapi.ExecEnvVar{Name: "AWS_CONFIG_FILE", Value: "~ana/config"})}
		if _, changed, err := home.separate(cfg, "SHOP-EKS-1"); err == nil || changed {
			t.Errorf("changed=%v err=%v: an SSO profile lost its session", changed, err)
		}
	})
}
