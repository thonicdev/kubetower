package ekstoken

import (
	"context"
	"errors"
	"fmt"
	"math/rand"
	"reflect"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/config"
)

// Every setting there is, one the SDK adds included, makes another key.
func TestEverySettingCounts(t *testing.T) {
	spec := Spec{Profile: "ops", Own: "x", Region: "1"}
	with := func(shared config.SharedConfig, env config.EnvConfig) aws.Config {
		return aws.Config{ConfigSources: []any{shared, env}}
	}
	base := settingsKey("credentials", with(config.SharedConfig{}, config.EnvConfig{}), spec, spec.Region)
	if again := settingsKey("credentials", with(config.SharedConfig{}, config.EnvConfig{}), spec, spec.Region); again != base {
		t.Fatal("the same settings have two keys")
	}
	seen := map[key]string{base: "nothing"}
	check := func(name string, cfg aws.Config, spec Spec, region string) {
		t.Helper()
		k := settingsKey("credentials", cfg, spec, region)
		if other, taken := seen[k]; taken {
			t.Errorf("%s has the key of %s", name, other)
		}
		seen[k] = name
	}
	none := with(config.SharedConfig{}, config.EnvConfig{})
	check("the region", none, spec, "2")
	check("the profile", none, Spec{Profile: "other", Own: "x"}, "1")
	check("the block's own", none, Spec{Profile: "ops", Own: "y"}, "1")
	for i := range reflect.TypeFor[config.SharedConfig]().NumField() {
		var shared config.SharedConfig
		f := reflect.ValueOf(&shared).Elem().Field(i)
		some(t, f)
		name := reflect.TypeFor[config.SharedConfig]().Field(i).Name
		check(name, with(shared, config.EnvConfig{}), spec, "1")
		// The profile under this one counts as much.
		check("source "+name, with(config.SharedConfig{Source: &shared, RoleARN: "r"}, config.EnvConfig{}), spec, "1")
	}
	for i := range reflect.TypeFor[config.EnvConfig]().NumField() {
		var env config.EnvConfig
		some(t, reflect.ValueOf(&env).Elem().Field(i))
		check("env "+reflect.TypeFor[config.EnvConfig]().Field(i).Name, with(config.SharedConfig{}, env), spec, "1")
	}
}

// some gives v a value that is not its zero.
func some(t *testing.T, v reflect.Value) {
	t.Helper()
	switch {
	case v.Kind() == reflect.Pointer:
		v.Set(reflect.New(v.Type().Elem()))
	case v.Kind() == reflect.Struct:
		some(t, v.Field(0))
	case v.Kind() == reflect.Map:
		v.Set(reflect.MakeMap(v.Type()))
		v.SetMapIndex(reflect.ValueOf("k"), reflect.New(v.Type().Elem()).Elem())
	case v.Kind() == reflect.Slice:
		v.Set(reflect.MakeSlice(v.Type(), 1, 1))
	case v.Kind() == reflect.String:
		v.SetString("x")
	case v.Kind() == reflect.Bool:
		v.SetBool(true)
	case v.CanInt():
		v.SetInt(1)
	case v.CanUint():
		v.SetUint(1)
	default:
		t.Fatalf("no value for a %s", v.Type())
	}
}

// Whatever happens to the files, and in whatever order, a cluster signs as the
// profile it read, and nobody else, and signs again as soon as the file is
// whole. Clusters open, sign, come to the end of what they hold and sign in
// again, while the profile is edited, emptied and put back.
func TestAClusterSignsAsTheSettingsItRead(t *testing.T) {
	const keyC, keyD = "AKIAIOSFODNN7EXAMPLC", "AKIAIOSFODNN7EXAMPLD"
	a, startsA := made(t, prints(keyA))
	b, _ := made(t, prints(keyB))
	broken, _ := made(t, "exit 1")
	static := func(key string) string {
		return "[profile ops]\naws_access_key_id = " + key + "\naws_secret_access_key = " + fakeSecret + "\n"
	}
	// Who each file signs as; "" is nobody.
	files := []struct{ text, who string }{
		{programProfile("ops", a), keyA},
		{programProfile("ops", b), keyB},
		{static(keyC), keyC},
		{static(keyD), keyD},
		{programProfile("ops", broken), ""},
		// Cut before its last line: a profile that gives nothing.
		{"[profile ops]\nregion = eu-west-3\n", ""},
	}
	// Nothing, or a file half written: it reads, and the profile is not in it.
	without := []string{"", "[default]\naws_access_key_id = " + keyD + "\naws_secret_access_key = " + fakeSecret + "\n[profile other]\nregion = eu-west-3\n"}
	type cluster struct {
		*Provider
		who string
	}
	for seed := range int64(40) {
		t.Run(fmt.Sprint(seed), func(t *testing.T) {
			draw := rand.New(rand.NewSource(seed)) //nolint:gosec // events, not secrets
			awsFiles(t, files[0].text, "")
			t.Setenv("AWS_EC2_METADATA_DISABLED", "true")
			var shared Shared
			var all []*cluster
			at, there := 0, true
			var story []string
			for range 120 {
				switch event := draw.Intn(9); event {
				case 0, 1:
					if len(all) > 5 {
						all = all[1:]
					}
					p, err := shared.New(t.Context(), Spec{Cluster: "c", Profile: "ops", Region: []string{"1", "2"}[draw.Intn(2)]})
					if (err == nil) != there {
						t.Fatalf("New: %v\n%s", err, strings.Join(story, "\n"))
					}
					if err == nil {
						all = append(all, &cluster{p, files[at].who})
					}
					story = append(story, fmt.Sprintf("open (%v)", there))
				case 2, 3:
					at, there = draw.Intn(len(files)), true
					rewrite(t, files[at].text)
					story = append(story, fmt.Sprintf("the file is %d", at))
				case 4:
					there = false
					half := draw.Intn(len(without))
					rewrite(t, without[half])
					story = append(story, fmt.Sprintf("the profile is gone (%d)", half))
				case 5:
					shared.SignInAgain(Spec{Cluster: "c", Profile: "ops", Region: "1"})
					story = append(story, "sign in again")
				default:
					// Some of them, at once.
					var wg sync.WaitGroup
					// All the ends before any signs: clusters share what they hold.
					signing := make([]bool, len(all))
					for i, c := range all {
						if signing[i] = draw.Intn(3) != 0; signing[i] && draw.Intn(2) == 0 {
							expire(c.base.held(), []time.Duration{-time.Second, 4 * time.Minute}[draw.Intn(2)])
						}
					}
					for i, c := range all {
						if signing[i] && c.base.held().due() && there {
							c.who = files[at].who
						}
					}
					for i, c := range all {
						if !signing[i] {
							continue
						}
						story = append(story, fmt.Sprintf("%d signs, as %q", i, c.who))
						wg.Go(func() {
							url, err := signedNow(c.Provider)
							switch {
							case err != nil && c.who != "":
								t.Errorf("%d: %v", i, err)
							case err == nil && (c.who == "" || !strings.Contains(url, c.who)):
								t.Errorf("%d signs as somebody else than %q", i, c.who)
							}
						})
					}
					wg.Wait()
				}
				if t.Failed() {
					t.Fatal(strings.Join(story, "\n"))
				}
			}
		})
	}
	if startsA() == 0 {
		t.Error("nothing was tried")
	}
}

// Clusters that read different settings, the profile gone since, each keep to
// their own failure: taking turns does not run the programs again.
func TestTurnsDoNotRunTheProgramsAgain(t *testing.T) {
	a, startsA := made(t, "exit 1")
	b, startsB := made(t, "exit 1")
	awsFiles(t, programProfile("ops", a), "")
	var s Shared
	one := clusters(t, &s, "ops", 1)[0]
	rewrite(t, programProfile("ops", b))
	two := clusters(t, &s, "ops", 1)[0]
	rewrite(t, "")
	for range 10 {
		for _, p := range []*Provider{one, two} {
			if _, err := signedNow(p); !errors.Is(err, ErrSignInNeeded) {
				t.Fatal(err)
			}
		}
	}
	if startsA() != 1 || startsB() != 1 {
		t.Errorf("%d and %d starts, want 1 each", startsA(), startsB())
	}
}

// What a program gave ends before the role over it. Its renewal that fails once
// is tried again in time, whichever of the two is asked for, and the cluster
// never stops.
func TestARoleOverAProgramOutlivesOneFailure(t *testing.T) {
	for _, life := range []time.Duration{15 * time.Minute, time.Hour, 12 * time.Hour} {
		for _, apart := range []bool{false, true} {
			t.Run(fmt.Sprint(life, apart), func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					s := &program{service{life: time.Hour}}
					shared, role := new(Shared), func(under aws.CredentialsProvider) aws.CredentialsProvider {
						return aws.CredentialsProviderFunc(func(ctx context.Context) (aws.Credentials, error) {
							creds, err := under.Retrieve(ctx)
							creds.CanExpire, creds.Expires = true, time.Now().Add(life)
							return creds, err
						})
					}
					from := s.settings()
					if !apart {
						from.over = role
					}
					l := shared.lease(from, func(context.Context) (opened, error) { return from, nil })
					// The role of `--role-arn`, held by the cluster itself.
					top := &held{open: func(context.Context) (opened, error) { return opened{provider: role(l)}, nil }}
					asks := func() error {
						var err error
						if apart {
							l.held().retry(t.Context())
							_, err = top.Retrieve(t.Context())
						} else {
							_, err = l.Retrieve(t.Context())
						}
						synctest.Wait()
						return err
					}
					_ = asks()
					s.set(0, errProcessFailed)
					for range 26 * 360 {
						time.Sleep(10 * time.Second)
						if err := asks(); err != nil {
							t.Fatalf("lost after %d starts: %v", s.asks(), err)
						}
						if s.asks() == 2 {
							s.set(time.Hour, nil)
						}
					}
				})
			})
		}
	}
}

// Credentials that live a few minutes are not renewed as soon as they come.
func TestShortCredentialsLiveMostOfTheirLife(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := &service{life: 6 * time.Minute}
		h := s.held()
		for range 60 * 60 {
			if _, err := h.Retrieve(t.Context()); err != nil {
				t.Fatal(err)
			}
			synctest.Wait()
			time.Sleep(time.Second)
		}
		if s.asks() > 16 {
			t.Errorf("%d exchanges in an hour, want one every four minutes", s.asks())
		}
	})
}

// What nobody needs any more is forgotten, and a failure is not.
func TestOldSettingsAreForgotten(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var shared Shared
		open := func(n int, err error) {
			s := &program{service{life: time.Hour, err: err}}
			from := s.settings()
			from.key, from.programKey = key{byte(n)}, key{1, byte(n)}
			_, _ = shared.lease(from, func(context.Context) (opened, error) { return from, nil }).Retrieve(t.Context())
		}
		open(100, errProcessFailed)
		for n := range 20 {
			open(n, nil)
			time.Sleep(2 * time.Hour)
		}
		if n := len(shared.all); n > 5 {
			t.Errorf("%d kept, want the last ones and the failure", n)
		}
		if shared.all[key{1, 100}] == nil {
			t.Error("the failure is forgotten: its program would run again")
		}
	})
}
