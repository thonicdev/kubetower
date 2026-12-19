package custom

import (
	"context"
	"testing"
	"time"

	"github.com/thonicdev/kubetower/internal/audit"
	"github.com/thonicdev/kubetower/internal/extras"
	"github.com/thonicdev/kubetower/internal/identity"
)

// Every part of the key keeps its record apart: a second read that differs
// in any one of them is recorded, never folded into the first.
func TestEachPartOfTheKeyIsAnotherRecord(t *testing.T) {
	base := audit.Record{Who: "anna", Via: "password", Cluster: "prod", Extension: "latency", ExtraVersion: "1.0.0",
		Verb: "query", Group: "g", Version: "v1", Resource: "prometheus", Namespace: "shop", Name: "p99",
		Decision: "allowed"}
	for name, change := range map[string]func(*audit.Record, *string){
		"who":       func(r *audit.Record, _ *string) { r.Who = "bob" },
		"via":       func(r *audit.Record, _ *string) { r.Via = "sso" },
		"mcp":       func(r *audit.Record, _ *string) { r.MCP = true },
		"cluster":   func(r *audit.Record, _ *string) { r.Cluster = "staging" },
		"extra":     func(r *audit.Record, _ *string) { r.Extension = "pressure" },
		"version":   func(r *audit.Record, _ *string) { r.ExtraVersion = "1.1.0" },
		"verb":      func(r *audit.Record, _ *string) { r.Verb = "list" },
		"group":     func(r *audit.Record, _ *string) { r.Group = "apps" },
		"version 2": func(r *audit.Record, _ *string) { r.Version = "v2" },
		"source":    func(r *audit.Record, _ *string) { r.Resource = "pods" },
		"namespace": func(r *audit.Record, _ *string) { r.Namespace = "db" },
		"name":      func(r *audit.Record, _ *string) { r.Name = "p50" },
		"decision":  func(r *audit.Record, _ *string) { r.Decision = "denied" },
		"opening":   func(_ *audit.Record, o *string) { *o = "b2" },
	} {
		m := NewRecent()
		if ok, _ := m.due(base, "a1", drawNow); !ok {
			t.Fatalf("%s: the first read is not due", name)
		}
		r, opening := base, "a1"
		change(&r, &opening)
		if ok, _ := m.due(r, opening, drawNow.Add(time.Second)); !ok {
			t.Errorf("%s: a read differing in it was folded into the first", name)
		}
		if ok, _ := m.due(base, "a1", drawNow.Add(time.Second)); ok {
			t.Errorf("%s: the same read again was recorded", name)
		}
	}
}

// Past maxRecent the oldest read is forgotten, and recorded again.
func TestTheOldestReadIsForgottenPastTheMost(t *testing.T) {
	m := NewRecent()
	r := audit.Record{Who: "anna", Cluster: "prod"}
	for i := range maxRecent {
		r.Name = string(rune('a'+i%26)) + time.Duration(i).String()
		m.due(r, "", drawNow.Add(time.Duration(i)*time.Millisecond))
	}
	first := audit.Record{Who: "anna", Cluster: "prod", Name: "a0s"}
	m.due(audit.Record{Who: "anna", Cluster: "prod", Name: "one more"}, "", drawNow.Add(time.Minute))
	if len(m.seen) > maxRecent {
		t.Errorf("%d remembered, want at most %d", len(m.seen), maxRecent)
	}
	if ok, _ := m.due(first, "", drawNow.Add(time.Minute)); !ok {
		t.Error("the oldest read is still remembered past the most")
	}
}

// A clock gone backwards records again rather than hide a read for longer
// than RecordEvery.
func TestAClockGoneBackRecordsAgain(t *testing.T) {
	m := NewRecent()
	r := audit.Record{Who: "anna", Cluster: "prod"}
	m.due(r, "", drawNow)
	if ok, _ := m.due(r, "", drawNow.Add(-time.Second)); !ok {
		t.Error("a read before the one remembered was not recorded")
	}
}

// A draft's query - the person's own or the assistant's - and any read
// through the assistant's gate are recorded every time; a view opened again
// is recorded again.
func TestDraftsAssistantReadsAndNewOpeningsAreAlwaysRecorded(t *testing.T) {
	e, prom, _, rec := engine(t, validManifest)
	prom.body = matrix
	e.Recent = NewRecent()
	mcp := identity.With(context.Background(), identity.Who{Name: "anna", Method: "password", MCP: true})
	draw := func(ctx context.Context) {
		t.Helper()
		if _, err := e.Draw(ctx, "prod", "ingress-latency", "latency"); err != nil {
			t.Fatal(err)
		}
	}
	draw(mcp)
	draw(mcp)
	if len(rec.got) != 2 {
		t.Fatalf("two reads through the assistant's gate: %d records, want 2", len(rec.got))
	}
	draw(extras.WithOpening(anna(), "a1"))
	draw(extras.WithOpening(anna(), "a1"))
	draw(extras.WithOpening(anna(), "b2"))
	if len(rec.got) != 4 {
		t.Fatalf("one opening read twice, another once: %d records, want 4", len(rec.got))
	}
	// The person's view read first: the same draft query is still recorded.
	draw(anna())
	n := len(rec.got)
	pe, _, prec := previewer(`{"status":"success","data":{"resultType":"vector","result":[]}}`)
	pe.Recent = e.Recent
	for _, ctx := range []context.Context{anna(), anna(), assistant(), assistant()} {
		if _, err := pe.Preview(ctx, "prod", []byte(draft), "now"); err != nil {
			t.Fatal(err)
		}
	}
	if len(prec.got) != 4 || len(rec.got) != n {
		t.Errorf("four draft queries: %d records, want 4", len(prec.got))
	}
}

// An opening is a short lower-case id; anything else is no opening.
func TestAnOpeningIsAShortID(t *testing.T) {
	for opening, kept := range map[string]bool{"a1": true, "0123456789abcdefghijklmnopqrstuv": true,
		"": false, "A1": false, "a-1": false, "0123456789abcdefghijklmnopqrstuvw": false} {
		if got := extras.OpeningOf(extras.WithOpening(context.Background(), opening)) != ""; got != kept {
			t.Errorf("%q kept %v, want %v", opening, got, kept)
		}
	}
}
