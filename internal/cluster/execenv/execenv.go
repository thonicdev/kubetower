// Package execenv reads the variables a kubeconfig exec block sets, by name,
// as the platform the plugin runs on names them: exactly, and on Windows in
// any case, where `Aws_Config_File` and `AWS_CONFIG_FILE` are one variable.
// Every reader of a block's variables goes through it, so a block is never
// read one way in one place and another way in the next.
package execenv

import (
	"runtime"
	"strings"

	clientcmdapi "k8s.io/client-go/tools/clientcmd/api"
)

// Windows says variables are named as Windows names them: in any case. True
// on Windows; a test of Windows' reading sets it and puts it back.
var Windows = runtime.GOOS == "windows"

// Lookup is the value of the block's variable name, and whether the block
// sets it: the last entry by that name, as Windows names it on Windows. The
// plugin's environment is this process's with the block's appended, and Go's
// os/exec keeps the last of two entries by one name, in any case on Windows.
func Lookup(env []clientcmdapi.ExecEnvVar, name string) (string, bool) {
	return LookupOn(env, name, Windows)
}

// Named reports whether the block sets name (Lookup).
func Named(env []clientcmdapi.ExecEnvVar, name string) bool {
	_, ok := Lookup(env, name)
	return ok
}

// LookupOn is Lookup for one platform: windows reads names in any case.
func LookupOn(env []clientcmdapi.ExecEnvVar, name string, windows bool) (string, bool) {
	for i := len(env) - 1; i >= 0; i-- {
		if env[i].Name == name || windows && strings.EqualFold(env[i].Name, name) {
			return env[i].Value, true
		}
	}
	return "", false
}

// NameIs reports whether a variable called got is one of names, on the
// platform windows says.
func NameIs(got string, windows bool, names ...string) bool {
	for _, name := range names {
		if got == name || windows && strings.EqualFold(got, name) {
			return true
		}
	}
	return false
}
