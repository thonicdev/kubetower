#!/usr/bin/env bash
# A custom extra end to end, on a cluster whose Prometheus answers: three
# requests to the person's Claude (claude -p, the shipped skill, `kubetower mcp`
# as its only MCP server) and the console driven in a real browser between them
# (web/e2e/custom-extras.spec.ts).
#
#   bash test/custom-extras-e2e.sh <run dir> <kube context> [<metrics source>]
#
#   1  a new extra is proposed; it is reviewed, installed and drawn
#   2  an update adding one view on the same queries: installed, nothing to confirm
#   3  an update adding a query: its difference shown before it is installed
#   then the extra is removed
#
# Each request is a conversation of its own: an update knows the extra only by
# what extra_installed answers. Every query a request adds must have been run
# (extra_query) and have answered at least one series before the manifest
# holding it is proposed; a query that answered none on the way is printed.
# Request 1 names the scrape job `apiserver`: on a cluster whose Prometheus
# names it otherwise (kind's, `kubernetes-api-servers`), a label to correct.
#
# <run dir> must be new or empty: a folder holding an earlier run is refused.
# <metrics source> (`namespace/service:port[/path]`) is set as the cluster's
# source before the first step, as Settings sets it, where discovery cannot
# choose one alone.
#
# Everything is in <run dir>: the binary (built from this tree unless
# KT_CUSTOM_BIN names one), the console's own state folder, a kubeconfig holding
# the one context, the password (600), the prompts, each request's transcript,
# each proposed manifest, and the captures at 1280 and 390 (shots/).
#
# Each request gets the Skill tool and the console's MCP tools only: no other
# built-in tool, none of the person's settings files (so none of their allow
# rules), and KUBECONFIG pointing at the run's one-context copy.
#
# The console, the browser run and the request it started are stopped on exit,
# Ctrl-C or TERM. A request started by hand (`propose`, below) is not: it ends
# by itself, or at its own 540 s bound.
#
# Never run by CI: it asks a real Claude, three times.
#
#   bash test/custom-extras-e2e.sh propose <run dir> <1|2|3>   one request, alone

set -euo pipefail

prompt() {
  case "$1" in
    1) printf '%s' "Build me a KubeTower custom extra: a Prometheus dashboard of my Kubernetes API server's request latency on my cluster, $2. Its scrape job is apiserver. Propose it so I can review it in KubeTower." ;;
    2) printf '%s' "Add one view to the API server extra installed in my KubeTower, built only on the queries it already has, and propose it as a new version." ;;
    3) printf '%s' "Add the API server's request rate by response code to the API server extra installed in my KubeTower, as a new query with its own view, and propose it as a new version." ;;
    *) return 2 ;;
  esac
}

# The tools a request may use: the skill, and the console's tools for building
# an extra. Everything else built in is absent (--tools) and denied besides.
MCP_TOOLS=(mcp__kubetower__extra_installed mcp__kubetower__extra_schema mcp__kubetower__extra_validate
  mcp__kubetower__extra_query mcp__kubetower__extra_propose mcp__kubetower__list_clusters mcp__kubetower__list_extras)
DENIED=(Bash Read Write Edit MultiEdit Glob Grep NotebookEdit WebFetch WebSearch Task Agent)

# propose <run dir> <step> [spec]: `spec` where the browser run starts it, in a
# process group made for this request alone.
propose() {
  local run=$1 step=$2 by=${3:-}
  [ -r "$run/run.env" ] || { echo "$run holds no run (run.env)" >&2; return 2; }
  # shellcheck disable=SC1091
  . "$run/run.env"
  prompt "$step" "$KT_CUSTOM_CONTEXT" > "$run/prompt-$step.txt" || { echo "no step $step" >&2; return 2; }
  # While the spec's request runs, its group is on record by its number, for the
  # cleanup to stop. One started by hand is not, leader or not: a shell puts
  # the rest of its pipeline (`| tee log`) in the same group.
  local group=''
  if [ "$by" = spec ] && [ "$(ps -o pgid= -p "$$" | tr -d ' ')" = "$$" ]; then
    group="$run/request-$$.group"
    : > "$group"
  fi
  # On record before this check, and the cleanup marks the run before it reads
  # the records: a request that starts as the run stops is seen by one of them.
  if [ -e "$run/stopped" ]; then
    if [ -n "$group" ]; then rm -f "$group"; fi
    echo "the run has stopped" >&2
    return 1
  fi
  local failed=0
  (
    cd "$run/project"
    export KUBECONFIG="$run/kubeconfig"
    # --foreground keeps claude in that group: timeout otherwise moves it to a
    # group of its own, which the spec's kill of the group at 600 s would not
    # reach. timeout still ends it first, at 540 s and KILL 10 s later; in this
    # mode it signals claude alone, and what claude started for the spec is
    # ended below.
    exec timeout --foreground -k 10 540 claude -p "$(cat "$run/prompt-$step.txt")" \
      --setting-sources '' --settings "$run/claude-settings.json" \
      --tools 'Skill,ToolSearch' --disallowedTools "${DENIED[@]}" \
      --allowedTools Skill "${MCP_TOOLS[@]}" \
      --plugin-dir "$run/plugin" \
      --mcp-config "$run/mcp.json" --strict-mcp-config \
      --output-format stream-json --verbose \
      > "$run/transcript-$step.jsonl" 2> "$run/claude-$step.stderr"
  ) || failed=1
  # Nothing claude started outlives the spec's request, and the number leaves the
  # record with it: another process may be given it later in the run.
  if [ -n "$group" ]; then
    local pid
    for pid in $(pgrep -g "$$"); do
      if [ "$pid" != "$$" ]; then kill -KILL "$pid" 2>/dev/null || true; fi
    done
    rm -f "$group"
  fi
  if [ "$failed" = 1 ]; then echo "claude -p failed on step $step: $run/claude-$step.stderr" >&2; return 1; fi
  # What was proposed, as the console keeps it. Each request loads the shipped
  # skill; an update (2, 3) reads what is installed (extra_installed) before it
  # proposes; and each query the update adds, or the new extra holds, answered
  # series before its manifest was proposed.
  python3 - "$run" "$step" <<'PY'
import json, pathlib, sys
run, step = pathlib.Path(sys.argv[1]), sys.argv[2]
calls, asked, answered = [], {}, {}


def sent(q):
    """A query as it is sent: its text, range and step."""
    return q.get("query"), q.get("range"), q.get("step")


def queries(text):
    """A manifest's queries by id, or none where the text is not one."""
    try:
        found = json.loads(text)["sources"].get("prometheus") or []
        return {q["id"]: q for q in found}
    except (ValueError, KeyError, TypeError, AttributeError):
        return {}


def total(part):
    """How many series an extra_query answered; None when it failed."""
    content = part.get("content")
    text = content if isinstance(content, str) else "".join(
        c.get("text", "") for c in content or [] if isinstance(c, dict))
    try:
        return json.loads(text).get("total")
    except (ValueError, AttributeError):
        return None


for line in (run / f"transcript-{step}.jsonl").read_text().splitlines():
    msg = json.loads(line).get("message")
    content = msg.get("content") if isinstance(msg, dict) else None
    for part in content if isinstance(content, list) else []:
        if not isinstance(part, dict):
            continue
        if part.get("type") == "tool_use":
            given = part.get("input") or {}
            name = part["name"].removeprefix("mcp__kubetower__")
            if name == "Skill":
                name += " " + str(given.get("skill"))
            if name == "extra_query":
                q = queries(given.get("manifest")).get(given.get("query"))
                asked[part["id"]] = sent(q) if q else None
            if name == "extra_propose":
                # Only what was answered before the proposal counts.
                before = dict(answered)
            calls.append(name)
        elif part.get("type") == "tool_result" and asked.get(part.get("tool_use_id")):
            q, n = asked[part["tool_use_id"]], total(part)
            answered[q] = n
            if not n:
                print(f"step {step}: " + ("no answer" if n is None else "no series") + f": {q[0]}")
print(f"step {step}: " + ", ".join(calls))
if "Skill kubetower-run:kubetower-custom-extra" not in calls:
    sys.exit(f"step {step}: the shipped skill was not loaded")
if step != "1" and ("extra_installed" not in calls or "extra_propose" not in calls
                    or calls.index("extra_installed") > calls.index("extra_propose")):
    sys.exit(f"step {step}: extra_installed was not read before extra_propose")
doc = json.loads((run / "state" / "custom-extras.json").read_text())
proposals = doc.get("proposals") or {}
if not proposals:
    sys.exit(f"step {step}: nothing proposed")
for eid, p in proposals.items():
    src = run / "state" / "extras" / eid / p["version"] / "manifest.json"
    had = run / f"manifest-{int(step) - 1}.json"
    kept = {sent(q) for q in queries(had.read_text()).values()} if had.exists() else set()
    for qid, q in queries(src.read_text()).items():
        if sent(q) not in kept and not before.get(sent(q)):
            sys.exit(f"step {step}: {qid} was proposed without having answered series: {q['query']}")
    (run / f"manifest-{step}.json").write_bytes(src.read_bytes())
    print(f"step {step}: {eid} {p['version']} proposed, sha256 {p['sha256'][:12]}")
PY
}

case "${1:-}" in
  propose) propose "${2:?run dir}" "${3:?step}"; exit $? ;;
  propose-for-spec) propose "${2:?run dir}" "${3:?step}" spec; exit $? ;;
esac

run=${1:?usage: $0 <run dir> <kube context> [<metrics source>]}
context=${2:?usage: $0 <run dir> <kube context> [<metrics source>]}
source=${3:-}
root=$(git rev-parse --show-toplevel)
command -v claude >/dev/null || { echo "claude is not on PATH" >&2; exit 2; }
if [ -e "$run" ] && [ -n "$(ls -A "$run")" ]; then
  echo "$run is not empty: give a new or empty folder" >&2
  exit 2
fi
install -d -m 700 "$run" "$run/state" "$run/shots" "$run/project"
run=$(cd "$run" && pwd)

console_pid='' browser_pid=''
cleanup() {
  trap - EXIT INT TERM HUP
  # Each in its own process group; a pid as well, should setsid have forked.
  if [ -n "$browser_pid" ]; then kill -- "-$browser_pid" "$browser_pid" 2>/dev/null || true; fi
  # A request the browser run started, still running: its own group, on record
  # while it runs (propose). KILL, as the spec's deadline does: a request that
  # ignored TERM could still propose.
  : > "$run/stopped" || true
  local record group
  for record in "$run"/request-*.group; do
    [ -e "$record" ] || continue
    group=${record##*/request-}
    kill -KILL -- "-${group%.group}" 2>/dev/null || true
  done
  if [ -n "$console_pid" ]; then kill -- "-$console_pid" "$console_pid" 2>/dev/null || true; fi
  wait 2>/dev/null || true
  return 0
}
trap cleanup EXIT
trap 'cleanup; exit 130' INT
trap 'cleanup; exit 143' TERM HUP

bin=${KT_CUSTOM_BIN:-$run/kubetower}
if [ -z "${KT_CUSTOM_BIN:-}" ]; then
  (cd "$root" && go build -o "$bin" ./cmd/kubetower)
fi
"$bin" --version

kubectl config view --minify --flatten --context "$context" > "$run/kubeconfig"
chmod 600 "$run/kubeconfig"
[ -s "$run/kubeconfig" ] || { echo "no kubeconfig for $context" >&2; exit 1; }
# The MCP switch, as Settings writes it.
printf '{"enabled":true}\n' > "$run/state/mcp.json"

# This run's password, hashed into the console's environment: the browser
# signs in with it (web/e2e/global-setup.ts).
umask 077
openssl rand -hex 24 > "$run/password"
printf "KT_STATE_DIR='%s'\n" "$run/state" > "$run/console.env"
(cd "$root" && go run ./cmd/devpassword -env "$run/console.env" < "$run/password") > /dev/null
grep -q '^KT_PASSWORD_HASH=' "$run/console.env" || { echo "no password hash written" >&2; exit 1; }
umask 022

port=$(python3 -c 'import socket; s = socket.socket(); s.bind(("127.0.0.1", 0)); print(s.getsockname()[1])')
console="http://127.0.0.1:$port"
# Its own process group, so the cleanup stops it with whatever it started.
setsid bash -c '
  set -a; . "$1/console.env"; set +a
  export KUBECONFIG="$1/kubeconfig" KT_LISTEN="$2" KT_UPDATE_CHECK=0
  exec "$3" --unattended --no-window > "$1/console.log" 2>&1
' console "$run" "127.0.0.1:$port" "$bin" &
console_pid=$!
for _ in $(seq 1 90); do
  curl -fsS "$console/kt-healthz" > /dev/null 2>&1 && break
  kill -0 "$console_pid" 2>/dev/null || { echo "the console exited" >&2; cat "$run/console.log" >&2; exit 1; }
  sleep 1
done
curl -fsS "$console/kt-healthz" > /dev/null || { echo "no answer on $console" >&2; exit 1; }

# The skill, as a plugin of the session (--plugin-dir): with no setting
# source, a project's own .claude/skills is not read.
"$bin" skill install --dir "$run/plugin/skills"
[ -s "$run/plugin/skills/kubetower-custom-extra/SKILL.md" ] || { echo "the skill was not installed" >&2; exit 1; }
install -d "$run/plugin/.claude-plugin"
printf '{"name":"kubetower-run"}\n' > "$run/plugin/.claude-plugin/plugin.json"

# The MCP server, this run's settings and the propose command, written as JSON.
python3 - "$run" "$bin" "127.0.0.1:$port" "$root/test/custom-extras-e2e.sh" "${MCP_TOOLS[@]}" <<'PY'
import json, pathlib, sys
run, binary, listen, script, tools = pathlib.Path(sys.argv[1]), sys.argv[2], sys.argv[3], sys.argv[4], sys.argv[5:]
(run / "mcp.json").write_text(json.dumps({"mcpServers": {"kubetower": {
    "command": binary, "args": ["mcp"],
    "env": {"KT_STATE_DIR": str(run / "state"), "KT_LISTEN": listen}}}}, indent=1))
(run / "claude-settings.json").write_text(json.dumps({"permissions": {
    "allow": ["Skill", *tools], "deny": ["Bash", "Read", "Write", "Edit", "WebFetch", "WebSearch"]}}, indent=1))
(run / "propose.json").write_text(json.dumps(["bash", script, "propose-for-spec", str(run)]))
PY
printf 'KT_CUSTOM_CONTEXT=%q\n' "$context" > "$run/run.env"

cd "$root/web"
status=0
KT_E2E_PASSWORD=$(cat "$run/password") \
KT_E2E_URL=$console KT_E2E_CLUSTER=$context KT_E2E_METRICS_SOURCE=$source \
KT_E2E_CUSTOM_PROPOSE=$(cat "$run/propose.json") \
KT_E2E_CUSTOM_SHOTS="$run/shots" \
  setsid pnpm exec playwright test e2e/custom-extras.spec.ts --reporter=list &
browser_pid=$!
# `wait` returns on a signal, where a foreground command would hold it.
wait "$browser_pid" || status=$?
browser_pid=''
ls "$run/shots"
exit "$status"
