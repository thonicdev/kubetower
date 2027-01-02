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

// Shared is one exchange for all the clusters that sign in with the same
// settings, so a program that asks for a passphrase asks once.
//
// What an exchange gives, its failure included, is kept under a key made of
// everything it was obtained with (settingsKey), and only a cluster that has
// just read those very settings finds it. Nothing is ever moved to another key:
// a cluster whose settings changed changes keys. So two profiles share nothing,
// nor does one profile before and after an edit.
//
// A role is asked for in the region of the cluster, so the region is in the key,
// and one region that is down keeps no cluster of another out. What a program
// gives is the same in all regions, and is kept under a key of its own.
//
// The zero value is ready to use.
type Shared struct {
	mu  sync.Mutex
	all map[key]*held
}

// at is what is kept under this key, made at the first call.
func (s *Shared) at(of key, program opener) *held {
	s.mu.Lock()
	defer s.mu.Unlock()
	if now := s.all[of]; now != nil {
		now.touch()
		return now
	}
	return s.start(of, program)
}

// start puts a held with nothing in it under this key, under s.mu. The clusters
// that sign with what was there keep it to its end.
func (s *Shared) start(of key, program opener) *held {
	for at, old := range s.all {
		switch {
		case at == of:
			old.replace()
		case old.idle():
			delete(s.all, at)
		}
	}
	if s.all == nil {
		s.all = map[key]*held{}
	}
	h := &held{shared: s, program: program != nil, open: program}
	h.touch()
	s.all[of] = h
	return h
}

// of is what the cluster that reads these settings signs with.
func (s *Shared) of(from opened) *held {
	h := s.at(from.key, nil)
	h.runs(from)
	return h
}

// under is what the program of these settings gives.
func (s *Shared) under(from opened) *held {
	return s.at(from.programKey, func(context.Context) (opened, error) {
		return opened{provider: from.provider}, nil
	})
}

// SignInAgain makes the next request of this cluster start a new exchange, after
// a failure too, its program included. One under way is kept, and so is what has
// just come.
func (s *Shared) SignInAgain(spec Spec) {
	// Files only. What does not load is New's to say.
	if cfg, err := load(context.Background(), spec); err == nil {
		s.again(openedFrom(cfg, spec))
	}
}

func (s *Shared) again(from opened) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.all[from.key]
	if now != nil && now.keeps() {
		return
	}
	if from.over != nil {
		if program := s.all[from.programKey]; program != nil {
			// AWS did not answer about the role, and the program has nothing to do
			// with it.
			if program.keeps() || now != nil && now.unanswered() && program.good() {
				return
			}
			s.start(from.programKey, program.open)
		}
	}
	if now != nil {
		s.start(from.key, nil).runs(from)
	}
}

// lease is one cluster's hold on credentials.
//
// The cluster keeps what it signs with until that is to be renewed. Then it
// reads its settings, and signs with what is under their key, or not at all.
type lease struct {
	shared *Shared
	// read reads this cluster's settings again.
	read opener

	// reading is held while the settings are read, so that the last ones read are
	// the ones kept. last is what they said.
	reading sync.Mutex
	last    opened

	// mu is held for a moment only.
	mu   sync.Mutex
	from *held
}

// lease is the hold of a cluster that has just read these settings.
func (s *Shared) lease(last opened, read opener) *lease {
	return &lease{shared: s, read: read, last: last, from: s.of(last)}
}

func (l *lease) Retrieve(ctx context.Context) (aws.Credentials, error) {
	from, last := l.now(ctx)
	return from.retrieve(ctx, func(context.Context) (opened, error) {
		// These settings may serve again, when the files can no longer be read: what
		// the SDK kept of their last exchange does not.
		if kept, ok := last.provider.(*aws.CredentialsCache); ok {
			kept.Invalidate()
		}
		return last, nil
	})
}

// now is what this cluster signs with, and the settings that name it.
func (l *lease) now(ctx context.Context) (*held, opened) {
	l.reading.Lock()
	defer l.reading.Unlock()
	from := l.held()
	if !from.due() {
		return from, l.last
	}
	before := l.last.key
	// Settings that can no longer be used leave the cluster those it read last: a
	// profile that has just been given static keys over its SSO session signs on
	// as the SSO identity, which is also the CLI's.
	if now, err := l.read(ctx); err == nil {
		l.last = now
	}
	next := l.shared.of(l.last)
	// The same settings, signed in with again by another cluster, in vain.
	if next != from && l.last.key == before && !from.spent() && next.spent() {
		return from, l.last
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.from = next
	return next, l.last
}

func (l *lease) held() *held {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.from
}

// source is where the credentials came from, asking nothing.
func (l *lease) source() string {
	if l == nil {
		return ""
	}
	return l.held().source()
}

// openedFrom is where the credentials of this configuration come from. With a
// program, the program is apart from the roles over it, so that each may be
// asked again without the other; the roles are asked for as the SDK does.
func openedFrom(cfg aws.Config, spec Spec) opened {
	settings := settingsOf(cfg)
	from := opened{provider: cfg.Credentials, key: settingsKey("credentials", cfg, spec, spec.Region)}
	if settings == nil || !runsAProgram(cfg.Credentials) {
		return from
	}
	var chain []*config.SharedConfig
	for at := settings; at != nil; at = at.Source {
		chain = append(chain, at)
	}
	slices.Reverse(chain)
	if chain[0].CredentialProcess == "" {
		return from
	}
	from.programKey = settingsKey("program", cfg, spec, "")
	from.provider = processcreds.NewProvider(chain[0].CredentialProcess)
	from.over = func(program aws.CredentialsProvider) aws.CredentialsProvider {
		cfg := asItWas(cfg)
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

// asItWas is this configuration as the SDK has it when it makes the client that
// asks for roles: what it fills in later is not there yet, and the client finds
// it, or not, on its own.
func asItWas(cfg aws.Config) aws.Config {
	return aws.Config{
		Region: cfg.Region, HTTPClient: cfg.HTTPClient, Logger: cfg.Logger, ClientLogMode: cfg.ClientLogMode,
		Retryer: cfg.Retryer, RetryMaxAttempts: cfg.RetryMaxAttempts, RetryMode: cfg.RetryMode,
		ConfigSources: cfg.ConfigSources, APIOptions: cfg.APIOptions,
		DefaultsMode: cfg.DefaultsMode, RuntimeEnvironment: cfg.RuntimeEnvironment,
	}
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
