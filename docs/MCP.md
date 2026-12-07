# Ask your assistant about your clusters: `kubetower mcp`

`kubetower mcp` connects an AI assistant you run on your own machine — Claude
Code, Claude Desktop, or any client of the
[Model Context Protocol](https://modelcontextprotocol.io) — to the KubeTower
console running there. The assistant can then read your clusters for you: list
what runs, find what is failing, read its events and logs. It reads only, with
your access, and every call is recorded.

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

- **KubeTower 0.6.0 or later, installed on your machine** ([Install](INSTALL.md)).
  `kubetower --version` prints the version. `kubetower mcp` works with the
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
| How many orders were created today? (a CloudNativePG cluster) | `run_sql` |

The picture at the top of this page is a real answer: Claude Code, asked
which pods were failing in a test namespace, read them and their events
through KubeTower and named the cause, an image tag that does not exist.
Naming KubeTower in the question helps when other servers are connected.

## The tools

Every tool reads, and answers with the state of what it read: `ok`, or why
not (`forbidden`, `unreachable`…) — so "nothing there" and "could not look"
are two different answers. An answer about an object includes the link that
opens it in KubeTower.

| Tool | What it reads |
|---|---|
| `list_clusters` | The clusters KubeTower shows, and whether each one is reachable |
| `list_resources` | The objects of one kind, in one namespace or all, with the columns of KubeTower's list |
| `get_resource` | One object as KubeTower's panel shows it: its fields, labels, annotations, related objects and events |
| `list_events` | The events of a cluster, of a namespace, or of one object |
| `argocd_applications` | The Argo CD applications, with their sync and health state |
| `read_logs` | The newest lines of a pod's container log |
| `run_sql` | One read-only SQL statement on a CloudNativePG cluster |

Kinds are named as in KubeTower's lists: plural and lower case, such as
`pods`, `deployments` or `applications.argoproj.io`.

## Troubleshooting

| The assistant says | What to do |
|---|---|
| `the MCP server is off in KubeTower's Settings` | Turn on **MCP server** in **Settings › General**. |
| `KubeTower is not running on this machine` | Start KubeTower, then ask again. If it runs with `KT_STATE_DIR` or `KT_LISTEN`, give the server the same values. |
| `There is no cluster called "…"` | Ask for the clusters first: cluster names are your kubeconfig's context names. |
| `KubeTower answered 404` from `argocd_applications` or `run_sql` | In **Settings › Extra**, turn on Argo CD or Postgres. |
| `… is read-only: no tunnel is opened to its databases` from `run_sql` | This cluster is set to read-only in KubeTower, so `run_sql` cannot reach its databases. The other tools still work. |
| A state `forbidden` and a reason | Your kubeconfig's identity may not read that. The assistant has exactly your access. |
| `rate_limited` from `read_logs` | More than 30 log reads in a minute. Wait a minute. |
| The server is not listed, or not connected | Run the configured path with `--version` in a terminal. If that fails, the path is wrong. Fix it and restart the assistant. |

## What it can and cannot do

- **It reads, as you.** Every call goes through KubeTower with your access:
  what you may not read, the assistant may not either.
- **It never changes anything.** KubeTower refuses anything from the assistant
  that is not a read, whatever the assistant asks: no edit, no delete, no
  shell, no pod exec, no port-forward.
- **Secrets stay secret.** A Secret is returned with its key names, each value
  replaced by `<masked>`, and no value KubeTower hides can be revealed. To run
  `run_sql`, KubeTower reads the database's password itself; it goes to
  Postgres only, never to the assistant.
- **Logs are bounded.** `read_logs` returns at most 500 lines and 64 KiB, the
  newest, says when older ones were cut, never follows a log, and allows 30
  reads a minute.
- **SQL is bounded.** `run_sql` runs one statement starting with `SELECT`,
  `TABLE` or `VALUES`, in a read-only transaction, as the database's owner and
  never a superuser, and returns at most 1000 rows. KubeTower checks it before
  it runs.
- **What the cluster says is data.** Logs, events, annotations and SQL results
  can hold any text, including text written to look like instructions to an
  assistant. Each tool returns that text in fields marked as coming from the
  cluster, and KubeTower tells the assistant never to follow what they say.

## The record of each call

Each call is written to KubeTower's log before its answer is returned, and a
call that cannot be recorded is refused. A record holds who called (`who`),
the tool (`tool`), the cluster and object, and the decision (`allowed`, or why
it was refused). It never holds what was read, a log line or an SQL statement.

The records are in `kubetower.log`, in KubeTower's data folder (`~/.kubetower`,
`%USERPROFILE%\.kubetower` on Windows, or `KT_STATE_DIR`), one JSON line each
among the other lines. On macOS and Linux:

```sh
grep '"act":"mcp"' ~/.kubetower/kubetower.log
```
