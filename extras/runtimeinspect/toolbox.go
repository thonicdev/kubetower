package runtimeinspect

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/thonicdev/kubetower/extension"
)

// The tool container: an ephemeral container from the kubetower-tools image,
// added next to a container through Host.Tools, so a process whose image has
// no jcmd, no pprof and no shell can still be read from beside it. The page
// asks for a plan first (`POST …/toolbox?purpose=…`), draws it, and adds the
// container only behind the confirmation word (`&confirm=`).
//
// Two settings decide it per cluster: whether tool containers are added at
// all, and which image, pinned by digest. KT_TOOLS_IMAGE sets the image for
// every cluster.

const (
	// SettingTools turns tool containers on or off on a cluster.
	SettingTools = "tool-containers"
	// SettingToolsImage is the tools image, pinned by digest.
	SettingToolsImage = "tools-image"
	// ToolsImageEnv sets the tools image on every cluster.
	ToolsImageEnv = "KT_TOOLS_IMAGE"

	toolsOn  = "on"
	toolsOff = "off"
)

// The problems only the tool container answers.
const (
	CodeToolsOff          = "tools_off"
	CodeToolsImage        = "tools_image"
	CodePodSecurity       = "pod_security"
	CodeAdmissionDenied   = "admission_denied"
	CodeToolsNotSupported = "not_supported_here"
	CodeUserUnknown       = "uid_unknown"
	CodeLowHeadroom       = "low_headroom"
	CodeRunsAsNonRoot     = "runs_as_non_root"
	CodeToolsNotStarted   = "tools_not_started"
	CodeToolsForbidden    = "verb_denied"
	CodeToolsUnreviewed   = "unreviewed"
	CodeBadPurpose        = "bad_purpose"
)

// Settings are the tool containers' two, and the JVM attach signal.
func (JVM) Settings() []extension.Setting {
	return []extension.Setting{{
		Key:        SettingAttachSignal,
		PerCluster: true,
		Label:      "JVM attach signal",
		Text:       true,
		// Off first: the choice answered where nobody chose.
		Choices: []extension.Choice{{Value: toolsOff, Label: "Off"}, {Value: toolsOn, Label: "On"}},
	}, {
		Key:        SettingTools,
		PerCluster: true,
		Label:      "Tool containers",
		Text:       true,
		Choices:    []extension.Choice{{Value: toolsOn, Label: "On"}, {Value: toolsOff, Label: "Off"}},
	}, {
		Key:         SettingToolsImage,
		Label:       "Tools image",
		Text:        true,
		Placeholder: placeholderImage(),
		Env:         ToolsImageEnv,
		Check:       checkToolsImage,
	}}
}

// Configurable is asserted here, so a signature that drifts from the contract
// fails this package's build.
var _ extension.Configurable = JVM{}

func placeholderImage() string {
	if defaultToolsImage == "" {
		return "name@sha256:…"
	}
	return defaultToolsImage
}

func checkToolsImage(value string) error {
	if !extension.PinnedImage(value) {
		return errors.New("an image pinned by its digest: name@sha256:<64 hex>")
	}
	return nil
}

// toolsImage is the image a cluster's tool containers run: KT_TOOLS_IMAGE, then
// the cluster's setting, then this build's.
func toolsImage(h extension.Host, r *http.Request, cluster string) string {
	if v := strings.TrimSpace(os.Getenv(ToolsImageEnv)); v != "" {
		return v
	}
	if v := h.Setting(r, cluster, SettingToolsImage); v != "" {
		return v
	}
	return defaultToolsImage
}

// toolsAllowed is whether the cluster allows tool containers: on unless set
// off.
func toolsAllowed(h extension.Host, r *http.Request, cluster string) bool {
	return h.Setting(r, cluster, SettingTools) != toolsOff
}

// toolbox is what the plan and the container say, as the page reads them.
type toolbox struct {
	Name    string `json:"name,omitempty"`
	Image   string `json:"image"`
	Target  string `json:"target"`
	Purpose string `json:"purpose"`
	Reused  bool   `json:"reused"`
	Planned bool   `json:"planned"`
	// User and Group are null in a plan when they are not known without
	// running `id` in the target.
	User         *int64   `json:"user"`
	Group        *int64   `json:"group"`
	Capabilities []string `json:"capabilities"`
	Until        string   `json:"until"`
	// HeadroomMiB is the pod's memory left under its limit, null when it has
	// no limit or its use could not be read.
	HeadroomMiB *int64 `json:"headroomMiB"`
	BudgetMiB   int64  `json:"budgetMiB"`
	Stays       bool   `json:"stays"`
}

// toolContainer asks Host.Tools under the cluster's two settings.
func toolContainer(h extension.Host, r *http.Request, t target, purpose extension.ToolPurpose, plan bool) (extension.ToolContainer, error) {
	if !toolsAllowed(h, r, t.cluster) {
		return extension.ToolContainer{}, errToolsOff
	}
	return h.Tools(r, t.cluster, extension.ToolQuery{
		Namespace: t.namespace, Pod: t.name, Target: t.container, Purpose: purpose,
		Image: toolsImage(h, r, t.cluster), Plan: plan, Left: toolLeft(purpose),
	})
}

// toolLeft is the life a tool container of that purpose must still have to be
// reused: for python, the longest record, its slack, the find before it and
// the setting up of each exec, so a record never starts in a container that
// ends under it. The plan and the reads ask the same, so a container the plan
// reuses is one they take.
func toolLeft(purpose extension.ToolPurpose) time.Duration {
	if purpose == extension.ToolsPython {
		return pyspyLongestRecord*time.Second + pyspyRecordSlack + pyspyStacksTimeout + pyspyExecSetup
	}
	return 0
}

var errToolsOff = errors.New("tool containers are off on this cluster")

// toolboxRoute is `POST /pod/{namespace}/{name}/{container}/toolbox?purpose=`:
// the plan of a tool container, or with `&confirm=` the container itself.
func (JVM) toolboxRoute(h extension.Host) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		purpose := extension.ToolPurpose(r.URL.Query().Get("purpose"))
		if _, ok := extension.ToolBudgets[purpose]; !ok {
			writeProblem(w, http.StatusBadRequest, CodeBadPurpose, quote(string(purpose))+" is not a tool container's purpose.", nil)
			return
		}
		confirm, asked := r.URL.Query()["confirm"]
		if asked && (len(confirm) != 1 || confirm[0] != h.ConfirmToken(r)) {
			writeProblem(w, http.StatusBadRequest, CodeNotConfirmed, "A tool container is added only once it is confirmed.", nil)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 3*time.Minute)
		defer cancel()
		r = r.WithContext(ctx)
		t, ok := resolve(w, r, h)
		if !ok {
			return
		}
		got, err := toolContainer(h, r, t, purpose, !asked)
		if err != nil {
			writeToolsFailure(w, t.cluster, err)
			return
		}
		writeJSON(w, http.StatusOK, toolboxOf(got, purpose))
	})
}

func toolboxOf(c extension.ToolContainer, purpose extension.ToolPurpose) toolbox {
	out := toolbox{
		Name: c.Name, Image: c.Image, Target: c.Target, Purpose: string(purpose), Reused: c.Reused, Planned: c.Planned,
		Capabilities: append([]string{}, c.Capabilities...),
		Until:        c.Until.UTC().Format(time.RFC3339), BudgetMiB: c.Budget.Memory >> 20, Stays: c.Stays,
	}
	if c.UserKnown {
		user, group := c.User, c.Group
		out.User, out.Group = &user, &group
	}
	if c.HeadroomKnown {
		mib := c.Headroom >> 20
		out.HeadroomMiB = &mib
	}
	return out
}

// podSecurityLevel is the level the API server names in a Pod Security
// refusal: `violates PodSecurity "baseline:latest"`.
var podSecurityLevel = regexp.MustCompile(`PodSecurity "([a-z]+)(?::[^"]*)?"`)

// podSecurityText names the namespace's level where the refusal says it.
func podSecurityText(err error) string {
	if m := podSecurityLevel.FindStringSubmatch(err.Error()); m != nil {
		return "Refused by the namespace's Pod Security level: " + m[1] + "."
	}
	return "Refused by the namespace's Pod Security level."
}

// How the timeout(1) around every tool container command (ToolContainer.Command)
// exits once its limit is reached.
const (
	// exitToolsTimeout is coreutils', and older BusyBox's: a status of its
	// own. An image set in place of the pinned one may carry such a timeout.
	exitToolsTimeout = 124
	// exitToolsTerminated is BusyBox 1.38's, the pinned image's: 128 and
	// SIGTERM, the status of the command it ended. Any other SIGTERM gives the
	// same one, so neither code is read as a timeout without the time.
	exitToolsTerminated = 143
)

// toolsTimeoutMargin is how short of the limit the time measured here may be
// and still have reached it. That time holds the review and the connection on
// top of the command's, so it is never short but for two clocks that do not
// run at one speed: 500 ms covers 0.08% of the longest limit, ten minutes. A
// SIGTERM from elsewhere within the margin and the connection's time of the
// limit still reads as the timeout.
const toolsTimeoutMargin = 500 * time.Millisecond

// sinceExec is time.Since, a variable so that the tests can set the time a
// command took.
var sinceExec = time.Since

// toolsTimedOut is whether argv, sent at started and ended with code, was
// ended by the timeout Command put around it: it exits as one does, and ran
// as long as the limit in argv. Without a tool container nothing wraps the
// command, and its codes are its own.
func toolsTimedOut(tools *extension.ToolContainer, argv []string, started time.Time, code int) bool {
	if tools == nil || len(argv) < 2 || (code != exitToolsTimeout && code != exitToolsTerminated) {
		return false
	}
	seconds, err := strconv.ParseInt(argv[1], 10, 64)
	return err == nil && sinceExec(started) >= time.Duration(seconds)*time.Second-toolsTimeoutMargin
}

// writeToolsFailure answers a tool container that was not added, one code per
// remedy.
func writeToolsFailure(w http.ResponseWriter, cluster string, err error) {
	switch {
	case errors.Is(err, errToolsOff):
		writeProblem(w, http.StatusConflict, CodeToolsOff, "Tool containers are off on this cluster.", nil)
	case errors.Is(err, extension.ErrToolsImage):
		writeProblem(w, http.StatusConflict, CodeToolsImage, "No tools image pinned by digest.", err)
	case errors.Is(err, extension.ErrUnknownCluster):
		writeProblem(w, http.StatusNotFound, CodeUnknownCluster, extension.UnknownClusterText(cluster), err)
	case errors.Is(err, context.Canceled):
	case errors.Is(err, extension.ErrReadOnly):
		writeReadOnly(w, cluster, err)
	case errors.Is(err, extension.ErrPodSecurity):
		writeProblem(w, http.StatusForbidden, CodePodSecurity, podSecurityText(err), err)
	case errors.Is(err, extension.ErrAdmissionDenied):
		writeProblem(w, http.StatusForbidden, CodeAdmissionDenied, "Refused by an admission webhook.", err)
	case errors.Is(err, extension.ErrDenied):
		writeProblem(w, http.StatusForbidden, CodeToolsForbidden,
			"Needs get pods, patch pods/ephemeralcontainers and create pods/exec on this pod.", err)
	case errors.Is(err, extension.ErrUnreviewable):
		writeProblem(w, http.StatusServiceUnavailable, CodeToolsUnreviewed, "Your access could not be checked. Try again.", err)
	case errors.Is(err, extension.ErrToolsNotSupported):
		writeProblem(w, http.StatusConflict, CodeToolsNotSupported, "This pod cannot take an ephemeral container.", err)
	case errors.Is(err, extension.ErrUserUnknown):
		writeProblem(w, http.StatusConflict, CodeUserUnknown, "The container's user could not be read.", err)
	case errors.Is(err, extension.ErrRunsAsNonRoot):
		writeProblem(w, http.StatusConflict, CodeRunsAsNonRoot, "The pod runs as non-root; this tool runs as root.", err)
	case errors.Is(err, extension.ErrLowHeadroom):
		writeProblem(w, http.StatusConflict, CodeLowHeadroom, "Too close to its memory limit.", err)
	case errors.Is(err, extension.ErrToolsNotStarted):
		writeProblem(w, http.StatusBadGateway, CodeToolsNotStarted, "The tool container did not start.", err)
	case errors.Is(err, extension.ErrNoSuchTarget):
		writeProblem(w, http.StatusNotFound, CodeUnknownContainer, "The pod has no such container.", err)
	default:
		writeProblem(w, http.StatusBadGateway, CodeExecFailed, fmt.Sprintf("The tool container could not be added on %s.", cluster), err)
	}
}
