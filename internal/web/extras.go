package web

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/thonicdev/kubetower/internal/access"
	"github.com/thonicdev/kubetower/internal/api"
	"github.com/thonicdev/kubetower/internal/extras"
	"github.com/thonicdev/kubetower/internal/statefile"
)

// This file is the console's half of `internal/extras`: the guard every one of
// the additive pages passes through, and the settings handler that turns
// one on or off.
//
// # Why the routes refuse and do not merely go unlinked
//
// Hiding a menu entry is a courtesy; refusing the route is the control. The two
// are not the same thing, and the difference is not theoretical here: these
// pages get bookmarked, `/c/{cluster}/security` is a URL people type, and
// a tab left open across a settings change keeps working against a page the
// installation has since turned off. An extra that is off must be off — a page
// that still answers is a page still making the API calls the installation asked
// this console to stop making.
//
// The same argument `internal/actions` makes about its confirmations, resolved
// the same way: the drawn state is the courtesy, the server-side check is the
// control, and either alone is a defect.

// refuseExtraOff answers a request for an extra this installation has turned
// off, and reports whether it did.
//
// 404 rather than 403, deliberately. 403 says "you may not", which sends the
// reader looking for a permission they lack; the truth is that this
// installation does not have that page at all, which is what a 404 says. The
// body then says how to have it — a refusal that only says no teaches nothing,
// which is the rule `actions.cannotRestart` is written to.
func (s *Server) refuseExtraOff(w http.ResponseWriter, r *http.Request, key string) bool {
	// **Does this build have the page at all**, asked first and without a
	// cluster: a page this KubeTower does not carry is not carried on any cluster,
	// including one whose name does not resolve. Asking the narrower question
	// first would answer "not ticked for this cluster" for a page that is not
	// here at all, and send the reader to a checkbox that does not exist.
	//
	// Every extra is registered by cmd/kubetower, so a key that is not known
	// here is a mounted route whose key the registry no longer holds (after
	// app.Reset) - practically unreachable. The sentence below speaks of a
	// "full build", which this repository does not produce; it is user-visible
	// text and is not reworded here.
	if !extras.Known(key) {
		http.Error(w, fmt.Sprintf("%s is not enabled on this KubeTower: this build of KubeTower "+
			"carries no extra pages — the full build does, and so does the container image.",
			extraLabel(key)), http.StatusNotFound)
		return true
	}
	if !s.extras.Enabled(key) {
		if s.extras.Pinned(key) && !s.inCluster {
			// The deployment's environment decided, and it is named as such:
			// where the deployment sets it, not a file or a page that may not
			// exist.
			http.Error(w, fmt.Sprintf("%s is not enabled on this KubeTower: it is turned off by %s "+
				"%s, which the console cannot change while it runs. "+
				"Change %s where the deployment sets it and restart KubeTower.",
				extraLabel(key), extras.EnvExtras, extras.WhereSet, extras.EnvExtras), http.StatusNotFound)
			return true
		}
		http.Error(w, fmt.Sprintf("%s is turned off. %s",
			extraLabel(key), s.howToTurnOn(s.apiClusterSegment(r), key)), http.StatusNotFound)
		return true
	}
	return false
}

// consoleMayNotUse is the refusal of `use` on the extra key, labeled label,
// when the gate refused the console's own ServiceAccount (RefusesTheConsole):
// the shared password account is reviewed as the console itself (a self
// review), so the grant missing is the ServiceAccount's, which an
// administrator gives - not the person's. One sentence for the route
// (refuseExtraUnavailable) and the listing (availability), so the two cannot say
// it differently.
func consoleMayNotUse(label, key string) string {
	return fmt.Sprintf("This console's ServiceAccount, which the shared account acts with, may not use %s on "+
		"this cluster: it needs the verb use on %s/%s, granted to the ServiceAccount by a ClusterRole. "+
		"An administrator grants it to the console.", label, UseGroup, extras.Canonical(key))
}

// extrasInMenu is which of the extras that are on the menu draws on cluster
// for the person ctx carries: the same question refuseExtraUnavailable asks at
// the route, so the menu never offers a link to its own refusal. An extension
// that cannot run there is left out.
//
// **Left out for different reasons, and one is said.** A resource not served
// and a denial are answers, and leave nothing to tell. A review that could not
// be made is nobody's answer: drawn as a bare absence, a person holding `use`
// under a failed review would get the menu of a person refused it - an empty
// answer and a failed one rendered alike. The note is the Extra heading's
// sentence for it, so the heading stays, with no link, and says the review
// could not be made.
func (s *Server) extrasInMenu(ctx context.Context, cluster string) (func(string) bool, string) {
	on := map[string]bool{}
	var keys []string
	for _, e := range extras.Catalogue() {
		if s.extras.Enabled(e.Key) {
			keys = append(keys, e.Key)
		}
	}
	var unreviewed []string
	reason := ""
	for i, why := range s.availability(ctx, cluster, keys) {
		switch why.code {
		case "":
			on[keys[i]] = true
		case api.UnavailableUnreviewable:
			unreviewed = append(unreviewed, extraLabel(keys[i]))
			if reason == "" {
				reason = why.cause
			}
		}
	}
	return func(key string) bool { return on[key] }, unreviewableNote(unreviewed, reason)
}

// unreviewableNote is the Extra heading's sentence for the extras whose `use`
// could not be reviewed, or "" where there are none. It names them, says they
// are left out because nobody could answer rather than because the answer was
// no, and carries the first reason the gate gave.
func unreviewableNote(labels []string, reason string) string {
	switch len(labels) {
	case 0:
		return ""
	case 1:
		return fmt.Sprintf("Whether you may use %s on this cluster could not be reviewed, so it is left out "+
			"until the review can be made: %s", labels[0], reason)
	}
	return fmt.Sprintf("Whether you may use %s on this cluster could not be reviewed, so they are left out "+
		"until the review can be made: %s", strings.Join(labels, ", "), reason)
}

// howToTurnOn is the sentence a refusal ends with: the two switches that exist,
// spelled so they can be typed. The cluster is the context name
// percent-encoded, which is what the API's `{cluster}` takes (`api/openapi.yaml`,
// the Cluster parameter) and the escape the console's own pages use too
// (`clusterPath`).
//
// The sentence itself is extras.HowToTurnOn, which the start-up line also uses,
// so the two cannot name different switches. This server
// supplies the one thing the sentence cannot know: which profile it runs, and
// whether it is one of several replicas, which have no per-cluster write.
func (s *Server) howToTurnOn(clusterSegment, key string) string {
	return extras.HowToTurnOn(clusterSegment, key, s.extrasProfile())
}

// extrasProfile is which switches exist here, from the same three facts
// internal/api's router is given (Deps.InCluster, Deps.Replicated,
// Deps.StateEphemeral) and through the same function.
func (s *Server) extrasProfile() extras.Profile {
	return extras.ProfileOf(s.inCluster, s.replicated, s.setup.StateEphemeral)
}

// extensionSwitch is whether the per-cluster write is registered, answered here
// for the listing's `writable`: the profile's, as the router reads it.
func (s *Server) extensionSwitch() bool {
	return s.extrasProfile().Switchable()
}

// UseGroup is the API group of the extras' `use` verb: "may use extra X" is `use` on the
// resource `<key>` of `extras.kubetower.dev`, granted with an ordinary
// ClusterRole and reviewed by SubjectAccessReview at the one choke point.
const UseGroup = "extras.kubetower.dev"

// useAttributes is the `use` question about one extension.
func useAttributes(key string) access.Attributes {
	return access.Attributes{Verb: "use", Group: UseGroup, Resource: extras.Canonical(key)}
}

// reviewUse answers `use` about each of keys on cluster, in order, and the
// question that answered it. Each is asked about its key first, all in one
// ReviewAll; one refused is then asked about every key it was published under
// (extras.LegacyOf), and the first of those allowed answers it.
//
// **A rename must not take the page from anyone.** An operator's ClusterRole
// grants `use` on the resource it named then: `jvm` for the Runtime Inspector
// published as the JVM Inspector. Asked only about the new key, that person
// loses the menu entry, the routes and the switch on upgrade, with nothing
// said. A refusal still names the new key, the one to grant from now on.
func (s *Server) reviewUse(ctx context.Context, cluster string, keys []string) ([]access.Answer, []access.Attributes) {
	asked := make([]access.Attributes, len(keys))
	for i, key := range keys {
		asked[i] = useAttributes(key)
	}
	answers := s.gate.ReviewAll(ctx, cluster, asked)
	var again []access.Attributes
	var of []int
	for i, key := range keys {
		if answers[i].Allowed() || answers[i].Decision == access.Unreviewable {
			continue
		}
		for _, old := range extras.LegacyOf(extras.Canonical(key)) {
			again = append(again, access.Attributes{Verb: "use", Group: UseGroup, Resource: old})
			of = append(of, i)
		}
	}
	if len(again) == 0 {
		return answers, asked
	}
	for j, answer := range s.gate.ReviewAll(ctx, cluster, again) {
		i := of[j]
		switch {
		case answers[i].Allowed():
		case answer.Allowed():
			answers[i], asked[i] = answer, again[j]
		case answer.Decision == access.Unreviewable:
			// A grant under the old key may exist and could not be read:
			// neither a yes nor a no, so 503, never 403, and nothing
			// granted (#157).
			answers[i], asked[i] = answer, again[j]
		}
	}
	return answers, asked
}

// lock is why one extension's switch is not the person's to press, or none.
type lock struct{ locked, reason string }

// extensionLocks answers, for each row of the store's State and in the same
// order, why the person asking may not turn it on or off and change its
// settings - or nothing, where they may. The listing's `writable` and the
// suggestion banner both read it; the writes refuse on their own (the store).
//
// No review: the switch is one for every cluster, and under the server profile
// the chart's values hold it (pinned), so no person's `use` moves it.
func (s *Server) extensionLocks(states []extras.State) []lock {
	out := make([]lock, len(states))
	for i, state := range states {
		switch {
		case !s.extensionSwitch():
			out[i] = lock{api.ExtensionNoSwitch, s.noSwitchReason()}
		case !state.Allowed:
			out[i] = lock{api.ExtensionNotInValues, extras.NotInValues}
		case state.Pinned:
			out[i] = lock{api.ExtensionPinned, state.Note}
		}
	}
	return out
}

// noSwitchReason is the sentence for a console with no settings write.
func (s *Server) noSwitchReason() string {
	if s.replicated {
		return "This console runs as several replicas: the chart's values (" + extras.EnvExtras +
			") turn extras on, and nothing here can change them."
	}
	return "This console keeps no state volume (KT_STATE_PERSISTENT=false): the chart's values (" +
		extras.EnvExtras + ") turn extras on, and nothing here can change them."
}

// useOrRefuse runs one write to the extras store about key on cluster -
// turning it on or off, or one of its settings - and, under the server
// profile, reviews it first as `use` for the person ctx carries and
// records it in the audit log (access.Gate.Administer): who, which
// extension, which cluster, and change. A denial never reaches the store.
//
// A key this build does not carry skips the review, so the store answers it
// as the 404 it is rather than as a refusal about nothing.
func (s *Server) useOrRefuse(ctx context.Context, cluster, key, change string, write func() error) error {
	if !extras.Known(extras.Canonical(key)) {
		return write()
	}
	return s.administerUse(ctx, cluster, key, change, write)
}

// administerUse is useOrRefuse past its check that key is an extension:
// under the server profile, the write is reviewed as `use` on key for the
// person ctx carries and recorded in the audit log; elsewhere it is made.
// The Applications switch (appsswitch.go) goes through it too, under its own
// key, so it is decided and recorded as an extension's per-cluster write is.
func (s *Server) administerUse(ctx context.Context, cluster, key, change string, write func() error) error {
	if !s.inCluster {
		return write()
	}
	// Administered as the question that allows it, so a grant on the name the
	// extra was published under writes as it reads.
	// Reviewed once: the answer reviewUse read is the one the write is
	// recorded under (#157).
	answers, granted := s.reviewUse(ctx, cluster, []string{key})
	_, err := s.gate.AdministerAnswered(ctx, cluster, granted[0], answers[0], change, func() (bool, error) {
		err := write()
		// A choice in effect that could not be written down was applied.
		return err == nil || errors.Is(err, statefile.ErrNotSaved), err
	})
	return err
}

// apiClusterSegment is the `{cluster}` of an API path for this request's
// cluster, or the placeholder `<cluster>` where there is none to name.
//
// The refusal for an extra that is off everywhere is asked before any cluster
// is resolved - see refuseExtraOff - so it can arrive here from a Server with no
// cluster manager, or from a request whose cluster does not resolve. A literal
// `{cluster}` there reads as a path to type; angle brackets read as "fill this
// in", and a real cluster, when there is one, needs no filling in at all.
func (s *Server) apiClusterSegment(r *http.Request) string {
	if s.clusters != nil {
		if name, ok := s.clusters.Resolve(requestCluster(r)); ok {
			return api.ClusterSegment(name)
		}
	}
	return "<cluster>"
}

// requestCluster is the cluster a request is about, from wherever this router
// puts it: a path value on a page, a query parameter on a fragment.
//
// Both spellings, because the eight extras routes are four pages and four
// fragments and the guard is one function. A guard that only knew the page form
// would let every fragment through, which is the half of the pair that refreshes
// itself every few seconds.
func requestCluster(r *http.Request) string {
	if name := r.PathValue("cluster"); name != "" {
		return name
	}
	return r.URL.Query().Get("cluster")
}

// extraLabel is what to call an extra in a sentence: its catalog label,
// falling back to the key.
//
// The fallback is not decoration: `refuseExtraOff` is reachable with whatever a
// URL carried. A key the catalog does not hold is one nothing registered, and
// this console does not know what it is called — inventing a label would be
// inventing the page. The key is what the URL carried, which is enough for "x
// is not enabled on this KubeTower" to read as a refusal rather than as a
// broken sentence.
func extraLabel(key string) string {
	for _, e := range extras.Catalogue() {
		if e.Key == key {
			return e.Label
		}
	}
	return key
}
