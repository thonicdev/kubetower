package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// losingSettings is fakeSettings over an archive a shorter retention costs days.
type losingSettings struct {
	fakeSettings
	days  string
	saved []SettingsWrite

	// Where set, previewed runs at the end of a preview and onSave in a save.
	previewed, onSave func()
}

func (l *losingSettings) PreviewGeneral(write SettingsWrite) (*PlanFacts, error) {
	if l.previewed != nil {
		defer l.previewed()
	}
	if write.RetentionDays == nil || *write.RetentionDays >= 7 {
		return nil, nil
	}
	return &PlanFacts{
		Verb: "delete", Count: 1, Destructive: true, Button: "Delete " + l.days,
		Targets:      []PlanTarget{{Kind: "archive", Name: l.days}},
		Confirmation: &Confirmation{Kind: "acknowledge"},
	}, nil
}

func (l *losingSettings) SaveGeneral(write SettingsWrite) (Settings, error) {
	l.saved = append(l.saved, write)
	if l.onSave != nil {
		l.onSave()
	}
	return l.fakeSettings.SaveGeneral(write)
}

// A write that deletes days of the archive is saved only with the plan that
// says which, and only while those are still the days.
func TestASaveThatDeletesDaysIsConfirmedFirst(t *testing.T) {
	settings := &losingSettings{days: "4 days"}
	mux := http.NewServeMux()
	New(Deps{
		Sessions: fakeSessions{}, Profile: fakeProfile{}, Clusters: fakeClusters{},
		Settings: settings, Prefs: fakePrefs{}, Reads: fakeReads{},
		Acts: fakeActs{}, Dock: fakeDock{}, Probe: fakeProbe{},
	}).Mount(mux)

	put := func(body string) (int, string, ProblemCode) {
		t.Helper()
		recorder := httptest.NewRecorder()
		request := httptest.NewRequest(http.MethodPut, "/api/settings", strings.NewReader(body))
		request.Header.Set("Content-Type", "application/json")
		request.Header.Set("X-KubeTower-Request", "1")
		mux.ServeHTTP(recorder, request)
		var problem struct {
			Code ProblemCode `json:"code"`
			Plan struct {
				Token string    `json:"token"`
				Facts PlanFacts `json:"facts"`
			} `json:"plan"`
		}
		_ = json.Unmarshal(recorder.Body.Bytes(), &problem)
		if recorder.Code == http.StatusConflict && problem.Code == ProblemPlanChanged &&
			(problem.Plan.Token == "" || problem.Plan.Facts.Targets[0].Name != settings.days) {
			t.Fatalf("the 409 carries no plan of the days: %s", recorder.Body.String())
		}
		return recorder.Code, problem.Plan.Token, problem.Code
	}
	const shorter = `{"retentionDays":3`

	if status, _, _ := put(`{"retentionDays":14}`); status != http.StatusOK || len(settings.saved) != 1 {
		t.Fatalf("a write that deletes nothing answered %d, saved %d times", status, len(settings.saved))
	}
	status, token, _ := put(shorter + `}`)
	if status != http.StatusConflict || len(settings.saved) != 1 {
		t.Fatalf("a write with no token answered %d, saved %d times", status, len(settings.saved)-1)
	}
	if status, _, code := put(shorter + `,"token":"made-up"}`); status != http.StatusConflict ||
		code != ProblemPlanExpired || len(settings.saved) != 1 {
		t.Fatalf("a made-up token answered %d %q", status, code)
	}

	// One more day went over the limit since the dialog opened.
	settings.days = "5 days"
	status, token, code := put(shorter + `,"token":"` + token + `"}`)
	if status != http.StatusConflict || code != ProblemPlanChanged || len(settings.saved) != 1 {
		t.Fatalf("a plan of other days answered %d %q, saved %d times", status, code, len(settings.saved)-1)
	}
	if status, _, _ := put(shorter + `,"token":"` + token + `"}`); status != http.StatusOK || len(settings.saved) != 2 {
		t.Fatalf("the agreed plan answered %d, saved %d times", status, len(settings.saved)-1)
	}
	if got := settings.saved[1]; got.RetentionDays == nil || *got.RetentionDays != 3 || got.ArchiveEnabled != nil {
		t.Errorf("saved %+v, want the retention alone", got)
	}
	if status, _, _ := put(shorter + `,"token":"` + token + `"}`); status != http.StatusConflict || len(settings.saved) != 2 {
		t.Errorf("the same plan a second time answered %d", status)
	}
}

// Two changes at the same instant go one after the other: the second is weighed
// against what the first saved, never against what it was about to change.
func TestTwoChangesOfSettingsAreWeighedInTurn(t *testing.T) {
	settings := &losingSettings{days: "4 days"}
	var inside, most atomic.Int32
	settings.previewed = func() {
		most.Store(max(most.Load(), inside.Add(1)))
		time.Sleep(20 * time.Millisecond)
	}
	settings.onSave = func() { inside.Add(-1) }
	mux := http.NewServeMux()
	New(Deps{
		Sessions: fakeSessions{}, Profile: fakeProfile{}, Clusters: fakeClusters{},
		Settings: settings, Prefs: fakePrefs{}, Reads: fakeReads{},
		Acts: fakeActs{}, Dock: fakeDock{}, Probe: fakeProbe{},
	}).Mount(mux)

	var both sync.WaitGroup
	for range 2 {
		both.Go(func() {
			recorder := httptest.NewRecorder()
			request := httptest.NewRequest(http.MethodPut, "/api/settings", strings.NewReader(`{"retentionDays":14}`))
			request.Header.Set("Content-Type", "application/json")
			request.Header.Set("X-KubeTower-Request", "1")
			mux.ServeHTTP(recorder, request)
			if recorder.Code != http.StatusOK {
				t.Errorf("answered %d: %s", recorder.Code, recorder.Body.String())
			}
		})
	}
	both.Wait()
	if most.Load() != 1 || len(settings.saved) != 2 {
		t.Errorf("%d changes were between their preview and their save at once, %d saved", most.Load(), len(settings.saved))
	}
}
