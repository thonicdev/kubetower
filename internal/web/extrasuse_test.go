package web

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/thonicdev/kubetower/internal/access"
	"github.com/thonicdev/kubetower/internal/access/accesstest"
	"github.com/thonicdev/kubetower/internal/api"
	"github.com/thonicdev/kubetower/internal/audit"
	"github.com/thonicdev/kubetower/internal/extras"
	"github.com/thonicdev/kubetower/internal/identity"
)

// The server profile's switch: the chart's values (KT_EXTRAS) turn an
// extension on for every cluster and nothing on the console moves it; the
// `use` permission on an extension says who may run it on one cluster, and who
// may change the settings it keeps per cluster; every such write leaves an
// audit record.

// auditRecords is every audit record written to sink so far.
func auditRecords(t *testing.T, sink *lockedBuffer) []audit.Record {
	t.Helper()
	var out []audit.Record
	for _, line := range strings.Split(strings.TrimSpace(sink.String()), "\n") {
		if line == "" {
			continue
		}
		var r audit.Record
		if err := json.Unmarshal([]byte(line), &r); err != nil {
			t.Fatalf("an audit line is not JSON: %v\n%s", err, line)
		}
		out = append(out, r)
	}
	return out
}

// alice (shellconsole_test.go) holds `use` on the extras a test grants; frank
// (access_test.go) holds it on none.

// useServer is a server-profile console on the cluster `prod`, with KT_EXTRAS
// set to values, its state in dir, and a gate that allows `use` on the keys in
// granted to alice alone, and every other question.
func useServer(t *testing.T, values, dir string, granted ...string) (*Server, *lockedBuffer, *accesstest.Reviews) {
	t.Helper()
	t.Setenv(extras.EnvExtras, values)
	s := serverFor(t, true)
	sink := &lockedBuffer{}
	reviews := &accesstest.Reviews{Answer: func(q accesstest.Question) (bool, error) {
		if q.Attributes.Group != UseGroup {
			return true, nil
		}
		if q.Attributes.Verb != "use" || q.User != alice.Name {
			return false, nil
		}
		for _, key := range granted {
			if q.Attributes.Resource == key {
				return true, nil
			}
		}
		return false, nil
	}}
	s.gate = access.New(access.Options{Reviews: reviews.For, InCluster: true, Audit: audit.New(sink)})
	s.extras = extras.New(dir, []string{"prod"}, nil, extras.InCluster())
	return s, sink, reviews
}

func listed(t *testing.T, s *Server, who identity.Who) map[string]api.Extension {
	t.Helper()
	rows, failure := apiClusters{s}.Extensions(as(who), "prod")
	if failure != nil {
		t.Fatalf("Extensions: %+v", failure)
	}
	out := map[string]api.Extension{}
	for _, row := range rows {
		out[row.Key] = row
	}
	return out
}

// **One replica, an extension the values name** is on for every cluster and
// pinned: nobody turns it off, a person holding `use` included, the store is
// untouched, no switch write is recorded, and it is still on after a restart.
// What a person holding `use` may change is a setting kept per cluster, and
// that write is reviewed and recorded; a setting kept for every cluster is the
// chart's values' too.
func TestUnderTheServerProfileTheValuesTurnAnExtraOnForEveryClusterAndPinIt(t *testing.T) {
	dir := t.TempDir()
	values := fixtureKey + "," + fixtureOtherKey + "," + fixturePerClusterKey
	s, sink, _ := useServer(t, values, dir, fixtureKey, fixtureOtherKey, fixturePerClusterKey)

	alfa := listed(t, s, alice)[fixtureKey]
	if !alfa.Enabled || !alfa.Pinned {
		t.Fatalf("an extension the values name is enabled=%v pinned=%v", alfa.Enabled, alfa.Pinned)
	}
	if alfa.Writable || alfa.Locked != api.ExtensionPinned || alfa.Reason != extras.InValues {
		t.Errorf("the values' switch is writable=%v locked=%q reason=%q, want pinned with %q",
			alfa.Writable, alfa.Locked, alfa.Reason, extras.InValues)
	}
	if alfa.Unavailable != nil {
		t.Errorf("alice holds use on %s and it is unavailable: %+v", fixtureKey, alfa.Unavailable)
	}

	if err := (apiClusters{s}).SetExtension(as(alice), "prod", fixtureKey, false); err == nil {
		t.Error("alice turned off an extension the values turn on")
	}
	if !s.extras.Enabled(fixtureKey) {
		t.Error("a refused switch write reached the store")
	}
	for _, r := range auditRecords(t, sink) {
		if r.Act == audit.Extension && strings.HasPrefix(r.Change, "enabled=") {
			t.Errorf("a switch write was recorded, and there is no such write: %+v", r)
		}
	}
	// The restart: a new store over the same state directory.
	again, _, _ := useServer(t, values, dir, fixtureKey)
	if !listed(t, again, alice)[fixtureKey].Enabled {
		t.Error("an extension the values name is off after a restart")
	}

	// A setting kept per cluster is the person's, reviewed and recorded.
	if err := (apiClusters{s}).SetExtensionSetting(as(alice), "prod", fixturePerClusterKey, fixturePerClusterSetting, false); err != nil {
		t.Fatalf("alice holds use on %s and may not change its per-cluster setting: %v", fixturePerClusterKey, err)
	}
	if s.extras.Setting("prod", fixturePerClusterKey, fixturePerClusterSetting) {
		t.Error("the per-cluster setting write did not reach the store")
	}
	var found bool
	for _, r := range auditRecords(t, sink) {
		if r.Act != audit.Extension || r.Phase != audit.Outcome {
			continue
		}
		found = true
		if r.Who != alice.Name || r.Cluster != "prod" || r.Resource != fixturePerClusterKey || r.Group != UseGroup ||
			r.Verb != "use" || r.Change != "setting "+fixturePerClusterSetting+"=false, was true" || r.Outcome != audit.Applied {
			t.Errorf("the audit record does not say who changed which setting where: %+v", r)
		}
	}
	if !found {
		t.Errorf("no audit record of the setting write: %+v", auditRecords(t, sink))
	}

	// A setting kept for every cluster is not one person's on one cluster.
	if err := (apiClusters{s}).SetExtensionSetting(as(alice), "prod", fixtureOtherKey, fixtureSetting, false); err == nil {
		t.Errorf("alice changed %s.%s, a setting kept for every cluster, under the server profile", fixtureOtherKey, fixtureSetting)
	}
	if !s.extras.Setting("prod", fixtureOtherKey, fixtureSetting) {
		t.Error("a refused setting write for every cluster reached the store")
	}
}

// putExtension is `PUT /api/c/prod/extensions/<key>` as who, through the
// console API's router under the server profile.
func putExtension(s *Server, who identity.Who, key, body string) *httptest.ResponseRecorder {
	request := httptest.NewRequest(http.MethodPut, "/api/c/prod/extensions/"+key, strings.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("X-KubeTower-Request", "1")
	request = request.WithContext(identity.With(request.Context(), who))
	rec := httptest.NewRecorder()
	api.New(api.Deps{Clusters: apiClusters{s}, InCluster: true}).ServeHTTP(rec, request)
	return rec
}

// **A person without `use`** on a cluster: the extension the values turn on
// is listed as unavailable to them there, naming the permission; its route
// answers 403; its switch is pinned like everyone's and the write is refused;
// and a per-cluster setting write is refused as the contract's 403 and
// recorded - the store untouched throughout.
func TestUnderTheServerProfileAPersonWithoutUseFindsTheExtraUnavailableAndCannotChangeIt(t *testing.T) {
	values := fixtureKey + "," + fixturePerClusterKey
	s, sink, _ := useServer(t, values, t.TempDir(), fixtureKey, fixturePerClusterKey)

	rows := listed(t, s, frank)
	for _, key := range []string{fixtureKey, fixturePerClusterKey} {
		row := rows[key]
		if row.Writable || row.Locked != api.ExtensionPinned || !row.Enabled {
			t.Errorf("%s for frank: writable=%v locked=%q enabled=%v, want the pinned switch everyone sees",
				key, row.Writable, row.Locked, row.Enabled)
		}
		if row.Unavailable == nil || row.Unavailable.Code != api.UnavailablePermission ||
			!strings.Contains(row.Unavailable.Reason, "use on "+UseGroup+"/"+key) {
			t.Errorf("frank holds no use on %s and the row's unavailable is %+v", key, row.Unavailable)
		}
	}
	if row := listed(t, s, alice)[fixtureKey]; row.Unavailable != nil {
		t.Errorf("alice holds use on %s and the row says unavailable: %+v", fixtureKey, row.Unavailable)
	}

	if err := (apiClusters{s}).SetExtension(as(frank), "prod", fixtureKey, false); err == nil {
		t.Errorf("frank turned %s off", fixtureKey)
	}
	if rec := putExtension(s, frank, fixtureKey, `{"enabled": false}`); rec.Code < 400 {
		t.Errorf("PUT as frank: %d %s, want a refusal", rec.Code, rec.Body.String())
	}
	if !s.extras.Enabled(fixtureKey) {
		t.Error("a refused switch write reached the store")
	}

	err := (apiClusters{s}).SetExtensionSetting(as(frank), "prod", fixturePerClusterKey, fixturePerClusterSetting, false)
	if !errors.Is(err, api.ErrRefused) {
		t.Errorf("frank changing a setting of %s: %v, want ErrRefused (403)", fixturePerClusterKey, err)
	}
	if !s.extras.Setting("prod", fixturePerClusterKey, fixturePerClusterSetting) {
		t.Error("a refused setting write reached the store")
	}
	refused := 0
	for _, r := range auditRecords(t, sink) {
		if r.Act == audit.Extension && r.Phase == audit.Outcome && r.Outcome == audit.Refused && r.Who == frank.Name {
			refused++
		}
	}
	if refused != 1 {
		t.Errorf("%d refused writes recorded, want the setting's 1: %+v", refused, auditRecords(t, sink))
	}

	// Its route, as a person reaches it.
	mux := http.NewServeMux()
	s.mountExtensions(mux)
	if rec := reach(mux, frank, extraRoutes(fixtureKey)["the page"]); rec.Code != http.StatusForbidden ||
		problemCode(rec) != string(api.ProblemRBACDenied) {
		t.Errorf("frank's page answered %d %q, want 403 rbac_denied", rec.Code, firstLine(rec.Body.String()))
	}
}

// **Settings cannot change the switch under the server profile**: turning an
// extension the values name off, or one they do not name on, is refused at
// the store and at `PUT .../extensions/<key>`, for a person holding `use` on
// both, and the store reads back as the values say.
func TestUnderTheServerProfileSettingsCannotChangeTheSwitch(t *testing.T) {
	s, _, _ := useServer(t, fixtureKey, t.TempDir(), fixtureKey, fixtureOtherKey)

	for key, enabled := range map[string]bool{fixtureKey: false, fixtureOtherKey: true} {
		if err := (apiClusters{s}).SetExtension(as(alice), "prod", key, enabled); err == nil {
			t.Errorf("SetExtension(%s, %v) was accepted under the server profile", key, enabled)
		}
		// The profile offers no switch: 403 not_available_in_this_profile,
		// whether the values name the key or not - never a malformed request.
		if rec := putExtension(s, alice, key, fmt.Sprintf(`{"enabled": %t}`, enabled)); rec.Code != http.StatusForbidden ||
			!strings.Contains(rec.Body.String(), "not_available_in_this_profile") {
			t.Errorf("PUT %s enabled=%v: %d %s, want 403 not_available_in_this_profile", key, enabled, rec.Code, rec.Body.String())
		}
	}
	if !s.extras.Enabled(fixtureKey) || s.extras.Enabled(fixtureOtherKey) {
		t.Errorf("the store reads %s=%v %s=%v, want what the values say: true, false", fixtureKey,
			s.extras.Enabled(fixtureKey), fixtureOtherKey, s.extras.Enabled(fixtureOtherKey))
	}
}

// **The shared password account's row names the ServiceAccount's grant.**
// Under the server profile the shared account is reviewed as the console
// itself (a self review); a denial there is the ServiceAccount's missing
// grant, which an administrator gives, and Settings > Extra says so in the
// route's words (consoleMayNotUse) - never "You may not".
func TestUnderTheServerProfileTheSharedAccountsRowNamesTheServiceAccount(t *testing.T) {
	s, _, reviews := useServer(t, fixtureKey, t.TempDir())
	reviews.Answer = func(q accesstest.Question) (bool, error) {
		return q.Attributes.Group != UseGroup, nil
	}
	admin := identity.Who{Name: "admin", Method: identity.Password}

	row := listed(t, s, admin)[fixtureKey]
	if row.Unavailable == nil || row.Unavailable.Code != api.UnavailablePermission {
		t.Fatalf("the shared account's refused use left the row available: %+v", row.Unavailable)
	}
	reason := row.Unavailable.Reason
	if want := consoleMayNotUse(row.Label, fixtureKey); reason != want {
		t.Errorf("the shared account's row says %q, want the route's sentence %q", reason, want)
	}
	if !strings.Contains(reason, "ServiceAccount") || !strings.Contains(reason, "use on "+UseGroup+"/"+fixtureKey) {
		t.Errorf("the shared account's row does not name the ServiceAccount's grant: %q", reason)
	}
	if strings.Contains(reason, "You may not") {
		t.Errorf("the shared account's row blames the person: %q", reason)
	}
	asked := false
	for _, q := range reviews.Asked() {
		if q.Attributes.Group == UseGroup {
			asked = true
			if !q.Self {
				t.Errorf("the shared account's use was reviewed as %q, want a self review", q.User)
			}
		}
	}
	if !asked {
		t.Error("the shared account's use was never reviewed")
	}

	// A person's own denial keeps the person's sentence.
	if why := listed(t, s, frank)[fixtureKey].Unavailable; why == nil || !strings.Contains(why.Reason, "You may not use") ||
		strings.Contains(why.Reason, "ServiceAccount") {
		t.Errorf("frank's own refusal says %+v, want the person's sentence", why)
	}
}

// **An extra the values do not name** is listed off with its button disabled
// and the reason, and its writes are refused - for a person who holds `use` on
// it too.
func TestUnderTheServerProfileAnExtraTheValuesDoNotNameIsListedAndRefused(t *testing.T) {
	s, _, _ := useServer(t, fixtureKey, t.TempDir(), fixtureKey, fixtureOtherKey)

	row := listed(t, s, alice)[fixtureOtherKey]
	if row.Writable || row.Enabled || row.Locked != api.ExtensionNotInValues || row.Reason != extras.NotInValues {
		t.Errorf("an extra the values do not name: %+v", row)
	}
	if !strings.Contains(strings.ToLower(row.Reason), "not enabled in this installation's chart values") {
		t.Errorf("the reason is %q", row.Reason)
	}
	err := (apiClusters{s}).SetExtension(as(alice), "prod", fixtureOtherKey, true)
	if !errors.Is(err, api.ErrNotInProfile) {
		t.Errorf("turning on an extra the values do not name: %v, want ErrNotInProfile (403)", err)
	}
	err = (apiClusters{s}).SetExtensionSetting(as(alice), "prod", fixtureOtherKey, fixtureSetting, false)
	if !errors.Is(err, api.ErrNotInProfile) {
		t.Errorf("configuring an extra the values do not name: %v, want ErrNotInProfile (403)", err)
	}
	if s.extras.Enabled(fixtureOtherKey) {
		t.Error("an extra the values do not name is on")
	}
}

// **Several replicas**: every row is a view saying why, and the writes are
// not registered (internal/api's router: TestTheExtensionWritesFollowTheProfile).
// The same with no state volume under the server profile. An extension the
// values do not name is refused at its own address with the server profile's
// sentence: the values turn it on, never a write this console does not have.
func TestWithSeveralReplicasOrNoStateVolumeEveryRowSaysWhyItCannotChange(t *testing.T) {
	for name, tc := range map[string]struct {
		set           func(*Server)
		says, notSays string
	}{
		"several replicas": {func(s *Server) { s.replicated = true }, "several replicas", "state volume (KT_STATE"},
		// One replica with no state volume is named as what it is, never as
		// several replicas.
		"no state volume": {func(s *Server) { s.setup.StateEphemeral = true }, "KT_STATE_PERSISTENT=false", "several replicas"},
	} {
		t.Run(name, func(t *testing.T) {
			s, _, _ := useServer(t, fixtureKey, t.TempDir(), fixtureKey)
			tc.set(s)
			for key, row := range listed(t, s, alice) {
				if row.Writable || row.Locked != api.ExtensionNoSwitch || !strings.Contains(row.Reason, tc.says) ||
					strings.Contains(row.Reason, tc.notSays) {
					t.Errorf("%s: writable=%v locked=%q reason=%q", key, row.Writable, row.Locked, row.Reason)
				}
			}
			rec := httptest.NewRecorder()
			request := httptest.NewRequest(http.MethodGet, "/x/prod/"+fixtureOtherKey+"/", nil)
			request.SetPathValue("cluster", "prod")
			if !s.refuseExtraOff(rec, request, fixtureOtherKey) {
				t.Fatal("refuseExtraOff let an extra through that the values do not name")
			}
			body := rec.Body.String()
			if !strings.Contains(body, extras.EnvExtras+"="+fixtureOtherKey) || !strings.Contains(body, "redeploy") ||
				strings.Contains(body, "PUT ") {
				t.Errorf("the refusal says %q", firstLine(body))
			}
		})
	}
}

// **A review that could not be made refuses** (under the server profile
// nothing is relaxed): the SubjectAccessReview answers an error, the listing
// marks the extension unavailable as unreviewable, and a per-cluster setting
// write answers 503 without touching the store.
func TestUnderTheServerProfileAReviewThatFailsRefusesTheExtraAndItsSettings(t *testing.T) {
	s, _, reviews := useServer(t, fixtureKey+","+fixturePerClusterKey, t.TempDir(), fixtureKey, fixturePerClusterKey)
	reviews.Answer = func(q accesstest.Question) (bool, error) {
		if q.Attributes.Group == UseGroup {
			return false, errors.New("the authorizer is unreachable")
		}
		return true, nil
	}

	row := listed(t, s, alice)[fixtureKey]
	if row.Unavailable == nil || row.Unavailable.Code != api.UnavailableUnreviewable ||
		!strings.Contains(row.Unavailable.Reason, "could not be reviewed") {
		t.Errorf("an unreviewable use: unavailable=%+v", row.Unavailable)
	}
	if row.Locked != api.ExtensionPinned {
		t.Errorf("an unreviewable use changed the switch's lock to %q", row.Locked)
	}

	err := (apiClusters{s}).SetExtensionSetting(as(alice), "prod", fixturePerClusterKey, fixturePerClusterSetting, false)
	if !errors.Is(err, api.ErrUnreviewable) {
		t.Errorf("configuring with no review: %v, want ErrUnreviewable (503)", err)
	}
	if !s.extras.Setting("prod", fixturePerClusterKey, fixturePerClusterSetting) {
		t.Error("a write nobody could review reached the store")
	}

	request := httptest.NewRequest(http.MethodPut, "/api/c/prod/extensions/"+fixturePerClusterKey+"/settings/"+fixturePerClusterSetting,
		strings.NewReader(`{"value": false}`))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("X-KubeTower-Request", "1")
	request = request.WithContext(identity.With(request.Context(), alice))
	rec := httptest.NewRecorder()
	api.New(api.Deps{Clusters: apiClusters{s}, InCluster: true}).ServeHTTP(rec, request)
	if rec.Code != http.StatusServiceUnavailable {
		t.Errorf("PUT a setting with no review: %d %s, want 503", rec.Code, rec.Body.String())
	}
}

// **Under the server profile the banner suggests nothing**: it offers only
// what the person could turn on, and there every switch is the chart's
// values' - named or not, holding `use` or not.
func TestUnderTheServerProfileTheBannerSuggestsNothing(t *testing.T) {
	for name, tc := range map[string]struct {
		values  string
		who     identity.Who
		granted []string
	}{
		"named, holding use":     {values: fixtureSuggestingKey, who: alice, granted: []string{fixtureSuggestingKey}},
		"named, without use":     {values: fixtureSuggestingKey, who: frank, granted: []string{fixtureSuggestingKey}},
		"not named, holding use": {values: fixtureKey, who: alice, granted: []string{fixtureSuggestingKey}},
	} {
		t.Run(name, func(t *testing.T) {
			s, _, _ := useServer(t, tc.values, t.TempDir(), tc.granted...)
			suggested.Lock()
			suggested.evidence, suggested.err, suggested.asked = "1 thing", nil, nil
			suggested.Unlock()

			r := httptest.NewRequest(http.MethodGet, "/api/c/prod/extensions/suggestions", nil)
			r = r.WithContext(identity.With(r.Context(), tc.who))
			items, failure := apiClusters{s}.ExtensionSuggestions(r, "prod")
			if failure != nil {
				t.Fatalf("the suggestions failed: %+v", failure)
			}
			if len(items) != 0 {
				t.Errorf("suggested %+v under the server profile", items)
			}
		})
	}
}

// On the desktop nothing is reviewed: the switch is the one operator's, as it
// always was, and every extension nothing pins is writable.
func TestOnTheDesktopTheSwitchIsNotReviewed(t *testing.T) {
	t.Setenv(extras.EnvExtras, "")
	s := serverFor(t, false)
	reviews := &accesstest.Reviews{Answer: func(accesstest.Question) (bool, error) { return false, nil }}
	s.gate = reviews.Gate()
	s.extras = extras.New(t.TempDir(), []string{"prod"}, nil)

	for key, row := range listed(t, s, frank) {
		if !row.Writable {
			t.Errorf("%s is not writable on the desktop: %+v", key, row)
		}
	}
	if err := (apiClusters{s}).SetExtension(as(frank), "prod", fixtureKey, true); err != nil {
		t.Errorf("SetExtension on the desktop: %v", err)
	}
	if n := len(reviews.Asked()); n != 0 {
		t.Errorf("the desktop asked %d reviews about its own switch", n)
	}
}

// **Two people changing one per-cluster setting at once**: each record names
// the value its own write replaced. alice turns the setting off and her review
// is held; frank turns it on meanwhile. Read outside the writes' critical
// section, both read `was true` and frank's record says "=true, was true" when
// his write replaced false.
//
// alice's review waits for frank's to begin, or for a bound: with the fix
// frank cannot begin until alice's write is done, so the bound is what lets
// her through. frank's waits for alice's write, so the order is always hers,
// then his.
func TestTwoConcurrentSettingWritesEachRecordWhatTheirWriteReplaced(t *testing.T) {
	s, sink, reviews := useServer(t, fixturePerClusterKey, t.TempDir(), fixturePerClusterKey)
	aliceReviewing, frankReviewing, aliceDone := make(chan struct{}), make(chan struct{}), make(chan struct{})
	var frankOnce sync.Once
	reviews.Answer = func(q accesstest.Question) (bool, error) {
		if q.Attributes.Group != UseGroup {
			return true, nil
		}
		switch q.User {
		case alice.Name:
			close(aliceReviewing)
			select {
			case <-frankReviewing:
			case <-time.After(300 * time.Millisecond):
			}
		case frank.Name:
			frankOnce.Do(func() { close(frankReviewing) })
			<-aliceDone
		}
		return true, nil
	}
	write := func(who identity.Who, value bool) error {
		return (apiClusters{s}).SetExtensionSetting(as(who), "prod", fixturePerClusterKey, fixturePerClusterSetting, value)
	}
	change := func(value, was bool) string {
		return fmt.Sprintf("setting %s=%t, was %t", fixturePerClusterSetting, value, was)
	}

	errs := make(chan error, 2)
	go func() {
		defer close(aliceDone)
		errs <- write(alice, false)
	}()
	<-aliceReviewing
	go func() { errs <- write(frank, true) }()
	for range 2 {
		if err := <-errs; err != nil {
			t.Fatalf("a write failed: %v", err)
		}
	}

	// The setting's declared default is true: alice turns it off, frank on.
	want := map[string]string{alice.Name: change(false, true), frank.Name: change(true, false)}
	seen := 0
	for _, r := range auditRecords(t, sink) {
		if r.Act != audit.Extension {
			continue
		}
		seen++
		if r.Change != want[r.Who] {
			t.Errorf("%s's %s record says %q, want %q", r.Who, r.Phase, r.Change, want[r.Who])
		}
	}
	if seen != 4 {
		t.Errorf("%d extension records, want an attempt and an outcome each: %+v", seen, auditRecords(t, sink))
	}
}

// A setting kept for every cluster is the chart's values' under the server
// profile: its write is refused as the profile's, before anybody is asked
// about `use` and with nothing recorded, since it cannot happen.
func TestUnderTheServerProfileASettingForEveryClusterIsRefusedBeforeItIsReviewed(t *testing.T) {
	s, audit, reviews := useServer(t, fixtureKey+","+fixtureOtherKey, t.TempDir(), fixtureKey, fixtureOtherKey)
	before, logged := len(reviews.Asked()), audit.String()
	err := (apiClusters{s}).SetExtensionSetting(as(alice), "prod", fixtureOtherKey, fixtureSetting, false)
	if !errors.Is(err, api.ErrNotInProfile) {
		t.Fatalf("a setting for every cluster answered %v, want ErrNotInProfile", err)
	}
	if asked := len(reviews.Asked()) - before; asked != 0 {
		t.Errorf("%d reviews were asked for a write that cannot happen", asked)
	}
	if audit.String() != logged {
		t.Errorf("a write that cannot happen was recorded: %q", strings.TrimPrefix(audit.String(), logged))
	}
	if !s.extras.Setting("prod", fixtureOtherKey, fixtureSetting) {
		t.Error("the setting moved")
	}
}
