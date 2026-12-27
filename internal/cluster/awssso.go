package cluster

import (
	"bufio"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/user"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	clientcmdapi "k8s.io/client-go/tools/clientcmd/api"

	"github.com/thonicdev/kubetower/internal/cluster/execenv"
	"github.com/thonicdev/kubetower/internal/cluster/procstart"
)

// What decides whether a private AWS home needs the SSO token cache, and the
// one place that links it in, for the in-process clients (awscache.go) and the
// dock's terminals (internal/terminal/awshome.go) alike.

// AnyProfileUsesSSO is ProfileUsesSSO of each profile, true when one is; with
// the first such profile, or the first profile when none is.
//
// profiles is ekstoken.Profiles', which is never empty: an exec block naming
// no profile answers the CLI's own `default` there, so there is no second
// place to decide what no profile means.
func AnyProfileUsesSSO(configFile string, profiles []string) (bool, string) {
	for _, profile := range profiles {
		if ProfileUsesSSO(configFile, profile) {
			return true, profile
		}
	}
	if len(profiles) == 0 {
		return false, ""
	}
	return false, profiles[0]
}

// ProfileUsesSSO reports whether an AWS profile signs in through AWS SSO, read
// from the shared config file: an `sso_session` or `sso_start_url` key on the
// profile, or on the profile its `source_profile` chain starts from.
//
// **An answer that cannot be read is yes.** A profile wrongly taken for SSO
// keeps the shared credential cache when its home cannot be linked, which is
// the CLI's own behaviour; one wrongly taken for not-SSO gets a home with no
// session in it and fails as an expired login. So an unreadable file, or a
// chain that loops, answers true. A config file that does not exist, or a
// profile it does not define, answers false: SSO needs the file.
//
// configFile is the path itself, with nothing left to expand
// (ExecConfigFile), and "" where it is not known.
func ProfileUsesSSO(configFile, profile string) bool {
	if configFile == "" {
		return true
	}
	f, err := os.Open(configFile)
	if errors.Is(err, fs.ErrNotExist) {
		return false
	}
	if err != nil {
		return true
	}
	defer f.Close()
	profiles, err := readAWSProfiles(f)
	if err != nil {
		return true
	}

	seen := map[string]bool{}
	for name := profile; name != ""; {
		if seen[name] {
			return true
		}
		seen[name] = true
		keys, ok := profiles[name]
		if !ok {
			return false
		}
		if keys["sso_session"] != "" || keys["sso_start_url"] != "" {
			return true
		}
		name = keys["source_profile"]
	}
	return false
}

// ExpandHome is path with a leading reference to the operator's own home
// replaced by it: a `~` (alone, or before a separator), or the variable HOME or
// USERPROFILE (`$HOME`, `${HOME}`, and on Windows `%USERPROFILE%` too). Any
// other path is returned as it is. ok is false when the path starts with such
// a reference and this process has no home to put there.
//
// It exists because a separated exec block runs with a private HOME and
// USERPROFILE: the AWS CLI expands variables, then `~` (botocore's expandvars,
// then expanduser), so a reference the operator wrote meaning their own home
// would otherwise be expanded into the private one, where there is no config.
// Any other variable is left to the CLI.
func ExpandHome(path string) (string, bool) {
	return expandHome(path, execenv.Windows, os.Getenv)
}

// homeVariables are the variables the private environment of a separated exec
// block sets to its private home (awscache.go).
var homeVariables = []string{"HOME", "USERPROFILE"}

// expandHome is ExpandHome for one platform: on Windows a variable is also
// written `%NAME%`, and its name is read in any case, as Windows reads it.
func expandHome(path string, windows bool, getenv func(string) string) (string, bool) {
	name, rest, ok := homeReference(path, windows)
	if !ok {
		return path, true
	}
	home := ""
	if name != "" {
		home = getenv(name)
	}
	if home == "" {
		dir, err := os.UserHomeDir()
		if err != nil {
			return path, false
		}
		home = dir
	}
	if home == "" {
		return path, false
	}
	return home + rest, true
}

// homeForm is one way of writing a variable: `${NAME}`, `$NAME`, and on
// Windows `%NAME%`. A bare `$NAME` ends where a name could not go on.
type homeForm struct {
	open, close string
	bare        bool
}

var (
	unixHomeForms    = []homeForm{{"${", "}", false}, {"$", "", true}}
	windowsHomeForms = append(unixHomeForms[:len(unixHomeForms):len(unixHomeForms)], homeForm{"%", "%", false})
)

// homeReference splits a leading reference to the home off path: the
// variable's name ("" for `~`) and what follows it.
func homeReference(path string, windows bool) (name, rest string, ok bool) {
	if after, found := strings.CutPrefix(path, "~"); found {
		return "", after, after == "" || after[0] == '/' || after[0] == '\\'
	}
	forms := unixHomeForms
	if windows {
		forms = windowsHomeForms
	}
	for _, v := range homeVariables {
		for _, f := range forms {
			at := len(f.open) + len(v)
			if !strings.HasPrefix(path, f.open) || len(path) < at+len(f.close) {
				continue
			}
			if got := path[len(f.open):at]; got != v && (!windows || !strings.EqualFold(got, v)) {
				continue
			}
			if !strings.HasPrefix(path[at:], f.close) {
				continue
			}
			after := path[at+len(f.close):]
			if f.bare && after != "" && isNameByte(after[0], windows) {
				continue
			}
			return v, after, true
		}
	}
	return "", path, false
}

func isNameByte(c byte, windows bool) bool {
	return c == '_' || 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z' || '0' <= c && c <= '9' || windows && c == '-'
}

// AWSFileFor is what a separated exec block is given for name,
// AWS_CONFIG_FILE or AWS_SHARED_CREDENTIALS_FILE, which point the CLI back at
// the operator's shared files: shared when this process's environment does not
// set it; the value expanded (ExpandHome) when it starts with a reference to
// the home, `~`, `$HOME` or `%USERPROFILE%`, since the
// plugin would expand it against its private HOME; and "" otherwise, the
// plugin inheriting the value as it is.
func AWSFileFor(name, shared string, getenv func(string) string) string {
	v := getenv(name)
	if v == "" {
		return shared
	}
	if expanded, ok := ExpandHome(v); ok && expanded != v {
		return expanded
	}
	return ""
}

// ExpandExecHomes expands a leading reference to the home (ExpandHome) in the
// exec block's own AWS_CONFIG_FILE and AWS_SHARED_CREDENTIALS_FILE, in place.
// **Only a reference to the home**: the value is the operator's, and any other
// is left exactly as written. The operator meant their own home, which the
// private HOME given to the plugin would otherwise replace. Idempotent: an
// expanded path has no reference left.
//
// **Never a variable the block sets itself**: with `USERPROFILE=/custom` in
// the block, `$USERPROFILE/.aws/config` means /custom, which the plugin keeps
// (the private home is added only where the block names none), so the value
// is left for the CLI to expand.
func ExpandExecHomes(env []clientcmdapi.ExecEnvVar) {
	windows := execenv.Windows
	for i := range env {
		if !execenv.NameIs(env[i].Name, windows, "AWS_CONFIG_FILE", "AWS_SHARED_CREDENTIALS_FILE") {
			continue
		}
		if BlockSetsHome(env, env[i].Value, windows) {
			continue
		}
		if expanded, ok := ExpandHome(env[i].Value); ok {
			env[i].Value = expanded
		}
	}
}

// ExecAWSFile is what a separated exec block is given for name, from given
// (AWSFileFor's answer for this process): "" when the block names the file
// itself, or when the process's own value refers to a home variable the
// block sets, which the plugin then inherits as written and the CLI expands
// against the block's value, as without a separate home.
func ExecAWSFile(env []clientcmdapi.ExecEnvVar, name, given string, getenv func(string) string) string {
	if EnvNamed(env, name) {
		return ""
	}
	if raw := getenv(name); raw != "" && BlockSetsHome(env, raw, execenv.Windows) {
		return ""
	}
	return given
}

// BlockSetsHome reports whether path starts with a reference to a home
// variable the exec block env sets itself: `$NAME` or `${NAME}` (and
// `%NAME%` on Windows, any case) for that name, or `~`, which the CLI expands
// from HOME, and on Windows from USERPROFILE.
func BlockSetsHome(env []clientcmdapi.ExecEnvVar, path string, windows bool) bool {
	_, ok := expandBlockHome(env, path, windows)
	return ok
}

// expandBlockHome is path with its leading reference to a home variable the
// exec block env sets (BlockSetsHome) replaced by the block's value, as the
// CLI the plugin runs expands it. ok is false, and path returned as it is,
// when it starts with no such reference.
func expandBlockHome(env []clientcmdapi.ExecEnvVar, path string, windows bool) (string, bool) {
	name, rest, ok := homeReference(path, windows)
	if !ok {
		return path, false
	}
	if name == "" {
		name = "HOME"
		if windows {
			name = "USERPROFILE"
		}
	}
	home, ok := execenv.LookupOn(env, name, windows)
	if !ok {
		return path, false
	}
	return home + rest, true
}

// ExecConfigFile is the AWS config the SSO decision reads for a separated exec
// block env: the file the CLI reads, from the block's own AWS_CONFIG_FILE, then
// given (AWSFileFor's answer for this process), then this process's own value.
//
// It is "" where the file is not known, which ProfileUsesSSO answers as SSO,
// and os.DevNull where the block sets AWS_CONFIG_FILE empty: the CLI then reads
// no config, rather than the shared one.
//
// **A reference to a home variable the block sets is the block's**, whether
// the block or this process wrote the path: ExpandExecHomes and ExecAWSFile
// leave it for the CLI, which expands it against the block's value. Any other
// reference to the home is the operator's.
func ExecConfigFile(env []clientcmdapi.ExecEnvVar, given string, getenv func(string) string) string {
	path, own := execenv.Lookup(env, "AWS_CONFIG_FILE")
	if own && path == "" {
		return os.DevNull
	}
	if !own {
		path = getenv("AWS_CONFIG_FILE")
		if given != "" && !BlockSetsHome(env, path, execenv.Windows) {
			path = given
		}
	}
	if !BlockSetsHome(env, path, execenv.Windows) {
		var ok bool
		if path, ok = expandHome(path, execenv.Windows, getenv); !ok {
			return ""
		}
	}
	path, ok := expandVariables(env, path, execenv.Windows, getenv)
	if !ok {
		return ""
	}
	if path, ok = expandTilde(env, path, execenv.Windows, getenv); !ok {
		return ""
	}
	return path
}

// What the CLI takes for a variable in a path (Python's posixpath and ntpath
// expandvars). On Windows a part in single quotes is left as written, and `%%`
// and `$$` are one character.
var (
	unixVariables    = regexp.MustCompile(`\$(\w+|\{[^}]*\}?)`)
	windowsVariables = regexp.MustCompile(`'[^']*'?|%(%|[^%]*%?)|\$(\$|[-\w]+|\{[^}]*\}?)`)
)

// expandVariables is path with each variable replaced once, by the exec block's
// value and else by this process's. ok is false when one is set nowhere, or is
// empty in this process: the CLI would leave the first as written.
func expandVariables(env []clientcmdapi.ExecEnvVar, path string, windows bool, getenv func(string) string) (string, bool) {
	forms := unixVariables
	if windows {
		forms = windowsVariables
	}
	known := true
	expanded := forms.ReplaceAllStringFunc(path, func(ref string) string {
		var name string
		switch {
		case ref == "%%", ref == "$$":
			return ref[:1]
		case ref[0] == '\'':
			return ref
		case ref[0] == '%' && len(ref) > 1 && strings.HasSuffix(ref, "%"):
			name = ref[1 : len(ref)-1]
		case strings.HasPrefix(ref, "${") && strings.HasSuffix(ref, "}"):
			name = ref[2 : len(ref)-1]
		case ref[0] == '%', strings.HasPrefix(ref, "${"):
			// Never closed: not a reference.
			return ref
		default:
			name = ref[1:]
		}
		if value, ok := execenv.LookupOn(env, name, windows); ok {
			return value
		}
		value := getenv(name)
		known = known && value != ""
		return value
	})
	return expanded, known
}

// lookupHome is the home directory of an account of this host.
var lookupHome = func(name string) (string, bool) {
	account, err := user.Lookup(name)
	if err != nil || account.HomeDir == "" {
		return "", false
	}
	return account.HomeDir, true
}

// expandTilde is path with a leading `~`, or `~name` for another account's
// home, expanded as the CLI does after the variables. ok is false for a home
// that is not known; on Windows that is every `~name`, which the CLI guesses
// from the folder of the current profile.
func expandTilde(env []clientcmdapi.ExecEnvVar, path string, windows bool, getenv func(string) string) (string, bool) {
	if !strings.HasPrefix(path, "~") {
		return path, true
	}
	if _, _, own := homeReference(path, windows); own {
		if expanded, ok := expandBlockHome(env, path, windows); ok {
			return expanded, true
		}
		return expandHome(path, windows, getenv)
	}
	if windows {
		return "", false
	}
	name, rest, _ := strings.Cut(path[1:], "/")
	home, ok := lookupHome(name)
	return home + "/" + rest, ok
}

// readAWSProfiles reads the profile sections of an AWS config file: `[default]`
// and `[profile <name>]`, each key lower-cased as the CLI reads it.
func readAWSProfiles(f *os.File) (map[string]map[string]string, error) {
	out := map[string]map[string]string{}
	var section map[string]string
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || line[0] == '#' || line[0] == ';' {
			continue
		}
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			name := strings.TrimSpace(line[1 : len(line)-1])
			section = nil
			switch {
			case name == "default":
			case strings.HasPrefix(name, "profile "):
				name = strings.TrimSpace(strings.TrimPrefix(name, "profile "))
			default:
				// `[sso-session …]`, `[services …]`: not a profile.
				continue
			}
			if out[name] == nil {
				out[name] = map[string]string{}
			}
			section = out[name]
			continue
		}
		if section == nil {
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		section[strings.ToLower(strings.TrimSpace(key))] = strings.TrimSpace(value)
	}
	return out, scanner.Err()
}

// ssoLinkMu serialises ShareSSO across the whole process.
//
// Without it, two homes built at once on a host where a link can fail race on
// the shared directory: one creates `~/.aws/sso`, the other links it, the
// first fails its own link and removes the directory it made, and the second
// is left with a dangling link and every SSO login missed (#174).
var ssoLinkMu sync.Mutex

// ShareSSO links the operator's SSO token cache, ssoDir, into a private home at
// link.
//
// When ssoDir does not exist yet it is created, 0700 as the CLI makes it, so
// the first `aws sso login` lands where the link points. When the link cannot
// be made after that, what was created here is taken back out (empty
// directories only) and the error is returned; the caller decides by the
// profile whether a home without the link is still worth having.
func ShareSSO(ssoDir, link string) error {
	ssoLinkMu.Lock()
	defer ssoLinkMu.Unlock()

	if isDir(ssoDir) {
		return shareDirectory(ssoDir, link)
	}
	parent := filepath.Dir(ssoDir)
	hadParent := isDir(parent)
	if err := os.MkdirAll(ssoDir, 0o700); err != nil {
		return fmt.Errorf("making the SSO token cache at %s: %w", ssoDir, err)
	}
	if err := shareDirectory(ssoDir, link); err != nil {
		// Empty directories only: os.Remove refuses anything else.
		_ = os.Remove(ssoDir)
		if !hadParent {
			_ = os.Remove(parent)
		}
		return err
	}
	return nil
}

// staleAWSHomeAge is how long a per-context home may sit untouched before a
// start-up removes it. A week: separate touches a home each time it hands it
// out, and the 0.1.x homes of GKE and AKS contexts, which nothing uses any
// more, are never touched again.
const staleAWSHomeAge = 7 * 24 * time.Hour

// liveMarkerPrefix names the file each console writes under the base at
// start-up, `.live-<pid>`. **A sweep that finds another live console's marker
// removes nothing**: that console may hold a client whose HOME is a home
// nothing has touched for a week (an idle context, a static-key profile), and
// removing it would fail its next token until it restarts. A marker whose
// process is gone is removed, and so is one whose pid another program took
// over: the marker holds when its console started (sameStart).
//
// **One host's**: a pid means something only on the host that wrote it. A
// cache directory on a network home shared by several hosts would let one
// host's sweep read another's live console as gone, drop its marker and
// remove homes it still holds; the separation assumes the cache directory is
// not shared that way, as the temporary directory before it never was.
const liveMarkerPrefix = ".live-"

// staleProbeAge is how long a symlink probe's directory may stay: the probe
// removes its own within a syscall, so one left over is from a killed process.
const staleProbeAge = time.Hour

// SweepAWSHomes removes the per-context AWS homes under their base
// (awsHomeBase) that nothing has touched for a week, and leftover symlink
// probes, unless another console is running. It returns how many it removed.
// Called once at start-up, before any client is built.
//
// A base that fails its check (checkPrivateDir) is neither swept nor marked:
// the error says why, and separate refuses it too.
func SweepAWSHomes() (int, error) {
	return sweepAWSHomes(awsHomeBase(), time.Now(), os.Getpid(), processAlive)
}

func sweepAWSHomes(base string, now time.Time, self int, alive func(int) bool) (int, error) {
	return sweepAWSHomesAs(base, os.Getuid(), now, self, alive)
}

// sweepAWSHomesAs is sweepAWSHomes for the account uid, so a test can ask
// about an owner it cannot create.
func sweepAWSHomesAs(base string, uid int, now time.Time, self int, alive func(int) bool) (int, error) {
	if err := checkPrivateDir(base, uid); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return 0, nil
		}
		return 0, fmt.Errorf("the AWS homes' directory is refused, so it is not swept: %w", err)
	}
	entries, err := os.ReadDir(base)
	if err != nil {
		return 0, err
	}
	other := false
	for _, e := range entries {
		pid, ok := strings.CutPrefix(e.Name(), liveMarkerPrefix)
		if !ok {
			continue
		}
		n, err := strconv.Atoi(pid)
		switch {
		case err == nil && n == self:
		case err == nil && alive(n) && sameStart(filepath.Join(base, e.Name()), n):
			other = true
		default:
			_ = os.Remove(filepath.Join(base, e.Name()))
		}
	}
	// This console's own marker, written whether or not the sweep runs.
	if err := markLive(base, self); err != nil {
		return 0, err
	}
	if other {
		return 0, nil
	}
	removed := 0
	var errs []error
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), liveMarkerPrefix) {
			continue
		}
		path := filepath.Join(base, e.Name())
		maxAge := staleAWSHomeAge
		if strings.HasPrefix(e.Name(), "symlink-probe-") {
			maxAge = staleProbeAge
		}
		if now.Sub(newestIn(path)) < maxAge {
			continue
		}
		// RemoveAll removes a symlink, never what it points at: the shared
		// `~/.aws/sso` linked into a home is left alone.
		if err := os.RemoveAll(path); err != nil {
			errs = append(errs, err)
			continue
		}
		removed++
	}
	return removed, errors.Join(errs...)
}

// removeLiveMarker is os.Remove, a seam for the test that plants a link
// between markLive's remove and its create.
var removeLiveMarker = os.Remove

// markLive writes this console's marker under base, which exists and was
// checked. A marker already there under this pid, from this process or a dead
// one whose pid was reused, is removed first (os.Remove takes a link, never
// what it points at), and the new one is created exclusively, so the write
// never follows a link planted in its place.
func markLive(base string, self int) error {
	path := liveMarker(base, self)
	if err := removeLiveMarker(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	_, start := procstart.Of(self)
	return createNoFollow(path, start, 0o600)
}

// sameStart is whether the running process pid may be the console that wrote
// marker. Only two start times that differ say it is not: a marker with none,
// as an older console wrote it, or a process that may not be opened, is taken
// for a console.
func sameStart(marker string, pid int) bool {
	written, err := os.ReadFile(marker)
	if err != nil || len(written) == 0 {
		return true
	}
	_, start := procstart.Of(pid)
	return start == "" || start == string(written)
}

func liveMarker(base string, pid int) string {
	return filepath.Join(base, liveMarkerPrefix+strconv.Itoa(pid))
}

// UnmarkAWSHomes removes this console's marker (liveMarkerPrefix), called once
// as it shuts down. Without it the marker waits for a later sweep to find its
// pid gone or taken over. A marker that is not there is no
// error: a console that built no AWS home wrote none under a base that does
// not exist.
func UnmarkAWSHomes() error {
	return unmarkLive(awsHomeBase(), os.Getpid())
}

func unmarkLive(base string, self int) error {
	if err := os.Remove(liveMarker(base, self)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

// newestIn is the latest modification time anywhere under path, links
// included but never followed. An entry that cannot be read counts as now, so
// nothing is removed on a guess.
func newestIn(path string) time.Time {
	var newest time.Time
	err := filepath.WalkDir(path, func(_ string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		if info.ModTime().After(newest) {
			newest = info.ModTime()
		}
		return nil
	})
	if err != nil {
		return time.Now()
	}
	return newest
}
