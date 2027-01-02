package ekstoken

import (
	"crypto/sha256"
	"fmt"
	"hash"
	"reflect"
	"slices"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/config"
)

// key names all the settings an exchange was made with. A digest: settings hold
// secrets.
type key [sha256.Size]byte

// settingsKey is the key of what these settings give: the profile as the AWS
// files say it, with those it builds on, this process's AWS_* variables, and what
// the kubeconfig block says of itself. region is the cluster's, where it counts.
//
// The profile's name is in it: none is a name of its own, and never shares with
// the profile it resolves to.
func settingsKey(what string, cfg aws.Config, spec Spec, region string) key {
	all := []any{what, spec.Profile, spec.Own, region}
	for _, from := range cfg.ConfigSources {
		switch from.(type) {
		case config.SharedConfig, config.EnvConfig:
			all = append(all, from)
		}
	}
	return digest(all)
}

// digest covers every field there is, so that one the SDK adds counts without
// anybody thinking of it.
func digest(of any) key {
	into := sha256.New()
	write(into, reflect.ValueOf(of))
	return key(into.Sum(nil))
}

// write says v in a way that no other value is said.
func write(into hash.Hash, v reflect.Value) {
	_, _ = fmt.Fprintf(into, "%s(", v.Kind())
	switch v.Kind() {
	case reflect.Invalid:
	case reflect.Pointer, reflect.Interface:
		write(into, v.Elem())
	case reflect.Struct:
		for i := range v.NumField() {
			_, _ = fmt.Fprintf(into, "%s:", v.Type().Field(i).Name)
			write(into, v.Field(i))
		}
	case reflect.Slice, reflect.Array:
		for i := range v.Len() {
			write(into, v.Index(i))
		}
	case reflect.Map:
		entries := make([]key, 0, v.Len())
		for _, at := range v.MapKeys() {
			entry := sha256.New()
			write(entry, at)
			write(entry, v.MapIndex(at))
			entries = append(entries, key(entry.Sum(nil)))
		}
		slices.SortFunc(entries, func(a, b key) int { return slices.Compare(a[:], b[:]) })
		_, _ = fmt.Fprintf(into, "%x", entries)
	case reflect.String:
		_, _ = fmt.Fprintf(into, "%q", v.String())
	default:
		// %v of a reflect.Value would use its String method, which may say two
		// values alike.
		switch {
		case v.CanInt():
			_, _ = fmt.Fprint(into, v.Int())
		case v.CanUint():
			_, _ = fmt.Fprint(into, v.Uint())
		case v.CanFloat():
			_, _ = fmt.Fprint(into, v.Float())
		case v.Kind() == reflect.Bool:
			_, _ = fmt.Fprint(into, v.Bool())
		default:
			_, _ = fmt.Fprint(into, v.Pointer())
		}
	}
	_, _ = fmt.Fprint(into, ")")
}
