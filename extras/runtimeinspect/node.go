package runtimeinspect

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/gorilla/websocket"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/util/validation"

	"github.com/thonicdev/kubetower/extension"
	"github.com/thonicdev/kubetower/safego"
)

// Node.js's diagnostics, through its inspector (the Chrome DevTools Protocol)
// reached by a tunnel to the pod (extension.PodForwarder).
//
// **Opening the inspector is the one act here that changes the process**, and
// it is confirmed, and it stays: the inspector listens on the pod's loopback
// until the process restarts, and anyone who reaches that port can run code in
// the process. It is opened the way `node inspect -p` does,
// `process._debugProcess(pid)` (SIGUSR1), by a fixed script run with
// Host.Exec - reviewed as `create pods/exec` and recorded. A process started
// with `--disable-sigusr1` refuses it. **No SIGUSR2 is ever sent**: without
// `--report-on-signal` it ends the process.
//
// Once open, three reads, each a fixed DevTools method:
//
//   - a heap snapshot (`HeapProfiler.takeHeapSnapshot`), confirmed: it stops
//     the process while it is written and can double its memory;
//   - a CPU profile (`Profiler.start`, `Profiler.stop`) of 10, 30 or 60 s,
//     copied to the response as it is read;
//   - the diagnostic report (`process.report.getReport()` through
//     `Runtime.evaluate` of a fixed expression), at most 32 MiB, its
//     secret-looking environment values masked.
//
// What the console holds of those messages is bounded (nodebudget.go).
//
// No expression comes from the client.

// nodeDefaultInspectPort is the inspector's port when nothing sets another.
const nodeDefaultInspectPort = 9229

// The codes these routes add.
const (
	CodeNotNode           = "not_node"
	CodeNoNode            = "no_node"
	CodeSigusr1Disabled   = "sigusr1_disabled"
	CodeInspectorClosed   = "inspector_closed"
	CodeInspectorRefused  = "inspector_refused"
	CodeInspectorFailed   = "inspector_failed"
	CodeChooseProcess     = "choose_process"
	CodeNoNodeProcess     = "no_node_process"
	CodeBadInspectorQuery = "bad_inspector_query"
	// CodeInspectorExposed: the process would open its inspector on an
	// address beyond the pod's loopback, so it is not opened.
	CodeInspectorExposed = "inspector_exposed"
	// CodeInspectorUnread: the process's command line or environment cannot
	// be read, so where its inspector would listen is unknown.
	CodeInspectorUnread = "inspector_unread"
)

// nodeOpenScript opens the inspector of the one Node.js process of the
// container, or of the pid its first argument names among them, and says
// what it did as one JSON line. A process is Node.js by its name (comm) or,
// when it set process.title (Next.js's next-server), by its executable -
// except a package manager's (npm start, npx, pnpm, yarn), which runs on
// node too and only launches the application. It reads /proc and calls
// process._debugProcess; it sends nothing else.
//
// **Before the signal it reads where the inspector could listen**: SIGUSR1
// opens it on the host of the process's own `--inspect*` options (`_` and `-`
// alike in their names, as Node reads them), from its command line and from
// the first NODE_OPTIONS of its environment (an image's `ENV` included, which
// the spec does not show), split by Node's own quoting rules. Every host named
// anywhere, the application's own arguments included, must be loopback: a
// host that is not would open an unauthenticated debugger to anything that
// reaches the pod, so the script says `exposed` and signals nothing. A command
// line or environment it cannot read, an unterminated quote, or a command line
// the process rewrote (process.title: its first word no longer names the
// executable, or its words are blanked, so its options are gone) or one
// started with `--title` (which can rewrite it to any length) says
// `retitled`, and an `--env-file`, whose NODE_OPTIONS Node reads but the
// script does not, says `envfile`; neither signals.
const nodeOpenScript = `const fs=require('fs');` +
	`const self=process.pid,parent=process.ppid,want=Number(process.argv[1]||0);` +
	`const pids=fs.readdirSync('/proc').filter(d=>/^[0-9]+$/.test(d)).map(Number)` +
	`.filter(p=>p!==self&&p!==parent).filter(p=>{const n=x=>x==='node'||x==='nodejs';let c='';` +
	`try{c=fs.readFileSync('/proc/'+p+'/comm','utf8').trim()}catch(e){}` +
	`if(n(c))return true;if(/^(npm|npx|pnpm|yarn)( |$)/.test(c))return false;` +
	`try{return n(require('path').basename(fs.readlinkSync('/proc/'+p+'/exe')))}catch(e){return false}});` +
	`const pick=want?(pids.includes(want)?want:0):(pids.length===1?pids[0]:0);` +
	`if(!pick){console.log(JSON.stringify({state:'choose',pids}));process.exit(0)}` +
	`const hostOf=v=>{const b=/^\[([^\]]*)\](:[0-9]*)?$/.exec(v);if(b)return b[1];const i=v.lastIndexOf(':');` +
	`if(i>=0)return v.slice(0,i);return /^[0-9]+$/.test(v)?null:v};` +
	`const norm=t=>{if(!t.startsWith('--'))return t;const i=t.indexOf('=');` +
	`return i<0?t.replace(/_/g,'-'):t.slice(0,i).replace(/_/g,'-')+t.slice(i)};` +
	`const hosts=t=>{const h=[];for(let i=0;i<t.length;i++){` +
	`const m=/^--(inspect|inspect-brk|inspect-brk-node|inspect-wait|inspect-port|debug-port)(?:=(.*))?$/.exec(norm(t[i]));` +
	`if(!m)continue;let v=m[2];if(v===undefined&&/port$/.test(m[1])&&i+1<t.length)v=t[++i];if(!v)continue;` +
	`const x=hostOf(v);if(x!==null)h.push(x)}return h};` +
	`const split=s=>{const o=[];let c='',q=false;for(let i=0;i<s.length;i++){const k=s[i];` +
	`if(q){if(k==='\\'&&i+1<s.length)c+=s[++i];else if(k==='"')q=false;else c+=k}` +
	`else if(k==='"')q=true;else if(k===' '){if(c!==''){o.push(c);c=''}}else c+=k}` +
	`if(q)return null;if(c!=='')o.push(c);return o};` +
	`const no=s=>{console.log(JSON.stringify(Object.assign({state:s.state,pid:pick},s)));process.exit(0)};` +
	`let cmd,env;try{cmd=fs.readFileSync('/proc/'+pick+'/cmdline','utf8').split('\0');` +
	`env=fs.readFileSync('/proc/'+pick+'/environ','utf8').split('\0')}catch(e){no({state:'unread'})}` +
	`const base=x=>require('path').basename(x||'');let exe='';try{exe=fs.readlinkSync('/proc/'+pick+'/exe')}catch(e){}` +
	`if(cmd[cmd.length-1]==='')cmd.pop();` +
	`if(!cmd.length||cmd.includes('')||!(/^nodejs?$/.test(base(cmd[0]))||(exe&&base(cmd[0])===base(exe))))` +
	`no({state:'retitled'});` +
	`const first=env.find(e=>e.startsWith('NODE_OPTIONS='));const opts=first===undefined?[]:split(first.slice(13));` +
	`if(opts===null)no({state:'unread'});` +
	`const elsewhere=/^--(env-file|env-file-if-exists|experimental-config-file|experimental-default-config-file)(=|$)/;` +
	`if(cmd.concat(opts).some(t=>elsewhere.test(norm(t))))no({state:'envfile'});` +
	`if(cmd.concat(opts).some(t=>/^--title(=|$)/.test(norm(t))))no({state:'retitled'});` +
	`const bad=hosts(cmd).concat(hosts(opts)).find(h=>!/^(127\.[0-9]+\.[0-9]+\.[0-9]+|localhost|::1)$/i.test(h));` +
	`if(bad!==undefined)no({state:'exposed',host:bad});` +
	`process._debugProcess(pick);console.log(JSON.stringify({state:'signalled',pid:pick}));`

// nodeLaunchers are the ways the script is started, tried in turn while the
// program is missing: without NODE_OPTIONS (an `--inspect` there would make
// the helper open an inspector of its own, a `--require` would load the
// application's hooks), then `node` as is, then distroless's path.
var nodeLaunchers = [][]string{
	{"env", "-u", "NODE_OPTIONS", "node"},
	{"node"},
	{"/nodejs/bin/node"},
}

// nodeOpenArgv is the argv of launcher with the script, and the pid when one
// was chosen.
func nodeOpenArgv(launcher []string, pid int) []string {
	argv := append(append([]string{}, launcher...), "-e", nodeOpenScript)
	if pid > 0 {
		argv = append(argv, strconv.Itoa(pid))
	}
	return argv
}

// nodeFlags is what the spec says about the inspector: the port it listens
// on and what set it, whether the process starts with it open, and whether
// SIGUSR1 is disabled.
type nodeFlags struct {
	// host is the address the inspector would listen on; empty is the
	// default, 127.0.0.1.
	host string
	// exposed is the first host beyond loopback any option names, wherever
	// it is: Node takes the last, but a check that refuses on any cannot be
	// misled about which one is last.
	exposed string
	// envFile: the process starts with --env-file or a config file, which
	// may set options the spec does not show.
	envFile   bool
	port      int
	source    string
	started   bool
	noSigusr1 bool
}

func readNodeFlags(c corev1.Container) nodeFlags {
	f := nodeFlags{port: nodeDefaultInspectPort, source: "default"}
	read := func(tokens []string, source string) {
		for i := 0; i < len(tokens); i++ {
			name, value, hasValue := strings.Cut(tokens[i], "=")
			if strings.HasPrefix(name, "--") {
				// Node reads `_` and `-` alike in an option's name.
				name = strings.ReplaceAll(name, "_", "-")
			}
			switch name {
			case "--inspect", "--inspect-brk", "--inspect-brk-node", "--inspect-wait":
				f.started = true
				if value != "" {
					f.setPort(value, source)
				}
			case "--inspect-port", "--debug-port":
				if !hasValue && i+1 < len(tokens) {
					i++
					value = tokens[i]
				}
				if value != "" {
					f.setPort(value, source)
				}
			case "--disable-sigusr1":
				f.noSigusr1 = true
			case "--env-file", "--env-file-if-exists", "--experimental-config-file", "--experimental-default-config-file":
				f.envFile = true
			}
		}
	}
	// NODE_OPTIONS first and the command line after it, as Node applies
	// them: the command line's value wins. Only the first NODE_OPTIONS, the
	// one the process reads.
	for _, e := range c.Env {
		if e.Name == "NODE_OPTIONS" {
			tokens, ok := splitNodeOptions(e.Value)
			if !ok {
				// Node refuses to start on it; nothing here is opened.
				f.exposed = "an unterminated quote in NODE_OPTIONS"
			}
			read(tokens, "env")
			break
		}
	}
	read(commandLine(c), "command")
	return f
}

// splitNodeOptions splits NODE_OPTIONS as Node does: on spaces only, a
// double-quoted string kept whole with `\` escaping the next character in
// it. False for an unterminated quote.
func splitNodeOptions(value string) ([]string, bool) {
	var out []string
	var word strings.Builder
	quoted := false
	for i := 0; i < len(value); i++ {
		c := value[i]
		switch {
		case quoted && c == '\\' && i+1 < len(value):
			i++
			word.WriteByte(value[i])
		case quoted && c == '"':
			quoted = false
		case quoted:
			word.WriteByte(c)
		case c == '"':
			quoted = true
		case c == ' ':
			// An empty word, `""`, is no word: Node drops it.
			if word.Len() > 0 {
				out = append(out, word.String())
				word.Reset()
			}
		default:
			word.WriteByte(c)
		}
	}
	if quoted {
		return out, false
	}
	if word.Len() > 0 {
		out = append(out, word.String())
	}
	return out, true
}

// setPort reads `9230`, `0.0.0.0:9230`, `[::1]:9230` or a host alone, as
// Node.js does: the host is kept as well as the port.
func (f *nodeFlags) setPort(value, source string) {
	host, port := "", value
	if i := strings.LastIndex(value, ":"); i >= 0 && !strings.HasSuffix(value, "]") {
		host, port = value[:i], value[i+1:]
	} else if _, err := strconv.Atoi(value); err != nil {
		host, port = value, ""
	}
	host = strings.TrimSuffix(strings.TrimPrefix(host, "["), "]")
	if host != "" {
		f.host = host
		if f.exposed == "" && !loopbackHost(host) {
			f.exposed = value
		}
	}
	if n, err := strconv.Atoi(port); err == nil && n > 0 && n < 65536 {
		f.port, f.source = n, source
	}
}

// address is where the inspector would listen, `host:port`.
func (f nodeFlags) address() string {
	host := f.host
	if host == "" {
		host = "127.0.0.1"
	}
	return net.JoinHostPort(host, strconv.Itoa(f.port))
}

// loopbackHost is whether host is the pod's own loopback, the only place an
// inspector is opened on.
func loopbackHost(host string) bool {
	if host == "" || strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// nodeAnswer is `POST …/node`.
type nodeAnswer struct {
	// Address is where the inspector listens or would: `host:port`.
	Address string `json:"address"`
	Port    int    `json:"port"`
	// Source is what set the port: `command`, `env` or `default`.
	Source string `json:"source"`
	// Started is the process started with `--inspect`.
	Started bool `json:"started"`
	// Sigusr1Disabled is `--disable-sigusr1`: the inspector cannot be opened.
	Sigusr1Disabled bool `json:"sigusr1Disabled"`
	// Open is whether the inspector answered.
	Open bool `json:"open"`
	// Detail is why not, one line.
	Detail string `json:"detail,omitempty"`
	// Pid is the process just signalled, on the open route's answer.
	Pid int `json:"pid,omitempty"`
}

// nodeTarget is the Node.js container a route names.
type nodeTarget struct {
	target
	flags nodeFlags
}

func resolveNode(w http.ResponseWriter, r *http.Request, h extension.Host) (nodeTarget, bool) {
	t := target{cluster: r.PathValue("cluster"), namespace: r.PathValue("namespace"), name: r.PathValue("name"),
		container: r.PathValue("container")}
	if len(validation.IsDNS1123Label(t.container)) > 0 {
		writeProblem(w, http.StatusBadRequest, CodeBadRequest, quote(t.container)+" is not a container name.", nil)
		return nodeTarget{}, false
	}
	p, ok := lookupPod(w, r, h, t.cluster, t.namespace, t.name)
	if !ok {
		return nodeTarget{}, false
	}
	found := false
	for _, c := range append(append([]corev1.Container(nil), p.Spec.Containers...), p.Spec.InitContainers...) {
		if c.Name == t.container {
			t.spec, found = c, true
			break
		}
	}
	if !found {
		writeProblem(w, http.StatusNotFound, CodeUnknownContainer, "The pod has no container "+quote(t.container)+".", nil)
		return nodeTarget{}, false
	}
	if detect(t.spec, annotatedRuntimes(p.Annotations, p.Spec.Containers)).runtime != runtimeNode {
		writeProblem(w, http.StatusUnprocessableEntity, CodeNotNode,
			"Nothing in the spec says "+quote(t.container)+" runs Node.js; "+AnnotationRuntime+" can say so.", nil)
		return nodeTarget{}, false
	}
	return nodeTarget{target: t, flags: readNodeFlags(t.spec)}, true
}

// inspectorTarget is one entry of the inspector's `/json/list`.
type inspectorTarget struct {
	Type string `json:"type"`
	URL  string `json:"webSocketDebuggerUrl"`
}

// inspectorList asks `/json/list` through tunnel: the process's debugging
// targets, or why there are none.
func inspectorList(ctx context.Context, tunnel extension.Tunnel) ([]inspectorTarget, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+tunnel.Addr+"/json/list", nil)
	if err != nil {
		return nil, err
	}
	client := &http.Client{Transport: &http.Transport{DisableKeepAlives: true}}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("/json/list answered %s", resp.Status)
	}
	var targets []inspectorTarget
	if err := json.NewDecoder(io.LimitReader(resp.Body, inspectorListLimit)).Decode(&targets); err != nil {
		return nil, fmt.Errorf("/json/list is not the inspector's: %w", err)
	}
	if len(targets) == 0 {
		return nil, errors.New("the inspector lists no target")
	}
	return targets, nil
}

func (JVM) nodeState(h extension.Host) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n, ok := resolveNode(w, r, h)
		if !ok {
			return
		}
		answer := nodeAnswer{Address: n.flags.address(), Port: n.flags.port, Source: n.flags.source, Started: n.flags.started,
			Sigusr1Disabled: n.flags.noSigusr1}
		tunnel, ok := tunnelTo(w, r, h, n.cluster, n.namespace, n.name, n.flags.port)
		if !ok {
			return
		}
		defer tunnel.Stop()
		ctx, cancel := context.WithTimeout(r.Context(), pprofProbeBudget)
		defer cancel()
		if _, err := inspectorList(ctx, tunnel); err != nil {
			answer.Detail = firstLine(err.Error())
		} else {
			answer.Open = true
		}
		writeJSON(w, http.StatusOK, answer)
	})
}

// nodeOpenBudget is how long the inspector is waited for once signalled.
const nodeOpenBudget = 5 * time.Second

func (JVM) nodeOpen(h extension.Host) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("confirm") != h.ConfirmToken(r) {
			writeProblem(w, http.StatusBadRequest, CodeNotConfirmed, "The inspector is opened only once it is confirmed.", nil)
			return
		}
		pid := 0
		if raw := r.URL.Query().Get("pid"); raw != "" {
			n, err := strconv.Atoi(raw)
			if err != nil || n <= 0 {
				writeProblem(w, http.StatusBadRequest, CodeBadInspectorQuery, quote(raw)+" is not a process id.", nil)
				return
			}
			pid = n
		}
		n, ok := resolveNode(w, r, h)
		if !ok {
			return
		}
		if n.flags.noSigusr1 {
			writeProblem(w, http.StatusUnprocessableEntity, CodeSigusr1Disabled,
				"The process starts with --disable-sigusr1, so its inspector cannot be opened.", nil)
			return
		}
		if n.flags.envFile {
			writeProblem(w, http.StatusUnprocessableEntity, CodeInspectorUnread,
				"The process starts with --env-file or a config file, which is not read here, so where its inspector "+
					"would listen is unknown and it is not opened.", nil)
			return
		}
		if n.flags.exposed != "" {
			writeProblem(w, http.StatusUnprocessableEntity, CodeInspectorExposed,
				"The inspector could listen on "+n.flags.exposed+", beyond the pod's loopback, so it is not opened.", nil)
			return
		}
		var res extension.ExecResult
		var err error
		for _, launcher := range nodeLaunchers {
			res, err = h.Exec(r, n.cluster, extension.ExecQuery{Namespace: n.namespace, Pod: n.name, Container: n.container,
				Command: nodeOpenArgv(launcher, pid)})
			// env present with no node on its PATH exits 127 rather than
			// failing to start: the next launcher is tried as well.
			if err == nil && res.ExitCode == 127 {
				err = extension.ErrNoSuchCommand
			}
			if !errors.Is(err, extension.ErrNoSuchCommand) {
				break
			}
		}
		if errors.Is(err, extension.ErrNoSuchCommand) {
			writeProblem(w, http.StatusUnprocessableEntity, CodeNoNode, "There is no node program in this container to open its inspector with.", nil)
			return
		}
		if err != nil {
			writeNodeExecFailure(w, n.cluster, err)
			return
		}
		var said struct {
			State string `json:"state"`
			Pid   int    `json:"pid"`
			Pids  []int  `json:"pids"`
			Host  string `json:"host"`
		}
		if res.ExitCode != 0 || json.Unmarshal([]byte(strings.TrimSpace(string(res.Stdout))), &said) != nil {
			writeProblem(w, http.StatusBadGateway, CodeInspectorFailed, "The inspector could not be opened.",
				errors.New(firstLine(strings.TrimSpace(string(res.Stderr)+" "+string(res.Stdout)))))
			return
		}
		// A chosen pid the script did not find has exited: said in one line,
		// with the processes left to choose from when there are any.
		if said.State == "choose" && len(said.Pids) == 0 {
			message := "No Node.js process was found in this container."
			if pid != 0 {
				message = "Process " + strconv.Itoa(pid) + " is no longer running, and no other Node.js process was found in this container."
			}
			writeProblem(w, http.StatusUnprocessableEntity, CodeNoNodeProcess, message, nil)
			return
		}
		switch said.State {
		case "exposed":
			writeProblem(w, http.StatusUnprocessableEntity, CodeInspectorExposed,
				"Process "+strconv.Itoa(said.Pid)+"'s inspector would listen on "+quote(said.Host)+
					", beyond the pod's loopback, so it is not opened.", nil)
			return
		case "envfile":
			writeProblem(w, http.StatusUnprocessableEntity, CodeInspectorUnread,
				"Process "+strconv.Itoa(said.Pid)+" starts with --env-file or a config file, which is not read here, so "+
					"where its inspector would listen is unknown and it is not opened.", nil)
			return
		case "retitled":
			writeProblem(w, http.StatusUnprocessableEntity, CodeInspectorUnread,
				"Process "+strconv.Itoa(said.Pid)+" rewrote its command line (process.title), so where its "+
					"inspector would listen is unknown and it is not opened.", nil)
			return
		case "unread":
			writeProblem(w, http.StatusUnprocessableEntity, CodeInspectorUnread,
				"Process "+strconv.Itoa(said.Pid)+"'s command line and environment cannot be read, so where its "+
					"inspector would listen is unknown and it is not opened.", nil)
			return
		case "signalled", "choose":
		default:
			writeProblem(w, http.StatusBadGateway, CodeInspectorFailed, "The inspector could not be opened.",
				errors.New("unexpected answer "+quote(said.State)))
			return
		}
		if said.State == "choose" {
			message := "Choose the Node.js process whose inspector to open."
			if pid != 0 {
				message = "Process " + strconv.Itoa(pid) + " is no longer running: choose another."
			}
			writeJSON(w, http.StatusConflict, map[string]any{"code": CodeChooseProcess, "pids": said.Pids,
				"message": message})
			return
		}
		tunnel, ok := tunnelTo(w, r, h, n.cluster, n.namespace, n.name, n.flags.port)
		if !ok {
			return
		}
		defer tunnel.Stop()
		deadline := time.Now().Add(nodeOpenBudget)
		var last error
		for {
			ctx, cancel := context.WithTimeout(r.Context(), time.Second)
			_, last = inspectorList(ctx, tunnel)
			cancel()
			if last == nil || time.Now().After(deadline) || r.Context().Err() != nil {
				break
			}
			time.Sleep(250 * time.Millisecond)
		}
		if last != nil {
			writeProblem(w, http.StatusUnprocessableEntity, CodeInspectorRefused,
				"Process "+strconv.Itoa(said.Pid)+" was signalled and its inspector did not answer on port "+
					strconv.Itoa(n.flags.port)+".", last)
			return
		}
		writeJSON(w, http.StatusOK, nodeAnswer{Address: n.flags.address(), Port: n.flags.port, Source: n.flags.source, Started: n.flags.started,
			Open: true, Pid: said.Pid})
	})
}

// --- the DevTools protocol -------------------------------------------------------

// cdp is one DevTools session over a WebSocket.
type cdp struct {
	conn *websocket.Conn
	// person is whose share of nodeBudget the session's reads take from
	// (extension.Person; empty for a request with no session).
	person string
	next   int
	// held is what the answers read so far took from nodeBudget, given
	// back on close.
	held []*counted
}

// cdpMessage is a command's answer or an event.
type cdpMessage struct {
	ID     int             `json:"id"`
	Method string          `json:"method"`
	Params json.RawMessage `json:"params"`
	Result json.RawMessage `json:"result"`
	Error  *struct {
		Message string `json:"message"`
	} `json:"error"`
}

// inspectorListLimit bounds the inspector's /json/list.
var inspectorListLimit int64 = 1 << 20

// dialInspector opens a session with the first Node.js target the inspector
// lists, through tunnel.
func dialInspector(ctx context.Context, tunnel extension.Tunnel) (*cdp, error) {
	targets, err := inspectorList(ctx, tunnel)
	if err != nil {
		return nil, err
	}
	target := targets[0]
	for _, t := range targets {
		if t.Type == "node" {
			target = t
			break
		}
	}
	u, err := url.Parse(target.URL)
	if err != nil || u.Scheme != "ws" {
		return nil, fmt.Errorf("the inspector's target %q is not a WebSocket address", target.URL)
	}
	u.Host = tunnel.Addr
	conn, _, err := websocket.DefaultDialer.DialContext(ctx, u.String(), nil)
	if err != nil {
		return nil, err
	}
	conn.SetReadLimit(cdpReadLimit)
	return &cdp{conn: conn}, nil
}

func (c *cdp) close() {
	_ = c.conn.Close()
	for _, h := range c.held {
		h.release()
	}
	c.held = nil
}

// call sends method and reads its answer with read: held (the answer whole)
// or streamed (one field of it, copied out as it is read).
func (c *cdp) call(ctx context.Context, method string, params any, read answerReader) (json.RawMessage, error) {
	c.next++
	id := c.next
	if deadline, ok := ctx.Deadline(); ok {
		_ = c.conn.SetWriteDeadline(deadline)
	}
	// The read ends when ctx does, deadline or cancel. Through safego:
	// context.AfterFunc runs this on a goroutine of its own.
	stop := context.AfterFunc(ctx, func() {
		_ = safego.Call("node inspector: ending a read as its request ends", func() error {
			return c.conn.SetReadDeadline(time.Now())
		})
	})
	defer stop()
	if err := c.conn.WriteJSON(map[string]any{"id": id, "method": method, "params": params}); err != nil {
		return nil, err
	}
	return read(c, id, method)
}

// answerReader reads the answer to the command id.
type answerReader func(c *cdp, id int, method string) (json.RawMessage, error)

// held reads the answer whole, handing every event that arrives meanwhile to
// onEvent.
func held(onEvent func(cdpMessage) error) answerReader {
	return func(c *cdp, id int, method string) (json.RawMessage, error) {
		for {
			var m cdpMessage
			in, err := c.readHeld(&m)
			if err != nil {
				return nil, err
			}
			if m.ID == id {
				// The answer is the caller's to use until the session closes.
				c.held = append(c.held, in)
				if m.Error != nil {
					return nil, fmt.Errorf("%s: %s", method, m.Error.Message)
				}
				return m.Result, nil
			}
			if m.Method != "" && onEvent != nil {
				err = onEvent(m)
			}
			in.release()
			if err != nil {
				return nil, err
			}
		}
	}
}

// The reads, by the route's last segment.
var nodeReads = map[string]bool{"heapsnapshot": true, "profile": true, "report": true}

// nodeProfileSeconds are the CPU profile's durations, in nodeProfileSecond
// (a second; shorter in the tests).
var (
	nodeProfileSeconds = []int{10, 30, 60}
	nodeProfileSecond  = time.Second
)

var (
	// nodeSnapshotLimit is the most bytes a heap snapshot download carries.
	nodeSnapshotLimit int64 = 1 << 30
	// nodeSnapshotBudget bounds a heap snapshot.
	nodeSnapshotBudget = 5 * time.Minute
)

// nodeReportExpression is the one expression evaluated in the process.
const nodeReportExpression = "JSON.stringify(process.report.getReport())"

func (JVM) nodeRead(h extension.Host) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		what := r.PathValue("read")
		if !nodeReads[what] {
			writeProblem(w, http.StatusBadRequest, CodeBadInspectorQuery, quote(what)+" is not a read this page makes.", nil)
			return
		}
		seconds := 0
		switch what {
		case "heapsnapshot":
			if r.URL.Query().Get("confirm") != h.ConfirmToken(r) {
				writeProblem(w, http.StatusBadRequest, CodeNotConfirmed, "A heap snapshot is taken only once it is confirmed.", nil)
				return
			}
		case "profile":
			n, err := strconv.Atoi(r.URL.Query().Get("seconds"))
			if err != nil || !contains(nodeProfileSeconds, n) {
				writeProblem(w, http.StatusBadRequest, CodeBadInspectorQuery, fmt.Sprintf("seconds is one of %v.", nodeProfileSeconds), nil)
				return
			}
			seconds = n
		}
		n, ok := resolveNode(w, r, h)
		if !ok {
			return
		}
		tunnel, ok := tunnelTo(w, r, h, n.cluster, n.namespace, n.name, n.flags.port)
		if !ok {
			return
		}
		defer tunnel.Stop()
		budget := pprofProbeBudget + time.Duration(seconds)*time.Second
		if what == "heapsnapshot" {
			budget = nodeSnapshotBudget
		}
		ctx, cancel := context.WithTimeout(r.Context(), budget)
		defer cancel()
		session, err := dialInspector(ctx, tunnel)
		if err != nil {
			writeProblem(w, http.StatusUnprocessableEntity, CodeInspectorClosed,
				"The inspector does not answer on port "+strconv.Itoa(n.flags.port)+": open it first.", err)
			return
		}
		defer session.close()
		session.person, _ = extension.Person(r)
		filename := n.name + "-" + n.container + "-" + time.Now().UTC().Format("20060102-150405")
		switch what {
		case "heapsnapshot":
			nodeSnapshot(ctx, w, session, filename+".heapsnapshot")
		case "profile":
			nodeProfile(ctx, w, session, seconds, filename+".cpuprofile")
		case "report":
			nodeReport(ctx, w, session)
		}
	})
}

func attachment(w http.ResponseWriter, filename string) {
	hd := w.Header()
	hd.Set("Content-Type", "application/octet-stream")
	hd.Set("Content-Disposition", `attachment; filename="`+filename+`"`)
	hd.Set("Cache-Control", "no-store")
	hd.Set("X-Content-Type-Options", "nosniff")
}

// nodeSnapshot streams the snapshot's chunks as they arrive. A failure
// before the first byte is a problem; past it the response is ended broken,
// so the browser fails the download rather than save a cut snapshot that
// DevTools cannot load. An empty chunk writes nothing, so it commits no 200,
// and a snapshot that ends with no byte at all is a problem too.
func nodeSnapshot(ctx context.Context, w http.ResponseWriter, session *cdp, filename string) {
	written := int64(0)
	_, err := session.call(ctx, "HeapProfiler.takeHeapSnapshot", map[string]any{"reportProgress": false},
		held(func(m cdpMessage) error {
			if m.Method != "HeapProfiler.addHeapSnapshotChunk" {
				return nil
			}
			var p struct {
				Chunk string `json:"chunk"`
			}
			if err := json.Unmarshal(m.Params, &p); err != nil {
				return err
			}
			if p.Chunk == "" {
				return nil
			}
			if written+int64(len(p.Chunk)) > nodeSnapshotLimit {
				return fmt.Errorf("the heap snapshot is larger than %d bytes", nodeSnapshotLimit)
			}
			if written == 0 {
				attachment(w, filename)
			}
			n, err := io.WriteString(w, p.Chunk)
			written += int64(n)
			return err
		}))
	switch {
	case err == nil && written > 0:
	case err == nil:
		writeProblem(w, http.StatusBadGateway, CodeInspectorFailed, "The heap snapshot came back empty.", nil)
	case written == 0 && messageRefused(w, "A heap snapshot chunk", cdpReadLimit, err):
	case written == 0:
		writeProblem(w, http.StatusBadGateway, CodeInspectorFailed, "The heap snapshot could not be taken.", err)
	default:
		panic(http.ErrAbortHandler)
	}
}

func nodeProfile(ctx context.Context, w http.ResponseWriter, session *cdp, seconds int, filename string) {
	for _, method := range []string{"Profiler.enable", "Profiler.start"} {
		if _, err := session.call(ctx, method, map[string]any{}, held(nil)); err != nil {
			writeProblem(w, http.StatusBadGateway, CodeInspectorFailed, "The CPU profile could not be started.", err)
			return
		}
	}
	select {
	case <-ctx.Done():
		return
	case <-time.After(time.Duration(seconds) * nodeProfileSecond):
	}
	// The profile is copied to the response as it is read, never held: a
	// failure before its first byte is a problem, past it the response is
	// ended broken, as a cut heap snapshot's is.
	var written int64
	_, err := session.call(ctx, "Profiler.stop", map[string]any{}, streamed("profile", func() io.Writer {
		attachment(w, filename)
		return w
	}, &written))
	switch {
	case err == nil && written > 0:
	case written > 0:
		panic(http.ErrAbortHandler)
	case err == nil:
		writeProblem(w, http.StatusBadGateway, CodeInspectorFailed, "The CPU profile came back empty.", nil)
	case messageRefused(w, "The CPU profile", nodeProfileLimit, err):
	default:
		writeProblem(w, http.StatusBadGateway, CodeInspectorFailed, "The CPU profile could not be read.", err)
	}
}

// nodeReportAnswer is the diagnostic report, its environment masked.
type nodeReportAnswer struct {
	Report map[string]any `json:"report"`
	// Masked is how many environment values and command-line values were
	// hidden.
	Masked int `json:"masked"`
}

func nodeReport(ctx context.Context, w http.ResponseWriter, session *cdp) {
	result, err := session.call(ctx, "Runtime.evaluate", map[string]any{"expression": nodeReportExpression, "returnByValue": true}, held(nil))
	if messageRefused(w, "The diagnostic report", cdpReadLimit, err) {
		return
	}
	if err != nil {
		writeProblem(w, http.StatusBadGateway, CodeInspectorFailed, "The diagnostic report could not be read.", err)
		return
	}
	var evaluated struct {
		Result struct {
			Value string `json:"value"`
		} `json:"result"`
		Exception json.RawMessage `json:"exceptionDetails"`
	}
	if err := json.Unmarshal(result, &evaluated); err != nil || len(evaluated.Exception) > 0 {
		writeProblem(w, http.StatusBadGateway, CodeInspectorFailed, "The process could not write its diagnostic report.", err)
		return
	}
	var report map[string]any
	if err := json.Unmarshal([]byte(evaluated.Result.Value), &report); err != nil {
		writeProblem(w, http.StatusBadGateway, CodeInspectorFailed, "The diagnostic report is not JSON.", err)
		return
	}
	masked := 0
	if env, ok := report["environmentVariables"].(map[string]any); ok {
		for name := range env {
			if secretName(name) {
				env[name] = maskedValue
				masked++
			}
		}
	}
	// The command line's secret-looking options, by the JVM tab's rule.
	if header, ok := report["header"].(map[string]any); ok {
		if line, ok := header["commandLine"].([]any); ok {
			tokens := make([]string, 0, len(line))
			for _, t := range line {
				s, _ := t.(string)
				tokens = append(tokens, s)
			}
			out := make([]any, 0, len(line))
			for _, a := range maskArgs(tokens) {
				if a.Secret != "" {
					out = append(out, a.Text+maskedValue)
					masked++
					continue
				}
				out = append(out, a.Text)
			}
			header["commandLine"] = out
		}
	}
	writeJSON(w, http.StatusOK, nodeReportAnswer{Report: report, Masked: masked})
}

// maskedValue stands for a hidden value in the report.
const maskedValue = "••••••"

// writeNodeExecFailure answers an exec of the inspector's opening script
// that gave no result, in the inspector's words rather than jcmd's.
func writeNodeExecFailure(w http.ResponseWriter, cluster string, err error) {
	switch {
	case errors.Is(err, extension.ErrUnknownCluster):
		writeProblem(w, http.StatusNotFound, CodeUnknownCluster, extension.UnknownClusterText(cluster), err)
	case errors.Is(err, context.Canceled):
	case errors.Is(err, extension.ErrReadOnly):
		writeReadOnly(w, cluster, err)
	case errors.Is(err, extension.ErrDenied):
		writeProblem(w, http.StatusForbidden, CodeExecForbidden,
			"The cluster says you may not run commands in this pod (create pods/exec), so the inspector was not opened.", err)
	case errors.Is(err, extension.ErrUnreviewable):
		writeProblem(w, http.StatusServiceUnavailable, CodeExecUnreviewed,
			"The console could not ask the cluster whether you may run commands in this pod, so the inspector was not opened. Try again.", err)
	case errors.Is(err, extension.ErrExecBusy):
		writeProblem(w, http.StatusTooManyRequests, CodeExecBusy,
			"Too many commands run by extensions are already running; try again in a moment.", err)
	case errors.Is(err, extension.ErrExecTimedOut):
		writeProblem(w, http.StatusGatewayTimeout, CodeExecTimedOut,
			"Opening the inspector did not finish within its deadline and was stopped.", err)
	default:
		writeProblem(w, http.StatusBadGateway, CodeExecFailed, "The inspector's opening script could not be run in the container.", err)
	}
}
