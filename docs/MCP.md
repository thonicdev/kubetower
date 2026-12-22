# Ask your assistant about your clusters: `kubetower mcp`

`kubetower mcp` connects an AI assistant you run on your own machine — Claude
Code, Claude Desktop, or any client of the
[Model Context Protocol](https://modelcontextprotocol.io) — to the KubeTower
console running there. The assistant can then read your clusters for you: list
what runs, find what is failing, read its events and logs. It reads with your
access, and proposes custom extras that only you install; every call is
recorded.

![Claude Code asking KubeTower which pods are failing in a namespace](images/mcp-claude-code.png)

- [Before you start](#before-you-start)
- [1. Turn it on](#1-turn-it-on)
- [2. Connect your assistant](#2-connect-your-assistant)
- [3. Check that it works](#3-check-that-it-works)
- [4. Ask it something](#4-ask-it-something)
- [The tools](#the-tools)
- [Troubleshooting](#troubleshooting)
- [What it can and cannot do](#what-it-can-and-cannot-do)
- [The record of each call](#the-record-of-each-call)

## Before you start

- **KubeTower 0.6.0 or later, installed on your machine** ([Install](INSTALL.md)),
  and 0.9.0 or later for the custom-extra tools ([Building a custom
  extra](#building-a-custom-extra)). `kubetower --version` prints the version. `kubetower mcp` works with the
  desktop console only, not with the Helm chart.
- **The console is running.** The assistant reaches your clusters through it:
  close KubeTower and the tools stop answering.
- **An assistant that can start an MCP server as a command** (called *stdio*
  in most clients). Claude Code and Claude Desktop can.

## 1. Turn it on

1. In KubeTower, open **Settings** (top right), then **General**.
2. Turn on **MCP server**. Its badge reads **On**.

It is off on a fresh install. Turning it off later ends every assistant's
access at once.

## 2. Connect your assistant

The assistant starts `kubetower mcp` itself, so it needs the full path of the
`kubetower` program:

| Installed with | Path |
|---|---|
| The Windows setup | `C:\Users\<you>\AppData\Local\Programs\KubeTower\kubetower.exe`, or the folder you chose |
| The macOS disk image, app moved to Applications | `/Applications/KubeTower.app/Contents/MacOS/kubetower` |
| `kubetower --install` on macOS | `/Users/<you>/Applications/KubeTower.app/Contents/MacOS/kubetower` |
| The `.deb` or `.rpm` | `/usr/bin/kubetower` |
| `kubetower --install` on Linux | `/home/<you>/.local/bin/kubetower` |
| The AppImage | the full path of the `.AppImage` file |
| A `.zip` or `.tar.gz` | where you unpacked it |

The examples use `/usr/bin/kubetower`, the `.deb` and `.rpm` path. Put yours
in its place. To check a path, run it with `--version` in a terminal: it prints
the version.

### Claude Code

In a terminal:

```sh
claude mcp add kubetower -- /usr/bin/kubetower mcp
```

This adds it for the current folder. To have it in every folder:

```sh
claude mcp add --scope user kubetower -- /usr/bin/kubetower mcp
```

Options such as `--scope` go before `--`; everything after it is the command.

### Claude Desktop

1. Open **Settings › Developer › Edit Config**. This opens
   `claude_desktop_config.json`.
2. Add the `kubetower` entry inside `mcpServers`, keeping any entries already
   there:

   ```json
   {
     "mcpServers": {
       "kubetower": {
         "command": "/usr/bin/kubetower",
         "args": ["mcp"]
       }
     }
   }
   ```

   On Windows, write the backslashes twice:
   `"command": "C:\\Users\\<you>\\AppData\\Local\\Programs\\KubeTower\\kubetower.exe"`.
3. Quit Claude Desktop completely (on Windows, also from its icon in the
   taskbar's notification area) and open it again.

### Another MCP client

Any client that starts a server as a command takes the same two values:

- command: the path of `kubetower`;
- arguments: `mcp`.

The block above is the format most clients read.

If you start KubeTower with `KT_STATE_DIR` or `KT_LISTEN` set, give the
server the same values: `"env": {"KT_STATE_DIR": "/path"}` next to `args` in
the JSON, or `-e KT_STATE_DIR=/path` before `--` for `claude mcp add`:

```sh
claude mcp add -e KT_STATE_DIR=/path kubetower -- /usr/bin/kubetower mcp
```

## 3. Check that it works

In Claude Code, `claude mcp list` shows the server connected:

```text
kubetower: /usr/bin/kubetower mcp - ✔ Connected
```

Then ask the assistant:

> Which clusters can you see in KubeTower?

It calls `list_clusters` and answers with the clusters of your kubeconfig and
whether each one is reachable. If it says the server is off, or that KubeTower
is not running, see [Troubleshooting](#troubleshooting).

## 4. Ask it something

Ask in your own words; the assistant picks the tools. For example:

| You ask | It uses |
|---|---|
| Which pods are failing in the namespace `shop`, and why? | `list_resources`, `list_events` |
| What happened in the cluster in the last hour? | `list_events` |
| Show me the deployment `api` in `shop`. | `get_resource` |
| Why does the pod `api-7d9f` keep restarting? | `get_resource`, `read_logs` |
| Which Argo CD applications are out of sync? | `argocd_applications` |
| Which CronJobs failed last night? | `kubecron_cronjobs`, `kubecron_cronjob` |
| What does the Security Center find on the deployment `api`? | `security_workload` |
| Why is the pod `api-7d9f` still Pending? | `pending_pod` |
| How many orders were created today? (a CloudNativePG cluster) | `run_sql` |

The picture at the top of this page is a real answer: Claude Code, asked
which pods were failing in a test namespace, read them and their events
through KubeTower and named the cause, an image tag that does not exist.
Naming KubeTower in the question helps when other servers are connected.

## The tools

Every tool reads, but `extra_propose` ([Building a custom extra](#building-a-custom-extra)).
The console's own tools answer with the state of what they
read: `ok`, or why not (`forbidden`, `unreachable`…) — so "nothing there" and
"could not look" are two different answers. An answer about an object, or
from an extra, includes the link that opens it in KubeTower.

| Tool | What it reads |
|---|---|
| `list_clusters` | The clusters KubeTower shows, and whether each one is reachable |
| `list_resources` | The objects of one kind, in one namespace or all, with the columns of KubeTower's list |
| `get_resource` | One object as KubeTower's panel shows it: its fields, labels, annotations, related objects and events |
| `list_events` | The events of a cluster, of a namespace, or of one object |
| `argocd_applications` | The Argo CD applications, with their sync and health state |
| `read_logs` | The newest lines of a pod's container log |
| `run_sql` | One read-only SQL statement on a CloudNativePG cluster ¹ |
| `list_extras` | The extras switched on, and whether each runs on one cluster, or why not |

Kinds are named as in KubeTower's lists: plural and lower case, such as
`pods`, `deployments` or `applications.argoproj.io`.

### The extras' tools

An extra's tools are offered only while the extra is on in **Settings ›
Extra**. On a cluster where it cannot run, its tools answer why, and
`list_extras` says so for every extra at once.

| Tool | Extra | What it reads |
|---|---|---|
| `argocd_application` | Argo CD and Flux | One Argo CD application: its sources, sync and health, its resources and events, through KubeTower's Delivery Center. |
| `argocd_resource` | Argo CD and Flux | One object as Argo CD sees it: the application that tracks it, its drift from what was applied, and Argo CD's own diff. A Secret's values are never shown. ¹ |
| `delivery_report` | Argo CD and Flux | The Delivery Center's report of a cluster: Argo CD applications, application sets, projects and the install's state. |
| `flux_resources` | Argo CD and Flux | The Flux Kustomizations and HelmReleases of a cluster, ready or not, with their revision. |
| `certmanager_overview` | cert-manager | cert-manager's certificates and issuers on a cluster, with their problems. |
| `cnpg_cluster` | CloudNativePG | One CloudNativePG cluster: its instances, backups, poolers and events. |
| `cnpg_clusters` | CloudNativePG | The CloudNativePG clusters of a cluster, with their state. |
| `cnpg_sql_available` | CloudNativePG | Whether run_sql can run a statement on a CloudNativePG cluster's database, and why not. ¹ |
| `cnpg_stats` | CloudNativePG | A CloudNativePG cluster's Postgres version, connections, database sizes and replicas, read from Postgres. ¹ |
| `cnpg_tables` | CloudNativePG | A CloudNativePG cluster's databases, schemas and tables, with their sizes. Never a row. ¹ |
| `kubeadjust_node` | KubeAdjust | KubeAdjust's view of one node: what is requested on it and what is used. |
| `kubeadjust_overview` | KubeAdjust | KubeAdjust's right-sizing table: each workload's requests and limits against what it uses. |
| `kubeadjust_workload` | KubeAdjust | KubeAdjust's suggestion for one workload's requests and limits. |
| `kubecron_cronjob` | KubeCron | One CronJob's history and runs, from the KubeCron collector. ¹ |
| `kubecron_cronjobs` | KubeCron | KubeCron's CronJobs of a cluster, each with its verdict and recent runs, from the KubeCron collector. ¹ |
| `kubecron_daily` | KubeCron | KubeCron's calendar of a cluster: runs and failures per day. ¹ |
| `kubecron_day` | KubeCron | The CronJob runs of one day. ¹ |
| `kubecron_job` | KubeCron | The CronJob and runs behind one Job. ¹ |
| `kubecron_pod` | KubeCron | The CronJob and runs behind one pod. ¹ |
| `kubecron_run` | KubeCron | One CronJob run: its outcome, timing and resource samples. Its log is read with read_logs while the pod exists. ¹ |
| `kubecron_status` | KubeCron | Whether KubeTower reaches the KubeCron collector, and what it says of itself. ¹ |
| `netinspect_overview` | Network Inspector | The Network Inspector's model of a cluster's NetworkPolicies: which pods are isolated, and by what. |
| `netinspect_pod` | Network Inspector | The Network Inspector's view of one pod: the policies that select it, what it may reach and what may reach it. |
| `netinspect_verdict` | Network Inspector | Whether the cluster's NetworkPolicies let one endpoint reach another on a port, and which policies decide. |
| `pending_pod` | Pod Debugging | Pod Debugging: why one pod is not running, with its fit on each node and its events. |
| `pending_pods` | Pod Debugging | Pod Debugging: the pods that are not running, and why. |
| `pending_workload` | Pod Debugging | Pod Debugging: the pods of one workload that are not running, and why. |
| `redis_overview` | Redis | The Redis and Valkey deployments KubeTower finds on a cluster, with their members. Never a key or a value. |
| `redis_service` | Redis | One Redis or Valkey Service: its deployment and members. Never a key or a value. |
| `runtime_history` | Runtime Inspector | One pod's CPU and memory over the last seven days, from the cluster's Prometheus. |
| `runtime_overview` | Runtime Inspector | The Runtime Inspector's pods: each container's runtime, memory and heap estimate. Adds nothing to a pod. |
| `runtime_pod` | Runtime Inspector | The Runtime Inspector's view of one pod's containers and runtimes. Adds nothing to the pod. |
| `security_cluster_findings` | Security Center | The Security Center's cluster-wide findings. |
| `security_compliance` | Security Center | The compliance reports of a cluster. |
| `security_overview` | Security Center | The Security Center's posture of a cluster: vulnerabilities, configuration findings and policies, by workload. |
| `security_policies` | Security Center | The policy engines' policies and their results. |
| `security_policy` | Security Center | One policy: its mode, category and severity, and its results on each object. Never the policy's own content. |
| `security_rbac_findings` | Security Center | The Security Center's RBAC findings. |
| `security_sbom` | Security Center | One workload's software bill of materials. |
| `security_workload` | Security Center | One workload's vulnerabilities, configuration findings and exposed-secret findings. Never the secret itself. |

¹ This read reaches a backend with a credential: see
[What it can and cannot do](#what-it-can-and-cannot-do).

### Building a custom extra

A custom extra is a page of your own: Prometheus queries and lists of
Kubernetes objects, drawn by KubeTower's own widgets, read-only. Your
assistant writes it, checks it and proposes it; you review it and install it
in KubeTower, or not. These tools are offered by the desktop console
only.

| Tool | What it does |
|---|---|
| `extra_installed` | Every custom extra KubeTower holds: the version installed and its state (`active`, `disabled`, `modified`, `invalid`, `missing`), what it reads and draws (its queries, kinds and views, as **Settings › Extra › Custom** shows them), the update held with the same, and the proposal to review. Nothing of a file modified, invalid or missing beyond its state. Fails, never answers an empty list, when KubeTower cannot read its custom extras. Changes nothing |
| `extra_schema` | The contract: the manifest's JSON Schema, the widgets and the caps. Changes nothing |
| `extra_validate` | KubeTower's validator on a manifest: valid, or every reason not. Changes nothing |
| `extra_query` | One Prometheus query of a draft, run on a cluster as the page would run it: how many series it answers, their labels and a few points, or why it was not answered. Within the same caps, also on a read-only cluster, at most 30 a minute, and recorded in **Settings › Audit** with the draft's `id` and the query's. Prometheus's own warnings come with the answer. Changes nothing |
| `extra_propose` | Keeps a valid manifest as a proposal, **to review** in KubeTower's **Settings › Extra › Custom**, where **Review** opens it and **Install**, or **Update** over an installed version, installs it. Installs nothing |

KubeTower ships a skill that teaches your assistant the contract and the
loop: read what is installed, write, validate, run each query, propose. A
query that matches nothing on your cluster is corrected, or told to you, before
anything is proposed. For Claude Code:

```sh
kubetower skill install
```

It writes `~/.claude/skills/kubetower-custom-extra/SKILL.md`;
`kubetower skill install --dir <folder>` writes it under another skills
folder, such as a project's `.claude/skills`. A `SKILL.md` already there
that differs, edited by you or written by another version, is left alone
unless you add `--force`. **Settings › Extra › Custom** offers the same file to download, under **Skill**. Then ask, for example:

> Build me a KubeTower extra with a Prometheus dashboard of the API server's
> request rate.

## Troubleshooting

| The assistant says | What to do |
|---|---|
| `the MCP server is off in KubeTower's Settings` | Turn on **MCP server** in **Settings › General**. |
| `KubeTower is not running on this machine` | Start KubeTower, then ask again. If it runs with `KT_STATE_DIR` or `KT_LISTEN`, give the server the same values. |
| `There is no cluster called "…"` | Ask for the clusters first: cluster names are your kubeconfig's context names. |
| An extra's tools are missing, or `… is turned off. Turn it on in Settings.` | Turn the extra on in **Settings › Extra**, then restart the assistant, or reconnect the server, so it lists the tools again. |
| An extra's tool answers that the extra cannot run on this cluster | That cluster lacks what the extra reads. `list_extras` gives the reason for each extra. |
| `… is read-only: no tunnel is opened to its databases` from `run_sql` | This cluster is set to read-only in KubeTower, so `run_sql` cannot reach its databases. The other tools still work. |
| A state `forbidden` and a reason | Your kubeconfig's identity may not read that. The assistant has exactly your access. |
| `KubeTower answered 429: at most 30 log reads a minute` | More than 30 log reads in a minute. Wait a minute. |
| `KubeTower answered 429: at most 30 queries of a draft a minute` | More than 30 runs of `extra_query` in a minute. Wait a minute. |
| `the read was not made: its audit record could not be written` | KubeTower could not write to its audit file, `audit.log` in its state directory, so it refuses every read rather than make one unrecorded. `kubetower.log` beside it says why: a full disk, or a directory that cannot be written. Fix that, then restart KubeTower: until it restarts, every read is refused, and **Settings › Audit** shows the badge `MCP audit broken`, its tooltip naming the cause. |
| The server is not listed, or not connected | Run the configured path with `--version` in a terminal. If that fails, the path is wrong. Fix it and restart the assistant. |

## What it can and cannot do

- **It reads, as you.** Every call goes through KubeTower with your access:
  what you may not read, the assistant may not either.
- **It never changes anything.** KubeTower refuses anything from the assistant
  that is not a read, whatever the assistant asks, but a custom extra's
  proposal, which waits for you and installs nothing: no edit, no delete, no
  shell, no pod exec, no port-forward of its own. The Postgres reads go
  through a port-forward KubeTower opens with your rights, as when you open
  them; the KubeCron and Argo CD reads through the console's own tunnel. Nothing of an extra that runs a command
  in a container is offered either: the Runtime Inspector reads its overview,
  a pod's page and its history, but takes no thread dump, heap dump, flight
  recording or profile; and CloudNativePG's replication lag is not read.
- **It holds `kubetower mcp`, not your terminal.** These limits bind what
  reaches KubeTower through `kubetower mcp`. An assistant that can also run
  commands in a terminal as you can read the files in KubeTower's state
  directory, as any program you run can, and reach KubeTower as you do, around
  them. Give such an assistant your terminal only as far as you would give it
  your account.
- **Secrets stay secret.** A Secret is returned with its key names, each value
  replaced by `<masked>`, and no value KubeTower hides can be revealed. An
  address in an extra's answer never carries its user or password, and a
  KubeCron run's stored log is left out.
- **Thirteen reads use a credential, and never hand it back.** The tools
  marked ¹ reach a backend that needs a password or a token: Postgres for
  `run_sql`, `cnpg_stats`, `cnpg_tables` and `cnpg_sql_available`, Argo CD's
  API for `argocd_resource`, and the KubeCron collector for the `kubecron_`
  tools. KubeTower reads the credential itself, records each read as it would
  for you in the browser, marked `"mcp":true` (and `mcp=true` on its log
  line), and sends it to that backend only: never to the assistant, never to
  a log.
- **Logs are bounded.** `read_logs` returns at most 500 lines and 64 KiB, the
  newest, says when older ones were cut, never follows a log, and allows 30
  reads a minute.
- **SQL is bounded.** `run_sql` runs one statement starting with `SELECT`,
  `TABLE` or `VALUES`, in a read-only transaction, as the database's owner and
  never a superuser. It is stopped after 5 seconds, and returns at most 1000
  rows and 4 MiB, saying when more were left out. KubeTower checks it before
  it runs.
- **What the cluster says is data.** Logs, events, annotations and SQL results
  can hold any text, including text written to look like instructions to an
  assistant. Each tool returns that text in fields marked as coming from the
  cluster, and KubeTower tells the assistant never to follow what they say.

## The record of each call

Each call is written to KubeTower's audit file before its answer is returned,
and a call that cannot be recorded is refused. A record holds who called (`who`),
the tool (`tool`), the cluster and object, and the decision (`allowed`, or why
it was refused). An SQL statement let through also records its database
(`target`): the one it names, or, when it names none, the sentence `none
named: the cluster's own, its bootstrap database, else its Secret's dbname,
else app`, which Settings › Audit shows as `default`. It never holds what was
read, a log line or an SQL statement.

`allowed` means the call was let through, not that it was answered: the record
is written before the read is made, and holds no status. A call let through can
still read nothing, because KubeTower refuses its address (400, a namespace
such as `Db` that no namespace can be named), because the cluster refuses you,
or because the object does not exist. The assistant is given that answer; the
record stays `allowed`.

Every record made for the assistant's session, these and the reveals of a
credential above, carries `"mcp":true`; a record made for a window never does.

The records are in `audit.log`, in KubeTower's data folder (`~/.kubetower`,
`%USERPROFILE%\.kubetower` on Windows, or `KT_STATE_DIR`), one JSON line each,
beside `kubetower.log`; nothing else is written to that file. Past 8 MiB it is
set aside as `audit.log.1`, and the one before that is deleted. On macOS and
Linux:

```sh
grep '"act":"mcp"' ~/.kubetower/audit.log
grep '"act":"reveal".*"mcp":true' ~/.kubetower/audit.log
```

Settings › Audit lists them, beside the acts of KubeTower's own pages, newest
first: filter by source (**MCP** keeps the assistant's calls only), by
person, by tool and by cluster. The assistant cannot read them: its request
for them is refused 403 `mcp_read_only`, and recorded.
