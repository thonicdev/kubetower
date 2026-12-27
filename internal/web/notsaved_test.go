package web

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/thonicdev/kubetower/internal/api"
	"github.com/thonicdev/kubetower/internal/columns"
	"github.com/thonicdev/kubetower/internal/extras"
	"github.com/thonicdev/kubetower/internal/hotbars"
	"github.com/thonicdev/kubetower/internal/nameplates"
	"github.com/thonicdev/kubetower/internal/resources"
)

// A preference write that took effect and could not be written down is not a
// refusal.
//
// `statefile.ErrNotSaved` says the change **is in effect now** and will be gone
// at the next start. A write wrapping it as `api.ErrInvalid` would make the
// client read a 400 - "nothing happened, your request was wrong" - for a
// change the console had made. `RailArrange.tsx`'s swap is two writes; if the first
// answered 400 the second would never be sent, and the rail would be left with the first
// half of a swap applied in memory.
//
// Over the real stores, on a state directory under a file, so that every write
// fails the way a full or read-only disk makes it fail, and the stores' own
// wording reaches the translation untouched.
func TestAWriteThatWasAppliedButNotSavedIsNotARefusal(t *testing.T) {
	t.Setenv(extras.EnvExtras, "")
	prefs, server := prefsUnder(t)
	contexts := server.clusters.Contexts()

	blocked := filepath.Join(t.TempDir(), "not-a-directory")
	if err := os.WriteFile(blocked, []byte("x"), 0o600); err != nil {
		t.Fatalf("%v", err)
	}
	state := filepath.Join(blocked, "state")
	server.bars = hotbars.New(state, nil)
	server.columns = columns.New(state, nil)
	server.plates = nameplates.New(state, nil)
	server.extras = extras.New(state, contexts, nil)

	bar := server.bars.Arrangement(contexts).Bars[0]
	if len(bar) < 3 {
		t.Fatalf("the fixture's hotbar 1 holds %d tiles, too few for these writes", len(bar))
	}
	first, second, third := bar[0], bar[1], bar[2]

	declared := resources.ColumnsOf("pods")
	keys := columnKeys(declared)
	key := func(i int) string { return keys[i] }
	last := len(declared) - 1
	width := 200
	label := "Somebody's name"

	// In order, not a map: each write changes what the next one starts from, and
	// a reset needs something to forget or it writes nothing at all.
	for _, c := range []struct {
		what  string
		write func() error
	}{
		{"rail bar", func() error { return prefs.SetRailBar(2) }},
		{"rail assign", func() error { return prefs.SetRailAssign(first, 2) }},
		{"rail move", func() error {
			return prefs.SetRailMove(second, positionOf(server.bars.Arrangement(contexts), second)+1)
		}},
		{"rail step", func() error { return prefs.SetRailStep(second, -1) }},
		{"rail place", func() error { return prefs.SetRailPlace(third, second, false) }},
		{"rail nameplate", func() error { return prefs.SetRailNameplate(api.RailNameplateWrite{Cluster: second, Label: &label}) }},
		{"rail hide", func() error { return prefs.SetRailHidden(third, true, false) }},
		{"column width", func() error { return prefs.SetColumnWidth("pods", key(1), &width) }},
		{"column order", func() error { return prefs.SetColumnOrder("pods", key(last), 1) }},
		{"column place", func() error { return prefs.SetColumnPlace("pods", key(1), key(last), true) }},
		{"column visible", func() error { return prefs.SetColumnVisible("pods", key(1), false) }},
		{"column density", func() error { return prefs.SetColumnDensity(string(columns.Compact)) }},
		{"columns reset", func() error { return prefs.ResetColumns("pods", string(columns.ScopeAll)) }},
		{"extension", func() error { return apiClusters{server}.SetExtension(context.Background(), first, fixtureKey, true) }},
		{"extension setting", func() error {
			return apiClusters{server}.SetExtensionSetting(context.Background(), first, fixtureOtherKey, fixtureSetting, false)
		}},
	} {
		t.Run(c.what, func(t *testing.T) {
			err := c.write()
			if !errors.Is(err, api.ErrNotSaved) {
				t.Fatalf("returned %v, want an api.ErrNotSaved: the change is in effect and the "+
					"client must be told it will not survive a restart, not that it was refused", err)
			}
			if errors.Is(err, api.ErrInvalid) {
				t.Errorf("%v is also an ErrInvalid, so it would still reach the client as a 400", err)
			}
		})
	}

	// The store really did apply them: that is what makes "not saved" the true
	// answer and "refused" the false one.
	if got := server.bars.Arrangement(contexts).Active; got != 2 {
		t.Errorf("hotbar %d is on screen after an unsaved SetRailBar(2); the change was not applied", got)
	}
	if !server.extras.Enabled(fixtureKey) {
		t.Error("the extension is off after an unsaved SetExtension; the change was not applied")
	}

	// A real refusal is still a refusal, on the same unwritable directory: the
	// store said no before it ever tried to write.
	if err := prefs.SetRailBar(99); !errors.Is(err, api.ErrInvalid) || errors.Is(err, api.ErrNotSaved) {
		t.Errorf("hotbar 99 returned %v, want an ErrInvalid and nothing else", err)
	}
}

// A change refused because the extras file is there and cannot be read took no
// effect: a refusal with its reason, never "applied, not saved".
func TestAnExtrasFileThatCannotBeReadIsARefusal(t *testing.T) {
	t.Setenv(extras.EnvExtras, "")
	_, server := prefsUnder(t)
	dir := t.TempDir()
	// A directory in its place: neither read nor set aside, whoever runs this.
	if err := os.Mkdir(filepath.Join(dir, extras.FileName), 0o700); err != nil {
		t.Fatal(err)
	}
	server.extras = extras.New(dir, server.clusters.Contexts(), nil)

	err := apiClusters{server}.SetExtension(context.Background(), "my-k3s", fixtureKey, true)
	if !errors.Is(err, api.ErrInvalid) || errors.Is(err, api.ErrNotSaved) {
		t.Errorf("returned %v, want an api.ErrInvalid and nothing else", err)
	}
	if err == nil || !strings.Contains(err.Error(), extras.FileName+" cannot be read") {
		t.Errorf("the answer does not give the reason: %v", err)
	}
	if server.extras.Enabled(fixtureKey) {
		t.Error("the refused change is in effect")
	}
}

// A file that can be read again gives its choices back with the next change:
// the listing and the menu read after that one press show every extra the file
// names, not only the one pressed. The switch an older console kept there for a
// page that is gone is passed over.
func TestAnExtrasFileReadAgainShowsEveryExtraAfterOnePress(t *testing.T) {
	t.Setenv(extras.EnvExtras, "")
	server, h, _ := railServerOn(t)
	dir := t.TempDir()
	path := filepath.Join(dir, extras.FileName)
	// Not readable at the start, whoever runs this: a directory in its place.
	if err := os.Mkdir(path, 0o700); err != nil {
		t.Fatal(err)
	}
	server.extras = extras.New(dir, server.clusters.Contexts(), nil)

	get := func(at string, into any) {
		t.Helper()
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/c/my-k3s/"+at, nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s answered %d: %s", at, rec.Code, rec.Body)
		}
		if err := json.Unmarshal(rec.Body.Bytes(), into); err != nil {
			t.Fatal(err)
		}
	}
	// shown is what the listing says is on, and the menu's addresses.
	shown := func() (on map[string]bool, menu string) {
		t.Helper()
		var list struct{ Items []api.Extension }
		get("extensions", &list)
		on = map[string]bool{}
		for _, row := range list.Items {
			if row.Enabled {
				on[row.Key] = true
			}
		}
		var nav struct{ Data api.NavMenu }
		get("nav", &nav)
		for _, group := range nav.Data.Groups {
			for _, item := range group.Items {
				menu += item.Href + "\n"
			}
		}
		return on, menu
	}
	if on, menu := shown(); len(on) != 0 || strings.Contains(menu, "/x/") {
		t.Fatalf("before the file is read, %v is on and the menu is\n%s", on, menu)
	}

	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	named := `{"format":3,"extensions":{"` + fixtureOtherKey + `":true,"` + fixturePerClusterKey + `":true},` +
		`"pages":{"my-k3s":{"applications":true}}}`
	if err := os.WriteFile(path, []byte(named), 0o600); err != nil {
		t.Fatal(err)
	}
	put := httptest.NewRequest(http.MethodPut, "/api/c/my-k3s/extensions/"+fixtureKey, strings.NewReader(`{"enabled":true}`))
	put.Header.Set("Content-Type", "application/json")
	put.Header.Set("X-KubeTower-Request", "1")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, put)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("the press answered %d: %s", rec.Code, rec.Body)
	}

	on, menu := shown()
	for _, key := range []string{fixtureKey, fixtureOtherKey, fixturePerClusterKey} {
		if !on[key] {
			t.Errorf("the listing shows %s off", key)
		}
		if !strings.Contains(menu, extraPageURL("my-k3s", key)+"\n") {
			t.Errorf("the menu has no %s:\n%s", key, menu)
		}
	}
	if len(on) != 3 {
		t.Errorf("on in the listing: %v, want the three", on)
	}
	if strings.Contains(menu, "/apps") {
		t.Errorf("the menu names the page that is gone:\n%s", menu)
	}
}

// An extension key this build does not carry is not found, not a malformed
// request: the key is well formed - the route's pattern already checked that -
// and names nothing. The contract declares 404 for it.
func TestAnUnknownExtensionKeyIsNotFound(t *testing.T) {
	t.Setenv(extras.EnvExtras, "")
	_, server := prefsUnder(t)
	server.extras = extras.New(t.TempDir(), server.clusters.Contexts(), nil)

	err := apiClusters{server}.SetExtension(context.Background(), "my-k3s", "no-such-extra", true)
	if !errors.Is(err, api.ErrNotFound) {
		t.Errorf("an unknown extension key returned %v, want an api.ErrNotFound (404)", err)
	}
	if errors.Is(err, api.ErrInvalid) {
		t.Errorf("%v is also an ErrInvalid, so it would still reach the client as a 400", err)
	}

	// The same for a setting: an extension this build does not carry, and a
	// setting a carried one does not offer, are both not found.
	for what, err := range map[string]error{
		"unknown extension": apiClusters{server}.SetExtensionSetting(context.Background(), "my-k3s", "no-such-extra", fixtureSetting, true),
		"unknown setting":   apiClusters{server}.SetExtensionSetting(context.Background(), "my-k3s", fixtureOtherKey, "no-such-setting", true),
		"no setting at all": apiClusters{server}.SetExtensionSetting(context.Background(), "my-k3s", fixtureKey, fixtureSetting, true),
	} {
		if !errors.Is(err, api.ErrNotFound) || errors.Is(err, api.ErrInvalid) {
			t.Errorf("%s returned %v, want an api.ErrNotFound (404) and nothing else", what, err)
		}
	}
}

// The listing carries what the Settings page's Extra tab draws: the
// extension's own words, and each setting at its value on that cluster - one
// value for every cluster, or the cluster's own where the setting is kept per
// cluster (PerCluster says which).
func TestTheListingCarriesEachExtensionsWordsAndSettings(t *testing.T) {
	t.Setenv(extras.EnvExtras, "")
	_, server := prefsUnder(t)
	contexts := server.clusters.Contexts()
	server.extras = extras.New(t.TempDir(), contexts, nil)
	clusters := apiClusters{server}

	for _, key := range []string{fixtureOtherKey, fixturePerClusterKey} {
		name := map[string]string{fixtureOtherKey: fixtureSetting, fixturePerClusterKey: fixturePerClusterSetting}[key]
		if err := clusters.SetExtensionSetting(context.Background(), contexts[0], key, name, false); err != nil {
			t.Fatalf("SetExtensionSetting(%s): %v", key, err)
		}
	}
	for i, cluster := range contexts[:2] {
		rows, failure := clusters.Extensions(context.Background(), cluster)
		if failure != nil {
			t.Fatalf("Extensions(%s): %+v", cluster, failure)
		}
		byKey := map[string]api.Extension{}
		for _, row := range rows {
			byKey[row.Key] = row
		}
		alfa, bravo := byKey[fixtureKey], byKey[fixtureOtherKey]
		if alfa.Enabled || bravo.Enabled {
			t.Errorf("on %s, with nothing chosen, an extension is on: %+v", cluster, rows)
		}
		if !alfa.Writable || alfa.Locked != "" || alfa.Reason != "" {
			t.Errorf("on the desktop an extension nothing pins is not writable: %+v", alfa)
		}
		if alfa.Summary == "" || alfa.Needs == "" {
			t.Errorf("the listing dropped the extension's words: %+v", alfa)
		}
		if alfa.Settings == nil || len(alfa.Settings) != 0 {
			t.Errorf("an extension with no setting carries %#v, want an empty list", alfa.Settings)
		}
		if len(bravo.Settings) != 1 || bravo.Settings[0].Key != fixtureSetting || !bravo.Settings[0].Default {
			t.Fatalf("the configurable fixture's setting is not listed as declared: %+v", bravo.Settings)
		}
		if bravo.Settings[0].PerCluster || bravo.Settings[0].Value {
			t.Errorf("on %s the setting for every cluster reads perCluster=%v value=%v, want false, false (chosen off under %s)",
				cluster, bravo.Settings[0].PerCluster, bravo.Settings[0].Value, contexts[0])
		}
		echo := byKey[fixturePerClusterKey]
		if len(echo.Settings) != 1 || !echo.Settings[0].PerCluster {
			t.Fatalf("the per-cluster fixture's setting is not listed as per cluster: %+v", echo.Settings)
		}
		if want := i != 0; echo.Settings[0].Value != want {
			t.Errorf("on %s the per-cluster setting reads %v, want %v (chosen off on %s only)",
				cluster, echo.Settings[0].Value, want, contexts[0])
		}
	}
}

// KT_EXTRA_SETTINGS pins a setting for every cluster:
// the listing says `pinned` with the pinned value, and the write is refused as
// a 400 naming the variable - the same answer a pinned extra's switch gets.
func TestAPinnedSettingIsListedAsPinnedAndItsWriteRefused(t *testing.T) {
	t.Setenv(extras.EnvExtras, "")
	t.Setenv(extras.EnvExtraSettings, fixtureOtherKey+"."+fixtureSetting+"=off")
	_, server := prefsUnder(t)
	contexts := server.clusters.Contexts()
	server.extras = extras.New(t.TempDir(), contexts, nil)
	clusters := apiClusters{server}

	rows, failure := clusters.Extensions(context.Background(), contexts[0])
	if failure != nil {
		t.Fatalf("Extensions: %+v", failure)
	}
	for _, row := range rows {
		if row.Key != fixtureOtherKey {
			continue
		}
		if len(row.Settings) != 1 || !row.Settings[0].Pinned || row.Settings[0].Value {
			t.Fatalf("the pinned setting is listed as %+v, want pinned and off", row.Settings)
		}
	}

	err := clusters.SetExtensionSetting(context.Background(), contexts[0], fixtureOtherKey, fixtureSetting, true)
	if !errors.Is(err, api.ErrInvalid) || !strings.Contains(err.Error(), extras.EnvExtraSettings) {
		t.Errorf("writing a pinned setting returned %v, want a 400 naming %s", err, extras.EnvExtraSettings)
	}
}
