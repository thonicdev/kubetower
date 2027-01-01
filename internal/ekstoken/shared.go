package ekstoken

import (
	"context"
	"reflect"
	"slices"
	"sync"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/config"
)

// Shared is one exchange for all the clusters of one AWS profile, so a
// program that asks for a passphrase asks once. Two profiles share nothing.
//
// A profile is the name the kubeconfig gives. None is a name of its own, and
// never shares with the profile it resolves to: with none, this process's own
// AWS_ACCESS_KEY_ID comes first. The name alone is not enough either: a
// cluster opened after the profile was edited does not sign with credentials
// of the profile as it was. And a kubeconfig block that gives files or keys of
// its own shares with the blocks that give the same.
//
// The zero value is ready to use.
type Shared struct {
	mu      sync.Mutex
	current map[signIn]*profile
}

// signIn is what the clusters that share have in common.
type signIn struct{ profile, own string }

func signInOf(spec Spec) signIn { return signIn{spec.Profile, spec.Own} }

// profile is what is held now for one name, and the settings it was opened
// with.
type profile struct {
	held     *held
	settings config.SharedConfig
}

// lease is one cluster's hold on its profile's credentials.
//
// The cluster keeps what it signs with for as long as that is good, even when
// another cluster signs in again and is refused. Then it takes what the
// profile holds.
type lease struct {
	shared *Shared
	of     signIn
	// open is this cluster's own: a role of the profile is asked for in the
	// cluster's region.
	open opener

	mu   sync.Mutex
	from *held
}

// lease joins the clusters of this profile.
func (s *Shared) lease(ctx context.Context, of signIn, open opener) *lease {
	settings := settingsOf(ctx, of.profile)
	s.mu.Lock()
	defer s.mu.Unlock()
	now, ok := s.current[of]
	if !ok || !reflect.DeepEqual(now.settings, settings) {
		now = &profile{held: &held{}, settings: settings}
		if s.current == nil {
			s.current = map[signIn]*profile{}
		}
		s.current[of] = now
	}
	return &lease{shared: s, of: of, open: open, from: now.held}
}

// SignInAgain makes the next request of this cluster's profile start a new exchange,
// after a failure too. One under way is kept, and so are credentials that have
// just come: they answer for every cluster of the profile.
func (s *Shared) SignInAgain(spec Spec) {
	of := signInOf(spec)
	s.mu.Lock()
	defer s.mu.Unlock()
	if now, ok := s.current[of]; ok && !now.held.keeps() {
		now.held = &held{}
	}
}

func (l *lease) Retrieve(ctx context.Context) (aws.Credentials, error) {
	return l.now().retrieve(ctx, l.open)
}

// now is what this cluster signs with.
func (l *lease) now() *held {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.from.spent() {
		l.shared.mu.Lock()
		l.from = l.shared.current[l.of].held
		l.shared.mu.Unlock()
	}
	return l.from
}

// source is where the credentials came from, asking nothing.
func (l *lease) source() string {
	if l == nil {
		return ""
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.from.source()
}

// settingsOf is the profile as the files have it now, empty when they do not
// read.
func settingsOf(ctx context.Context, name string) config.SharedConfig {
	shared, err := config.LoadSharedConfigProfile(ctx, effectiveProfile(name), sharedConfigFiles)
	if err != nil {
		return config.SharedConfig{}
	}
	return shared
}

// runsAProgram is whether these credentials come from a `credential_process`,
// through a `source_profile` too.
func runsAProgram(provider aws.CredentialsProvider) bool {
	from, ok := provider.(aws.CredentialProviderSource)
	return ok && slices.Contains(from.ProviderSources(), aws.CredentialSourceProcess)
}
