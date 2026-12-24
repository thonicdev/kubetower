package kafka

import (
	"encoding/json"
	"errors"
	"net/http"

	apierrors "k8s.io/apimachinery/pkg/api/errors"

	"github.com/thonicdev/kubetower/extension"
	"github.com/thonicdev/kubetower/textutil"
)

// The problem codes the page branches on. Protocol, not display text:
// web/app/extras/kafka/data.ts names each of them.
const (
	CodeUnknownCluster = "unknown_cluster"
	// CodeKindUnknown: Strimzi is not installed. CodeKindNotServed: its kind is
	// defined and no version of it is served. Absences, drawn as such.
	CodeKindUnknown   = "kind_unknown"
	CodeKindNotServed = "kind_not_served"
	// CodeCatalogueUnreadable: whether Strimzi is installed could not be told.
	CodeCatalogueUnreadable = "catalogue_unreadable"
	CodeListFailed          = "list_failed"
	CodeListForbidden       = extension.CodeListForbidden
	// CodeNotFound: no Kafka cluster of that name the person may read. Absent
	// and unreadable give the same answer, so it reveals nothing.
	CodeNotFound   = "not_found"
	CodeBadRequest = "bad_request"

	// What stops the brokers from being asked.
	CodeReadOnly        = "read_only"
	CodeNoTunnel        = "no_tunnel"
	CodeTunnelForbidden = "tunnel_forbidden"
	CodeTunnelFailed    = "tunnel_failed"
	// CodeNoOpenListener: no listener this console can use.
	CodeNoOpenListener = "no_open_listener"
	// CodeUserNeeded: a listener opens with a KafkaUser, and none was named.
	CodeUserNeeded = "user_needed"
	// CodeNoSuchUser: no KafkaUser of that name is this cluster's. CodeUserUnread:
	// the person may not read them.
	CodeNoSuchUser = "no_such_user"
	CodeUserUnread = "users_forbidden"
	// CodeUserRefused: a broker did not take the user, or did not prove it
	// knows it.
	CodeUserRefused = "user_refused"
	// What keeps the Secret of a KafkaUser from being read: the person may not,
	// the console could not ask, the read failed, or it holds nothing usable.
	CodeSecretDenied = "secret_denied"
	CodeSecretUnsure = "secret_unreviewed"
	CodeSecretFailed = "secret_failed"
	CodeSecretBad    = "secret_unusable"
	// CodeACLsForbidden: Kafka does not let that user, or that listener, read
	// the ACLs.
	CodeACLsForbidden = "acls_forbidden"
	// CodeNoBroker: no broker pod is running, or none may be read.
	CodeNoBroker = "no_broker"
	// CodeUnreachable: a tunnel opened and no broker answered through it.
	CodeUnreachable = "unreachable"
	// CodeTooLarge: an answer past its limit (bounds.go).
	CodeTooLarge = "too_large"
	// CodeBusy: every place to read brokers from is taken (places.go).
	CodeBusy = "busy"
	// CodeCertificate: a broker's certificate failed the check.
	CodeCertificate = "certificate"
	// CodeKafkaRefused: a broker answered with an error of its own.
	CodeKafkaRefused = "kafka_refused"
	CodeNoSuchTopic  = "no_such_topic"
	// CodeNoSuchGroup: no broker keeps a consumer group of that name.
	CodeNoSuchGroup = "no_such_group"
	// CodeGroupUnread: the broker that keeps the group could not be told, or
	// was not reached in time.
	CodeGroupUnread = "group_unread"
	// CodeNotRegistered: a broker the cluster does not have at the moment.
	CodeNotRegistered = "not_registered"
	// CodeMessagesOff: the setting that opens the messages is off.
	CodeMessagesOff = "messages_off"
	// CodeInternalTopic: a topic Kafka keeps for itself.
	CodeInternalTopic = "internal_topic"
	// What keeps one partition from being read further: a batch larger than
	// this console opens, one that does not read, one of Kafka before 0.11.
	CodeBatchTooLarge = "batch_too_large"
	CodeBatchCorrupt  = "batch_corrupt"
	CodeBatchOld      = "batch_old_format"
	// CodeReadFailed: the console itself failed on a broker's answer.
	CodeReadFailed = "read_failed"
)

// problem is a refusal or a failure, as the page reads it. It is also the
// error the helpers below hand up to the route.
type problem struct {
	status  int
	Code    string `json:"code"`
	Message string `json:"message"`
	Detail  string `json:"detail,omitempty"`
}

func (p *problem) Error() string { return p.Message }

func problemf(status int, code, message string, err error) *problem {
	p := &problem{status: status, Code: code, Message: message}
	if err != nil {
		p.Detail = textutil.FirstLineN(err.Error(), 300)
	}
	return p
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	// The status line is written, so an encoding error has nowhere to go.
	_ = json.NewEncoder(w).Encode(body)
}

// answer writes body, or the problem that kept it from being read.
func answer[T any](w http.ResponseWriter, body T, p *problem) {
	if p != nil {
		writeJSON(w, p.status, p)
		return
	}
	writeJSON(w, http.StatusOK, body)
}

// refused is a read the person, or the console's own account, may not make;
// nil when err is a failure instead.
func refused(err error, message string) *problem {
	if said, ok := extension.ConsoleNotGranted(err); ok {
		return problemf(said.Status, said.Code, said.Message, err)
	}
	if said, ok := extension.RefusedRead(err, message); ok {
		return problemf(said.Status, said.Code, said.Message, err)
	}
	if apierrors.IsForbidden(err) {
		return problemf(http.StatusForbidden, CodeListForbidden, message, err)
	}
	return nil
}

// kindOf resolves Strimzi's Kafka kind. Not installed, installed but refused,
// and not told are three different answers.
func kindOf(r *http.Request, h extension.Host, cluster string) (extension.CRDRegistry, extension.CRD, *problem) {
	const unread = "You may not read the custom resource definitions, so whether Strimzi is installed is unknown."
	registry, err := h.Definitions(r, cluster)
	if errors.Is(err, extension.ErrUnknownCluster) {
		return nil, extension.CRD{}, problemf(http.StatusNotFound, CodeUnknownCluster, extension.UnknownClusterText(cluster), err)
	}
	var crd extension.CRD
	if err == nil {
		crd, err = registry.Lookup(r.Context(), ClusterKind)
	}
	switch {
	case err == nil:
		return registry, crd, nil
	case errors.Is(err, extension.ErrUnknownKind):
		return nil, crd, problemf(http.StatusNotFound, CodeKindUnknown, "Strimzi is not installed on this cluster.", nil)
	case errors.Is(err, extension.ErrNotServed):
		return nil, crd, problemf(http.StatusNotFound, CodeKindNotServed,
			"Strimzi's Kafka kind is defined on this cluster, and no version of it is served.", err)
	}
	if p := refused(err, unread); p != nil {
		return nil, crd, p
	}
	return nil, crd, problemf(http.StatusBadGateway, CodeCatalogueUnreadable,
		"The custom resource catalog could not be read, so whether Strimzi is installed is unknown.", err)
}

// Source is what one secondary read gave: read, absent, refused or failed.
type Source struct {
	State string `json:"state"`
	Note  string `json:"note,omitempty"`
	// Complete is false when the list was cut short or narrowed.
	Complete bool `json:"complete"`
}

func sourceOf(what string, page extension.Page, err error) Source {
	switch {
	case err == nil:
		return Source{State: "read", Note: page.Note, Complete: page.Complete}
	case errors.Is(err, extension.ErrDenied), apierrors.IsForbidden(err), errors.Is(err, extension.ErrConsoleNotGranted):
		return Source{State: "refused", Note: "You may not list " + what + "."}
	case errors.Is(err, extension.ErrUnreviewable):
		return Source{State: "refused", Note: extension.UnreviewedText}
	}
	return Source{State: "failed", Note: textutil.FirstLineN(err.Error(), 200)}
}

// listKind lists one of the operator's secondary kinds, absent when the
// cluster does not serve it.
func listKind(r *http.Request, h extension.Host, cluster string, registry extension.CRDRegistry, kind string, q extension.ListQuery) (extension.Page, Source) {
	crd, err := registry.Lookup(r.Context(), kind)
	if errors.Is(err, extension.ErrUnknownKind) || errors.Is(err, extension.ErrNotServed) {
		return extension.Page{}, Source{State: "absent"}
	}
	if err != nil {
		return extension.Page{}, sourceOf(kind, extension.Page{}, err)
	}
	q.GVR = crd.GVR()
	page, err := h.List(r, cluster, q)
	return page, sourceOf(kind, page, err)
}
