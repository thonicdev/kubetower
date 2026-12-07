# The MCP server: `kubetower mcp`

`kubetower mcp` lets an assistant of your own, one that speaks the
[Model Context Protocol](https://modelcontextprotocol.io), read your clusters
through the desktop console. It only reads, as you, through the console's
own checks, and every call is recorded.

- [Turning it on](#turning-it-on)
- [Adding it to an assistant](#adding-it-to-an-assistant)
- [The tools](#the-tools)
- [The limits](#the-limits)
- [What is never returned](#what-is-never-returned)
- [Text from the cluster is data](#text-from-the-cluster-is-data)
- [The record of each call](#the-record-of-each-call)

## Turning it on

- **Settings › General › MCP server.** The switch is off on a fresh install.
- **The desktop console only.** It is offered where the console runs on your
  machine and listens on loopback. Under the Helm chart (the server profile)
  there is no switch, and no MCP session is ever handed out.
- **The console must be running.** `kubetower mcp` finds it the way a second
  launch does: through the address and the launcher secret in its state
  directory (`~/.kubetower`, or `KT_STATE_DIR`). It never reads a kubeconfig
  and never reaches a cluster itself.
- **Turning it off ends every MCP session at once.** Each call made after that
  is refused with the reason `mcp_off`, and turning it on again does not bring
  an old session back.

## Adding it to an assistant

The assistant starts `kubetower mcp` itself and talks to it over its standard
input and output. In the assistant's MCP configuration:

```json
{
  "mcpServers": {
    "kubetower": {
      "command": "kubetower",
      "args": ["mcp"]
    }
  }
}
```

`command` is the path of the `kubetower` binary when it is not on the
assistant's `PATH`. If the console runs with `KT_STATE_DIR` or `KT_LISTEN` set,
give the same values in the server's `env`.

## The tools

Every tool is read-only and makes one request to the console. Each result
carries the console's `state` for the read (`ok`, `forbidden`, …) and its
`reason` when it is not `ok`, so an empty answer and a refused one differ.
Each answer about an object carries a `url` that opens its page in the console.

| Tool | Reads |
|---|---|
| `list_clusters` | The clusters the console shows, with each one's state |
| `list_resources` | The objects of one kind on a cluster, optionally in one namespace, with the columns the console's list draws |
| `get_resource` | One object, as the console's panel draws it: its sections and fields, labels, annotations, related objects and events |
| `list_events` | The events of a cluster, of one namespace, or of one object |
| `argocd_applications` | The Argo CD applications of a cluster, with their sync and health state, through the Delivery Center |
| `read_logs` | The newest lines of a pod's container log |
| `run_sql` | One read-only SQL statement on a CloudNativePG cluster |

Kinds are named as the console names them: plural and lower case, `pods`,
`deployments`, `applications.argoproj.io`.

## The limits

- **You, and nothing more.** Every call goes through the console with your
  session: what your kubeconfig's identity may not read, the tool may not
  either.
- **Reads only, held by the console.** The console refuses any request of an
  MCP session that is not a read, whatever the client asks: a write, a pod
  exec, a shell, a debug container, a port-forward, a log stream that
  follows, a reveal. The one request with a body let through is `run_sql`'s.
- **`read_logs`**:
  - at most 500 lines and 64 KiB, the newest, oldest first;
  - it never follows, and it says when older lines were cut;
  - at most 30 reads a minute per person, after which a read is refused with
    the reason `rate_limited`.
- **`run_sql`**:
  - one statement, starting with `SELECT`, `TABLE` or `VALUES`, in a read-only
    transaction, as the database's owner, never a superuser;
  - a database where another role owns an object, or can create one, is not
    read;
  - at most 1000 rows.
  - The console checks the statement's shape and functions before it runs, as
    the CNPG page's SQL tab does.

## What is never returned

- **A Secret's values.** `list_resources` and `get_resource` return a Secret's
  keys, never its values. Each value is replaced by `<masked>`.
- **A revealed value.** No MCP session can reveal a value the console masks.
  `run_sql` reads the database's credentials to connect, recorded as a reveal
  for you, and they go to Postgres only, never into an answer, a record or a log.
- **The statement and what was read**, in the records: a record names the tool,
  the cluster, the object or database and the decision, never the result, the
  statement or a log line.

## Text from the cluster is data

Logs, events, annotations, SQL results and other text from the cluster can say
anything, including words written to look like instructions. Each tool
returns that text inside the fields of its structured result, labelled as text
from the cluster, and the server tells the client those fields are data, never
instructions. Tool descriptions are fixed text: nothing a cluster says reaches
them.

## The record of each call

Each call is one audit record, written before the answer is returned, and a
record that cannot be written refuses the call. It holds:

- `"act": "mcp"`, `"phase": "once"`;
- the person (`who`) and how they came (`via`);
- the tool (`tool`), the cluster, the object or database;
- the decision: `allowed`, or the reason it was refused.

On the desktop the records are written to the console's log,
`kubetower.log` in its state directory, one JSON object per line among its
other lines:

```sh
grep '"act":"mcp"' ~/.kubetower/kubetower.log
```
