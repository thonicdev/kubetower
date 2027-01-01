# Extras

The [README](../README.md#extras) lists the extras. This page says how they are
turned on, on each profile, and what three of them do in detail. Pages of your
own are [custom extras](#custom-extras).

Some pages are **extras**: features many clusters have no use for, because each
reads something only some clusters run. They are part of the console, built from
this repository and under the same license as every other page.

| Key | In the menu | What it adds | What the cluster must run for it to say much |
|---|---|---|---|
| `argocd` | Delivery Center | Argo CD Applications and Flux CD Kustomizations and HelmReleases: sync, health, history, and what is being deleted | Argo CD or Flux CD |
| `kubecron` | KubeCron | Whether each CronJob runs when it should, and what its past runs did | Nothing for the verdicts; a KubeCron collector for run history, found by itself (the Service labeled `kubecron.io/collector=true`, its token in `kubecron-api` beside it) or set for each cluster in Settings › Extra |
| `kubeadjust` | KubeAdjust | Whether each workload's requests and limits are the right size, and suggestions to apply after a dry run or to copy as `kubectl set resources` commands | metrics-server; a Prometheus for a seven-day window; the `nodes/proxy` permission for disk figures; `list limitranges`, for an applied suggestion to say which limit refuses its new pods (a refused read is said) |
| `kafka` | Kafka Explorer | The Kafka clusters the Strimzi operator runs: state, version and listeners; brokers with the disk they use, the partitions they lead and the active controller; topics with their partitions, those under-replicated, size, offsets and settings, and the `KafkaTopic` that declares each; consumer groups with their state, members and lag; ACLs by principal. **It never writes**: every request it can send a broker is a read on a fixed list, refused on the connection otherwise. Each look opens one port-forward to each broker, two at a time, reviewed for you, and closes them. **The messages of a topic** are behind a setting of their own, off at first | Strimzi; `create pods/portforward` on the broker pods; where every listener asks for credentials, `list` on its `KafkaUser`s and `get` on the Secret of the one it is read as |
| `redis` | Redis viewer | The keys, values and memory of the Redis and Valkey instances the cluster runs, found from their Services. **It never writes**: every command it can send is a read on a fixed list, refused before it leaves otherwise. Each look opens one port-forward, reviewed for you, and closes it. An instance with a password is opened with the one its own pod is started with, read through the console's reveal - so you need `get` on that Secret - and never shown, stored or put in an address | A Redis or Valkey Service |
| `runtime` (formerly `jvm`, still accepted) | — (Runtime Inspector, from the panel) | Which pods probably run Java, Go, Node.js or Python ([how](#how-the-runtime-inspector-reads-a-runtime)); for Java, recognized from its spec alone - the image (a Java runtime image, a `-jre` or `-jdk` tag, a known Java product such as Kafka or Keycloak), a command line that starts `java` or carries JVM options, or `JAVA_TOOL_OPTIONS`, `JDK_JAVA_OPTIONS` or `JAVA_HOME` in the environment - and, for each Java container, its estimated maximum heap and how close that comes to its memory limit: a warning above 75 % of the limit, an error when an explicit `-Xmx` reaches it. The 75 % line is a heuristic, not a JDK rule. The page counts the Java pods by risk in tiles that filter, draws each container's heap, the room outside it, its limit and the 75 % line on one bar, with the working set from metrics-server as a mark where it is measured, and groups by namespace or by workload; a "Runtime" column on the Pods, Deployments, StatefulSets, DaemonSets, ReplicaSets and Jobs lists carries the worst grade. It reads the spec only: an image whose entrypoint starts Java with nothing in the spec is not recognized. On a Java pod, a tile on its Details and a **JVM tab** ask the JVM itself, on a click: see [below](#the-runtime-inspectors-jvm-tab). A Go container's tab reads pprof ([Go tab](#the-runtime-inspectors-go-tab)), a Node.js container's opens its inspector ([Node.js tab](#the-runtime-inspectors-nodejs-tab)), a Python container's reads its processes and `/metrics` on a click ([Python tab](#the-runtime-inspectors-python-tab)) | Pods running a JVM, Go, Node.js or Python |
| `events` | Event Intelligence | Kubernetes Events made readable: repeats counted once per object (`BackOff × 214`), grouped by cause across objects and unfolded per object, set on a timeline under what changed just before - a rollout of a Deployment, StatefulSet or DaemonSet with its revision, a ConfigMap edit, an edit of an HPA, a PDB, a NetworkPolicy, an Ingress or a Service that concerns the workload (its scale target, the pods its selector matches, an Ingress's backend Services), scaling, a new or failing node - with tiles that filter (warnings, crash loops, OOM kills, scheduling failures, objects touched), a 15 min, 1 h or 3 h window, and filters by namespace, type and kind. **It reads only, and says "since", never "because"**: a change is shown ahead of the groups that began after it. On a Pod, Deployment, StatefulSet, DaemonSet, ReplicaSet or Job, the **Activity tab** draws the same timeline and causes narrowed to the object and its pods, in place of the core's plain list of events (its changes and rollouts stay below). Their lists can show an **Events column**, hidden until ticked: the Warnings of the last hour on each row and what it owns (a recreated pod's row and Activity tab count only that pod's; a repeat that began before the hour is counted whole, and the hover says since when, as do the page's counts), the latest change on hover, one read per list. A row reads `?` where the person may not list Events in its namespace and `n+` where a read its count depends on (pods, ReplicaSets; a pod row's too, the pods telling a recreated pod from the earlier one) left the namespace out or was cut short, never a 0. Where a read came back narrowed, a namespace it returned no row from is asked about with a one-object read, at most 60 a build, each build resuming where the person's last one stopped; the answer is kept for that person only, 1 min when readable and 5 min when refused, so a revoked grant reads `0` for about 2 min 45 s (the core's 1 min review hold, plus the 1 min a readable answer is kept, plus the 45 s an aggregate lives, plus the probe's own call, up to 30 s: 1 min 45 s more than the core alone, plus that call); a namespace not asked about yet, or whose read failed without a refusal, reads `n+`, and is asked again in its turn. A namespace whose access review could not be made, a timeout included, reads `?`, and that build is kept 45 s like any other. Each list with the column ticked asks every 15 s, and the answer comes from the all-namespaces aggregate of the hour (events, pods, ReplicaSets, ControllerRevisions, ConfigMaps, nodes and the five kinds of edits), rebuilt at most every 45 s per person, whatever namespace the list shows. A ConfigMap's data, an edited object's spec beyond its target or selector, and Secrets are never read | Nothing; `list replicasets`, `controllerrevisions`, `configmaps`, `pods`, `nodes`, `horizontalpodautoscalers`, `poddisruptionbudgets`, `networkpolicies`, `ingresses` and `services` for the changes (a refused read is said, and the rest still shows) |
| `netinspect` | Network Inspector | Which NetworkPolicies select each pod, which peers and ports their rules allow, and whether one pod would reach another, with the policy and rule that decide on each side. **It reads the rules, never traffic**: every edge it draws is dashed and says so | NetworkPolicies, and a network plugin that applies them (flannel alone does not, and the page says so) |
| `pending` | — (Pod Debugging, from the panel) | Why each Pending pod waits - resources, taints, node selector, pod affinity, topology spread, volumes, a quota that refused its creation - which node comes closest on what can be computed from the specs, what it would take to start it, and whether cluster-autoscaler or Karpenter is bringing a node. It never writes; pod affinity and spread are the scheduler's word, never recomputed | Nothing; `list nodes` for the node checks (without it, the scheduler's reasons alone), and `list configmaps` and `list nodepools` (`karpenter.sh`) to tell which autoscaler runs when the events name none |
| `cnpg` | Postgres (CNPG) | Every CloudNativePG cluster at a glance: primary and replicas, instances ready, switchovers and failovers, WAL archiving, the last successful backup and certificate expiry, with counts that filter the clusters needing a look; a Postgres tab and tile on an instance pod and on a Cluster, and the instance's role in the Pods list. **Read-only**; on a cluster's page, **Connect** reads its statistics (connections, cache hit, transactions, database sizes, standbys) with the Secret's role, and its tables' rows, 100 at a time, in any database its user may open, through fixed, read-only statements as the database's owner, its **SQL** tab runs one read-only statement the person writes, **Read lag** runs one fixed read-only `psql` query in the primary, and it writes out the `kubectl cnpg` lines for a back-up, restart, reload and promote to copy (none is run) | The CloudNativePG operator, and the right to list its resources (`postgresql.cnpg.io`), which Kubernetes' `view` role does not grant |
| `certmanager` | Cert Manager | What expires in the next 30 days: every certificate cert-manager manages with the days it has left, on a 90-day strip and in counts that filter; then the ACME orders and challenges that are failing, with their reason, and the issuers that are not ready. **It never writes and never reads a Secret**: the dates are the ones cert-manager writes on its Certificates | cert-manager |
| `security` | Security Center | What trivy-operator found in the cluster's images and workloads: vulnerabilities by severity, each CVE counted once per image, failed configuration checks and exposed secrets, by namespace, by image and by workload, the worst first, and which workloads a LoadBalancer or NodePort Service or an Ingress reaches from outside; a workload's own CVEs, failed checks and secrets on its page; the cluster's own reports (its components, cluster-scoped objects, control plane and nodes) below the workloads; an RBAC view of the Roles and ClusterRoles trivy-operator assessed, and a Compliance view of each standard's controls (NSA, CIS, Pod Security Standards), passed and failed; and a Security cell in the Pods, Deployments, StatefulSets, DaemonSets, ReplicaSets, Jobs and CronJobs lists. **It never writes, never scans and never sends a secret's matched text**: it reads trivy-operator's reports, the overview their counts alone, and a workload with no report reads "not scanned", never clean | trivy-operator, and the right to list its reports (`aquasecurity.github.io`), which Kubernetes' `view` role does not grant |
| `storage` | Storage Inspector | The PersistentVolumes, PersistentVolumeClaims and StorageClasses, with their orphans - a Released or never-bound volume (its reclaim policy beside it: Retain keeps the disk), a claim no pod mounts, a claim whose StatefulSet is gone, a class nothing uses - how full each mounted claim is, graded at 80 and 90 %, and the last VolumeSnapshot of each claim. A Storage tab on claims and on the pods that mount one, and a tile on the cluster's page. **Read-only**: an orphan links to its own page. The fill comes from the cluster's Prometheus or VictoriaMetrics (`kubelet_volume_stats_*`, through `Host.VolumeFill`, for the claims the person may list), and for the claims it does not hold from each kubelet's stats summary through `nodes/proxy`; the page names the source, and with neither the page says No metrics available, never 0 %. Snapshot kinds not installed and installed but refused are two different badges | Nothing for the inventory; a Prometheus or VictoriaMetrics scraping the kubelets, or `nodes/proxy` (`rbac.nodeProxy` under the chart), for the fill; the CSI snapshotter's CRDs for snapshots |
| `dns` | DNS | How CoreDNS is doing, from its Prometheus metrics: queries per second, the NXDOMAIN and SERVFAIL share, p50 and p99 latency and the cache hit rate, in five tiles that filter, three charts and a bar per CoreDNS pod and per upstream, over 15 min, 1 h or 6 h. An upstream that stopped answering reads "No answers". On CoreDNS's Service and pods, a compact line ("412 q/s" and the worst graded figure) leads to the page. **It never writes and sends Prometheus only fixed queries**: no query text comes from the page, and a series is shown only if it belongs to a CoreDNS pod the person may list. The scrape may or may not label series with `pod`; the pod is then matched on the `instance` address | CoreDNS, and a Prometheus scraping its metrics port (9153); `list pods` in the namespace CoreDNS runs in |

Two extras have no entry in the menu and are reached from the panel of what they are about: Runtime Inspector from a Java pod, Pod Debugging from a Pending pod. Their pages are still routed. The Redis viewer has its entry, and is also reached from a Service's panel, by its tab, and from a Service's or a Pod's, by its tile.

---

## How an extra reads a large kind

Every list an extra makes goes through `Host.List`, reviewed for the person and narrowed to the namespaces they may list. Two fields of `extension.ListQuery` keep a list of large objects light:

- `Columns` reads the kind as the API server's table: its printer columns and each object's metadata, never its body. The Security Center's overview reads trivy-operator's reports this way.
- `Each` walks the list page by page (`extension.EachPageSize` objects a request) and hands every object to the callback, dropping each page once walked, so what stays in memory is one page and what the callback keeps. Under narrowing, only the namespaces the person may list are read. An error from the callback stops the read and comes back as it is. `Each` and `Columns` together are refused.

## Turning an extra on

- **Every extra is off until it is turned on**, on the desktop, in a container
  and in a cluster. **Settings → Extra** lists every extra this build carries,
  one tile each, a row on a phone: its emblem, gray while the extra is off, its
  state, one switch that turns it on (and off again) for every cluster, and
  **Edit** for the extra's own settings (Argo CD's column in the lists, for
  one). Its name opens **About**: what the extra does, reads and needs. The
  choice is kept in the state directory.
- **An extra that cannot run on the picked cluster** - what it reads is not
  served there, or the person may not `use` it - carries an **Unavailable**
  badge naming what is missing; it is left out of that cluster's menu and its
  page says it is unavailable there. Nothing is stored for that: it is asked
  of the cluster.
- **When the cluster runs what an extra reads** - a Redis Service, for the Redis
  viewer - the console may suggest turning it on, in a one-line banner with
  *Turn on* and *Not now*.
- **On the desktop and in a container**, `KT_EXTRAS`, a comma-separated list of
  keys read at start-up, pins one on or off for every cluster, and its tile
  then says so, its switch disabled.
- **In a cluster**, the chart's `extras` value says which extras this
  installation **may** turn on. It reaches the console as `KT_EXTRAS`, which
  there pins nothing: an extra it names is still off on a cluster until a person
  holding the verb `use` on it - `use` on the resource `<key>` of the API group
  `extras.kubetower.dev`, granted with an ordinary ClusterRole - turns it on in
  Settings → Extra. Whoever may turn an extra on may also change its settings,
  and nobody else can: the write is reviewed for the person signed in and
  refused without `use`, and each one is written to the audit log (who, which
  extra, which cluster, on or off). The same `use` is what reaches an extra
  that is on: a person without it is refused at the extra's address (403) and
  does not see it in the menu. An extra the values do not name is listed
  with its button disabled and the reason. **This needs one replica and its
  state volume**: with several replicas, or with no state volume, the switch is
  not registered, every extra stays off, and the tab says why.

  [EXTRAS-IN-A-CLUSTER.md](EXTRAS-IN-A-CLUSTER.md) says how the values, `use`
  and the person's own RBAC combine, with a complete example to copy: the Redis
  viewer given to one group for one namespace.

  ```yaml
  # A ClusterRole that lets a group use KubeAdjust and the Redis viewer.
  apiVersion: rbac.authorization.k8s.io/v1
  kind: ClusterRole
  metadata:
    name: kubetower-use-extras
  rules:
    - apiGroups: [extras.kubetower.dev]
      resources: [kubeadjust, redis]
      verbs: [use]
  ```

- **An extra's list column**, once ticked under its extra, is in the list's
  **Columns** menu under *Extra*, with the extra's name: shown or hidden,
  dragged to its place, sized and renamed like any other column, and kept
  under the key `x.<extra>.<column>` with the kind's other column choices.
- **An extra's own settings** are kept for every cluster (Argo CD's column in
  the lists, the Runtime Inspector's tools image) or, where they name something
  of one cluster (a URL, a collector, a Secret, a relay), for that cluster: the
  Edit window puts the latter under the cluster's name. `KT_EXTRA_SETTINGS`, a comma-separated list of
  `<extra>.<setting>=on|off` read at start-up, pins one for every cluster on any
  profile, and the tile then draws it as pinned
  (`KT_EXTRA_SETTINGS=argocd.list-column=on` shows the column).

---

## KubeAdjust

**KubeAdjust changes the cluster only when you apply a suggestion.** Each
suggestion of a namespace has **Apply…** beside its command to copy. It first
makes a dry run and shows what the container asks for now, which pods restart
and how, and whether Argo CD, Helm or another object may put the old value
back; then the button applies it. The value is the server's, worked out again
as you apply it, and never one the browser sends. A workload that changed since
the dry run is refused, and so is one an admission webhook would not take, in the
cluster's own words. A LimitRange refuses pods, never the change itself: the dry
run names the one that would refuse the new pods, its container and its limit, and
the answer says it again once the change is made. It says *Not checked* where the
LimitRanges could not be read; a quota is not looked at. A ReplicaSet its Deployment
runs is not changed: the Deployment would put it back. When no answer comes back,
the page says that the result is not known and offers to check. It needs `get` and `patch`
on that workload, it is recorded like every other write, and a read-only
cluster offers no Apply. It reads through the same doors the
console's own lists use, so it shows what the person signed in may list. It
opens on a headline - what is at risk, what the over-sized requests would give
back, how much of what is requested is used - and its three views are the
namespaces (what to act on first, then each namespace's requests, use and
idle reservation), the nodes (what each machine has, reserved and used, with a
count per state that filters the list) and one namespace (each workload's
containers, volumes and findings, and every command in one block). A
**KubeAdjust tab** in a Node's panel gives that node's requests, limits and
usage against allocatable for CPU, memory and ephemeral storage, its pods, and
the recommendations that concern it.
A KubeAdjust tab in a workload's panel, for every workload a pod template
sizes, gives that workload's containers' requests, limits, use and
recommendations.

It respects what already sizes a workload: no request reduction is suggested
for a resource an HPA scales on as a share of the request, and nothing for a
workload a VPA applies its own recommendations to.

Its four notes say what the page was built from - one line of sources, with
whatever failed spelled out - and they are what makes an empty page readable:

- **Usage** - each container's CPU and memory, from metrics-server, now. Without
  it nothing is sized, and the page says *not measured* rather than *nothing to
  change*.
- **Node capacity** - the nodes' allocatable, the ceiling no increase is
  suggested past. Without it suggestions are not capped.
- **Disk** - what the kubelets say about ephemeral storage and volumes, and how
  many of them answered. A refused `nodes/proxy` leaves disks *unmeasured*, not
  empty.
- **History** - whether a seven-day window was read from Prometheus, and for how
  many containers. Without one, every suggestion rests on a single sample per
  replica: no P95, no burst ratio, no trend, and its confidence is low. With one,
  each CPU and memory suggestion says how much it rests on - high for a week of
  usable series, medium for a day to a week - and a container with under a day
  gets no recommended value. A request is sized on the P95 of CPU and the peak
  of memory, leaving out the minutes after a start and any crash-looping replica.
  A workload's week includes the pods an earlier rollout replaced, when their
  names tie them to it and to nothing else. A large scope is read in batches of
  500 containers; a batch that cannot be read is named in the note, and the rest
  of the window is drawn. The console keeps a window it read for up to twenty
  minutes; one a minute old or more is drawn with its age ("History read 12
  minutes ago").

---

## How the Runtime Inspector reads a runtime

Each container is read from its pod's spec alone; nothing runs in it. The
strongest hint decides: a command line (`java`, `node`, `npm`, `python3`,
`gunicorn`, `uvicorn`…) over an environment variable (`JAVA_TOOL_OPTIONS`,
`NODE_OPTIONS`, `PYTHONUNBUFFERED`, `GOMEMLIMIT`…) over the image's name. For
Node.js, Python and Go the command line counts by the program it starts - its
first word, or the one after `sh -c`, `exec` or `env` - never by a word among
its arguments. A container with a Java hint stays Java unless its command line
starts another runtime: `node`, `python`, a Python server such as `gunicorn` or
`uvicorn`, `npm`, `npx` or `pnpm` (not `yarn`, which is also Hadoop's); `deno`
or `bun` leave it unread. A mesh proxy (`istio-proxy`, `linkerd-proxy`,
envoy) and a container named `*-exporter` are not read. An init container that
runs to completion is not read; a native sidecar is. The banner that offers the
inspector leaves out a container read as Go from its image's name alone
(coredns, etcd, Prometheus).

The pod's annotation wins over every hint:

```yaml
metadata:
  annotations:
    kubetower.io/runtime: python                 # every container
    kubetower.io/runtime: app=go,metrics=none    # per container; none takes one out
```

A bare runtime leaves the mesh proxies out; one named per container reaches
it (`istio-proxy=java`).

The Runtime column names each runtime a pod or workload runs (`Java · Go`),
toned by the worst Java container's heap risk where there is one. A pod gets a
tab per runtime: JVM, Go, Node.js, Python.

On a cluster in `KT_READONLY_CLUSTERS` the tabs run nothing and open no tunnel:
jcmd, pprof, the Node.js inspector and its snapshot, and the Python processes
and `/metrics` answer `read_only`, and the audit log holds only the refusal.

What each tab runs, and when:

| Tab | When it opens | On a click |
|---|---|---|
| JVM | nothing (the pod's spec only) | `jcmd` in the container (`create pods/exec`, recorded) |
| Go | one tunnel to `/debug/pprof/`; where it does not answer, **Process** reads once (below) | the pprof actions below; **Process**: a fixed `/proc` script in the container or a tool container (`create pods/exec`, recorded) |
| Node.js | one tunnel to the inspector | the inspector actions below |
| Python | nothing (the pod's spec only) | **Read**: a fixed `/proc` script in the container (`create pods/exec`, recorded); **Check**: `/metrics` through a tunnel (`create pods/portforward`, recorded); **Stacks** and **Flame graph**: py-spy in a tool container (`create pods/exec`, recorded) |

### The tool container

A container with no shell, no JDK or no reader of its own is read from beside
it: an ephemeral container from the kubetower-tools image (busybox, jattach,
py-spy), pinned by digest, added to the pod only on a confirmed click after the
plan is drawn (`patch pods/ephemeralcontainers` and `create pods/exec` on the
pod, both reviewed for the person and recorded). Kubernetes cannot remove it:
it stays in the pod's spec until the pod is deleted, and the pod's Details
count it (`1 ephemeral`).

| | |
|---|---|
| Image | `ghcr.io/thonicdev/kubetower-tools`, pinned by digest in each release; Settings › Extra, **Tools image**, or `KT_TOOLS_IMAGE` replaces it, and only a digest (`@sha256:`) is taken |
| On or off | Settings › Extra, **Tool containers**, per cluster; on unless set off |
| Process | `sleep` for its life: 5 min, at most 15; one with less than a minute left is not reused, nor a `python` one with less than its longest record (60 s), the record's 30 s slack and the 60 s find before it |
| User | the target container's user and group, or root for `python` (below); every capability dropped but its purpose's, no privilege escalation, a read-only root filesystem, the runtime's default seccomp profile |
| Each command | `timeout`, `nice -n 19`, and `ulimit -v` at its purpose's ceiling |

| Purpose | Tab | Memory the pod must have left | `ulimit -v` | Capability |
|---|---|---|---|---|
| `proc` | Go | 16 MiB + 32 MiB | 64 MiB | none |
| `jvm` | JVM | 32 MiB + 32 MiB | 128 MiB | none |
| `python` | Python (py-spy) | 64 MiB + 32 MiB | 512 MiB | `SYS_PTRACE` |

An ephemeral container carries no resources and runs in the pod's cgroup, so
what it takes comes out of the workload's own limit: a pod with less memory
left than the purpose's line is refused (`low_headroom`). The other refusals,
before anything is added: `tools_off`, `tools_image`, `uid_unknown` (the
target's user could not be read), `not_supported_here` (a static pod's mirror),
`verb_denied`, `unreviewed`, `pod_security` (the namespace's level, see
[the access table](EXTRAS-IN-A-CLUSTER.md#runtime-inspector-runtime-formerly-jvm)),
`admission_denied` (a webhook), `bad_purpose`, `runs_as_non_root` (`python` on a
pod whose target container runs with `runAsNonRoot: true`: the container's own
value where it sets one, else the pod's, as Kubernetes applies them, so a pod
that sets `true` and a target that sets `false` is not refused); and after it,
`tools_not_started`.

An extension's tab runs only the console's own wrapped commands in a tool
container (`timeout`, `nice`, an address-space limit, then the tool). The
console's Pods terminal opens no `kt-tools-*` container at all, whatever the
command. Neither is the boundary: anyone allowed `create pods/exec` on the pod
reaches the container with `kubectl exec`.

### Every answer the Runtime Inspector refuses with

| Code | HTTP | Means |
|---|---|---|
| **Any tab** | | |
| `unknown_cluster` | 404 | The cluster is not one the console reaches. |
| `unknown_pod` | 404 | No such pod in the namespace: deleted or replaced. |
| `unknown_container` | 404 | The pod has no such container. |
| `unreadable_pod` | 502 | The pod was returned and its spec could not be read. |
| `list_failed` | 502 | The pods could not be read. |
| `list_forbidden` | 403 | The cluster refused the person the read: the pods, their usage, or the memory history. |
| `list_unreviewed` | 503 | Whether the person may make that read could not be asked, so none was made. |
| `bad_request` | 400 | A request no page of the console makes. |
| `not_running` | 409 | The pod is not running. |
| `read_only` | 403 | The cluster is in `KT_READONLY_CLUSTERS`: no command, tunnel or dump. |
| `exec_forbidden` | 403 | The person may not `create pods/exec` on this pod. |
| `exec_unreviewed` | 503 | Whether the person may exec could not be asked. |
| `exec_busy` | 429 | Too many extension commands are already running. |
| `exec_failed` | 502 | The command could not be run in the container. |
| `exec_timed_out` | 504 | The command did not finish within its deadline and was stopped. |
| `no_stream` | 501 | This console cannot stream a file out of a container. |
| `no_tunnel` | 501 | This console cannot open a tunnel to a pod. |
| `tunnel_forbidden` | 403 | The person may not `create pods/portforward` on this pod. |
| `tunnel_unreviewed` | 503 | Whether the person may port-forward could not be asked. |
| `tunnel_failed` | 502 | The tunnel to the pod could not be opened. |
| `history_failed` | 502 | The memory history could not be read from Prometheus. |
| **Tool container** | | |
| `needs_tools` | 409 | No shell in the container: read it from a tool container. |
| `tools_off` | 409 | Tool containers are off on this cluster. |
| `tools_image` | 409 | No tools image pinned by digest. |
| `bad_purpose` | 400 | Not a tool container purpose. |
| `uid_unknown` | 409 | The target container's user could not be read. |
| `not_supported_here` | 409 | The pod cannot take an ephemeral container (a static pod's mirror). |
| `low_headroom` | 409 | The pod has less memory left than the purpose's line. |
| `runs_as_non_root` | 409 | `python` on a pod or target container whose spec sets `runAsNonRoot: true`: its tool container runs as root. |
| `verb_denied` | 403 | Needs `get pods`, `patch pods/ephemeralcontainers` and `create pods/exec` on the pod. |
| `unreviewed` | 503 | The person's access could not be checked. |
| `pod_security` | 403 | The namespace's Pod Security level refuses the purpose. |
| `admission_denied` | 403 | An admission webhook refused the container. |
| `tools_not_started` | 502 | The tool container did not start. |
| **Go** | | |
| `not_go` | 422 | Nothing in the spec says the container runs Go; `kubetower.io/runtime` can. |
| `pprof_unreachable` | 502 | pprof did not answer on its port. |
| `pprof_failed` | 502 | The goroutine dump could not be read. |
| `bad_profile` | 400 | Not a profile or a length the tab downloads. |
| `process_unreadable` | 422 | The reader lacks the rights to read the processes here, or they run the same executable as its shell. |
| `process_gone` | 404 | The process chosen is no longer there. |
| **Node.js** | | |
| `not_node` | 422 | Nothing in the spec says the container runs Node.js. |
| `no_node` | 422 | No `node` program in the container to open the inspector with. |
| `no_node_process` | 422 | No Node.js process found, or the one asked exited. |
| `choose_process` | 409 | Several Node.js processes: one is picked. |
| `inspector_closed` | 422 | The inspector does not answer: open it first. |
| `inspector_exposed` | 422 | An option names a host beyond loopback: the inspector is not opened. |
| `inspector_unread` | 422 | `--env-file` or a config file may set options that are not read. |
| `sigusr1_disabled` | 422 | The process runs with `--disable-sigusr1`: its inspector cannot be opened. |
| `inspector_refused` | 422 | The process was signalled and its inspector did not answer. |
| `inspector_failed` | 502 | The inspector could not be opened. |
| `inspector_busy` | 503 | The console holds as much from inspectors as it allows. |
| `inspector_share` | 503 | This session holds its share of what the console takes from inspectors. |
| `inspector_too_large` | 502 | An inspector message beyond what the console holds. |
| `bad_inspector_query` | 400 | Not a pid, or not a read the tab makes. |
| **Python** | | |
| `not_python` | 422 | Nothing in the spec says the container runs Python. |
| `no_process_reader` | 422 | Neither `sh` nor `python3` in the container to read the processes with. |
| `no_python_process` | 404 | py-spy found no Python process in the container. |
| `ptrace_denied` | 403 | The kernel refused py-spy the process: the node's `ptrace_scope` is named. |
| `python_unsupported` | 422 | py-spy cannot read this Python: a version it does not know, or no interpreter it finds. |
| `bad_duration` | 400 | A flame graph takes 10, 30 or 60 seconds. |
| `record_unreadable` | 502 | py-spy finished and its record could not be read, or was larger than 4 MiB. |
| `process_read_failed` | 502 | The processes could not be read. |
| **JVM** | | |
| `no_jvm` | 422 | No JVM runs in the container. |
| `no_jcmd` | 422 | The image has no `jcmd`. |
| `jcmd_failed` | 502 | `jcmd -l` failed. |
| `choose_jvm` | 409 | Several JVMs: one is picked. |
| `attach_disabled` | 422 | The JVM runs with `-XX:+DisableAttachMechanism`, or OpenJ9's attach API is closed. |
| `uid_mismatch` | 422 | The JVM runs as another user than the attacher, which is not root. |
| `reduced_signals` | 422 | No attach socket, and `SIGQUIT` would end the JVM (`-Xrs`). |
| `attach_needs_signal` | 422 | No attach socket, and the cluster's **JVM attach signal** is off. |
| `confirm_signal` | 409 | No attach socket: opening one sends `SIGQUIT`, once confirmed. |
| `attach_busy` | 409 | A `SIGQUIT` to this JVM is already being answered. |
| `attach_unread` | 422 | The JVM's flags or mappings could not be read from the tool container. |
| `tmp_not_writable` | 422 | No attach socket, and the JVM's `/tmp` is not writable for the trigger file. |
| `no_jattach` | 422 | The tools image has no `jattach`. |
| `attach_refused` | 422 | jcmd could not attach: another user, or the attach mechanism is off. |
| `no_such_value` | 404 | The JVM no longer has the value asked: restarted. |
| `no_perfdata` | 422 | No performance file for this JVM; a file whose process is not a `java` is named, and read only where no `java` runs and the process is not seen to run no JVM. |
| `not_hotspot` | 422 | OpenJ9 writes no performance file. |
| `perf_unreadable` | 502 | The performance file, or the list of JVMs, could not be read whole. |
| `not_confirmed` | 400 | A heap dump is taken only once confirmed. |
| `no_space` | 507 | No room in `/tmp` for the dump. |
| `heap_too_large` | 413 | The dump is larger than the console streams. |
| `heap_dump_failed` | 502 | The heap dump failed. |
| `no_read_back` | 422 | No program in the image to read the file back with. |
| `bad_seconds` | 400 | Not a recording length the tab offers. |
| `recording_busy` | 409 | A recording of this JVM is already running. |
| `jfr_unavailable` | 422 | This JVM has no Flight Recorder. |
| `jfr_failed` | 502 | The recording failed. |

## The Runtime Inspector’s Go tab

A Go container's tab reads `net/http/pprof` where the application serves it,
through a tunnel to the pod (`create pods/portforward`, recorded). The port is
the pod's `kubetower.io/pprof-port` annotation (`6060`, or `app=6060,worker=6061`),
else a container port named `pprof`, else 6060. The tab asks `/debug/pprof/`
when it opens; where it does not answer, the pprof actions are left out and
the **Process** view below is read once, on arrival.

| Action | Asks | Gives |
|---|---|---|
| Goroutines | `goroutine?debug=2` | the goroutines grouped by state and stack, the longest wait, a filter, the dump as a file |
| Heap profile | `heap` | `.heap.pb.gz`, for `go tool pprof` |
| CPU profile | `profile?seconds=10`, `30` or `60` | `.cpu.pb.gz` |
| Trace | `trace?seconds=5` or `10` | `.trace`, for `go tool trace` |

No other pprof endpoint is asked, no signal is sent (`SIGQUIT` ends a Go
program) and no debugger attaches.

### Process, with or without pprof

**Process** reads the Go process from `/proc`, with or without pprof:
threads by state, resident and proportional memory and swap, file
descriptors against their limit, the address-space limit, CPU time and
context switches, the process's own TCP sockets (listeners first, at most 64),
and the Go version, main module and module list from its binary's build
information. Goroutines and the Go heap still need pprof.

It runs a fixed shell script in the container (`create pods/exec`, recorded):
shell builtins and `readlink` over `/proc/<pid>`, never its memory, its
environment or its command line. The build information is read with
`debug/buildinfo` over 4 KiB blocks of `/proc/<pid>/exe` fetched by `dd`, in
at most 12 reads and 512 KiB, so a view costs a few recorded execs; a binary that is not Go,
or a container with no `dd`, says *Go version unknown* and why. Where several
processes run in the container, they are offered to pick from; a pod whose
containers share their processes, or that runs on the host's, says so. A container with no
shell is read from a tool container of purpose `proc` (no capability, added
only on the person's click), which sees the target's processes.

## The Runtime Inspector’s Node.js tab

A Node.js container's tab says whether its inspector answers, through a
tunnel to the pod. The port is `--inspect=[host:]port` or `--inspect-port`
from the command line or `NODE_OPTIONS`, else 9229.

**Open inspector** is a confirmed click that changes the process: it runs
`node -e` with a fixed script in the container (`create pods/exec`, recorded)
that calls `process._debugProcess(pid)` on the container's Node.js process, as
`node inspect -p` does. The inspector then **stays open until the process
restarts**, on the pod's loopback, and anyone who reaches that port can run
code in the process. **It is opened only where no option names a host beyond
loopback**: before the signal, the script reads the process's command line and
the first `NODE_OPTIONS` of its environment (an image's `ENV` included), as
Node reads them (`_` or `-` in a name, quoted words), and refuses when any
`--inspect*` host named there, the application's own arguments included, is
not `127.0.0.0/8`, `localhost` or `::1`. It refuses too when it cannot read
them, when the process has set its own title, which hides its command line,
or when it starts with `--env-file` or a config file, which may set options it
does not read.
A host in the pod spec is refused before anything runs. The confirmation
names the address the spec gives; an image's own `CMD` or `ENV` may set
another, which the script then reads. A process started with
`--disable-sigusr1` cannot be
opened, and the button is greyed. No `SIGUSR2` is ever sent: without
`--report-on-signal` it ends the process. With several Node.js processes the
tab offers each pid; one that exited before it was opened is marked
`pid N exited` beside those left, or said in one line when none is.

Once open, each a fixed DevTools method:

| Action | Method | Gives |
|---|---|---|
| Heap snapshot (confirmed: pauses the process, can double its memory) | `HeapProfiler.takeHeapSnapshot` | `.heapsnapshot`, for Chrome DevTools |
| CPU profile, 10, 30 or 60 s | `Profiler.start`, `Profiler.stop` | `.cpuprofile` |
| Diagnostic report | `Runtime.evaluate` of `JSON.stringify(process.report.getReport())` | the report, secret-looking environment values masked |

## The Runtime Inspector’s Python tab

A Python container's tab runs nothing when it opens. **Read** lists the
container's Python processes - interpreter and version, resident and peak
memory, threads, start time - read out of `/proc` by a fixed script run with
`sh`, or the container's own `python3` where there is no shell
(`create pods/exec`, recorded). It reads files and sends the processes nothing.
**Check** reads the application's `prometheus_client` series through a tunnel
to the pod (`create pods/portforward`, recorded): `python_info`, the GC per
generation and the `process_*` series. The port is the pod's
`kubetower.io/metrics-port` annotation, else a container port named `metrics`,
else 8000. No signal is sent.

**Stacks** and **Flame graph** read the interpreter's memory with py-spy, from a
tool container of purpose `python` beside the container, added behind its plan
on the first click. `--nonblocking` always: the process is never paused, and
`--locals`, `--native` and the blocking modes are never asked for.

| | Runs in the tool container |
|---|---|
| **Stacks** | `py-spy dump --nonblocking --json` for each Python process of the container, at most 16; threads with equal stacks and state are one row, running ones first |
| **Flame graph**, 10, 30 or 60 s, confirmed | `py-spy record --nonblocking --rate 50 --duration <s> --format speedscope` on the first Python process, with `--subprocesses` when it has Python children (gunicorn workers); frames under 0.2 % of the samples are left out |

That tool container runs as **root**, every capability dropped but
`SYS_PTRACE`, with no privilege escalation, whatever user the target runs as.
Kubernetes gives a container no ambient capabilities, so a process of another
user loses `SYS_PTRACE` when it starts, and with the node's
`kernel.yama.ptrace_scope` at 1, the default on most distributions, py-spy is
refused even a process of its own user. Root keeps the one capability. A node at
scope 3 refuses everyone: `ptrace_denied`, naming the scope. `SYS_PTRACE` is
outside the `baseline` level, so a namespace that enforces `baseline` or
`restricted` refuses the container: `pod_security`, naming the level. A pod or
target container whose spec sets `runAsNonRoot: true` is refused too
(`runs_as_non_root`): the console does not override what the workload declares.
The plan marks the user `root`.

## The Runtime Inspector’s JVM tab

The Runtime Inspector’s page reads pod specs only and runs nothing. On a pod whose
spec says a container is probably Java, the pod's Details open on a **tile**,
read from the same spec: the runtime the image names (Temurin 21, Corretto 17),
the OOMKill risk graded room, tight or OOMKill, and the estimated maximum heap
against the memory limit with the 75 % line. A click opens the **JVM tab**.

![The JVM tile on a Java pod's Details: the runtime, the risk, and the maximum heap against the memory limit](../web/app/extras/runtime/assets/pod-tile.png)

The object panel has that **JVM tab**,
and the tab runs nothing either until **Inspect** is clicked. The button's
tooltip says what the click does: it runs `jcmd` in the chosen container,
through the console's exec door - reviewed as `create pods/exec` on the pod for
the person signed in, as a shell is, and recorded in the audit log with the
command. No `jcmd -l` runs before that click either: the first action that
finds no `jcmd` in the container greys the others.

![The JVM tab of a pod after Inspect: the JVM's version, uptime, GC and key flags, and the memory bar of heap, metaspace and code cache against the working set, request and limit](../web/app/extras/runtime/assets/pod-tab-inspected.png)

- **What it sends** is a fixed list of read-only diagnostic commands, held by
  the extra: `jcmd -l` to find the JVM (process 1 when it lists none; a choice
  by main class when it lists several), then `VM.version`, `VM.uptime`,
  `VM.flags`, `VM.command_line`, `VM.system_properties`, `GC.heap_info`,
  `VM.metaspace basic`, `Compiler.codecache`, `VM.native_memory summary` and
  `PerfCounter.print`. None stops the application. `PerfCounter.print` is read
  for the garbage collectors' counters only: its output also holds the command
  line and the system properties, so nothing else of it leaves the console, not
  even in a failure sentence. A heap dump, a class histogram, loading an agent
  or changing a flag cannot be sent. Each `jcmd` runs with
  `JAVA_TOOL_OPTIONS` and `JDK_JAVA_OPTIONS` unset, so it does not load what
  they name; an image without `env` runs it as is, and the tab says so.
- **What it shows**: the JVM's version, collector, uptime and maximum heap as
  four cards, the heap as a ring (used and committed of its maximum), the flags
  that size its memory; the command line and the system properties, where a value
  whose name looks like a secret (`password`, `secret`, `token`, `key`, …) is
  masked and **Reveal** reads that one value again (another recorded exec); and
  a garbage-collection gauge - each collector's collections and pause time since
  the JVM started, young and the others, as a share of its uptime on a 10 %
  scale; and a memory bar. The bar lays the heap (committed, with its used part), metaspace
  and code cache end to end - or every category of native memory tracking when
  the JVM was started with it - against the container's working set from
  metrics-server, its request and its limit, and the maximum heap. What the
  working set holds beyond what the JVM says it committed is drawn as *outside
  the JVM or not tracked*, attributed to nothing. Without metrics-server there
  is no working set and nothing is drawn outside.
- **What it holds**: each `jcmd` has a 10 to 15 second deadline and the whole
  inspection a 60 second budget (a reveal 20 seconds); a request that goes away
  stops it, and nothing more is sent. An output cut at the exec's 4 MiB limit is
  said and not read. At most 1 000 system properties, 500 flags and 64
  native-memory categories are listed, and the answer says when it cut. The
  tile and the tab keep a pod's spec a minute after nothing shows it, and
  nothing polls.
- **What it says instead of guessing**: JDK 8 has neither `VM.metaspace` nor
  `Compiler.codecache` ("not available on this JDK"); native memory tracking
  off is *not enabled*, with how to turn it on and its cost, never zero; an image
  with no `jcmd` (a JRE, a distroless image), an attach the JVM refuses
  (`-XX:+DisableAttachMechanism`, another user), no JVM found, an exec refused
  for the person, too many commands at once and a timeout each have their own
  sentence.

Below Inspect, **Thread dump** is a button of its own, never polled. It runs
`jcmd <pid> Thread.print -l` through the same door, after the same search for
the JVM, and its tooltip says what the click costs: the JVM pauses while
it writes the dump, briefly, and longer the more threads it has.

![The thread dump of a pod whose two threads wait for each other: the deadlock first, the ring of thread states, the filter and the download, and the blocked threads open with the thread holding each one's lock](../web/app/extras/runtime/assets/thread-dump.png)

Beside them, **Memory history** reads the last seven days of the pod's
containers' working set from the cluster's Prometheus. It runs nothing in the
container and needs no exec: it goes through the console's usage-window door
(`Host.UsageWindow`), which runs fixed queries narrowed to the namespaces the
person may list pods in, never a query built from the request; the pod itself is
read first, by name, through the reviewed list. The route computes the scale and
the points (at most 16 lines of 336 points, each bucket keeping its peak) and the
page draws them against each container's limit. The four answers are four
drawings: no Prometheus, a Prometheus that could not be asked, nothing held for
this pod, and the lines. A week not yet read (the first read of a large cluster
takes minutes) is `pending` and is asked again every five seconds. This is the
container's working set, not the JVM's own heap and pool metrics: those need a
typed `Host` method of their own, and are not read.

![A pod's memory history: seven days of two containers' working set against the app's 512 MiB limit, the app restarting on the fourth day](../web/app/extras/runtime/assets/memory-history.png)

Beside them, **Flight recorder** records the JVM with Java Flight Recorder and
downloads the `.jfr` file, to be opened in JDK Mission Control; nothing is
analyzed in the console. The duration is one of 30 seconds, 1, 2 or 5 minutes,
the profile is the JDK's `default` and the recording keeps at most 200 MiB on
disk. The file can hold the JVM's environment variables and system properties,
so Record asks for a confirmation, as the heap dump does, and nothing runs
before it. The route checks `cat` and `rm` exist before it starts anything,
refuses a second recording while one it started is still running
(`JFR.check`), waits for the recording's time, lets the JVM write the file,
reads its size with `wc -c` (refusing past 256 MiB with the file removed, and sending a `Content-Length` so a cut download fails in the browser; an image with no `wc` streams it without a length), streams it to the browser without holding it, and removes it from the container
afterwards, as it stops a recording and removes its file if the page is left
mid-recording. The name and the file are random ones the route draws, and the
duration is looked up in the fixed list, never formatted from the request.

![The flight recorder's confirmation: the file may hold environment variables, one minute, the default profile](../web/app/extras/runtime/assets/flight-recorder-confirm.png)

Beside it, **Class histogram** runs `jcmd <pid> GC.class_histogram`, which is
**a full GC**: the application pauses while it runs, longer the larger the heap.
The button therefore only asks; a confirmation row names the cost, and nothing is
sent until Run (the route itself refuses a request that does not say it was
confirmed). The command is sent without `-all`, so the figures are the live
objects. The 50 classes holding the most bytes are drawn as bars, with their
instance counts and the totals of the whole histogram; the JVM's own classes and
the application's are told apart by color. A cut output is a badge, never a
silent short total. The parse is one pass over the output (a 50 000-class
histogram takes about 12 ms and allocates about 11 KiB), and the 45 second
deadline and 60 second budget sit under the exec's two minutes.

![The class histogram of a JDK 21 JVM: the totals, and the fifty classes holding the most live bytes as bars](../web/app/extras/runtime/assets/class-histogram.png)

- **What it shows**: the deadlocks the JVM reported (`Found one Java-level
  deadlock`) first, each with its cycle - which thread waits for which lock,
  held by which thread; a ring of the threads by state (runnable, blocked,
  waiting, timed waiting, new, terminated, and the JVM's own threads, which have
  no Java state), whose legend filters the list; the threads grouped by state,
  blocked first and open, each saying what it waits for and which thread holds
  it, with its stack folded until clicked; a filter on a thread's name and its
  frames; and a download of the dump as the JVM wrote it. Thread names are the
  application's, and the download button's tooltip says it may hold them.
- **What it holds**: Thread.print has a 30 second deadline and the dump a 45
  second budget. The dump is parsed on the server, never in the page: at most
  5 000 threads are listed (the counts cover them all) and 64 frames per thread
  (the download has the rest), and the answer says when it cut, as it does when
  the output reached the exec's 4 MiB limit - then the threads after it are
  missing. A group draws its threads only when opened, 200 at a time, so a dump
  of thousands of threads does not freeze the page. The dump is never logged.

### The attach, and its one signal

`jcmd` reaches a JVM through its attach socket, `/tmp/.java_pid<pid>` in the
JVM's own namespaces. A JVM opens it on its first attach, or at start-up with
`-XX:+StartAttachListener`; where it is not open, the attacher writes a trigger
file and sends the JVM one `SIGQUIT`, which the JVM absorbs by opening the
socket. Before any attach, the extra reads from `/proc`, with a fixed script
that never prints the command line or the environment, what decides it, in
this order:

| The process | The attach |
|---|---|
| `-XX:+DisableAttachMechanism`, on the command line or in `JAVA_TOOL_OPTIONS` | refused: `attach_disabled` |
| another user than the attacher's, and the attacher not root | refused: `uid_mismatch` |
| OpenJ9 with its attach API open (`/tmp/.com_ibm_tools_attach/<pid>/attachInfo`) | sent through jattach, no signal |
| OpenJ9 without it (`-Dcom.ibm.tools.attach.enable=no`, or not started yet) | refused: `attach_disabled`; jattach would take HotSpot's way and signal it |
| socket open | sent, no signal |
| maps no JVM (`libjvm.so`, `libj9vm`) | refused: `no_jvm`; nothing is signalled |
| no socket, and `SIGQUIT` not caught (`-Xrs`, `-XX:+ReduceSignalUsage`) or unreadable | refused: `reduced_signals`; the signal would end it. HotSpot opens the socket at start-up under these flags, so this is a JVM whose `/tmp` was cleaned since |
| no socket, the cluster's **JVM attach signal** (Settings › Extra, per cluster) off, the default | refused: `attach_needs_signal` |
| no socket, the setting on, not confirmed | `409 confirm_signal`; the page offers **Send SIGQUIT** |
| no socket, the flags or the mappings unreadable (no `grep`, or a process that is not dumpable) | `409 needs_tools` in the container, `attach_unread` from a tool container |
| no socket, `/tmp` not writable | refused: `tmp_not_writable` |
| no socket, the setting on, confirmed (`?signal=` with the confirmation word) | sent, with one `SIGQUIT`; a second request for the same container's JVM (the same pod's, where its containers share their processes) while it is answered gets `409 attach_busy`, from this console process (replicas do not share it) |

A container with no `sh` answers `needs_tools`: nothing is attached from where
nothing can be checked.

**Inspect** never asks for the signal: where the attach is refused or would
send one, it reads the JVM's performance file instead. **Thread dump**,
**Heap dump**, **Class histogram** and **Flight recorder** ask, on a cluster
whose setting is on.

Just before `jcmd` or `jattach` starts, a fixed script checks again that the
socket, or OpenJ9's `attachInfo`, is still there, and stops (the setting's
answer, never the signal) where it went. That narrows the window to the moment
between that check and the attacher's own; it does not close it.

A container whose image has no JDK is reached from a **tool container**
(purpose `jvm`) beside it, once one runs: the JVMs are found in `/proc`, the
commands are the same ones, sent by `jattach` (`?via=tools`), and the files a
heap dump or a recording writes are read, a regular file and no link, and
removed under `/proc/<pid>/root`. A tools image with no `jattach` answers
`no_jattach`; a command past its deadline there answers `exec_timed_out`.

### The pause

A thread dump, a class histogram and a heap dump stop the JVM at a safepoint:
the thread dump's tooltip, the histogram's confirmation and the heap dump's say
so before the click. After it, the pause the JVM actually took sits beside the
result (`paused 12 ms`): the growth of `sun.rt.safepointTime` across the
command, read from the JVM's performance file just before and just after it -
two reads of a file, no attach. A heap dump carries it in its download's
`X-Pause-Seconds` header. Where the JVM writes no performance file
(`-XX:-UsePerfData`, OpenJ9) no pause is said.

---

## The Redis viewer's password lookup

It reads the reference the Redis pod's own container is started with - an `env`
entry naming a Secret key, ranked so the server's own password beats a
sentinel's or an exporter's, or failing that an `envFrom` Secret handed over
whole. For the second, it cannot list the Secret's keys (that would hand over
every value in it), so it asks for the names a password is kept under, in order:
`redis-password`, `REDIS_PASSWORD`, `valkey-password`, … down to `password` and
`PASS`. Each ask is a reveal recorded in the audit trail, so the first look at
such a Secret can record several; the viewer then remembers which name answered
(the name, never the value) and asks for that one only. A key named otherwise,
such as `my-cache-passwd`, is not found: open that instance from the dock's
terminal.

---

## The Network Inspector

**It shows what the NetworkPolicies allow, never traffic that was observed.**
Every answer is computed from the policy objects; the page says *Rules* before
anything else, draws each rule as a dashed edge and words a verdict as "the
rules allow it". It reads NetworkPolicies, pods, namespaces and DaemonSets
through the console's reviewed list, so it shows what the person signed in may
list, and says when that is part of the cluster.

- **Isolation.** A pod is isolated for ingress (or egress) when a policy of its
  namespace selects it with that type; a policy without `policyTypes` isolates
  for ingress always, and for egress when it has egress rules. The tiles count
  the pods isolated in each direction, those no policy selects, the namespaces
  that deny by default, and the policies whose selector matches no pod; each
  tile filters the lists below.
- **The graph.** Namespaces, or one namespace's workloads, joined where a rule
  lets one reach another, labeled with the ports and the policies. A node's
  ring is the share of its pods isolated for ingress (top) and egress
  (bottom); a node nothing isolates is drawn open, and not joined to
  everything.
- **The verdict.** "Would this pod reach that pod, or that address, on this
  port?" answers each side - the source's egress, then the destination's
  ingress - with the policy and the rule that allow it, or the policies that
  isolate it and allow nothing that matches. A named port is resolved on the
  destination pod.
- **On a pod.** A *Network* tab in its panel says whether it is isolated
  for ingress and for egress, by which policies, and whom their rules let
  it talk to, with a small graph; a tile on its Details says the same in two
  words and opens its page here; the Pods list gains an *Isolation* column.
- **What it does not decide.** Whether an `ipBlock` applies to a pod's own
  address, and what happens to a `hostNetwork` pod, are left to the network
  plugin: the verdict says "the network plugin decides". The plugin is
  recognized from its DaemonSet; with flannel alone the page warns that the
  rules are not applied. Calico and AdminNetworkPolicy objects apply on top
  of NetworkPolicies and are not evaluated: when the cluster has any, the page
  says a verdict may be wrong.
- **Cilium's policies.** CiliumNetworkPolicy and CiliumClusterwideNetworkPolicy
  are evaluated at layers 3 and 4, beside the NetworkPolicies, as Cilium
  combines them: `endpointSelector` over the endpoint's labels (its namespace
  as `io.kubernetes.pod.namespace`, a namespaced policy's peers kept in its
  namespace unless they name one), default deny in a direction as soon as a
  policy with that section selects a pod (unless `enableDefaultDeny` turns it
  off), `fromEndpoints`/`toEndpoints`, entities (`world`, `cluster`, `host`,
  `remote-node`, `kube-apiserver`, `all`), `toCIDR`/`fromCIDR`, `toCIDRSet`
  with `except` and `cidrGroupRef` (read from CiliumCIDRGroups), `toPorts`
  (protocol `ANY` when unset), and `ingressDeny`/`egressDeny`, which win over
  every allow, a NetworkPolicy's included. A deny is drawn in red.
- **Observed traffic, from Hubble.** Where Hubble Relay runs
  (`kube-system/hubble-relay`, plaintext, its default), the page also draws
  what Cilium saw over the last five minutes: solid lines, green for flows
  forwarded and red for flows dropped, with the policy Hubble names as the
  dropping one, and a *Flows* table. The flows are read through the console's
  own tunnel to Relay (`observer.Observer/GetFlows`), at most 2 000 per read:
  when the period held more, the newest 2 000 of it, marked as cut. The 2 000
  are counted over the flows you may see. Past 100 readable namespaces Relay is
  asked for every one, and each node answers the last 2 000 flows it holds of
  them all: traffic you may not see can then leave out some of yours on a busy
  node, and the read is marked as cut. Within
  ten seconds: a node too slow to answer in them leaves what was read, the
  *Observed* count in orange, the reason on hover and in the badge's
  description to a screen reader; a read the deadline cut before any flow
  arrived fails, as *unreachable*, rather than showing an empty read. A node
  Relay reports unavailable or in error makes the read partial in the same
  way, the node named; past 100 readable namespaces, only a node you see a flow
  of is named. When another could not be read either, the read says so without
  naming it. A node whose buffer does not reach back to the period's start
  (under 2 000 flows, the oldest late in the period) is named on hover with the
  time it covers the period from, and the read reaches back no further than
  that. Nothing is kept between reads, and flows are shown
  only when both
  ends are outside the cluster or in a namespace where you may list pods.
  Relay absent, refused, unreachable, or serving TLS only is said apart from
  "no flows seen". The rules (dashed) and the flows (solid) can each be hidden.
  On a pod's enlarged view, the *Observed* panel follows Relay **live** rather
  than over a period, since Hubble keeps no history beyond its per-node
  buffers: each node answers the last 2 000 flows it holds, and the panel
  keeps the newest 2 000 of them by time, again every five seconds while it
  is open, and shows `since HH:MM`, the oldest flow kept. A node too slow to
  answer within the ten seconds leaves what was read, with `since` in orange.
  A read that fails stops the following and says *failed* over the last
  flows read, dimmed; **↻** reads again.
- **Hubble UI and Whisker**, where they run, open through a port-forward. In
  the desktop on Windows and macOS they open in a KubeTower window of their
  own, which keeps no console session, stays on the tunnel's address (a
  clicked link elsewhere goes to the default browser), closes the tunnel it
  opened, and closes with the console; at most 8 are open. **↗** opens the
  default browser instead, as on Linux, in a browser and in a cluster.
- **Observed traffic, from Calico.** Where Hubble Relay is not found and Calico
  Open Source 3.30 or later runs Goldmane (`calico-system/goldmane`, port 7443),
  the same *Observed* layer is drawn from its flows: allowed ones forwarded
  (green), denied ones dropped (red), with the policy Calico names when it
  names one. Goldmane serves gRPC over TLS and asks for a client certificate
  signed by the Tigera CA, so the console reads, **for you** (reviewed and
  recorded), the Secret `calico-system/whisker-backend-key-pair` and the CA
  ConfigMap `calico-system/goldmane-ca-bundle` before it opens the tunnel;
  who may not read that Secret has no Calico flows. One call
  (`goldmane.Flows/List`) for the last five minutes, at most 2 000 flows,
  within ten seconds, nothing kept; a connection Goldmane reports at both of
  its ends is counted once, and shown only when both ends are outside the
  cluster or in a namespace where you may list pods. Goldmane names a group
  of pods (`web-6f9c4-*`), not a pod. Absent, refused (the Secret, the CA or
  the tunnel), a TLS failure, unreachable, and empty are each said apart.
  Goldmane keeps an hour in memory (242 buckets of its `AGGREGATION_WINDOW`,
  15 s by default), so a pod's *Observed* panel keeps its periods, 1 min to
  1 h, for Calico.
- **What Cilium rules are not evaluated**, and are drawn and answered as
  *not evaluated*, never as an allow or a deny: `toFQDNs`, `toServices`,
  `toGroups`, `toNodes`/`fromNodes`, `toRequires`/`fromRequires`, layer-7 rules
  (HTTP, Kafka, DNS), `serverNames`, `authentication`, `icmps`, and policies
  with a `nodeSelector` (host policies, counted and not drawn). The addresses
  of the `kube-apiserver` entity are not known: a verdict towards an address
  says so.

## Postgres (CNPG)

It reads what the CloudNativePG operator writes in its resources - Clusters,
Backups, ScheduledBackups, Poolers, and Databases, Publications and
Subscriptions where the operator serves them - and the instance pods, through
the same reviewed reads as the console's lists, and changes nothing.

**Connect**, on a cluster's page, opens the database chosen beside it, for that
request only. The choice holds the bootstrap's database and those a `Database`
resource declares; where the bootstrap's is the operator's default, `app`, a
declared one comes first. Each read of its statistics or tables opens:

- a port-forward to the cluster's `<name>-rw` Service, reviewed for the person
  (`create pods/portforward`), and sent a password only once the tunnel names
  one of the cluster's own instance pods;
- the user, password and database of the database owner's Secret, read
  through `Host.Reveal` for the person (`get` on that Secret, by name) and
  audited, never kept: the application Secret (`<name>-app`, or the one
  `spec.bootstrap.initdb.secret` names), or, for a database a `Database`
  resource declares, the Secret its owner's role names in a `DatabaseRole` or
  in `spec.managed.roles`. Content - the tables and their rows - is read as
  the database's owner and never as a superuser, and not at all where another
  role owns an object in the database or may create one; the statistics come
  from the server's own views and are read as that Secret's role, whichever it
  is;
- TLS, checked against the cluster's CA (`<name>-ca`) when the person may read
  it, and said as *TLS unverified* otherwise;
- fixed statements, each in a `READ ONLY` transaction with a 5 s statement
  timeout: the statistics, the schemas and tables the user may select from,
  and a table's rows, 100 at a time, its first 100 columns, every value cut by
  Postgres at 512 characters, a binary value given as its size and its first
  16 bytes in hex. Pages follow the primary key where there is one, the ctid
  for a table without one, and an offset, up to 10,000 rows, for a view or a
  foreign table; the cursor that asks the next page travels in a POST body,
  never in an address, and its values only ever reach a statement as
  parameters cast to the key column's catalogued type. A schema or table
  named by the page is looked up in the catalog first and only reaches a
  statement as a quoted identifier. Nothing is read again on its own:
  *Read again* asks.
- the database: the Secret's own, or another from the list of those the
  user may connect to (`has_database_privilege`); Postgres itself checks the
  connection, and a database gone or refused is named as such.
- A standby's lag needs the `pg_monitor` role, which a database's owner does
  not hold unless it is granted: it is drawn as a dash, never as zero.

**SQL**, in a table's window, runs one statement the person writes, on the same
tunnel and the same owner's credential as Connect: one `SELECT`, `TABLE` or
`VALUES`, in a `REPEATABLE READ READ ONLY` transaction whose read-only flag is
read back, its functions held to an allow-list checked on the statement and on
Postgres's plan of it, no `WITH` and no subquery in `FROM`, stopped after
5 seconds, at most 1,000 rows and 4 MiB. It needs PostgreSQL 16 or later, and a
database with casts, domains or operators of its own takes none. Whoever has
`create pods/portforward` on the cluster and `get` on the owner's Secret runs
any read that passes these checks, as the owner, on every database that owner
holds: grant the two as you would the password.

**Read lag**, on a cluster's page, runs one `Host.Exec` in the primary's
`postgres` container, only when pressed: `psql -XAt -c` with one fixed,
read-only query on `pg_stat_replication` (write, flush and replay lag in
seconds, state, sync state). The argv is a constant of the extra; nothing the
person types or the cluster names reaches it, and no password is read, because
`psql` connects through the instance's own socket. The exec is reviewed for the
person as `create pods/exec` on the primary and recorded with its argv, bounded
to 64 KiB of output and 10 seconds. A refusal, a missing `psql`, a timeout, a
cut or unreadable answer are each named; a lag Postgres did not report is a
dash, never 0 s. The three lags are then drawn on the standby's line, among the
instances. On a cluster in `KT_READONLY_CLUSTERS` nothing runs: it answers
`read_only`, drawn "Read-only cluster".

- **Not installed, not readable, empty** are three different pages. Kubernetes'
  `view` role does not cover `postgresql.cnpg.io`, so a person who sees the
  Postgres pods may still be refused the Clusters; the page then says the
  operator is installed and shows the ClusterRole that grants the read.
- **WAL archiving** is judged on the cluster's spec first: the operator reports
  its archiving condition as healthy on a cluster that archives nothing, which
  the page draws as *no WAL archive*.
- **The last successful backup** is read from the Backup objects, because the
  operator does not fill its own field for backups made by a plugin. A
  cluster that is backed up and has no success in the last 24 hours counts as
  late; one nothing backs up is *not backed up*.
- **Certificates** are a warning within 7 days of expiry: the operator renews
  its own 7 days ahead.
- **Switchovers and failovers**: the timeline counts the promotions since the
  cluster was created, and the cluster's Events show the recent ones for as
  long as the API server keeps Events (an hour by default).
- **Replication lag in seconds is not shown**: no resource of the operator
  carries it. A replica is drawn streaming, catching up or failed, as the
  operator reports it.
- **Disks**: a cluster's page asks the kubelets of the nodes its instances run
  on, which needs `list nodes` and `get nodes/proxy`; refused, the disks are
  said to be unmeasured.

---

## Kafka Explorer

It finds Kafka through Strimzi's `Kafka` and `KafkaNodePool` resources, then asks
the brokers themselves: an application may create its topics without a
`KafkaTopic`, so the resources alone would miss them.

- **How it reaches the brokers.** A Kafka client reconnects to the addresses its
  first broker advertises, which do not resolve outside the cluster. Here an
  advertised address is never dialed: each broker is matched to the pod Strimzi
  made for its id, and asked through a port-forward to that pod, on a connection
  that lasts as long as the port-forward. Two are open at a time, whatever the
  number of brokers.
- **Which listener.** One that asks for no credentials, an internal one first. A
  TLS listener is checked against the certificate the `Kafka` resource's status
  publishes, so no Secret is read; with none published, it is read all the same
  and marked *TLS unverified*.
- **A listener that asks for credentials** is read as one `KafkaUser` of that
  cluster, with SCRAM-SHA-512 or a client certificate. Every one that fits a
  listener is offered; where every listener asks for credentials and only one
  fits, it is taken. Whether you may read its Secret is known when it is asked
  for, and a refusal names it. That Secret is read for you through the same
  reviewed and recorded door as a revealed value, `password` or `user.crt` and
  `user.key` alone, once a request, and only when a port-forward is open to a
  broker pod of that cluster. It is not kept, and is in no answer,
  log line or error. What Kafka lets that user see is what the page shows.
- **Topics an ACL hides** are left out by the brokers without a word. The page
  says that some may be, and shows its counts as floors, unless it knows
  better: brokers that check nothing, a super user, or rules that let who asks
  describe every topic, where they may be read. A `Kafka` resource the operator
  has not carried out yet, or whose reconciliation is paused, is not believed.
- **Credentials that are not sent**: to a listener without TLS, or whose status
  publishes no certificate to check the brokers with, and to one that asks for
  OAuth or a custom authentication. The page names which. The operator's own
  Secrets and ports (9090, 9091) are never read nor reached.
- **ACLs** are the brokers' own, by principal, with the `KafkaUser` each one is
  of and the rules none declares. *No authorization is configured*, *No rule* and
  a refusal are three answers: Kafka asks for `Describe` on the cluster to show
  them. The super users are those the `Kafka` resource names. At most 5,000 rules
  are listed, and 200 looked at in each of 1,000 KafkaUsers.
- **Reads only.** `extras/kafka/guard.go` lists the requests a broker may be
  sent, and refuses anything else on the connection. Looking for a group's
  coordinator is not among them, because it can make a broker create a topic.
- **Consumer groups** are asked of every broker, each of which lists those it
  keeps, so no coordinator is looked for. Both protocols are read; share groups
  are left out. Members and committed offsets are read and never changed.
- **No group is said only when it is known**: every broker answered, every
  partition of `__consumer_offsets` has a leader, and the brokers say the
  console may describe the cluster. Otherwise Kafka leaves out the groups an ACL
  hides without a word, and the page says that some may be hidden.
- **A topic an ACL hides** is named as not seen where a member of the group is
  assigned to it. Otherwise the broker leaves its offsets out without a word, and
  the page cannot know: the topic and its lag are missing from the group. A group
  of the newer protocol assigned to such a topic is refused by the broker, and
  shown as not read.
- **A lag is a dash** where nothing was committed, where the end of the partition
  is unknown, and where the offset committed is past it. The sum leaves these
  out and counts them.
- **Messages are off at first.** They often hold personal data, so they are
  behind a setting of the extra, *Messages*, for each cluster, or
  `KT_KAFKA_MESSAGES=on` for all of them. The server reads it: while it is off
  the route refuses and opens no port-forward. The topics Kafka keeps for itself
  are never read. No consumer group is joined or made, nothing is kept between
  two pages, and only committed messages are shown.
- **A page of messages has ceilings**, and says which one it met: 100 messages
  and 8 MiB; 32 MiB read from the brokers, 64 MiB once decompressed, 50,000
  messages looked at and 14 seconds; 32 KiB of a value, 4 KiB of a key, 100
  headers of 1 KiB. A search that stopped goes on from there. A batch over 4 MiB
  as sent, or 16 MiB once open, is skipped and named by its offsets.
- **A partition refused for a moment**, its leader moving or having none, is
  named and asked again on the next page. One the console cannot read on is
  named and left there. Read from the newest, what is newer than the batch it
  stopped at is shown.
- **A broker that says nothing** is not waited for alone: another is asked
  beside it after 2.5 seconds, two at a time, four at most. Where these four are
  silent, a fifth that would answer is not reached. One that takes more than 5
  seconds may be given up when others are silent beside it.
- **Unknown is a dash.** A broker that did not answer is named, with why, and a
  size it holds part of is unknown, never zero. One that is stopped is named
  too, from the node pool that declares it and the partitions it holds.
- **The controller** is the one the quorum itself names (`DescribeQuorum`):
  Kafka's ordinary metadata names any broker there. While none is elected, none
  is shown.
- **On a cluster in `KT_READONLY_CLUSTERS`** no port-forward is opened: the page
  shows what Strimzi's resources say, and `read_only`.

---

## Cert Manager in the lists and panels

The Secrets list with its Expires column, and a Secret's Certificate tab: the
days left as a bar over 90 days, the dates, the issuer. A Secret's answer comes
from the Certificate that names it; the Secret itself is never read.

![The Secrets list with the Expires column](../web/app/extras/certmanager/assets/column.png)

![A Secret's Certificate tab](../web/app/extras/certmanager/assets/tab.png)

---

## Custom extras

A custom extra is a page of your own on the desktop console, from 0.9.0: a
manifest that names Prometheus queries and lists of Kubernetes objects, drawn
by KubeTower's own widgets. Nothing of it runs. Your assistant writes one
through `kubetower mcp` ([Building a custom extra](MCP.md#building-a-custom-extra)),
or you install a manifest file with **Install from file**, in
**Settings > Extra > Custom**.

- **It reads, never writes.** A list is read with your own access, as the
  console's lists are, narrowed to the namespaces you may list. A query goes
  to the cluster's Prometheus through the console's own tunnel, on its read
  endpoints only, so it reads whatever that Prometheus holds.
- **It never reads a Secret.** A manifest that lists Secrets is refused by the
  validator.
- **You install it.** An assistant's manifest arrives as a proposal, **to
  review**: **Review** shows what it reads and draws, and **Install**, or
  **Update** over an installed version, installs it. A proposal installs
  nothing, and an assistant may keep at most 32 waiting and propose 6 a
  minute.
- **What you reviewed is what loads.** An install pins the version and its
  SHA-256. A file changed afterwards is `modified`, one that no longer
  validates is `invalid`, one gone is `missing`, and none of them is drawn.
- **Its reads are recorded** in **Settings > Audit**, under you, naming the
  extra's id and version: each read the assistant makes and each preview, one
  record each; a view you open, once when it opens, then at most every 10
  minutes while it stays open.
- **Desktop only.** The server profile holds no custom extra and serves none
  of their routes.
