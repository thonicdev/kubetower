package ekstoken

import (
	"context"
	"slices"
	"sync"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/credentials/processcreds"
	"github.com/aws/aws-sdk-go-v2/credentials/stscreds"
	"github.com/aws/aws-sdk-go-v2/service/sts"
)

// Shared is one exchange for all the clusters of one AWS profile, so a
// program that asks for a passphrase asks once. Two profiles share nothing.
//
// A profile is the name the kubeconfig gives. None is a name of its own, and
// never shares with the profile it resolves to: with none, this process's own
// AWS_ACCESS_KEY_ID comes first. The name alone is not enough either: a
// sign-in is shared only for the settings it was read with. And a kubeconfig block that gives files or keys of
// its own shares with the blocks that give the same.
//
// The zero value is ready to use.
type Shared struct {
	mu      sync.Mutex
	current map[signIn]*held
}

// signIn is what the clusters that share have in common.
type signIn struct{ profile, own string }

func signInOf(spec Spec) signIn { return signIn{spec.Profile, spec.Own} }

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

// lease joins the clusters of this profile. settings are those the cluster
// opens with.
func (s *Shared) lease(ctx context.Context, of signIn, settings *config.SharedConfig, open opener) *lease {
	s.mu.Lock()
	now := s.current[of]
	s.mu.Unlock()
	if now != nil {
		// Files only. An exchange that starts after this one reads them later
		// than this cluster did.
		now.settled(ctx)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if now = s.current[of]; now == nil || !now.fits(settings) {
		now = s.renew(of)
	}
	return &lease{shared: s, of: of, open: open, from: now}
}

// renew starts from nothing for this profile, under s.mu. The clusters that
// sign with what was there keep it to its end.
func (s *Shared) renew(of signIn) *held {
	if old := s.current[of]; old != nil {
		old.replace()
	}
	if s.current == nil {
		s.current = map[signIn]*held{}
	}
	s.current[of] = &held{}
	return s.current[of]
}

// SignInAgain makes the next request of this cluster's profile start a new exchange,
// after a failure too. One under way is kept, and so are credentials that have
// just come: they answer for every cluster of the profile.
func (s *Shared) SignInAgain(spec Spec) {
	of := signInOf(spec)
	s.mu.Lock()
	defer s.mu.Unlock()
	if now := s.current[of]; now != nil && !now.keeps() {
		s.renew(of)
	}
}

func (l *lease) Retrieve(ctx context.Context) (aws.Credentials, error) {
	return l.now().retrieve(ctx, l.open)
}

// now is what this cluster signs with. At the time to renew it, what another
// cluster has signed in with since serves instead.
func (l *lease) now() *held {
	l.shared.mu.Lock()
	current := l.shared.current[l.of]
	l.shared.mu.Unlock()
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.from != current && (l.from.spent() || l.from.due() && !current.spent()) {
		l.from = current
	}
	return l.from
}

// overAProgram is whether a program of the profile gives its credentials.
func (l *lease) overAProgram() bool {
	if l == nil {
		return false
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.from.overAProgram()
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

// openedFrom is where the credentials of this configuration come from. With a
// program, the program is apart from the roles over it, so that each may be
// asked again without the other; the roles are asked for as the SDK does.
func openedFrom(cfg aws.Config) opened {
	from := opened{provider: cfg.Credentials, settings: settingsOf(cfg)}
	if from.settings == nil || !runsAProgram(cfg.Credentials) {
		return from
	}
	var chain []*config.SharedConfig
	for at := from.settings; at != nil; at = at.Source {
		chain = append(chain, at)
	}
	slices.Reverse(chain)
	if chain[0].CredentialProcess == "" {
		return from
	}
	from.provider = processcreds.NewProvider(chain[0].CredentialProcess)
	from.over = func(program aws.CredentialsProvider) aws.CredentialsProvider {
		cfg := cfg.Copy()
		cfg.Credentials = program
		for _, at := range chain {
			if at.RoleARN != "" {
				cfg.Credentials = stscreds.NewAssumeRoleProvider(sts.NewFromConfig(cfg), at.RoleARN, asWritten(at))
			}
		}
		return cfg.Credentials
	}
	return from
}

// asWritten is what a profile says of its role. One that wants a code from a
// person (`mfa_serial`) does not load at all.
func asWritten(at *config.SharedConfig) func(*stscreds.AssumeRoleOptions) {
	return func(o *stscreds.AssumeRoleOptions) {
		o.RoleSessionName = at.RoleSessionName
		if at.RoleDurationSeconds != nil && *at.RoleDurationSeconds/time.Minute > 15 {
			o.Duration = *at.RoleDurationSeconds
		}
		if at.ExternalID != "" {
			o.ExternalID = aws.String(at.ExternalID)
		}
	}
}

// settingsOf is the profile a configuration was made from, nil when it has none.
func settingsOf(cfg aws.Config) *config.SharedConfig {
	for _, from := range cfg.ConfigSources {
		if shared, ok := from.(config.SharedConfig); ok {
			return &shared
		}
	}
	return nil
}

// runsAProgram is whether these credentials come from a `credential_process`,
// through a `source_profile` too.
func runsAProgram(provider aws.CredentialsProvider) bool {
	from, ok := provider.(aws.CredentialProviderSource)
	return ok && slices.Contains(from.ProviderSources(), aws.CredentialSourceProcess)
}
