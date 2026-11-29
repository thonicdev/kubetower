package ekstoken

import (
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
	cases := []struct {
		name   string
		exec   *clientcmdapi.ExecConfig
		getenv func(string) string
		want   string
	}{
		{"nothing", block(nil), env(), "default"},
		{"no block", nil, env("AWS_PROFILE", "x"), "default"},
		{"the flag", block([]string{"--profile", "flag"}, clientcmdapi.ExecEnvVar{Name: "AWS_PROFILE", Value: "envp"}), env(), "flag"},
		{"the flag, inline", block([]string{"--profile=inline"}), env(), "inline"},
		{"the block's AWS_PROFILE", block(nil, clientcmdapi.ExecEnvVar{Name: "AWS_PROFILE", Value: "envp"}), env("AWS_PROFILE", "proc"), "envp"},
		{"the block's AWS_DEFAULT_PROFILE", block(nil, clientcmdapi.ExecEnvVar{Name: "AWS_DEFAULT_PROFILE", Value: "dflt"}), env("AWS_PROFILE", "proc"), "dflt"},
		{"AWS_DEFAULT_PROFILE before AWS_PROFILE", block(nil), env("AWS_PROFILE", "proc", "AWS_DEFAULT_PROFILE", "d"), "d"},
		{"the process's AWS_PROFILE", block(nil), env("AWS_PROFILE", "proc"), "proc"},
		{"the process's AWS_DEFAULT_PROFILE over the block's AWS_PROFILE", block(nil, clientcmdapi.ExecEnvVar{Name: "AWS_PROFILE", Value: "a"}), env("AWS_DEFAULT_PROFILE", "b"), "b"},
		{"the block's empty AWS_DEFAULT_PROFILE hides the process's", block(nil, clientcmdapi.ExecEnvVar{Name: "AWS_DEFAULT_PROFILE", Value: ""}, clientcmdapi.ExecEnvVar{Name: "AWS_PROFILE", Value: "a"}), env("AWS_DEFAULT_PROFILE", "b"), "a"},
		{"the process's AWS_DEFAULT_PROFILE", block(nil), env("AWS_DEFAULT_PROFILE", "d"), "d"},
		{"a flag with no value", block([]string{"--profile", "--region"}), env(), "default"},
	}
	for _, tc := range cases {
		if got := Profile(tc.exec, tc.getenv); got != tc.want {
			t.Errorf("%s: Profile = %q, want %q", tc.name, got, tc.want)
		}
	}
}
