package execenv

import (
	"testing"

	clientcmdapi "k8s.io/client-go/tools/clientcmd/api"
)

// A block's variable is read as the plugin gets it: the last entry by its
// name, which on Windows is any case and elsewhere the exact one.
func TestAVariableIsReadAsThePluginGetsIt(t *testing.T) {
	env := []clientcmdapi.ExecEnvVar{
		{Name: "AWS_PROFILE", Value: "first"},
		{Name: "Aws_Profile", Value: "mixed"},
		{Name: "OTHER", Value: "x"},
	}
	if v, ok := LookupOn(env, "AWS_PROFILE", true); !ok || v != "mixed" {
		t.Errorf("on Windows AWS_PROFILE reads %q, %v; want the last entry, mixed", v, ok)
	}
	if v, ok := LookupOn(env, "AWS_PROFILE", false); !ok || v != "first" {
		t.Errorf("elsewhere AWS_PROFILE reads %q, %v; want the exact name's, first", v, ok)
	}
	twice := []clientcmdapi.ExecEnvVar{{Name: "AWS_PROFILE", Value: "a"}, {Name: "AWS_PROFILE", Value: "b"}}
	if v, _ := LookupOn(twice, "AWS_PROFILE", false); v != "b" {
		t.Errorf("a name set twice reads %q, want the last, b", v)
	}
	if _, ok := LookupOn(env, "AWS_REGION", true); ok {
		t.Error("a name the block does not set reads as set")
	}
	if !NameIs("Aws_Config_File", true, "AWS_PROFILE", "AWS_CONFIG_FILE") || NameIs("Aws_Config_File", false, "AWS_CONFIG_FILE") {
		t.Error("NameIs does not read a name as the platform does")
	}
}
