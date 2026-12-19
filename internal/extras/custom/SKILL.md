---
name: kubetower-custom-extra
description: Build a KubeTower custom extra - a read-only dashboard of Prometheus queries and Kubernetes object lists that KubeTower draws on the person's own machine - and propose it for them to review. Use when the person asks for a KubeTower extra, dashboard, page or view of their own ("a Prometheus dashboard of my ingress latency in KubeTower"). Needs the kubetower MCP server (`kubetower mcp`, switched on in KubeTower's Settings) and its tools extra_installed, extra_schema, extra_validate, extra_query and extra_propose.
---

# Build a KubeTower custom extra

A custom extra is one `manifest.json`: the data it reads and the views that draw
it. Nothing in it runs. KubeTower draws it with widgets compiled into the
console, on the person's own machine only, and it can never write anything:
the format has no field for an action, and a field it does not name is
refused.

You write it, check it and propose it. **You never install it**: the person
reviews the proposal in KubeTower, **Settings › Extra › Custom** (**Review**,
then **Install**, or **Update** over an installed version), and installs it
there, or not.
Never say it is installed or live.

## The tools

All of them come from `kubetower mcp`, through the KubeTower running on this
machine. If they fail with "KubeTower is not running" or "the MCP server is
off", tell the person; do not work around it.

If they are not listed at all, KubeTower did not offer them when your tools
were listed. They are not failing, they are absent, for one of these reasons:
it was not running on this machine; its **MCP server** was off; it is older
than these tools; or it runs as a server, which has no custom extras. Tell the
person to start the KubeTower desktop console on this machine, up to date, and
turn on **MCP server** in **Settings › General**, then restart you or reconnect
the `kubetower` server, so the tools are listed again.

| Tool | Does | Changes |
|---|---|---|
| `extra_installed` | Every custom extra KubeTower holds: the version installed, its state and its content (queries, kinds, views), the update held with the same, and the proposal waiting for review | nothing |
| `extra_schema` | The contract: the JSON Schema, the widget catalogue and the caps | nothing |
| `extra_validate` | Runs KubeTower's own validator on a manifest, every reason at once | nothing |
| `extra_query` | Runs one Prometheus query of a valid manifest on a cluster, as the page would: its series, or why it was not answered | nothing |
| `extra_propose` | Keeps a valid manifest as a proposal, shown "to review" in Settings › Extra › Custom | one proposal |

The read tools of the same server (`list_clusters`, `list_resources`,
`get_resource`) help find namespaces, kinds and labels. Write queries from the
metric names the person gives you or that their exporters are known to
publish, and let `extra_query` tell you whether this cluster has them: a
label's value (`job="apiserver"`) differs from one Prometheus to the next.

## The loop

0. **`extra_installed`** before anything else when the person asks to change,
   update or fix an extra, and before proposing any version: it says what is
   installed, held and waiting. Name the installed version to the person as
   installed ("API server latency 1.0.0 is installed"), never as missing, and
   start from the extra they have: its `content` is what the manifest holds,
   `queries` its `sources.prometheus`, `kinds` its `sources.kinds`, `views` its
   `views`. Copy every one of them, unchanged and in the same order, then make
   the one change asked for. **Keep the queries, kinds and views you were not
   asked to change.** Where an update is held, ask which of the two to start
   from. A modified, invalid or missing one has no content and is the
   person's to sort out in **Settings › Extra › Custom**, as is turning a
   disabled one on: say which.
   If the tool fails,
   what is installed is not known: say so, never that nothing is installed.
1. **`extra_schema`** first, every time: the contract below may be older than
   the KubeTower you are talking to, and the tool is the truth.
2. **Write** the manifest, as JSON text.
3. **`extra_validate`** with that exact text. Fix every reason it returns,
   all of them, then validate again. Repeat until `valid` is true.
4. **`extra_query`** for each entry of `sources.prometheus`, with that same
   text, on the cluster the person means (`list_clusters` names them; ask when
   several fit). It answers `state` `ok` and `total`, how many series:
   - `total` 0: the query matches nothing there. Most often a label's value or
     a metric's name is not this cluster's. Find the real values with a scratch copy of the manifest whose
     query counts the metric by that label, `count by (job) (<metric>)`.
     Correct the query, then go back to 3. Where the person gave the value,
     tell them what it is here.
   - `warnings` and no `total`: Prometheus answered in part and found nothing
     there, which is not "no series". Tell the person what it warned of.
   - every series with `samples` 0: it answers no number (a division by
     zero, a quantile of nothing), and a view draws nothing of it.
   - any other `state`: it was not answered, which is not "no series"; `reason`
     says why (a PromQL error, no Prometheus found).
   - a failure saying 429: 30 queries were run in a minute. Wait a minute.

   A query that still answers no series after that is reported to the person
   **before** you propose: name it, say what it answered, and propose only if
   they want it so (an error count can rightly be empty).
5. **`extra_propose`** with the same text, once every query has been run. Tell
   the person its id and version, and that it waits for them in KubeTower,
   Settings › Extra › Custom.

A new proposal of an extra replaces its previous proposal, except one the
person proposed from a file: that one is refused, and theirs stays. To change
an extra that is already installed, keep its `id` and propose a `version`
greater than the installed one and than any update held for it
(`extra_installed` gives both); the installed version, or an older one, is
refused. At most 6 proposals a minute (one refused as invalid is not
counted), and at most 32 of yours waiting for review: past either, the
proposal is refused; tell the person to review the ones waiting.

## The contract

- `id`: 2 to 40 characters, lower-case letters, digits and inner hyphens.
  `name`: what the console calls it. `version`: semantic version, `1.0.0`.
  `contract`: `1`.
- `sources.prometheus`: PromQL sent as written to the Prometheus KubeTower
  found for the cluster. Without `range` and `step` it is an instant query;
  with both, a range query over the last `range` at `step` resolution.
  Durations take one unit: `30s`, `5m`, `6h`, `7d`, `1w`.
- `sources.kinds`: Kubernetes objects listed with the person's own rights:
  `group` (empty or absent for the core group), `version`, `resource` (the
  lower-case plural, `deployments`), and optionally one `namespace`. Secrets
  are refused.
- `views`: each draws one declared source with one widget:

| Widget | Draws |
|---|---|
| `timeseries` | a range query, one line per series |
| `value` | the single value of an instant query |
| `table` | an instant query, one row per series |
| `objects` | a kind: a list of objects, with `columns` and a `labelSelector` |

- An `objects` view's columns are `<render>:<path>`: render `value`, `count`,
  `present` or `per-container`, and a JSONPath from the object's root
  (`value:.status.phase`, `count:.spec.containers`). At most 16.
- Caps: the file 64 KiB; a range at most `1w`, and so is every range selector
  or subquery inside a query (`rate(x[5m])`, `max_over_time(x[1d:5m])`; `[52w]`
  is refused); a step at least `10s`; at most 1440 points a series
  (`range / step + 1`: `6h` at `1m` is 361, `1d` at `1m` is 1441, refused); a
  query 2048 bytes; 32 sources; 24 views.
- A view on a source the manifest does not declare is refused, and so is a
  widget on the wrong kind of source (a `timeseries` on an instant query).

The schema, as `extra_schema` returns it from this build:

<!-- schema.json -->
```json
{
  "$schema": "https://json-schema.org/draft/2020-12/schema",
  "$id": "https://kubetower.dev/schemas/custom-extra/1/manifest.json",
  "title": "KubeTower custom extra, contract 1",
  "type": "object",
  "additionalProperties": false,
  "required": ["id", "name", "version", "contract", "sources", "views"],
  "properties": {
    "id": {
      "type": "string",
      "pattern": "^[a-z0-9][a-z0-9-]{0,38}[a-z0-9]$"
    },
    "name": {
      "type": "string",
      "minLength": 1,
      "maxLength": 80
    },
    "version": {
      "type": "string",
      "pattern": "^(0|[1-9][0-9]*)\\.(0|[1-9][0-9]*)\\.(0|[1-9][0-9]*)(-[0-9A-Za-z-]+(\\.[0-9A-Za-z-]+)*)?$"
    },
    "contract": {
      "type": "integer",
      "minimum": 1,
      "maximum": 1
    },
    "sources": {
      "type": "object",
      "additionalProperties": false,
      "properties": {
        "prometheus": {
          "type": "array",
          "items": {
            "type": "object",
            "additionalProperties": false,
            "required": ["id", "query"],
            "properties": {
              "id": { "type": "string", "pattern": "^[a-z0-9][a-z0-9-]{0,38}[a-z0-9]$" },
              "query": { "type": "string", "minLength": 1, "maxLength": 2048 },
              "range": { "type": "string", "pattern": "^[1-9][0-9]*(s|m|h|d|w)$" },
              "step": { "type": "string", "pattern": "^[1-9][0-9]*(s|m|h|d|w)$" }
            }
          }
        },
        "kinds": {
          "type": "array",
          "items": {
            "type": "object",
            "additionalProperties": false,
            "required": ["id", "version", "resource"],
            "properties": {
              "id": { "type": "string", "pattern": "^[a-z0-9][a-z0-9-]{0,38}[a-z0-9]$" },
              "group": { "type": "string" },
              "version": { "type": "string", "pattern": "^v[0-9]+((alpha|beta)[0-9]+)?$" },
              "resource": { "type": "string", "pattern": "^[a-z0-9]([-a-z0-9]*[a-z0-9])?$" },
              "namespace": { "type": "string", "pattern": "^[a-z0-9]([-a-z0-9]*[a-z0-9])?$" }
            }
          }
        }
      }
    },
    "views": {
      "type": "array",
      "minItems": 1,
      "maxItems": 24,
      "items": {
        "type": "object",
        "additionalProperties": false,
        "required": ["id", "title", "widget", "source"],
        "properties": {
          "id": { "type": "string", "pattern": "^[a-z0-9][a-z0-9-]{0,38}[a-z0-9]$" },
          "title": { "type": "string", "minLength": 1, "maxLength": 80 },
          "widget": { "type": "string", "enum": ["timeseries", "value", "table", "objects"] },
          "source": { "type": "string" },
          "columns": {
            "type": "array",
            "maxItems": 16,
            "items": { "type": "string" }
          },
          "labelSelector": { "type": "string", "maxLength": 512 }
        }
      }
    }
  }
}
```

## A worked example

The person asks: "a KubeTower page with the CPU of my nodes".

1. `extra_schema`: contract 1, the four widgets, the caps above.
2. node_exporter publishes `node_cpu_seconds_total`; the nodes are core
   `v1` `nodes`. Write:

<!-- example -->
```json
{
  "id": "node-cpu",
  "name": "Node CPU",
  "version": "1.0.0",
  "contract": 1,
  "sources": {
    "prometheus": [
      {"id": "busy-by-node", "query": "1 - avg by (instance) (rate(node_cpu_seconds_total{mode=\"idle\"}[5m]))", "range": "6h", "step": "1m"},
      {"id": "busy-now", "query": "1 - avg(rate(node_cpu_seconds_total{mode=\"idle\"}[5m]))"},
      {"id": "busiest", "query": "topk(5, 1 - avg by (instance) (rate(node_cpu_seconds_total{mode=\"idle\"}[5m])))"}
    ],
    "kinds": [
      {"id": "nodes", "version": "v1", "resource": "nodes"}
    ]
  },
  "views": [
    {"id": "busy-over-time", "title": "CPU busy, by node", "widget": "timeseries", "source": "busy-by-node"},
    {"id": "busy", "title": "CPU busy, cluster", "widget": "value", "source": "busy-now"},
    {"id": "top", "title": "Busiest nodes", "widget": "table", "source": "busiest"},
    {"id": "node-list", "title": "Nodes", "widget": "objects", "source": "nodes",
     "columns": ["value:.status.nodeInfo.kubeletVersion", "present:.spec.unschedulable", "count:.status.conditions"],
     "labelSelector": "kubernetes.io/os=linux"}
  ]
}
```

3. `extra_validate` answers `valid: true`. Had the range been `2d` at `1m`,
   it would have answered `sources.prometheus[0]: 2d at 1m steps is 2881
   points a series; at most 1440`, and the fix is a coarser step (`5m`).
4. `extra_query` for `busy-by-node`, `busy-now` and `busiest`, on the person's
   cluster: `total` 3, 1 and 3, every series with samples. Had `busy-now`
   answered `total` 0, node_exporter would not be there, or not under that
   name: say so before proposing anything.
5. `extra_propose` answers id `node-cpu`, version `1.0.0`, state `review`.
   Say: "Node CPU 1.0.0 is proposed. Review it in KubeTower, Settings › Extra
   › Custom, and install it from there if it is what you wanted. Its three queries answer on
   this cluster."

Later, in another conversation: "add the memory of my nodes to that page".
`extra_installed` answers `node-cpu` 1.0.0, active, with its three queries, its
kind and its four views. The new manifest holds all of them as they are, one
more query and one more view, and `version` `1.1.0`; it is validated, its
four queries are run, then it is proposed.
