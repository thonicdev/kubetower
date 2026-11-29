package ekstoken

import (
	"strings"
	"testing"

	clientcmdapi "k8s.io/client-go/tools/clientcmd/api"
)

// Which exec commands get the AWS CLI's treatment (a private HOME, the SSO
// link), as decided in #174.
func TestWhichCommandsAreTheAWSCLI(t *testing.T) {
	cases := []struct {
		command string
		cli     bool
		why     string
	}{
		{"aws", true, "the CLI"},
		{"/usr/local/bin/aws", true, "a path to it"},
		{`C:\Program Files\Amazon\AWSCLIV2\aws.exe`, true, "the Windows installer's"},
		{`C:\Users\dev\AppData\Roaming\Python\Scripts\aws.cmd`, true, "a pip install on Windows"},
		{"AWS.CMD", true, "Windows names are not case-sensitive"},
		{"aws-iam-authenticator", false, "the Go SDK: no ~/.aws/cli/cache to protect, reads the real SSO cache"},
		{"aws-vault", false, "hands credentials to the inner aws, keeps its keyring under HOME"},
		{"granted", false, "a wrapper"},
		{"env", false, "a wrapper"},
		{"aws.cmd.exe", false, "not a name the CLI is installed under"},
		{"awscmd", false, "another tool"},
	}
	for _, tc := range cases {
		exec := &clientcmdapi.ExecConfig{Command: tc.command, Args: []string{"exec", "prod", "--", "aws", "eks", "get-token"}}
		if got := UsesAWSCLI(exec); got != tc.cli {
			t.Errorf("UsesAWSCLI(%q) = %v, want %v (%s)", tc.command, got, tc.cli, tc.why)
		}
	}
}

// aws.cmd runs the same CLI, so its `eks get-token` is minted in process too.
func TestAWSCmdIsParsedLikeAWS(t *testing.T) {
	exec := awsExec([]string{"--region", "eu-west-1", "eks", "get-token", "--cluster-name", "p"}, "prod")
	exec.Command = `C:\Python\Scripts\aws.cmd`
	spec, ok := Parse(exec)
	if !ok || spec.Cluster != "p" || spec.Profile != "prod" {
		t.Fatalf("Parse(aws.cmd) = %+v, %v", spec, ok)
	}
}

func TestTheProfileAnExecBlockRunsUnder(t *testing.T) {
	env := func(kv ...string) func(string) string {
		m := map[string]string{}
		for i := 0; i+1 < len(kv); i += 2 {
			m[kv[i]] = kv[i+1]
		}
		return func(k string) string { return m[k] }
	}
	block := func(args []string, env ...clientcmdapi.ExecEnvVar) *clientcmdapi.ExecConfig {
		return &clientcmdapi.ExecConfig{Command: "aws", Args: args, Env: env}
	}
	E := func(name, value string) clientcmdapi.ExecEnvVar {
		return clientcmdapi.ExecEnvVar{Name: name, Value: value}
	}
	cases := []struct {
		name   string
		exec   *clientcmdapi.ExecConfig
		getenv func(string) string
		want   []string
	}{
		{"nothing", block(nil), env(), []string{"default"}},
		{"no block", nil, env("AWS_PROFILE", "x"), []string{"default"}},
		{"the flag alone", block([]string{"--profile", "flag"}, E("AWS_PROFILE", "envp")), env("AWS_DEFAULT_PROFILE", "d"), []string{"flag"}},
		{"the flag, inline", block([]string{"--profile=inline"}), env(), []string{"inline"}},
		{"the block's AWS_PROFILE over the process's", block(nil, E("AWS_PROFILE", "envp")), env("AWS_PROFILE", "proc"), []string{"envp"}},
		{"AWS_PROFILE first, the CLI v2 order, and AWS_DEFAULT_PROFILE too", block(nil), env("AWS_PROFILE", "proc", "AWS_DEFAULT_PROFILE", "d"), []string{"proc", "d"}},
		{"the block's AWS_PROFILE with the process's AWS_DEFAULT_PROFILE", block(nil, E("AWS_PROFILE", "a")), env("AWS_DEFAULT_PROFILE", "b"), []string{"a", "b"}},
		{"the same profile twice is one", block(nil, E("AWS_PROFILE", "a"), E("AWS_DEFAULT_PROFILE", "a")), env(), []string{"a"}},
		{"the block's empty AWS_DEFAULT_PROFILE hides the process's", block(nil, E("AWS_DEFAULT_PROFILE", ""), E("AWS_PROFILE", "a")), env("AWS_DEFAULT_PROFILE", "b"), []string{"a"}},
		{"the process's AWS_DEFAULT_PROFILE alone", block(nil), env("AWS_DEFAULT_PROFILE", "d"), []string{"d"}},
		{"a flag with no value", block([]string{"--profile", "--region"}), env(), []string{"default"}},
	}
	for _, tc := range cases {
		if got := Profiles(tc.exec, tc.getenv); strings.Join(got, ",") != strings.Join(tc.want, ",") {
			t.Errorf("%s: Profiles = %q, want %q", tc.name, got, tc.want)
		}
	}
}
