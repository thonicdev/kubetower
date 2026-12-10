package web

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/thonicdev/kubetower/internal/identity"
)

// A session of `kubetower mcp` never reads a masked value, whichever door it
// knocks at: internal/mcp/mcpgate refuses the reveal routes, and the reveals
// themselves refuse it before anything is reviewed or read.

func asMCP() context.Context {
	return identity.With(context.Background(), identity.Who{Name: "operator", Method: identity.Launch, MCP: true})
}

func TestAnMCPSessionRevealsNothing(t *testing.T) {
	sink := &revealSink{}
	s, fake := revealServer(t, true, sink)
	value, fail := apiReads{s}.RevealEnv(asMCP(), revealPassword)
	if fail == nil || value.Value != "" {
		t.Fatalf("an MCP session's reveal answered %+v %+v", value, fail)
	}
	if readTheSecret(fake) || len(sink.records(t)) != 0 {
		t.Fatalf("an MCP session's reveal read the Secret (%v) or was recorded as an act (%d)",
			readTheSecret(fake), len(sink.records(t)))
	}
	noValue(t, "the refusal", fail.Reason.Message)
}

func TestAnMCPSessionRevealsNothingThroughAnExtension(t *testing.T) {
	sink := &revealSink{}
	s, fake := hostRevealServer(t, allowSecrets, sink)
	req := httptest.NewRequest(http.MethodGet, "/x/prod/alfa/", nil).WithContext(asMCP())
	value, err := s.hostFor(revealExt).Reveal(req, "prod", "shop", "db", "password")
	if err == nil || value != "" || readTheSecret(fake) {
		t.Fatalf("an MCP session's reveal through an extension answered %q, %v", value, err)
	}
}

// Nor through the console's own identity: a Secret an extension's
// configuration names, which the console reads for a person at a browser, is
// not read for an MCP session, and nothing is reviewed, recorded or asked of
// the cluster.
func TestAnMCPSessionReadsNoConfiguredSecret(t *testing.T) {
	sink := &revealSink{}
	s, fake, reviews := configuredServer(t, consoleOnly, true, sink)
	req := httptest.NewRequest(http.MethodGet, "/x/prod/"+fixtureKey+"/", nil).WithContext(asMCP())
	value, err := s.hostFor(fixtureKey).ConfiguredSecret(req, "prod", "shop", "db", "password")
	if err == nil || value != "" {
		t.Fatalf("an MCP session's configured read answered %q, %v", value, err)
	}
	if len(askedFor(fake, "/secrets/")) != 0 || len(reviews.Asked()) != 0 || len(sink.records(t)) != 0 {
		t.Fatalf("the Secret was asked for %v, reviewed %d times, recorded %d times",
			askedFor(fake, "/secrets/"), len(reviews.Asked()), len(sink.records(t)))
	}
	noValue(t, "the refusal", err.Error())
}
