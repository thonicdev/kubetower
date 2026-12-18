package terminal

import (
	"fmt"
	"os"
	"path/filepath"

	clientcmdapi "k8s.io/client-go/tools/clientcmd/api"

	"github.com/thonicdev/kubetower/internal/cluster"
	"github.com/thonicdev/kubetower/internal/cluster/execenv"
	"github.com/thonicdev/kubetower/internal/ekstoken"
)

// Giving each terminal session its own AWS CLI credential cache.
//
// The AWS CLI files an assumed role under `~/.aws/cli/cache/<sha1>.json` and
// writes it with open(O_WRONLY|O_CREAT), truncate(), write(): no O_TRUNC, no
// lock, no atomic rename. Two `aws` processes writing one entry both write from
// offset zero, the loser's tail survives, and the file becomes two JSON
// documents end to end that every later read fails on, with nothing more than
// `exec: executable aws failed with exit code 255` to show for it.
// internal/cluster/awscache.go separates the in-process clients; this
// separates the dock's `kubectl` and `helm`, whose EKS exec block is the same
// `aws eks get-token`.
//
// # Per session, not per context
//
// internal/cluster keys its homes on the context because its clients are
// shared. Two terminals on one cluster are two `aws` processes, and keying on
// the context would put them on one entry again. So the home is the session's,
// inside its working directory, and is removed with it (`session.close`): a
// corrupt cache cannot outlive its session.
//
// # Through the kubeconfig, not the shell's environment
//
// The lever is HOME: the cache directory is a constant
// (`~/.aws/cli/cache` in awscli/customizations/assumerole.py) with no variable
// of its own. HOME in the shell's environment would also move the Claude
// config, helm's repository list and the shell history. The session kubeconfig
// carries an `env` list per exec block that client-go hands to the credential
// plugin alone, so the redirect reaches that process and no other; it is the
// same field internal/cluster sets on its rest.Config.
//
// # What must not move with it
//
//   - `~/.aws/config` and `~/.aws/credentials` hold the profiles.
//     AWS_CONFIG_FILE and AWS_SHARED_CREDENTIALS_FILE point back at them, set
//     only when this process's environment does not already name them.
//   - `~/.aws/sso/cache` holds the SSO token, renewed in place, so it must
//     stay shared. It has no variable either (a constant in botocore), so it is
//     linked into the new home. If the link cannot be made, an exec block whose
//     profile uses SSO keeps the real HOME: breaking every SSO context to fix
//     the assume-role cache is worse. Any other block gets the home without
//     the link, which it does not read (cluster.ProfileUsesSSO).
//
// Cost: a session's cache starts empty, so a terminal on an EKS cluster costs
// one AssumeRole; the CLI caches within the session after that.
//
// Not covered: two `kubectl` commands run concurrently inside one terminal
// still share that session's entry. Closing that would need a lock inside a CLI
// this project does not own.

// sessionAWSHomeDir is the directory, inside a session's working directory, that
// becomes HOME for that session's credential plugin.
const sessionAWSHomeDir = "aws-home"

// sessionAWSHome is one session's private AWS CLI credential cache. A value so
// a test can point every path at a temporary directory. An empty Dir disables
// the separation, which happens when there is no home directory to point the
// shared files back at.
type sessionAWSHome struct {
	// Dir is the per-session HOME.
	Dir string
	// SSODir is the operator's own ~/.aws/sso, linked into Dir so the session
	// token stays shared and renewable, whether or not it exists yet
	// (cluster.ShareSSO). Empty shares nothing.
	SSODir string
	// ConfigFile and CredentialsFile are the shared ~/.aws/config and
	// ~/.aws/credentials, or this process's own value with its reference to the
	// home (`~`, `$HOME`, `%USERPROFILE%`) expanded
	// (cluster.AWSFileFor): the plugin inherits this environment and runs with
	// a private HOME. Empty when the value is any other: a value already
	// supplied must not be second-guessed.
	ConfigFile      string
	CredentialsFile string
	// Getenv reads this process's environment, which the plugin inherits; nil
	// is os.Getenv.
	Getenv func(string) string
	// Logf, when set, is told when the SSO link could not be made.
	Logf func(string, ...any)
}

// newSessionAWSHome describes the private home a session's exec plugins get,
// under the session's own working directory.
func newSessionAWSHome(workdir string) sessionAWSHome {
	if workdir == "" {
		return sessionAWSHome{}
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		// No home means no shared config to point back at; leave the exec blocks
		// alone.
		return sessionAWSHome{}
	}
	aws := filepath.Join(home, ".aws")

	// Whether or not it exists yet: a terminal opened before the machine's first
	// `aws sso login` is where that login is typed, and its kubectl has to see
	// the session it writes (cluster.ShareSSO).
	h := sessionAWSHome{Dir: filepath.Join(workdir, sessionAWSHomeDir), SSODir: filepath.Join(aws, "sso")}
	h.ConfigFile = cluster.AWSFileFor("AWS_CONFIG_FILE", filepath.Join(aws, "config"), os.Getenv)
	h.CredentialsFile = cluster.AWSFileFor("AWS_SHARED_CREDENTIALS_FILE", filepath.Join(aws, "credentials"), os.Getenv)
	return h
}

// separate gives every AWS CLI exec block in a session kubeconfig its own AWS
// CLI credential cache, by giving it this session's HOME. It reports whether
// anything changed, so the caller can log it.
//
// A kubeconfig with no such exec block is untouched and no directory is
// created. An exec block that sets HOME itself is left alone: the operator
// meant it. So is any other plugin (`gke-gcloud-auth-plugin`, `kubelogin`):
// it reads its own state from HOME and keeps the process's, as kubectl gives it.
func (h sessionAWSHome) separate(cfg *clientcmdapi.Config) (bool, error) {
	if cfg == nil || h.Dir == "" {
		return false, nil
	}

	targets := make([]*clientcmdapi.ExecConfig, 0, len(cfg.AuthInfos))
	for _, user := range cfg.AuthInfos {
		if user == nil || !ekstoken.UsesAWSCLI(user.Exec) {
			continue
		}
		if hasExecEnv(user.Exec.Env, "HOME") {
			continue
		}
		targets = append(targets, user.Exec)
	}
	if len(targets) == 0 {
		return false, nil
	}

	// 0700: this holds live STS credentials, under a work root shared by every
	// session.
	if err := os.MkdirAll(filepath.Join(h.Dir, ".aws"), 0o700); err != nil {
		return false, fmt.Errorf("making the session AWS home: %w", err)
	}
	if h.SSODir != "" {
		// Before any environment is written: without its SSO token cache the home
		// authenticates nothing on an SSO profile.
		if err := cluster.ShareSSO(h.SSODir, filepath.Join(h.Dir, ".aws", "sso")); err != nil {
			kept := targets[:0]
			for _, exec := range targets {
				if sso, _ := cluster.AnyProfileUsesSSO(h.configFile(exec.Env), ekstoken.Profiles(exec, h.getenv)); sso {
					continue
				}
				kept = append(kept, exec)
			}
			if len(kept) == 0 {
				return false, fmt.Errorf("sharing the SSO token cache into the session AWS home: %w", err)
			}
			if h.Logf != nil {
				h.Logf("terminal: the session AWS home does not share the SSO token cache, "+
					"which %d of its %d AWS profiles use: %v", len(targets)-len(kept), len(targets), err)
			}
			targets = kept
		}
	}

	for _, exec := range targets {
		cluster.ExpandExecHomes(exec.Env)
		env := exec.Env
		own := env[:len(env):len(env)]
		// HOME for everything else, USERPROFILE for Windows, where ntpath.expanduser
		// reads it. Both, so the result does not depend on the platform.
		env = addExecEnv(env, "HOME", h.Dir)
		env = addExecEnv(env, "USERPROFILE", h.Dir)
		if f := cluster.ExecAWSFile(own, "AWS_CONFIG_FILE", h.ConfigFile, h.getenv); f != "" {
			env = addExecEnv(env, "AWS_CONFIG_FILE", f)
		}
		if f := cluster.ExecAWSFile(own, "AWS_SHARED_CREDENTIALS_FILE", h.CredentialsFile, h.getenv); f != "" {
			env = addExecEnv(env, "AWS_SHARED_CREDENTIALS_FILE", f)
		}
		exec.Env = env
	}
	return true, nil
}

func (h sessionAWSHome) getenv(name string) string {
	if h.Getenv != nil {
		return h.Getenv(name)
	}
	return os.Getenv(name)
}

// configFile is the AWS config the plugin will read: the exec block's own
// AWS_CONFIG_FILE, then the one this home points it at, then the process's.
func (h sessionAWSHome) configFile(env []clientcmdapi.ExecEnvVar) string {
	if v, _ := execenv.Lookup(env, "AWS_CONFIG_FILE"); v != "" {
		return v
	}
	if h.ConfigFile != "" {
		return h.ConfigFile
	}
	return h.getenv("AWS_CONFIG_FILE")
}

// hasExecEnv reports whether an exec block already names a variable: in any
// case on Windows (cluster.EnvNamed).
func hasExecEnv(env []clientcmdapi.ExecEnvVar, name string) bool {
	return cluster.EnvNamed(env, name)
}

// addExecEnv appends a variable unless the exec block already names it. Never
// replace or rebuild: an EKS exec block carries AWS_PROFILE, the only thing
// telling the CLI which role to assume.
func addExecEnv(env []clientcmdapi.ExecEnvVar, name, value string) []clientcmdapi.ExecEnvVar {
	if hasExecEnv(env, name) {
		return env
	}
	return append(env, clientcmdapi.ExecEnvVar{Name: name, Value: value})
}
