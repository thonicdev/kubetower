// Package ekstoken mints an EKS bearer token in this process, instead of
// running the AWS CLI to get one.
//
// An EKS context authenticates through a kubeconfig exec block running
// `aws eks get-token --region <r> --cluster-name <c>` (sometimes with
// `--role-arn`, with `AWS_PROFILE` in its environment). What comes back is a
// presigned STS GetCallerIdentity URL, signed with SigV4 with
// `x-k8s-aws-id: <cluster>` as a signed header, base64-encoded behind the
// prefix `k8s-aws-v1.`. The API server replays it against STS to learn who is
// calling. This package signs the same URL in process, which:
//
//   - starts no child process, so no console window flashes on Windows (a
//     GUI-subsystem parent gets a visible console for every console child);
//   - writes nothing to `~/.aws/cli/cache`, which the CLI corrupts when two
//     processes write one entry (no truncation, lock or atomic rename);
//     credentials are resolved once and held in memory;
//   - saves a process launch and a Python start, 150 ms and up per token.
//
// It is the server's path to an API server only: `kubectl` and `helm` in the
// dock's terminals still run the kubeconfig's exec block.
//
// It refuses anything it does not recognize: any other exec block is left as
// it was for client-go to run. A fallback that mints the wrong token would be
// far worse than a subprocess.
package ekstoken

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"

	clientcmdapi "k8s.io/client-go/tools/clientcmd/api"

	"github.com/thonicdev/kubetower/internal/cluster/execenv"
)

// Spec is everything an EKS token needs, read out of an exec block.
type Spec struct {
	// Cluster is the EKS cluster name: the signed `x-k8s-aws-id` header that
	// makes the token usable against this cluster and no other.
	Cluster string
	// Region is where STS is reached and where the cluster lives.
	Region string
	// RoleARN is the role to assume first, or empty to use the profile's own
	// credentials.
	RoleARN string
	// Profile is which set of credentials to use: `--profile` from the
	// arguments, otherwise `AWS_PROFILE` from the block's environment. Empty
	// means the default resolution.
	//
	// Args first, because that is the CLI's precedence. Reading only the
	// environment would turn `--profile prod-admin` into the default credential
	// chain and mint a valid token for the wrong IAM identity, refused with a
	// bare `Unauthorized` where a dock terminal running the real CLI works.
	Profile string
	// Own is what the block says for itself of where the profile's credentials
	// come from, as a digest (there may be keys in it), empty for most. It only
	// keeps its sign-in apart (Shared).
	Own string
}

// signInVariables are the variables of a block that Spec.Own holds.
var signInVariables = []string{"AWS_CONFIG_FILE", "AWS_SHARED_CREDENTIALS_FILE",
	"AWS_ACCESS_KEY_ID", "AWS_SECRET_ACCESS_KEY", "AWS_SESSION_TOKEN"}

// Parse reads an exec block and reports whether it is an `aws eks get-token`
// invocation this package can replace.
//
// False is the safe answer and is returned generously: anything unfamiliar
// leaves client-go running the block itself. That costs a subprocess;
// guessing wrong costs authenticating as somebody else, or against a cluster
// the operator did not name.
//
// The arguments are read as the CLI reads them (readArgs), abbreviations
// included: the CLI takes `--role` for `--role-arn`, and reading only the full
// spelling signed as the profile's own role, which the cluster refused with a
// bare 401 while kubectl in a terminal worked.
func Parse(exec *clientcmdapi.ExecConfig) (Spec, bool) {
	if exec == nil {
		return Spec{}, false
	}
	if !isAWS(exec.Command) {
		return Spec{}, false
	}
	args, ok := readArgs(exec.Args)
	if !ok {
		return Spec{}, false
	}
	// `eks` and `get-token` are the only positionals and, in the kubeconfigs AWS
	// writes, not first (`--region eu-west-3 eks get-token --cluster-name x`).
	if len(args.positionals) != 2 || args.positionals[0] != "eks" || args.positionals[1] != "get-token" {
		return Spec{}, false
	}
	if _, outposts := args.values["--cluster-id"]; outposts {
		// A local cluster on Outposts, which `x-k8s-aws-id` names by its id: not a
		// shape this package has been checked against.
		return Spec{}, false
	}
	spec := Spec{
		Cluster: args.values["--cluster-name"],
		Region:  args.values["--region"],
		RoleARN: args.values["--role-arn"],
		// The flag before `AWS_PROFILE`, the CLI's precedence (see Spec.Profile).
		// Both occur: `aws eks update-kubeconfig` writes the variable, hand
		// edits the flag.
		Profile: args.values["--profile"],
	}
	if spec.Profile == "" {
		spec.Profile = envValue(exec.Env, "AWS_PROFILE")
	}
	var own []string
	for _, name := range signInVariables {
		if value, set := envLookup(exec.Env, name); set {
			own = append(own, name, value)
		}
	}
	if own != nil {
		sum := sha256.Sum256([]byte(strings.Join(own, "\x00")))
		spec.Own = hex.EncodeToString(sum[:])
	}
	if spec.Cluster == "" {
		// Without it there is no `x-k8s-aws-id` to sign, and a token signed for
		// the wrong cluster is refused by the right one.
		return Spec{}, false
	}
	if spec.Region == "" {
		// The CLI would fall back to the profile's region; guessing it from the
		// shared config could point STS at another region, so client-go runs the
		// CLI instead.
		return Spec{}, false
	}
	return spec, true
}

// UsesAWSCLI reports whether an exec block runs the AWS CLI, whatever the
// subcommand: wider than Parse, which answers only for the `eks get-token`
// shape it can replace in process.
//
// It reads the exec command alone. What is decided for the neighbours (#174):
//
//   - `aws.cmd` (a pip install on Windows) is the CLI and is recognised.
//   - `aws-iam-authenticator` is not the CLI: it signs with the AWS SDK for Go,
//     which keeps no `~/.aws/cli/cache` to corrupt and reads the SSO token
//     where the operator's own login wrote it. A private home would protect
//     nothing, so it keeps the real one.
//   - `aws-vault exec <profile> -- aws …` hands the inner `aws` credentials in
//     its environment, so that `aws` assumes no role and writes no cache entry;
//     aws-vault itself keeps its keyring under HOME (`~/.awsvault`). A private
//     home would break the keyring and protect nothing: it keeps the real one.
//
// Other wrappers (`granted`, `env … aws`, a shell script) are not recognised
// either and keep the real HOME.
func UsesAWSCLI(exec *clientcmdapi.ExecConfig) bool {
	return exec != nil && isAWS(exec.Command)
}

// Profiles are the AWS profiles an exec block may run under: `--profile` in
// the arguments alone when it is there; else `AWS_PROFILE` and
// `AWS_DEFAULT_PROFILE`, each read from the environment the plugin runs with
// (the block's value, else this process's, which it inherits); else `default`.
//
// **Both variables, not one.** The AWS CLI v2 reads `AWS_PROFILE` first and
// v1 `AWS_DEFAULT_PROFILE` first, and which one runs is not known here. A
// caller deciding whether the SSO token cache is needed asks of every profile
// listed, so a profile that needs it is never missed. `AWS_PROFILE` comes
// first, the v2 order.
func Profiles(exec *clientcmdapi.ExecConfig, getenv func(string) string) []string {
	if exec == nil {
		return []string{"default"}
	}
	for i := 0; i < len(exec.Args); i++ {
		arg := exec.Args[i]
		if value, ok := strings.CutPrefix(arg, "--profile="); ok && value != "" {
			return []string{value}
		}
		if arg == "--profile" && i+1 < len(exec.Args) && !strings.HasPrefix(exec.Args[i+1], "-") {
			return []string{exec.Args[i+1]}
		}
	}
	var out []string
	for _, name := range []string{"AWS_PROFILE", "AWS_DEFAULT_PROFILE"} {
		v, set := envLookup(exec.Env, name)
		if !set && getenv != nil {
			v = getenv(name)
		}
		if v != "" && (len(out) == 0 || out[0] != v) {
			out = append(out, v)
		}
	}
	if len(out) == 0 {
		return []string{"default"}
	}
	return out
}

// isAWS recognizes the CLI however it is written down.
//
// `aws`, a path to it, `aws.exe` and `aws.cmd` are the same tool. A wrapper
// called `aws-sso` or `aws-vault` is not: it does something this package does
// not, and replacing it would quietly change how the operator authenticates.
func isAWS(command string) bool {
	base := command
	if i := strings.LastIndexAny(base, `/\`); i >= 0 {
		base = base[i+1:]
	}
	base = strings.ToLower(base)
	for _, suffix := range []string{".exe", ".cmd"} {
		if trimmed, ok := strings.CutSuffix(base, suffix); ok {
			base = trimmed
			break
		}
	}
	return base == "aws"
}

// The options of `aws eks get-token` in the AWS CLI v2, true where one takes a
// value. The CLI parses with argparse and its default `allow_abbrev`: the
// global options first, over every argument (MainArgParser), then the
// command's own over what is left (ArgTableArgParser). From awscli/argparser.py,
// awscli/data/cli.json and awscli/customizations/eks/get_token.py.
var (
	awsGlobalOptions = map[string]bool{
		"--ca-bundle": true, "--cli-auto-prompt": false, "--cli-binary-format": true,
		"--cli-connect-timeout": true, "--cli-error-format": true, "--cli-read-timeout": true,
		"--color": true, "--debug": false, "--endpoint-url": true, "--help": false,
		"--no-cli-auto-prompt": false, "--no-cli-pager": false, "--no-paginate": false,
		"--no-sign-request": false, "--no-verify-ssl": false, "--output": true,
		"--profile": true, "--query": true, "--region": true, "--version": false,
	}
	getTokenOptions = map[string]bool{
		"--cluster-id": true, "--cluster-name": true, "--role-arn": true,
	}
)

// awsArgs is an argument list as the CLI understood it: each option under its
// full name, the last occurrence winning as in argparse, and the positionals.
type awsArgs struct {
	values      map[string]string
	positionals []string
}

// readArgs reads an argument list as the CLI does, or refuses one the CLI would
// refuse or that cannot be read for certain: an ambiguous abbreviation
// (`--cluster` is `--cluster-name` or `--cluster-id`), an option neither parser
// knows, a short option, a missing value.
func readArgs(raw []string) (awsArgs, bool) {
	out := awsArgs{values: map[string]string{}}
	for i := 0; i < len(raw); i++ {
		arg := raw[i]
		if !strings.HasPrefix(arg, "-") {
			out.positionals = append(out.positionals, arg)
			continue
		}
		if !strings.HasPrefix(arg, "--") || arg == "--" {
			return awsArgs{}, false
		}
		name, value, inline := strings.Cut(arg, "=")
		full, takesValue, ok := resolveOption(name)
		if !ok || full == "--help" || full == "--version" {
			// --help and --version print and exit: no token comes back.
			return awsArgs{}, false
		}
		if _, own := getTokenOptions[full]; own && len(out.positionals) < 2 {
			// The command's options are parsed after the command is known: before
			// `eks get-token`, the CLI refuses them.
			return awsArgs{}, false
		}
		switch {
		case !takesValue && inline:
			return awsArgs{}, false
		case !takesValue:
			value = ""
		case !inline:
			// argparse does not take a word starting with `-` as a value.
			if i+1 >= len(raw) || strings.HasPrefix(raw[i+1], "-") {
				return awsArgs{}, false
			}
			i++
			value = raw[i]
		}
		out.values[full] = value
	}
	return out, true
}

// resolveOption is argparse's lookup, one parser after the other: the exact
// name, else the one option it abbreviates. Several is the CLI's "ambiguous
// option" error, and a refusal here too.
func resolveOption(name string) (full string, takesValue, ok bool) {
	for _, table := range []map[string]bool{awsGlobalOptions, getTokenOptions} {
		if value, exact := table[name]; exact {
			return name, value, true
		}
		var matches []string
		for option := range table {
			if strings.HasPrefix(option, name) {
				matches = append(matches, option)
			}
		}
		switch len(matches) {
		case 0:
			continue
		case 1:
			return matches[0], table[matches[0]], true
		default:
			return "", false, false
		}
	}
	return "", false, false
}

// envLookup is a variable of an exec block, and whether the block sets it, as
// the plugin reads it (execenv: in any case on Windows, the last entry).
func envLookup(env []clientcmdapi.ExecEnvVar, name string) (string, bool) {
	return execenv.Lookup(env, name)
}

func envValue(env []clientcmdapi.ExecEnvVar, name string) string {
	v, _ := execenv.Lookup(env, name)
	return v
}
