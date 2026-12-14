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
# <metrics source> (`namespace/service:port[/path]`) is set as the cluster's
# source before the first step, as Settings sets it, where discovery cannot
# choose one alone.
#
# Everything is in <run dir>: the binary (built from this tree unless
# KT_CUSTOM_BIN names one), the console's own state folder, a kubeconfig holding
# the one context, the password (600), the prompts, each request's transcript,
# each proposed manifest, and the captures at 1280 and 390 (shots/).
#
# Never run by CI: it asks a real Claude, three times.
#
#   bash test/custom-extras-e2e.sh propose <run dir> <1|2|3>   one request, alone

set -uo pipefail

prompt() {
  case "$1" in
    1) printf '%s' "Build me a KubeTower custom extra: a Prometheus dashboard of my Kubernetes API server's request latency on my cluster, $2. Propose it so I can review it in KubeTower." ;;
    2) printf '%s' "Add one view to that extra, built only on the queries it already has, and propose it as a new version." ;;
    3) printf '%s' "Add the API server's request rate by response code to that extra, as a new query with its own view, and propose it as a new version." ;;
    *) return 2 ;;
  esac
}

propose() {
  local run=$1 step=$2 cont=()
  # shellcheck disable=SC1091
  . "$run/run.env"
  prompt "$step" "$KT_CUSTOM_CONTEXT" > "$run/prompt-$step.txt" || { echo "no step $step" >&2; return 2; }
  [ "$step" = 1 ] || cont=(--continue)
  (cd "$run/project" && claude -p "$(cat "$run/prompt-$step.txt")" "${cont[@]}" \
    --mcp-config "$run/mcp.json" --strict-mcp-config \
    --allowedTools 'Skill' 'mcp__kubetower__extra_schema' 'mcp__kubetower__extra_validate' \
      'mcp__kubetower__extra_propose' 'mcp__kubetower__list_clusters' 'mcp__kubetower__list_extras' \
    --output-format stream-json --verbose \
    > "$run/transcript-$step.jsonl" 2> "$run/claude-$step.stderr") || {
      echo "claude -p failed on step $step: $run/claude-$step.stderr" >&2; return 1; }
  # What was proposed, as the console keeps it.
  python3 - "$run" "$step" <<'PY'
import json, pathlib, sys
run, step = pathlib.Path(sys.argv[1]), sys.argv[2]
doc = json.loads((run / "state" / "custom-extras.json").read_text())
for eid, p in (doc.get("proposals") or {}).items():
    src = run / "state" / "extras" / eid / p["version"] / "manifest.json"
    (run / f"manifest-{step}.json").write_bytes(src.read_bytes())
    print(f"step {step}: {eid} {p['version']} proposed, sha256 {p['sha256'][:12]}")
PY
}

if [ "${1:-}" = propose ]; then
  propose "${2:?run dir}" "${3:?step}"
  exit $?
fi

run=${1:?usage: $0 <run dir> <kube context>}
context=${2:?usage: $0 <run dir> <kube context>}
source=${3:-}
root=$(git rev-parse --show-toplevel) || exit 2
command -v claude >/dev/null || { echo "claude is not on PATH" >&2; exit 2; }
install -d -m 700 "$run" "$run/state" "$run/shots" "$run/project"
run=$(cd "$run" && pwd)

bin=${KT_CUSTOM_BIN:-$run/kubetower}
if [ -z "${KT_CUSTOM_BIN:-}" ]; then
  (cd "$root" && go build -o "$bin" ./cmd/kubetower) || { echo "build failed" >&2; exit 1; }
fi
"$bin" --version

kubectl config view --minify --flatten --context "$context" > "$run/kubeconfig" || exit 1
chmod 600 "$run/kubeconfig"
# The MCP switch, as Settings writes it.
printf '{"enabled":true}\n' > "$run/state/mcp.json"

# This run's password, hashed into the console's environment: the browser
# signs in with it (web/e2e/global-setup.ts).
umask 077
openssl rand -hex 24 > "$run/password"
printf "KT_STATE_DIR='%s'\n" "$run/state" > "$run/console.env"
(cd "$root" && go run ./cmd/devpassword -env "$run/console.env" < "$run/password") >/dev/null || exit 1
umask 022

port=$(python3 -c 'import socket; s = socket.socket(); s.bind(("127.0.0.1", 0)); print(s.getsockname()[1])')
console="http://127.0.0.1:$port"
(
  set -a; . "$run/console.env"; set +a
  export KUBECONFIG="$run/kubeconfig" KT_LISTEN="127.0.0.1:$port" KT_UPDATE_CHECK=0
  exec "$bin" --unattended --no-window > "$run/console.log" 2>&1
) &
pid=$!
trap 'kill "$pid" 2>/dev/null; wait "$pid" 2>/dev/null' EXIT
for _ in $(seq 1 90); do
  curl -fsS "$console/kt-healthz" >/dev/null 2>&1 && break
  kill -0 "$pid" 2>/dev/null || { echo "the console exited" >&2; cat "$run/console.log" >&2; exit 1; }
  sleep 1
done
curl -fsS "$console/kt-healthz" >/dev/null || { echo "no answer on $console" >&2; exit 1; }

"$bin" skill install --dir "$run/project/.claude/skills" || exit 1
cat > "$run/mcp.json" <<JSON
{"mcpServers":{"kubetower":{"command":"$bin","args":["mcp"],
  "env":{"KT_STATE_DIR":"$run/state","KT_LISTEN":"127.0.0.1:$port"}}}}
JSON
printf 'KT_CUSTOM_CONTEXT=%q\n' "$context" > "$run/run.env"

cd "$root/web" || exit 2
KT_E2E_PASSWORD=$(cat "$run/password") \
KT_E2E_URL=$console KT_E2E_CLUSTER=$context KT_E2E_METRICS_SOURCE=$source \
KT_E2E_CUSTOM_PROPOSE="bash $root/test/custom-extras-e2e.sh propose $run" \
KT_E2E_CUSTOM_SHOTS="$run/shots" \
  pnpm exec playwright test e2e/custom-extras.spec.ts --reporter=list
status=$?
ls "$run/shots"
exit "$status"
