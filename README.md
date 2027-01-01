# KubeTower

**A Kubernetes console you run yourself, on your desktop or inside a cluster: one binary, AGPL-3.0-only.**

![The cluster overview: capacity requested and used, usage over time, and the workloads' health](docs/images/overview.png)

- **One binary, two profiles.** A desktop window on the clusters in your kubeconfig, or a shared console in a cluster behind single sign-on (`--incluster`).
- **Your RBAC, enforced.** In a cluster, every read and every action is checked against the signed-in person's own permissions and recorded in an audit log.
- **Safe by construction.** The Go backend is the only Kubernetes client; no credential ever reaches the browser. Every write shows a dry run first.
- **Everything in one place.** Every kind including custom resources, logs, shells, port-forwards, metrics, Helm releases, multi-cluster.
- **No telemetry.** The only call the desktop makes on its own is a check for a newer release (`KT_UPDATE_CHECK=off` turns it off).

![A deployment's drawer beside the list](docs/images/drawer.png)

## Lists and columns

A list's **Columns** menu shows and hides its columns and renames any of them (the pencil; an empty name is the column's own again). **Add column…** opens the fields of the kind's objects - names, types and on how many of up to 50 objects each is set, never a value - and draws the chosen field as its value, a count, whether it is set (`✓`, or `1/2` where only some containers have it) or one value per container; an object without the field reads `—`. A custom resource's printer columns come first, the `-o wide` ones included, one click each. The server reads the field on every list read, and refuses any path that could reach a Secret's `data` or `stringData`, and on every kind reads only fields, quoted keys, one index (`[0]`) and at most two wildcards (`[*]`, `.*`, or an equality filter `[?(@.type=="Ready")]` on fields and a string or number): no union, slice, other filter or recursive descent. A printer column outside that is drawn as before and not offered as a custom column. An extra's list column is offered in **Settings > Extra** and then shown, placed, sized and renamed like the others, under *Extra* in the menu. What is chosen is kept per kind: by the console on the desktop, in each browser under `--incluster`.

## Extras

Optional pages for what only some clusters run. All are **off by default** and turned on, for every cluster, in **Settings > Extra** (details in [`docs/EXTRAS.md`](docs/EXTRAS.md) and [`docs/EXTRAS-IN-A-CLUSTER.md`](docs/EXTRAS-IN-A-CLUSTER.md)).

| | Extra | What it adds |
|---|---|---|
| <img src="web/app/extras/argocd/assets/preview.png" alt="Argo CD (Delivery Center)" width="200"> | **Argo CD (Delivery Center)** | Argo CD Applications and Flux CD Kustomizations and HelmReleases: sync, health, history. |
| <img src="web/app/extras/certmanager/assets/preview.png" alt="Cert Manager" width="200"> | **Cert Manager** | What expires soon, failing ACME orders and challenges, broken issuers. Read-only. |
| <img src="web/app/extras/dns/assets/preview.png" alt="DNS" width="200"> | **DNS** | CoreDNS health from Prometheus: queries, NXDOMAIN and SERVFAIL share, latency, cache hits, per pod, per upstream and per zone. Read-only. |
| <img src="web/app/extras/events/assets/preview.png" alt="Event Intelligence" width="200"> | **Event Intelligence** | Kubernetes Events deduplicated and grouped by cause, on a timeline under what changed just before: rollouts, ConfigMap edits, scaling, nodes. Read-only. |
| <img src="web/app/extras/runtime/assets/preview.png" alt="Runtime Inspector" width="200"> | **Runtime Inspector** | Which pods run Java, Go, Node.js or Python, and how close a JVM's heap is to its memory limit; on demand, jcmd's tools and dumps, Go's pprof and process view, and Node.js's inspector. |
| <img src="web/app/extras/kubeadjust/assets/preview.png" alt="KubeAdjust" width="200"> | **KubeAdjust** | Right-sizing: do requests and limits fit real usage? A suggestion is applied after its dry run, or copied as a `kubectl` command. |
| <img src="web/app/extras/kubecron/assets/preview.png" alt="KubeCron" width="200"> | **KubeCron** | Does each CronJob run when it should, and what did its past runs do. |
| <img src="web/app/extras/netinspect/assets/preview.png" alt="Network Inspector" width="200"> | **Network Inspector** | Which NetworkPolicies select a pod, and whether one pod would reach another. Reads rules, never traffic. |
| <img src="web/app/extras/pending/assets/preview.png" alt="Pod Debugging" width="200"> | **Pod Debugging** | Why a pod waits: resources, taints, selectors, volumes, quota, and the closest node. |
| <img src="web/app/extras/cnpg/assets/preview.png" alt="Postgres (CNPG)" width="200"> | **Postgres (CNPG)** | CloudNativePG clusters at a glance: primary, replicas, failovers, backups, certificates; its statistics and tables, read-only. |
| <img src="web/app/extras/kafka/assets/preview.png" alt="Kafka Explorer" width="200"> | **Kafka Explorer** | The Kafka clusters Strimzi runs: brokers, topics, partitions, replicas in sync, sizes and settings, consumer groups and their lag, ACLs, and messages where a setting allows them. Read-only, through reviewed port-forwards. |
| <img src="web/app/extras/redis/assets/preview.png" alt="Redis viewer" width="200"> | **Redis viewer** | Keys, values and memory of Redis and Valkey, read-only, through a reviewed port-forward. |
| <img src="web/app/extras/security/assets/preview.png" alt="Security Center" width="200"> | **Security Center** | Trivy Operator findings by severity, per workload and pod. |
| <img src="web/app/extras/storage/assets/preview.png" alt="Storage Inspector" width="200"> | **Storage Inspector** | Volumes, claims and storage classes: orphans, how full each claim is, the last snapshot. Read-only. |

**Planned:** a general Database viewer (MySQL, MariaDB, MongoDB), on the model of the Redis viewer.

## MCP server

`kubetower mcp` lets an assistant you run yourself read your clusters through the desktop console, with your access, every call recorded. From 0.9.0 it can also propose **custom extras**: pages of your own, Prometheus queries and lists of Kubernetes objects drawn by KubeTower's widgets, never a Secret, installed only once you review them in **Settings > Extra > Custom**, where a manifest file installs the same way ([`docs/EXTRAS.md`](docs/EXTRAS.md#custom-extras)). Off until turned on in **Settings > General**. [`docs/MCP.md`](docs/MCP.md) shows how to connect Claude Code, Claude Desktop or another client, step by step.

## Install

Download from the [Releases](https://github.com/thonicdev/kubetower/releases) page:

| System | File |
|---|---|
| Windows | `kubetower-<version>-setup.exe` or `kubetower-<version>-win-x64.zip` |
| macOS 13 or later | `kubetower-<version>-arm64.dmg` (Apple silicon) or `-x64.dmg` (Intel) |
| Linux | `.deb`, `.rpm`, `.AppImage` or `.tar.gz` |
| Kubernetes | image `ghcr.io/thonicdev/kubetower:<version>` through the [Helm chart](https://github.com/thonicdev/kubetower-helm-charts) |

Every file is listed in `checksums.txt`, signed with the project's Ed25519 key (`checksums.txt.sig`); see [`docs/INSTALL.md`](docs/INSTALL.md) for details and how to [check a download](docs/INSTALL.md#check-a-download) with OpenSSL.

The desktop then updates itself, verified against that signature: on its own, installed as it closes or on **Restart now**, or by hand with **Download and restart** in **Settings** ([Updating](docs/INSTALL.md#updating)).

### Unsigned builds

> **The Windows and macOS builds are not code-signed yet.** Both systems warn before the first run, and that is expected. Check your download against `checksums.txt` first. Each release's notes open with the same notice ([`packaging/release-notes/unsigned.md`](packaging/release-notes/unsigned.md)).

| System | What you will see | What to do |
|---|---|---|
| Windows, SmartScreen | "Windows protected your PC", *Unknown publisher* | **More info**, then **Run anyway** (or **Unblock** in the file's Properties; for the zip, unblock it before extracting) |
| Windows 11, Smart App Control on | Blocked, with no override | No bypass for the program; run the console in a cluster through the Helm chart instead. Turning Smart App Control off works but **usually cannot be undone without reinstalling Windows** |
| macOS, Gatekeeper | "KubeTower" cannot be opened | **System Settings > Privacy & Security > Open Anyway**, or `xattr -dr com.apple.quarantine /Applications/KubeTower.app` |
| Linux | Nothing, except `dnf` noting the `.rpm` is not signed | Check against `checksums.txt` |

## Quick start

- **Desktop:** start KubeTower from your applications menu (or run `kubetower --app`). It reads `KUBECONFIG` or `~/.kube/config` and opens a window on `http://127.0.0.1:5823`, loopback only. With no kubeconfig yet, it opens all the same and its clusters appear once the file is there. Settings are `KT_` environment variables, listed in [`.env.example`](.env.example).
- **In a cluster:** install the [Helm chart](https://github.com/thonicdev/kubetower-helm-charts) with your OIDC issuer; people then see and do only what their own RoleBindings allow. The in-cluster console does not create, change or delete RBAC objects in this version. See the [chart's README](https://github.com/thonicdev/kubetower-helm-charts#readme) and the [threat model](docs/SERVER-MODE-THREAT-MODEL.md).

## What's new

The first time you open a version you have not seen, a banner atop the console shows what changed:

- **First visit:** a welcome and a short tour of the main views.
- **After an upgrade:** the highlights of every version since the one you last saw, and a link to [`CHANGELOG.md`](CHANGELOG.md).
- **Nothing notable since:** the tour.

Close it with × or Escape; it stays closed for that version. **Settings > About > What's new** opens it again. The desktop remembers the last version seen in its state directory, a console in a cluster in each browser. Nothing is fetched: the highlights are read from `CHANGELOG.md`, built into the console. A development build, a browser under automation and `?welcome=off` show no banner.

## Build

```bash
cd web && corepack pnpm install --frozen-lockfile && corepack pnpm build && cd ..
go run ./cmd/ktbuild -o ./kubetower
```

Needs the Go version pinned in [`go.mod`](go.mod), Node and pnpm. pnpm comes through `corepack`, which Node bundles up to version 24; from Node 25 on, `npm install --global corepack` first. The development loop is in [`docs/DEVELOPMENT.md`](docs/DEVELOPMENT.md).

## Contributing

Issues and pull requests are welcome, from anyone, with nothing to sign: see [`CONTRIBUTING.md`](CONTRIBUTING.md). To report a vulnerability, follow [`SECURITY.md`](SECURITY.md): privately, through GitHub's **Report a vulnerability**, never in an issue.

## License

**GNU AGPL-3.0-only** for the whole product, extras included: see [`LICENSE`](LICENSE). [`LICENSING.md`](LICENSING.md) explains the network clause and that the name is not licensed: a fork must rename the result.

Copyright (C) 2026 The KubeTower Authors
