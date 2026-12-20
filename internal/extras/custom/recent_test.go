package custom

import (
	"context"
	"fmt"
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

// A person sending a new opening with every read writes no more than
// maxOpenings records of one read within RecordEvery: past the cap, a new
// opening is folded as if it had none. Another person keeps their own
// openings apart, and once the window has passed the first person's are
// kept apart again.
func TestOpeningsPastTheCapAreFolded(t *testing.T) {
	m := NewRecent()
	r := audit.Record{Who: "anna", Cluster: "prod", Extension: "latency", Name: "p99", Decision: "allowed"}
	recorded := 0
	for i := range 4 * maxOpenings {
		if ok, _ := m.due(r, fmt.Sprintf("o%03d", i), drawNow.Add(time.Duration(i)*time.Millisecond)); ok {
			recorded++
		}
	}
	if recorded != maxOpenings {
		t.Errorf("%d openings of one read by one person wrote %d records, want %d", 4*maxOpenings, recorded, maxOpenings)
	}
	if len(m.openings["anna"]) != maxOpenings-1 {
		t.Errorf("anna holds %d openings apart, want %d", len(m.openings["anna"]), maxOpenings-1)
	}

	// The fold is one view's: past the cap another view anna reads is still
	// recorded, under a new opening, and an opening she already holds keeps
	// its own record rather than the fold's.
	other := r
	other.Name = "p50"
	if ok, _ := m.due(other, "o900", drawNow.Add(time.Second)); !ok {
		t.Error("past the cap, anna's read of another view was not recorded")
	}
	if ok, _ := m.due(other, "o000", drawNow.Add(time.Second)); !ok {
		t.Error("past the cap, an opening anna holds was folded")
	}

	bob := r
	bob.Who = "bob"
	for i := range 3 {
		if ok, _ := m.due(bob, fmt.Sprintf("b%d", i), drawNow.Add(time.Second)); !ok {
			t.Errorf("bob's opening %d was folded by anna's", i)
		}
	}

	later := drawNow.Add(RecordEvery + time.Second)
	for _, opening := range []string{"fresh", "fresher"} {
		if ok, _ := m.due(r, opening, later); !ok {
			t.Errorf("past the window, anna's new opening %s was folded", opening)
		}
	}
	if ok, _ := m.due(r, "o000", later); !ok {
		t.Error("past the window, anna's old opening was not recorded again")
	}
}

func TestAFullTableOfPeopleDropsOnlyTheQuietOnes(t *testing.T) {
	read := func(m *Recent, who string, at time.Time) bool {
		r := audit.Record{Who: who, Cluster: "prod", Extension: "latency", Name: "p99", Decision: "allowed"}
		ok, _ := m.due(r, "o1", at)
		return ok
	}
	m := NewRecent()
	for i := range maxRecent {
		read(m, fmt.Sprintf("p%04d", i), drawNow)
	}
	if len(m.openings) != maxRecent {
		t.Fatalf("the table holds %d people, want %d", len(m.openings), maxRecent)
	}
	// Nobody quiet yet: the newcomer is added and nobody is dropped, so no
	// one's cap starts again.
	if !read(m, "newcomer", drawNow.Add(time.Second)) {
		t.Error("a newcomer to a full table of active people was not recorded")
	}
	if len(m.openings) != maxRecent+1 || m.openings["p0000"] == nil {
		t.Errorf("a full table of active people dropped someone: %d people, p0000 kept %v", len(m.openings), m.openings["p0000"] != nil)
	}
	// Past the window everybody but the newcomer is quiet: the next newcomer
	// clears them.
	later := drawNow.Add(RecordEvery + time.Millisecond)
	read(m, "newcomer", later)
	if !read(m, "late", later) {
		t.Error("a newcomer after the window was not recorded")
	}
	if len(m.openings) != 2 || m.openings["newcomer"] == nil || m.openings["late"] == nil {
		t.Errorf("past the window the table holds %d people, want newcomer and late only", len(m.openings))
	}
}
