package web

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/thonicdev/kubetower/internal/access"
	"github.com/thonicdev/kubetower/internal/api"
	"github.com/thonicdev/kubetower/internal/customresources"
	"github.com/thonicdev/kubetower/internal/extras"
)

// An extension's switch is one for every cluster; whether it can run on a
// given cluster is that cluster's answer, asked here and never stored:
//
//   - **what it requires is served** (extension.Requirer): at least one of
//     each requirement's resources, through the custom-resource catalog, which
//     is discovery and cached as discovery is;
//   - **under the server profile, the person may use it**: the verb `use` on
//     `extras.kubetower.dev/<key>`, reviewed by SubjectAccessReview and held a
//     minute by the gate like every answer.
//
// Where it cannot, the tile says Unavailable with what is missing, the menu
// leaves the extension out, and its routes answer that state. A catalog that
// could not be read is not an answer: the extension stays available and its
// page answers what it reads, so an unreachable cluster is never drawn as one
// that lacks a CRD.

// unavailable is why an extension cannot run on one cluster for one person,
// or the zero value where it can.
type unavailable struct {
	code, reason string
	// cause is the review's own reason where it could not be made, for the
	// menu's note, which words the sentence around it itself.
	cause string
}

// availability answers, for each of keys on cluster and in the same order,
// why the extension cannot run there for the person ctx carries.
func (s *Server) availability(ctx context.Context, cluster string, keys []string) []unavailable {
	out := make([]unavailable, len(keys))
	if s.inCluster && len(keys) > 0 {
		answers, _ := s.reviewUse(ctx, cluster, keys)
		for i, answer := range answers {
			switch {
			case answer.Allowed():
			case answer.Decision == access.Unreviewable:
				cause := firstLine(answer.Reason)
				out[i] = unavailable{api.UnavailableUnreviewable, fmt.Sprintf(
					"Whether you may use %s on this cluster could not be reviewed: %s",
					extraLabel(keys[i]), cause), cause}
			case s.gate.RefusesTheConsole(answer):
				out[i] = unavailable{api.UnavailablePermission, consoleMayNotUse(extraLabel(keys[i]), keys[i]), ""}
			default:
				out[i] = unavailable{api.UnavailablePermission, fmt.Sprintf(
					"You may not use %s on this cluster: it needs the verb use on %s/%s, granted by a ClusterRole.",
					extraLabel(keys[i]), UseGroup, extras.Canonical(keys[i])), ""}
			}
		}
	}
	required := map[string][]extras.Requirement{}
	for _, e := range extras.Catalogue() {
		required[e.Key] = e.Requires
	}
	for i, key := range keys {
		if out[i].code != "" {
			continue
		}
		for _, req := range required[extras.Canonical(key)] {
			if missing := s.unserved(ctx, cluster, req); missing != "" {
				out[i] = unavailable{api.UnavailableNotServed, missing, ""}
				break
			}
		}
	}
	return out
}

// unserved is the sentence naming a requirement none of whose resources the
// cluster serves, or "" where one is served or the catalog could not say.
func (s *Server) unserved(ctx context.Context, cluster string, req extras.Requirement) string {
	if s.clusters == nil || s.custom == nil {
		return ""
	}
	client, err := s.clusters.Client(cluster)
	if err != nil {
		return ""
	}
	names := make([]string, 0, len(req.Any))
	for _, gr := range req.Any {
		_, err := s.custom.Definition(ctx, client, gr.String())
		switch {
		case err == nil:
			return ""
		case errors.Is(err, customresources.ErrUnknownKind), errors.Is(err, customresources.ErrNotServed):
			names = append(names, gr.String())
		default:
			return ""
		}
	}
	if len(names) == 1 {
		return names[0] + " is not served on this cluster."
	}
	return "Neither " + strings.Join(names[:len(names)-1], ", ") + " nor " + names[len(names)-1] +
		" is served on this cluster."
}

// refuseExtraUnavailable answers a request for an extension that is on but
// cannot run on this cluster, and reports whether it did. Asked after
// refuseExtraOff, so an extension that is off stays the 404 it is.
//
// A resource not served is 404, the state `absent`: the cluster answered and
// does not have it. A `use` refused is 403 and names the permission; one that
// could not be reviewed is 503: nobody said no, and nothing is relaxed for it.
func (s *Server) refuseExtraUnavailable(w http.ResponseWriter, r *http.Request, key string) bool {
	cluster := requestCluster(r)
	if s.clusters != nil {
		name, ok := s.clusters.Resolve(cluster)
		if !ok {
			api.UnknownCluster(w, cluster)
			return true
		}
		cluster = name
	}
	why := s.availability(r.Context(), cluster, []string{key})[0]
	switch why.code {
	case "":
		return false
	case api.UnavailableNotServed:
		api.WriteProblem(w, http.StatusNotFound, api.ProblemNotFound, "Unavailable on this cluster", why.reason)
	case api.UnavailableUnreviewable:
		api.WriteProblem(w, http.StatusServiceUnavailable, api.ProblemAccessUnreviewable, "Access could not be reviewed", why.reason)
	default:
		api.WriteProblem(w, http.StatusForbidden, api.ProblemRBACDenied, "Refused", why.reason)
	}
	return true
}
