package runtimeinspect

import (
	"bytes"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/thonicdev/kubetower/extension"
)

// The attach, and the one signal it may send.
//
// jcmd and jattach both reach a HotSpot JVM through its attach socket,
// /tmp/.java_pid<pid> in the JVM's own namespaces. A JVM opens it on its first
// attach, or at start-up with -XX:+StartAttachListener. Where it is not open,
// the attacher writes a trigger file (.attach_pid<pid>) and sends the JVM one
// SIGQUIT, which the JVM absorbs and answers by opening the socket.
//
//   - J1, the socket is open: no signal. The only way used by default.
//   - J2, the socket is not open: the attach sends SIGQUIT. Only where the
//     cluster's `attach-signal` setting is on, and only once the person
//     confirmed it with the signal named (`?signal=` carrying the
//     confirmation word, Host.ConfirmToken).
//
// Before any attach, attachGuardScript reads the target from /proc and says,
// in a few words, what decides it: whether it is a JVM at all (libjvm or
// libj9vm mapped), the socket, the JVM's user against this shell's, whether
// the JVM catches SIGQUIT at all (a JVM started with -Xrs or
// -XX:+ReduceSignalUsage does not, and SIGQUIT would end it), whether its /tmp
// can take the trigger file, -XX:+DisableAttachMechanism (on the command line
// or in JAVA_TOOL_OPTIONS), and OpenJ9's attach API. jattach reaches OpenJ9
// without a signal only through /tmp/.com_ibm_tools_attach/<pid>/attachInfo;
// where that file is missing it takes HotSpot's way and signals, so an OpenJ9
// JVM without it is refused, never sent J2. The guard holds on both ways in:
// jcmd in the container, and jattach in a tool container (purpose jvm) beside
// a container with no JDK.

// The problems the attach answers. attach_disabled is inspect.go's.
const (
	// CodeAttachNeedsSignal: no socket is open, and the cluster does not
	// allow the attach signal.
	CodeAttachNeedsSignal = "attach_needs_signal"
	// CodeConfirmSignal: no socket is open and the cluster allows the
	// signal; the person has not confirmed it yet.
	CodeConfirmSignal = "confirm_signal"
	// CodeReducedSignals: the JVM does not catch SIGQUIT (-Xrs), which
	// would end it.
	CodeReducedSignals = "reduced_signals"
	// CodeTmpNotWritable: the JVM's /tmp cannot take the trigger file.
	CodeTmpNotWritable = "tmp_not_writable"
	// CodeUIDMismatch: the attacher does not run as the JVM's user, which
	// HotSpot's attach requires.
	CodeUIDMismatch = "uid_mismatch"
	// CodeNoJattach: the tools image carries no jattach.
	CodeNoJattach = "no_jattach"
	// CodeAttachBusy: a signal to this JVM is already on its way.
	CodeAttachBusy = "attach_busy"
	// CodeAttachUnread: what decides the attach could not be read, even from
	// a tool container.
	CodeAttachUnread = "attach_unread"
)

// SettingAttachSignal lets the attach send its one SIGQUIT on a cluster: off
// unless set on.
const SettingAttachSignal = "attach-signal"

// signalOn is whether the cluster allows the attach signal.
func signalOn(h extension.Host, r *http.Request, cluster string) bool {
	return h.Setting(r, cluster, SettingAttachSignal) == toolsOn
}

// attachGuardScript reads what decides an attach to $1, under the root $2
// ("" in the JVM's own container, /proc/$1/root from a tool container). It
// prints `nspid`, `uid` and `me` (the JVM's user and this shell's), `sigcgt`
// (the signals the JVM catches), and the words `socket`, `tmpw`, `disabled`,
// `flags` (the command line and the environment were searched: the flag
// found in one, or both read without it; an open refused is neither), `maps`
// (the mappings were read: opened, which a non-dumpable process refuses
// though access(2) allows it), `hotspot` or `j9` (libjvm, libj9vm), and
// `j9attach` (OpenJ9's attachInfo) where they hold. Builtins, and grep -q for
// one flag: the command line and the environment are never printed.
const attachGuardScript = `p=$1; r=$2
[ -d "/proc/$p" ] || exit 4
ns=; uid=; sig=; me=
{ while read -r k a rest; do
  case "$k" in
    NSpid:) ns=$a; for x in $rest; do ns=$x; done;;
    Uid:) uid=$a;;
    SigCgt:) sig=$a;;
  esac
done < "/proc/$p/status"; } 2>/dev/null
{ while read -r k a rest; do [ "$k" = Uid: ] && me=$a; done < "/proc/$$/status"; } 2>/dev/null
echo "nspid $ns"; echo "uid $uid"; echo "me $me"; echo "sigcgt $sig"
[ -n "$ns" ] && [ -S "$r/tmp/.java_pid$ns" ] && echo socket
[ -d "$r/tmp" ] && [ -w "$r/tmp" ] && echo tmpw
if command -v grep >/dev/null 2>&1; then
  f=flags
  for x in cmdline environ; do
    grep -qa -e -XX:+DisableAttachMechanism "/proc/$p/$x" 2>/dev/null
    case $? in 0) echo disabled; break;; 1) ;; *) f=;; esac
  done
  [ -n "$f" ] && echo "$f"
fi
hs=; j9=
if { while read -r a b c d e f _; do
    case "$f" in *libj9vm*) j9=1;; */libjvm.so) hs=1;; esac
  done < "/proc/$p/maps"; } 2>/dev/null; then
  echo maps
fi
if [ -n "$j9" ]; then echo j9; elif [ -n "$hs" ]; then echo hotspot; fi
[ -n "$ns" ] && [ -f "$r/tmp/.com_ibm_tools_attach/$ns/attachInfo" ] && echo j9attach
exit 0
`

// jattachScript sends one diagnostic command to $1 through jattach, $2 being
// the JVM's own pid and $3 the way decided (j1, j2 or j9). On j1 and j9 it
// checks again, just before jattach starts, that what made the way
// signal-free is still there - the socket, OpenJ9's attachInfo - and exits 9
// where it is gone. That narrows the window to the moment between this test
// and jattach's own; it does not close it: a socket removed in between is
// signalled by jattach, as by jcmd.
const jattachScript = `p=$1; ns=$2; m=$3; shift 3
case "$m" in
  j1) [ -S "/proc/$p/root/tmp/.java_pid$ns" ] || exit 9;;
  j9) [ -f "/proc/$p/root/tmp/.com_ibm_tools_attach/$ns/attachInfo" ] || exit 9;;
esac
exec jattach "$p" jcmd "$*"`

// jcmdRecheckScript runs a jcmd argv ($2…) in the JVM's own container once the
// socket of pid $1 is checked again, exiting 9 where it is gone: the same
// narrowing as jattachScript's, on J1.
const jcmdRecheckScript = `ns=$1; shift
[ -S "/tmp/.java_pid$ns" ] || exit 9
exec "$@"`

// exitSocketGone is the scripts' exit where the socket or attachInfo went.
const exitSocketGone = 9

// way is how an attach reaches a JVM.
type way string

const (
	wayJ1 way = "j1" // the socket is open: no signal
	wayJ2 way = "j2" // the attach signal, allowed and confirmed
	wayJ9 way = "j9" // OpenJ9: no signal
)

// guard is what attachGuardScript printed.
type guard struct {
	nspid    int
	uid, me  string
	sigQuit  bool
	sigKnown bool
	socket   bool
	tmpW     bool
	disabled bool
	flags    bool
	maps     bool
	hotspot  bool
	j9       bool
	j9attach bool
}

func parseGuard(out []byte) guard {
	var g guard
	for _, line := range lines(out) {
		f := strings.Fields(line)
		if len(f) == 0 {
			continue
		}
		switch f[0] {
		case "nspid":
			if len(f) == 2 {
				g.nspid, _ = strconv.Atoi(f[1])
			}
		case "uid":
			if len(f) == 2 {
				g.uid = f[1]
			}
		case "me":
			if len(f) == 2 {
				g.me = f[1]
			}
		case "sigcgt":
			if len(f) == 2 {
				if mask, err := strconv.ParseUint(f[1], 16, 64); err == nil {
					g.sigKnown, g.sigQuit = true, mask&(1<<(3-1)) != 0
				}
			}
		case "socket":
			g.socket = true
		case "tmpw":
			g.tmpW = true
		case "disabled":
			g.disabled = true
		case "flags":
			g.flags = true
		case "maps":
			g.maps = true
		case "hotspot":
			g.hotspot = true
		case "j9":
			g.j9 = true
		case "j9attach":
			g.j9attach = true
		}
	}
	return g
}

// attachProblem is an attach refused before anything was sent to the JVM.
type attachProblem struct {
	code, text string
}

func (p *attachProblem) Error() string { return p.text }

// The sentences of the refusals.
const (
	needsSignalText = "No attach socket is open in this JVM, and opening one sends it SIGQUIT, which this cluster " +
		"does not allow (Runtime Inspector › JVM attach signal)."
	confirmSignalText = "No attach socket is open in this JVM: opening one sends it SIGQUIT once, which it absorbs."
	reducedText       = "The JVM does not catch SIGQUIT (-Xrs): the attach signal would end it."
	tmpText           = "The JVM's /tmp cannot take the attach's trigger file."
	uidText           = "The attach runs as another user than the JVM's, and HotSpot refuses it."
	noJattachText     = "The tools image has no jattach."
	notJVMText        = "This process is not a JVM: nothing is attached to it."
	j9ClosedText      = "This OpenJ9 JVM has no attach API open (-Dcom.ibm.tools.attach.enable=no, or not started yet): " +
		"attaching would signal it."
	unreadText = "What decides the attach could not be read in this container: read it from a tool container."
	busyText   = "A signal to this JVM is already on its way."
)

// decideWay is the way to attach, or the refusal, from what the guard read.
// signalAllowed is the cluster's setting; confirmed, the person's word.
//
// OpenJ9 is reached without a signal only through its attachInfo; one without
// it is refused, whatever the setting. A process neither mapping a JVM nor
// holding an attach socket is refused, so a Go program, which SIGQUIT ends,
// is never signalled. The signal goes only once the flags could be searched.
func decideWay(g guard, signalAllowed, confirmed bool) (way, error) {
	switch {
	case g.disabled:
		return "", &attachProblem{CodeAttachDisabled, attachDisabledText}
	case g.uid != "" && g.me != "" && g.uid != g.me && g.me != "0":
		return "", &attachProblem{CodeUIDMismatch, uidText}
	case g.j9 && g.j9attach:
		return wayJ9, nil
	case g.j9:
		return "", &attachProblem{CodeAttachDisabled, j9ClosedText}
	case g.socket:
		return wayJ1, nil
	case g.maps && !g.hotspot:
		return "", &attachProblem{CodeNoJVM, notJVMText}
	case g.sigKnown && !g.sigQuit:
		return "", &attachProblem{CodeReducedSignals, reducedText}
	case !signalAllowed:
		return "", &attachProblem{CodeAttachNeedsSignal, needsSignalText}
	case !confirmed:
		return "", &attachProblem{CodeConfirmSignal, confirmSignalText}
	case !g.sigKnown:
		// Whether it catches SIGQUIT could not be read: not sent.
		return "", &attachProblem{CodeReducedSignals, "Whether the JVM catches SIGQUIT could not be read, so the attach signal is not sent."}
	case !g.flags || !g.hotspot:
		// -XX:+DisableAttachMechanism, or what the process is, could not be
		// read: a tool container can.
		return "", &attachProblem{CodeNeedsTools, unreadText}
	case !g.tmpW:
		return "", &attachProblem{CodeTmpNotWritable, tmpText}
	}
	return wayJ2, nil
}

// writeAttachProblem answers an attach refused before anything was sent.
func writeAttachProblem(w http.ResponseWriter, p *attachProblem) {
	status := http.StatusUnprocessableEntity
	switch p.code {
	case CodeConfirmSignal, CodeAttachBusy, CodeNeedsTools:
		status = http.StatusConflict
	}
	writeProblem(w, status, p.code, p.text, nil)
}

// asAttachProblem is err's refusal, or nil.
func asAttachProblem(err error) *attachProblem {
	var p *attachProblem
	if errors.As(err, &p) {
		return p
	}
	return nil
}

// jattachHeader is the lines jattach prints before the JVM's answer.
var jattachHeader = [][]byte{[]byte("Connected to remote JVM"), []byte("JVM response code = ")}

// fromJattach is jattach's result read as jcmd's: its own lines dropped, and
// a JVM's non-zero response code kept as the exit code.
func fromJattach(res extension.ExecResult) extension.ExecResult {
	out := res.Stdout
	for {
		line, rest, found := bytes.Cut(out, []byte("\n"))
		trimmed := bytes.TrimRight(line, "\r")
		header := false
		for _, h := range jattachHeader {
			if bytes.HasPrefix(trimmed, h) {
				header = true
				if bytes.Equal(h, jattachHeader[1]) {
					if code, err := strconv.Atoi(string(bytes.TrimPrefix(trimmed, h))); err == nil && code != 0 && res.ExitCode == 0 {
						res.ExitCode = code
					}
				}
			}
		}
		if !header || !found {
			if header {
				out = nil
			}
			break
		}
		out = rest
	}
	res.Stdout = out
	return res
}

// jattachArgv turns a jcmd argv - `[env -u …] jcmd <pid> <command> <args…>` -
// into the tool container's: jattachScript with the pid, the JVM's own pid,
// the way, and the same command words. Anything else is refused.
func jattachArgv(cmd []string, nspid int, w way) ([]string, error) {
	i := -1
	for j, word := range cmd {
		if word == "jcmd" {
			i = j
			break
		}
	}
	if i < 0 || len(cmd) < i+3 {
		return nil, errors.New("not a jcmd command")
	}
	pid, err := strconv.Atoi(cmd[i+1])
	if err != nil || pid <= 0 {
		return nil, errors.New("not a jcmd command to a process")
	}
	if nspid <= 0 {
		nspid = pid
	}
	argv := []string{"sh", "-c", jattachScript, "sh", strconv.Itoa(pid), strconv.Itoa(nspid), string(w)}
	return append(argv, cmd[i+2:]...), nil
}

// attachPID is the pid a jcmd argv attaches to, or 0 for one that does not
// attach (`jcmd -l`).
func attachPID(cmd []string) int {
	for j, word := range cmd {
		if word == "jcmd" && j+1 < len(cmd) {
			pid, err := strconv.Atoi(cmd[j+1])
			if err == nil && pid > 0 {
				return pid
			}
			return 0
		}
	}
	return 0
}
