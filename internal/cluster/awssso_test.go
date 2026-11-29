package cluster

import (
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"k8s.io/client-go/rest"
	clientcmdapi "k8s.io/client-go/tools/clientcmd/api"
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
	base := t.TempDir()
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

	removed, err := sweepAWSHomes(base, now)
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

	if n, err := sweepAWSHomes(filepath.Join(base, "absent"), now); n != 0 || err != nil {
		t.Errorf("an absent base: %d, %v", n, err)
	}
}

// The sweep removes a home's link to the shared SSO cache, never the cache.
func TestTheSweepNeverFollowsTheSSOLink(t *testing.T) {
	requireSymlinks(t)
	base := t.TempDir()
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
	if removed, err := sweepAWSHomes(base, time.Now().Add(30*24*time.Hour)); err != nil || removed != 1 {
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
	t.Setenv("HOME", user)
	t.Setenv("USERPROFILE", user)
	probe := symlinkProbe
	t.Cleanup(func() { symlinkProbe = probe })
	symlinkProbe = func(string) error { return errors.New("symlink: A required privilege is not held by the client") }

	if home := defaultAWSHome(); home.NoLink == nil {
		t.Fatal("a host that cannot link was not noticed while ~/.aws/sso does not exist")
	}
	if _, err := os.Stat(filepath.Join(user, ".aws")); err == nil {
		t.Error("the probe created ~/.aws")
	}
}
