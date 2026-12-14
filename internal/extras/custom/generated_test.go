package custom

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/thonicdev/kubetower/internal/audit"
)

// The guards of a custom extra, proved on one an assistant generated: the
// manifest the recorded run of `kubetower mcp` proposed (`extra_propose`,
// guided by the shipped skill), kept as it was proposed in
// testdata/generated-extra.json. Every test below starts from those bytes,
// reached the way the person reaches them: proposed by Claude, reviewed, and
// accepted with the sha256 they saw.
//
// internal/web, internal/launch, internal/metrics and internal/mcp/mcpserver
// read the same file for the guards that live there.

// generatedPath is the generated extra, relative to this package.
const generatedPath = "testdata/generated-extra.json"

const generatedID = "apiserver-requests"

func generatedRaw(t *testing.T) []byte {
	t.Helper()
	raw, err := os.ReadFile(generatedPath)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

// generatedVariant is the generated extra with change applied to its JSON.
func generatedVariant(t *testing.T, change func(m map[string]any)) []byte {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(generatedRaw(t), &m); err != nil {
		t.Fatal(err)
	}
	change(m)
	raw, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func promSources(m map[string]any) []any {
	return m["sources"].(map[string]any)["prometheus"].([]any)
}

func promSource(m map[string]any, id string) map[string]any {
	for _, s := range promSources(m) {
		if s := s.(map[string]any); s["id"] == id {
			return s
		}
	}
	panic("no source " + id)
}

// acceptGenerated proposes raw as Claude does and accepts it as the person
// does, naming the sha256 they reviewed.
func acceptGenerated(t *testing.T, s *Store, raw []byte) Extra {
	t.Helper()
	p, err := s.Propose(raw, OriginClaude)
	if err != nil {
		t.Fatalf("Propose: %v", err)
	}
	if p.State != StateReview {
		t.Fatalf("the proposal is %q, want %q", p.State, StateReview)
	}
	e, err := s.Accept(p.ID, p.Version, Hash(raw))
	if err != nil {
		t.Fatalf("Accept: %v", err)
	}
	return e
}

// generatedEngine is an engine over a store holding the generated extra,
// accepted.
func generatedEngine(t *testing.T) (*Engine, *fakeProm, *fakeObjects, *records) {
	t.Helper()
	s := Open(t.TempDir(), t.Logf)
	if e := acceptGenerated(t, s, generatedRaw(t)); e.State != StateActive {
		t.Fatalf("accepted: %+v", e)
	}
	p, o, r := &fakeProm{body: matrix}, &fakeObjects{}, &records{}
	return &Engine{Store: s, Prometheus: p, Objects: o, Records: r, Now: func() time.Time { return drawNow }}, p, o, r
}

// vector answers the instant queries.
const vector = `{"status":"success","data":{"resultType":"vector","result":[{"metric":{"verb":"GET"},"value":[1000,"4.67"]}]}}`

// drawEvery draws each view of the generated extra, answering a range query
// with a matrix and an instant one with a vector.
func drawEvery(t *testing.T, e *Engine, prom *fakeProm, ids ...string) {
	t.Helper()
	m, err := Parse(generatedRaw(t))
	if err != nil {
		t.Fatal(err)
	}
	if len(ids) == 0 {
		for _, v := range m.Views {
			ids = append(ids, v.ID)
		}
	}
	for _, id := range ids {
		prom.body = vector
		if id == "by-verb" || id == "by-code" {
			prom.body = matrix
		}
		if _, err := e.Draw(anna(), "kind-kubetower", generatedID, id); err != nil {
			t.Fatalf("Draw %s: %v", id, err)
		}
	}
}

// **Read-only by construction.** The generated extra loads, and the same
// extra declaring anything that is not a read - an action, a method, an
// endpoint, a verb, a tunnel, a command - is refused by the validator, by a
// proposal and by an install, and nothing is kept. Nor can the engine send
// one: the doors it is handed answer reads alone.
func TestTheGeneratedExtraIsReadOnlyByConstruction(t *testing.T) {
	if _, err := Parse(generatedRaw(t)); err != nil {
		t.Fatalf("the generated extra does not validate: %v", err)
	}
	for name, change := range map[string]func(m map[string]any){
		"an action": func(m map[string]any) {
			m["actions"] = []any{map[string]any{"id": "restart", "verb": "delete", "resource": "pods"}}
		},
		"an action on a view": func(m map[string]any) {
			m["views"].([]any)[0].(map[string]any)["action"] = "scale"
		},
		"a method on a query": func(m map[string]any) { promSource(m, "rate-now")["method"] = "POST" },
		"another endpoint":    func(m map[string]any) { promSource(m, "rate-now")["endpoint"] = "/api/v1/admin/tsdb/delete_series" },
		"a path on a query":   func(m map[string]any) { promSource(m, "rate-now")["path"] = "/api/v1/admin/tsdb/snapshot" },
		"a verb on a kind": func(m map[string]any) {
			m["sources"].(map[string]any)["kinds"] = []any{map[string]any{"id": "p", "version": "v1", "resource": "pods", "verb": "delete"}}
		},
		"a port-forward source": func(m map[string]any) {
			m["sources"].(map[string]any)["portForward"] = []any{map[string]any{"id": "pf", "service": "x", "port": 80}}
		},
		"an exec source": func(m map[string]any) {
			m["sources"].(map[string]any)["exec"] = []any{map[string]any{"id": "sh", "command": []any{"sh"}}}
		},
		"an http source": func(m map[string]any) {
			m["sources"].(map[string]any)["http"] = []any{map[string]any{"id": "h", "url": "http://x"}}
		},
	} {
		t.Run(name, func(t *testing.T) {
			raw := generatedVariant(t, change)
			if _, err := Parse(raw); !errors.Is(err, ErrInvalid) || !strings.Contains(err.Error(), "is not a field of contract 1") {
				t.Errorf("Parse: %v, want it refused as a field the contract does not have", err)
			}
			s := Open(t.TempDir(), t.Logf)
			if _, err := s.Propose(raw, OriginClaude); !errors.Is(err, ErrInvalid) {
				t.Errorf("Propose: %v", err)
			}
			if _, err := s.Install(raw); !errors.Is(err, ErrInvalid) {
				t.Errorf("Install: %v", err)
			}
			if all := s.Load(); len(all) != 0 {
				t.Errorf("kept: %+v", all)
			}
		})
	}

	// What the engine is handed answers reads, and nothing else: a method
	// added to one of these is a door the guard above no longer covers.
	for door, want := range map[reflect.Type][]string{
		reflect.TypeFor[Prometheus](): {"Query", "QueryRange"},
		reflect.TypeFor[Objects]():    {"List", "Review"},
		reflect.TypeFor[Recorder]():   {"Once"},
	} {
		var got []string
		for i := range door.NumMethod() {
			got = append(got, door.Method(i).Name)
		}
		if !slices.Equal(got, want) {
			t.Errorf("%s answers %v, want %v", door, got, want)
		}
	}
}

// **Audit.** Every query of the generated extra is one record, written before
// it is sent, under the person, naming the extra's id and version and the
// source it read.
func TestEveryQueryOfTheGeneratedExtraIsOneRecordUnderThePerson(t *testing.T) {
	e, prom, _, rec := generatedEngine(t)
	// The order of records and reads, as one sequence.
	var order []string
	e.Records = recorderFunc(func(r audit.Record) error {
		rec.got = append(rec.got, r)
		order = append(order, "record "+r.Name)
		return nil
	})
	e.Prometheus = promHook{prom, func(q string) { order = append(order, "send "+q) }}
	drawEvery(t, e, prom)

	m, _ := Parse(generatedRaw(t))
	if len(prom.sent) != len(m.Views) || len(rec.got) != len(prom.sent) {
		t.Fatalf("%d views drawn: %d reads sent, %d records", len(m.Views), len(prom.sent), len(rec.got))
	}
	queries := map[string]PromQuery{}
	for _, q := range m.Sources.Prometheus {
		queries[q.ID] = q
	}
	for i, r := range rec.got {
		q, ok := queries[r.Name]
		wantVerb := VerbQuery
		if q.Range != "" {
			wantVerb = VerbQueryRange
		}
		if !ok || r.Act != audit.Custom || r.Who != "anna" || r.Via != "password" || r.Extension != generatedID ||
			r.ExtraVersion != "1.0.0" || r.Verb != wantVerb || r.Resource != PrometheusResource ||
			r.Cluster != "kind-kubetower" || r.Decision != "allowed" {
			t.Errorf("record %d: %+v", i, r)
		}
		if want := "kind-kubetower " + wantVerb + " " + q.Query; prom.sent[i] != want {
			t.Errorf("read %d: %q, want %q", i, prom.sent[i], want)
		}
	}
	for i := 0; i < len(order); i += 2 {
		if !strings.HasPrefix(order[i], "record ") || i+1 >= len(order) || !strings.HasPrefix(order[i+1], "send ") {
			t.Fatalf("not one record before each read: %q", order)
		}
	}
}

type recorderFunc func(audit.Record) error

func (f recorderFunc) Once(_ context.Context, r audit.Record) error { return f(r) }

// promHook is a Prometheus that says each query as it is sent.
type promHook struct {
	*fakeProm
	sent func(string)
}

func (p promHook) Query(ctx context.Context, cluster, promQL string) ([]byte, error) {
	p.sent(promQL)
	return p.fakeProm.Query(ctx, cluster, promQL)
}

func (p promHook) QueryRange(ctx context.Context, cluster, promQL string, start, end time.Time, step time.Duration) ([]byte, error) {
	p.sent(promQL)
	return p.fakeProm.QueryRange(ctx, cluster, promQL, start, end, step)
}

// **No widening without the person.** An update of the generated extra that
// adds a query, or a kind, is held: the installed version is drawn, the new
// source is never sent, and its view does not exist until the person
// confirms the sha256 they saw. A proposal that adds one is never drawn until
// accepted.
func TestTheGeneratedExtraIsNotWidenedWithoutThePerson(t *testing.T) {
	addQuery := func(m map[string]any) {
		m["version"] = "1.1.0"
		m["sources"].(map[string]any)["prometheus"] = append(promSources(m),
			map[string]any{"id": "latency", "query": "histogram_quantile(0.99, sum by (le) (rate(apiserver_request_duration_seconds_bucket[5m])))"})
		m["views"] = append(m["views"].([]any), map[string]any{"id": "p99", "title": "p99", "widget": "value", "source": "latency"})
	}
	addKind := func(m map[string]any) {
		m["version"] = "1.1.0"
		m["sources"].(map[string]any)["kinds"] = []any{map[string]any{"id": "nodes", "version": "v1", "resource": "nodes"}}
		m["views"] = append(m["views"].([]any), map[string]any{"id": "nodes", "title": "Nodes", "widget": "objects", "source": "nodes"})
	}
	for name, c := range map[string]struct {
		change func(map[string]any)
		view   string
	}{
		"a query": {addQuery, "p99"},
		"a kind":  {addKind, "nodes"},
	} {
		for _, how := range []string{"installed from a file", "proposed by Claude"} {
			t.Run(name+" "+how, func(t *testing.T) {
				e, prom, objs, _ := generatedEngine(t)
				update := generatedVariant(t, c.change)
				sum := Hash(update)
				var confirm func(string) (Extra, error)
				if how == "installed from a file" {
					got, err := e.Store.Install(update)
					if err != nil {
						t.Fatal(err)
					}
					if got.State != StateActive || got.Version != "1.0.0" || got.Update == nil || got.Update.State != StateHeld ||
						!got.Update.Diff.Widens() {
						t.Fatalf("not held: %+v", got)
					}
					confirm = func(s string) (Extra, error) { return e.Store.Confirm(generatedID, "1.1.0", s) }
				} else {
					got, err := e.Store.Propose(update, OriginClaude)
					if err != nil || got.State != StateReview || got.Manifest != nil {
						t.Fatalf("Propose: %+v %v", got, err)
					}
					confirm = func(s string) (Extra, error) { return e.Store.Accept(generatedID, "1.1.0", s) }
				}

				// Meanwhile: the installed version is drawn, the new view is
				// absent, and nothing of the new source is sent.
				drawEvery(t, e, prom)
				if _, err := e.Draw(anna(), "kind-kubetower", generatedID, c.view); !errors.Is(err, ErrNoSuchView) {
					t.Errorf("the new view before the person: %v", err)
				}
				for _, sent := range append(prom.sent, objs.sent...) {
					if strings.Contains(sent, "histogram_quantile") || strings.Contains(sent, "nodes") {
						t.Errorf("sent before the person confirmed: %q", sent)
					}
				}

				// Another sha256 than the one reviewed confirms nothing.
				if _, err := confirm(strings.Repeat("0", 64)); err == nil {
					t.Fatal("confirmed with a sha256 nobody saw")
				}
				if _, err := e.Draw(anna(), "kind-kubetower", generatedID, c.view); !errors.Is(err, ErrNoSuchView) {
					t.Errorf("the new view after a wrong sha256: %v", err)
				}

				got, err := confirm(sum)
				if err != nil || got.State != StateActive || got.Version != "1.1.0" {
					t.Fatalf("confirmed: %+v %v", got, err)
				}
				prom.body = vector
				if _, err := e.Draw(anna(), "kind-kubetower", generatedID, c.view); err != nil {
					t.Errorf("the new view once confirmed: %v", err)
				}
			})
		}
	}
}

// **Caps.** The generated extra past the range, the step, the points or the
// query length is refused by the validator and kept by nobody; one that
// reaches the store by hand, pinned with its own sha256, is invalid and never
// drawn; and the engine, handed it as it is, refuses it before anything is
// recorded or sent.
func TestTheGeneratedExtraPastACapIsRefusedBeforeItIsSent(t *testing.T) {
	past := map[string]func(m map[string]any){
		// Each one past its own cap alone: 97 points, then 13.
		"a range past a week": func(m map[string]any) {
			promSource(m, "rate-by-verb")["range"] = "8d"
			promSource(m, "rate-by-verb")["step"] = "2h"
		},
		"a step under 10s": func(m map[string]any) {
			promSource(m, "rate-by-verb")["range"] = "1m"
			promSource(m, "rate-by-verb")["step"] = "5s"
		},
		"too many points": func(m map[string]any) { promSource(m, "rate-by-verb")["range"] = "2d" }, // 2881 at 1m
		"a query too long": func(m map[string]any) {
			promSource(m, "rate-by-verb")["query"] = "sum by (verb) (rate(apiserver_request_total[5m]))" + strings.Repeat(" ", MaxQueryLength)
		},
	}
	for name, change := range past {
		t.Run(name, func(t *testing.T) {
			raw := generatedVariant(t, change)
			if _, err := Parse(raw); !errors.Is(err, ErrInvalid) {
				t.Errorf("Parse: %v", err)
			}
			s := Open(t.TempDir(), t.Logf)
			if _, err := s.Propose(raw, OriginClaude); !errors.Is(err, ErrInvalid) {
				t.Errorf("Propose: %v", err)
			}
			if _, err := s.Install(raw); !errors.Is(err, ErrInvalid) {
				t.Errorf("Install: %v", err)
			}

			// Written and pinned by hand, its sha256 right: invalid at load.
			dir := t.TempDir()
			path := filepath.Join(dir, "extras", generatedID, "1.0.0", "manifest.json")
			if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, raw, 0o600); err != nil {
				t.Fatal(err)
			}
			doc, _ := json.Marshal(stateDoc{Format: format, Extras: map[string]pin{
				generatedID: {Version: "1.0.0", SHA256: Hash(raw), InstalledAt: drawNow},
			}})
			if err := os.WriteFile(filepath.Join(dir, FileName), doc, 0o600); err != nil {
				t.Fatal(err)
			}
			prom, rec := &fakeProm{body: matrix}, &records{}
			e := &Engine{Store: Open(dir, t.Logf), Prometheus: prom, Records: rec, Now: func() time.Time { return drawNow }}
			if all := e.Store.Load(); len(all) != 1 || all[0].State != StateInvalid {
				t.Errorf("forged on disk: %+v", all)
			}
			if _, err := e.Draw(anna(), "kind-kubetower", generatedID, "by-verb"); !errors.Is(err, ErrNoSuchView) {
				t.Errorf("Draw of a forged extra: %v", err)
			}

			// Handed to the engine as it is, past Parse and the store.
			var m Manifest
			if err := json.Unmarshal(raw, &m); err != nil {
				t.Fatal(err)
			}
			var q PromQuery
			for _, s := range m.Sources.Prometheus {
				if s.ID == "rate-by-verb" {
					q = s
				}
			}
			extra := Extra{ID: generatedID, Version: "1.0.0", Manifest: &m}
			if _, err := e.drawQuery(anna(), "kind-kubetower", extra, q, Drawn{Widget: WidgetTimeSeries}); !errors.Is(err, ErrCap) {
				t.Errorf("drawQuery: %v, want ErrCap", err)
			}
			if len(prom.sent) != 0 || len(rec.got) != 0 {
				t.Errorf("sent %q, recorded %d", prom.sent, len(rec.got))
			}
		})
	}

	// The generated extra itself is inside every cap, and is sent.
	e, prom, _, _ := generatedEngine(t)
	drawEvery(t, e, prom, "by-verb")
	if len(prom.sent) != 1 || prom.end.Sub(prom.start) != 6*time.Hour || prom.step != time.Minute {
		t.Errorf("the generated window: sent %q, %s to %s by %s", prom.sent, prom.start, prom.end, prom.step)
	}
}
