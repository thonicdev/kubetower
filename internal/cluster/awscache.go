package cluster

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"k8s.io/client-go/rest"
	clientcmdapi "k8s.io/client-go/tools/clientcmd/api"

	"github.com/thonicdev/kubetower/internal/ekstoken"
)

// Giving each context its own AWS CLI credential cache.
//
// An EKS context's exec block is `aws eks get-token`, and a profile that
// assumes a role caches the result in `~/.aws/cli/cache/<sha1>.json`. The CLI
// writes that file with no lock, no `O_TRUNC` and no atomic rename, so two
// concurrent writers can leave two JSON documents end to end, and the profile
// then fails until the file is deleted.
//
// Several contexts routinely share one profile, so the fix removes the
// sharing: a lock could not cover the operator's own terminals, which are
// other processes. The lever is `HOME`: the CLI expands `~` from `HOME`
// (`USERPROFILE` on Windows, so both are set), so a per-context `HOME` in the
// exec environment is a per-context cache, with no cooperation from the CLI.
//
// Two things must not move with it:
//
//   - `~/.aws/config` and `~/.aws/credentials`: `AWS_CONFIG_FILE` and
//     `AWS_SHARED_CREDENTIALS_FILE` override the `~` default, and are set here
//     when the process environment does not already set them.
//   - `~/.aws/sso/cache`, the SSO session token, which must stay shared for
//     renewal and has **no environment variable**. The real directory is
//     linked back into the new home. If the link cannot be made, a context
//     whose profile signs in through SSO (ProfileUsesSSO) is not redirected,
//     rather than fixing the assume-role cache by breaking SSO; any other
//     context gets its home without the link, which it does not read.
//
// Not fixed: the SSO token cache uses the same unlocked writer, but it cannot
// be separated without breaking renewal, and a token refresh is far rarer.
//
// The cost is one AssumeRole per context per token lifetime, where a shared
// cache makes one per profile.

// awsHomeBase is the directory the per-context homes and the consoles' live
// markers are created under: kubetower/aws in this account's cache directory
// (PerUserCacheDir: ~/.cache, ~/Library/Caches, %LocalAppData%), the same on
// every system, when no other account can change that directory or the
// kubetower/ in it. Otherwise, a private directory of this account's
// (PerUserDir): $XDG_RUNTIME_DIR/kubetower/aws when that is usable, otherwise
// kubetower-aws-<uid> in os.TempDir. Either is read back before every use
// (SecurePrivateDir): a base another account made, or could reach into, would
// let it swap a home or read the role cache the AWS CLI keeps there.
//
// **Not the temporary directory where it can be helped**: temp cleaners
// (macOS removes what sits untouched in $TMPDIR for 3 days, systemd-tmpfiles
// ages /tmp after 10) would delete a running console's marker, so another
// console's sweep would remove homes still in use, and would age a home a
// long-lived client still holds. Nothing cleans the cache directory behind
// the console's back; its own start-up sweep (SweepAWSHomes) removes a home a
// week untouched.
//
// Not the state directory: a cache that starts empty cannot start corrupt,
// and these are live STS credentials no other installation should inherit. A
// restart costs one AssumeRole per context in use.
func awsHomeBase() string {
	if dir := PerUserCacheDir(); dir != "" {
		// kubetower/ in between is read back too when it is there: one that is
		// a link, another account's, or open to one could have aws/ renamed
		// or swapped under it. When it is not there, SecurePrivateDir makes it
		// 0700, and nobody else can make it first in a cache directory only
		// this account can write to.
		app := filepath.Join(dir, "kubetower")
		if err := checkPrivateDir(app, os.Getuid()); err == nil || errors.Is(err, fs.ErrNotExist) {
			return filepath.Join(app, "aws")
		}
	}
	return PerUserDir(filepath.Join("kubetower", "aws"), "kubetower-aws")
}

// awsHomeKeyHexLen is how much of the context's digest goes in its directory
// name. Twelve hex characters is 48 bits: no collision among a kubeconfig's
// contexts, and short enough to stay readable.
const awsHomeKeyHexLen = 12

// awsHomeNameLen caps the readable half of a directory name. An EKS context is
// often named after its ARN; the digest makes the name unique, so this half only
// has to be recognisable.
const awsHomeNameLen = 48

// awsHome is where the AWS files that must stay shared live, and where a
// per-context HOME may be built.
//
// A value rather than package-level functions so a test can point every path at
// a temporary directory. An empty Base disables the separation: with no home
// directory there are no shared files to point the redirect back at.
type awsHome struct {
	// Base is the directory per-context homes are created under.
	Base string
	// SSODir is the operator's own ~/.aws/sso, linked into every per-context
	// home so the session token stays shared and renewable, whether or not it
	// exists yet (linkSSO). Empty shares nothing.
	SSODir string
	// ConfigFile and CredentialsFile are the shared ~/.aws/config and
	// ~/.aws/credentials, or the process environment's own value with its
	// leading reference to the home expanded, `~`, `$HOME`, `${HOME}`,
	// `$USERPROFILE` or on Windows `%USERPROFILE%` (AWSFileFor). Empty when the
	// process environment names them otherwise, since the exec plugin
	// inherits it. Not given to a block that sets the variable the value
	// refers to (ExecAWSFile).
	ConfigFile      string
	CredentialsFile string
	// NoLink is why this host cannot link the SSO token cache into a home at
	// all, or nil when it can.
	//
	// **Probed once for the whole process**: the link fails the same way for
	// every context (a Windows host without the symlink privilege). A context
	// whose profile uses SSO then keeps the shared cache, and the directory
	// briefly made for it is removed; any other still gets its own home,
	// without the link.
	NoLink error
	// OnNoLink, when set, is told about a context whose home went without the
	// SSO link, and why. The caller says it once per context.
	OnNoLink func(context string, why error)
	// Getenv reads this process's environment, which the plugin inherits; nil
	// is os.Getenv. A test replaces it.
	Getenv func(string) string
}

// defaultAWSHome reads the machine.
func defaultAWSHome() awsHome {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		// No home means no shared config to point back at: leave HOME alone.
		return awsHome{}
	}
	aws := filepath.Join(home, ".aws")

	// SSODir is set whether or not it exists yet: a machine that has never run
	// `aws sso login` has none at start, and the first login creates it later.
	// separate() makes it, so that login is seen through the
	// link instead of being missed until a restart.
	h := awsHome{Base: awsHomeBase(), SSODir: filepath.Join(aws, "sso")}
	// Asked once, before any context, whether or not ~/.aws/sso exists yet: a
	// profile that uses SSO but has never signed in still needs the link for
	// its first `aws sso login` to be seen (#174). Not where there is no AWS
	// configuration at all, so the base is not made for nothing.
	// A base that fails its check is not probed: separate refuses it for each
	// context, which then says why it keeps the shared cache.
	if isDir(aws) || os.Getenv("AWS_CONFIG_FILE") != "" {
		if SecurePrivateDir(h.Base, os.Getuid()) == nil {
			if err := symlinkProbe(h.Base); err != nil {
				h.NoLink = err
			}
		}
	}
	h.ConfigFile = AWSFileFor("AWS_CONFIG_FILE", filepath.Join(aws, "config"), os.Getenv)
	h.CredentialsFile = AWSFileFor("AWS_SHARED_CREDENTIALS_FILE", filepath.Join(aws, "credentials"), os.Getenv)
	return h
}

// separate gives a context's exec plugin its own AWS CLI credential cache, by
// giving it its own HOME.
//
// It returns the directory it settled on and whether anything changed, so the
// caller can say so out loud.
//
// A context with no exec block has no cache to corrupt and is untouched. An
// exec block that sets HOME itself is untouched too: the operator meant it.
// So is a plugin other than the AWS CLI (`gke-gcloud-auth-plugin`,
// `kubelogin`): it reads its own state from HOME (`~/.config/gcloud`,
// `~/.kube/cache/kubelogin`) and keeps the process's, as kubectl gives it.
func (h awsHome) separate(cfg *rest.Config, context string) (string, bool, error) {
	if cfg == nil || cfg.ExecProvider == nil || h.Base == "" {
		return "", false, nil
	}
	if !ekstoken.UsesAWSCLI(cfg.ExecProvider) {
		return "", false, nil
	}
	if hasEnv(cfg.ExecProvider.Env, "HOME") {
		return "", false, nil
	}

	// Read back before anything is written under it: a base that is a link,
	// another account's, or open to one is never used, and the context keeps
	// the shared cache.
	if err := SecurePrivateDir(h.Base, os.Getuid()); err != nil {
		return "", false, fmt.Errorf("the AWS homes' directory is refused: %w", err)
	}
	dir := filepath.Join(h.Base, awsHomeKey(context))
	// 0700: these directories hold live credentials.
	if err := os.MkdirAll(filepath.Join(dir, ".aws"), 0o700); err != nil {
		return "", false, fmt.Errorf("making an AWS home for %q: %w", context, err)
	}
	// Touched each time it is handed out, so a start-up sweep reads it as in
	// use (SweepAWSHomes).
	now := time.Now()
	_ = os.Chtimes(dir, now, now)
	var noLink error
	switch {
	case h.SSODir == "":
	case h.NoLink != nil:
		noLink = h.NoLink
	default:
		// Before the environment is written: an SSO profile is not redirected
		// into a home without the session.
		noLink = ShareSSO(h.SSODir, filepath.Join(dir, ".aws", "sso"))
	}
	if noLink != nil {
		if sso, profile := AnyProfileUsesSSO(h.configFile(cfg.ExecProvider.Env), ekstoken.Profiles(cfg.ExecProvider, h.getenv)); sso {
			// A home without the session authenticates nothing on this profile.
			// Remove it: nothing else prunes it before a restart.
			_ = os.RemoveAll(dir)
			return "", false, fmt.Errorf("its profile %q uses AWS SSO and the SSO token cache could "+
				"not be shared into its AWS home: %w", profile, noLink)
		}
		if h.OnNoLink != nil {
			h.OnNoLink(context, noLink)
		}
	}

	env := cfg.ExecProvider.Env
	own := env[:len(env):len(env)]
	ExpandExecHomes(env)
	// HOME for Unix, USERPROFILE because Windows' expanduser reads that.
	env = addEnv(env, "HOME", dir)
	env = addEnv(env, "USERPROFILE", dir)
	if f := ExecAWSFile(own, "AWS_CONFIG_FILE", h.ConfigFile, h.getenv); f != "" {
		env = addEnv(env, "AWS_CONFIG_FILE", f)
	}
	if f := ExecAWSFile(own, "AWS_SHARED_CREDENTIALS_FILE", h.CredentialsFile, h.getenv); f != "" {
		env = addEnv(env, "AWS_SHARED_CREDENTIALS_FILE", f)
	}
	cfg.ExecProvider.Env = env

	// And this console says it is running, for a console started after the
	// base was first made here, whose sweep saw no base at all.
	_ = markLive(h.Base, os.Getpid())
	return dir, true, nil
}

func (h awsHome) getenv(name string) string {
	if h.Getenv != nil {
		return h.Getenv(name)
	}
	return os.Getenv(name)
}

// configFile is the AWS config the plugin will read: the exec block's own
// AWS_CONFIG_FILE, then the one this home points it at, then the process's.
func (h awsHome) configFile(env []clientcmdapi.ExecEnvVar) string {
	for _, v := range env {
		if v.Name == "AWS_CONFIG_FILE" && v.Value != "" {
			return v.Value
		}
	}
	if h.ConfigFile != "" {
		return h.ConfigFile
	}
	return h.getenv("AWS_CONFIG_FILE")
}

// hasEnv reports whether an exec block already names a variable (EnvNamed).
func hasEnv(env []clientcmdapi.ExecEnvVar, name string) bool {
	return EnvNamed(env, name)
}

// EnvNamed reports whether an exec block names a variable: exactly, and on
// Windows in any case. Windows reads `UserProfile` as USERPROFILE, and Go's
// os/exec keeps the last of two names that differ only in case there, so a
// USERPROFILE appended after a block's `UserProfile` would replace it.
func EnvNamed(env []clientcmdapi.ExecEnvVar, name string) bool {
	return envNamed(env, name, WindowsNames)
}

// WindowsNames says variables are named as Windows names them: in any case,
// `%NAME%` too. The platform's; a test, here or in a package that reads an exec
// block through EnvNamed, sets it to run Windows' reading. Never set otherwise.
var WindowsNames = runtime.GOOS == "windows"

// envNamed is EnvNamed for one platform.
func envNamed(env []clientcmdapi.ExecEnvVar, name string, windows bool) bool {
	for _, v := range env {
		if v.Name == name || windows && strings.EqualFold(v.Name, name) {
			return true
		}
	}
	return false
}

// addEnv appends a variable unless the exec block already names it.
//
// Append, never replace or rebuild: the exec block's `AWS_PROFILE` is what
// tells the CLI which role to assume, and losing it fails as a missing
// profile. Idempotent, because rest.CopyConfig shares the *api.ExecConfig by
// pointer, so this can run twice on one exec block.
func addEnv(env []clientcmdapi.ExecEnvVar, name, value string) []clientcmdapi.ExecEnvVar {
	if hasEnv(env, name) {
		return env
	}
	return append(env, clientcmdapi.ExecEnvVar{Name: name, Value: value})
}

func isDir(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

// shareDirectory makes link a symlink to target, idempotently.
func shareDirectory(target, link string) error {
	// **The target must exist**: Unix creates a dangling symlink without
	// complaint, and every SSO context would then authenticate against an empty
	// token cache. Windows refuses the call for another reason, so a Windows
	// test alone would not see this.
	if info, err := os.Stat(target); err != nil {
		return fmt.Errorf("the SSO token cache at %s cannot be read: %w", target, err)
	} else if !info.IsDir() {
		return fmt.Errorf("%s is not a directory", target)
	}

	if existing, err := os.Readlink(link); err == nil {
		if existing == target {
			return nil
		}
		if err := os.Remove(link); err != nil {
			return fmt.Errorf("replacing the link at %s: %w", link, err)
		}
	} else if _, err := os.Lstat(link); err == nil {
		// Something that is not a link is there. Refuse rather than delete a
		// real directory that may hold session tokens.
		return fmt.Errorf("%s exists and is not a link to %s", link, target)
	}
	if err := os.Symlink(target, link); err != nil {
		return fmt.Errorf("linking %s to %s: %w", link, target, err)
	}
	return nil
}

// awsHomeKey is a context's directory name: recognisable, and unique.
//
// A context name is not a filename (an EKS one is an ARN), so the readable
// half is sanitized and clipped, and the digest of the *whole* name keeps two
// contexts apart when they differ only past the clip.
func awsHomeKey(name string) string {
	sum := sha256.Sum256([]byte(name))
	return safeDirName(name) + "-" + hex.EncodeToString(sum[:])[:awsHomeKeyHexLen]
}

// safeDirName reduces a context name to something a filesystem accepts.
//
// Everything outside a conservative set becomes an underscore, so the output
// is ASCII and safe to clip by byte. A name that reduces to nothing becomes
// "context".
func safeDirName(name string) string {
	var b strings.Builder
	for _, r := range name {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_', r == '.':
			b.WriteRune(r)
		default:
			b.WriteRune('_')
		}
	}
	out := strings.Trim(b.String(), "._")
	if out == "" {
		return "context"
	}
	if len(out) > awsHomeNameLen {
		out = out[:awsHomeNameLen]
	}
	return out
}

// symlinkProbe is canSymlink, replaced by a test.
var symlinkProbe = canSymlink

// canSymlink reports whether this host lets this process create a symlink,
// by making one and removing it.
//
// Asked rather than inferred from GOOS: Windows grants it to an administrator
// or in Developer Mode only, and a Unix filesystem may have no symlinks. The
// probe runs under the base the real homes go in, since the answer can differ
// per filesystem.
func canSymlink(base string) error {
	if base == "" {
		return errors.New("no directory to test in")
	}
	if err := SecurePrivateDir(base, os.Getuid()); err != nil {
		return err
	}
	dir, err := os.MkdirTemp(base, "symlink-probe-")
	if err != nil {
		return err
	}
	// Removed whatever happens, so the probe leaves nothing behind.
	defer os.RemoveAll(dir)

	target := filepath.Join(dir, "target")
	if err := os.Mkdir(target, 0o700); err != nil {
		return err
	}
	return os.Symlink(target, filepath.Join(dir, "link"))
}
