# Changelog

Every release of KubeTower, newest first. Versions are bare semver tags
(`0.1.0`, never `v0.1.0`); the binaries, packages and image of a version are
built from its tag.

This file is built into the console, whose What's new dialog shows each
release's highlights: every entry under `### Added`, and an entry under
`### Changed` or `### Fixed` that ends with `<!-- highlight -->`, by its bold
lead, at most five per release. Keep the bold lead one short sentence: it is all
the dialog draws.
An entry that introduces an extra carries `<!-- extra: <key> -->`, and the
dialog draws it first, with its emblem. An entry under `### Changed` that draws
an extra anew carries `<!-- redone: <key> -->`, and is drawn the same way. An
entry whose subject a later release removed carries `<!-- gone -->`, and the
dialog no longer draws it. What follows the version in a release's heading is
its short title there.

## 0.14.0 — KubeTower starts with no kubeconfig, and more pages fit a phone

### Added

- **A pending pod says whether a node is coming.** Pod Debugging says what the
  autoscaler decided last, by whom and when: `Node coming`, `Node chosen`, or
  `No new node` and why, by node pool where the autoscaler names it. It reads the
  events of the pod, then looks for cluster-autoscaler and Karpenter. In a cluster,
  the console needs the right to list Karpenter's NodePools for that last part
  (#1077).

### Changed

- **Kafka Explorer counts its groups and its ACLs on one line**, like its topics,
  and one `Refresh` reads the page and the tab that is open. The count `Denied` has
  a lock (#1081).
- **The update banner says what it is about on its left**: `Update ready`, and the
  version (#1076).

### Fixed

- **KubeTower starts on a computer that has no kubeconfig.** It stopped at once,
  with a message only a terminal shows. It now opens and says `No kubeconfig`,
  `Kubeconfig not readable` with the reason, and the line when there is one, or
  `No context`. The clusters appear once the file is there or is repaired, without
  a restart, even when another file stays broken. In a container, the start is
  still refused (#1087). <!-- highlight -->
- **The lists of Security Center, Network Inspector, Runtime Inspector and KubeAdjust
  fit a phone.** Their main tables are lists there, and the row being read is found
  again when the phone is turned. In Runtime Inspector, only the `JVM` button opens
  the JVM tab there. On a computer, the results of a policy with long names stay
  inside their frame (#1083, #1084, #1085, #1078). <!-- highlight -->
- **A day of KubeCron and the note of a Helm release are read whole on a phone**
  (#1073, #1079).
- **The calendar of KubeCron no longer cuts the name of a month** that starts in
  its last week (#1090).
- **The chart of Event Intelligence stays in place** under the arrow keys and the
  mouse (#1082).
- **Security Center and Argo CD keep a warning already found**, on the page of
  `Extra`, when their second read is late. A Flux that could not be read is said,
  and never counted as healthy (#1080).
- **The DNS table by zone always keeps the same zones at its limit of 50**, each
  with all its figures (#1074).
- **A view that cannot be chosen is struck out**, and its words can be read
  (#1072).
- **A long word stays within the screen** in empty lists, refused reads, a cluster
  that does not answer and Helm releases (#1058).
- **The old address of `Columns` leaves the page where you put it**, also while an
  update downloads (#1057).
- **The arrow back of a Postgres or Kafka cluster keeps the keyboard** while the
  cluster is read (#1071).

## 0.13.0 — One look on every page, and Settings in five tabs

### Added

- **Settings has a tab for the clusters.** Each context of the kubeconfig has its
  state in words, what answers for its metrics, and a switch `In the rail` in place
  of `Add` and `Remove`: off takes the cluster off the rail and disconnects it. The
  kubeconfig is never written. The metrics source is set there for any cluster that
  can be reached, and no longer for the current one alone. A shared console lists
  its own clusters, with no switch (#1033).
- **KubeAdjust says when a LimitRange refuses the pods of a suggestion.** The dry
  run names the LimitRange, the container and the limit, before anything is changed.
  The suggestion can still be applied, and the answer then says that its new pods
  are refused. This needs the right to list LimitRanges: without it the line says
  `Not checked`, and why (#999).

### Changed

- **Every page has the same buttons, tabs and filter box.** <!-- highlight -->
  - One `Refresh` to read a page again, where some said `Read again` or
    `Check again`. Its word stays while it reads (#1002).
  - Every dialog ends with `Cancel`, then its action, at the right. Those of the
    manifest editor and of a terminal's paste had the action first (#1003).
  - One filter box, with a magnifier (#1004).
  - One row of tabs, which goes on to a second line where it does not fit. Those of
    Security Center have a row of their own, under the title (#1005).
  - One look for a choice of two or three views, such as `Map` and `List` in Kafka
    Explorer (#1006).
  - One title for the pages of the extras, never cut (#1007).
  - One icon on each link of an extra that leaves the console. An address that is
    not http or https is written as text (#1008).
- **On a phone, the buttons are drawn smaller, and a finger still has 44 px of
  height.** So are `Refresh`, the tabs, the filter box, and the buttons of a dialog
  and of an object (#1038, #1046, #1004, #1005). <!-- highlight -->
- **The archive asks before it deletes days.** A shorter retention, or the archive
  turned back on over older days, first says how many days go and which. A script
  that sends such a change to `PUT /api/settings` is answered 409 with that plan,
  and sends it again with the plan's token (#1032). <!-- highlight -->
- **Turning the archive off also turns `Capture pod output` off.** It was refused
  while the capture was on. Turning the archive back on leaves the capture off
  (#1032).
- **Settings has five tabs: `General`, `Clusters`, `Extra`, `Audit` and `About`.**
  `Infos` is now `About`, and `Columns` is a card of `General`. Their old addresses
  still lead there. The archive has one card and the tools another, and a screen has
  one update button (#1034, #1032).
- **The page of `Extra` reads the pods of a cluster once.** Four extras each read
  them all for their state there. That state may rest on pods up to 45 seconds old
  (#1035).

### Fixed

- **Security Center fits a phone.** The names of its lists are read whole, with
  their counts under them, and so are a workload's name and namespace (#1039).
- **An application of Delivery Center fits a phone.** Its resources are a list
  there, with their sync and their health in words (#1021).
- **A value of a Postgres table can be copied over plain HTTP.** `Copy` says whether
  it was copied; where the browser refuses, the value is selected (#1009).
- **A long word of an error message stays inside its frame**, and the page no longer
  scrolls sideways (#1047).
- **A dialog that opens by itself has its keys at once.** Escape pressed as it
  appeared could close what was under it (#1027).
- **The second choice of a plan is no longer cut at its top**, such as `Cordon only`
  for a drain, and a long title no longer squeezes a dialog's cross (#1038).
- **A long namespace is read whole on the page of a CronJob**, in KubeCron (#1022).

## 0.12.0 — A page for each heading of the menu

### Added

- **The headings of the menu open a page.** Press the name of one for a tile per
  kind, with its count and what is wrong in it, then one list of what is not in
  the state it should be in, worst first. The namespaces you chose apply to both.
  A kind you may not list says `Refused`, and nothing is read once the page is
  closed.
  - `Workloads`: a failing pod is in the row of its workload (#961, #960).
  - `Network`: a Service with no pod ready behind it, a load balancer without an
    address, an Ingress whose Service or port does not exist, and a route its
    Gateway refused. A Service whose workloads were all scaled to zero says
    `Stopped`, in gray, and is not counted (#962).
  - `Configuration`: a quota used up, an autoscaler that cannot scale or that asks
    for more than its maximum, and a disruption budget that allows no disruption.
    Secrets and ConfigMaps are read without their content (#991).
  - `Access Control`: a binding whose role or ServiceAccount does not exist, and
    how many ClusterRoleBindings lead to `cluster-admin` (#991).
  - `Storage`: a claim that is lost or pending, and a volume that failed or was
    released and kept. A pending claim says why: its class is missing, the volume
    it names is not found, too small or kept for another claim, or the cluster's
    last warning (#992).
  - `Custom Resources`: a tile for each API group of the cluster, which opens the
    page of its kinds, and the definitions that are not established. Only the
    definitions are judged, so the page says `No definition in trouble` where all
    is well (#992).
  - `Favorites`: a tile for each favorite, in the menu's order, with no list under
    them. An extra's tile says its state, as on the page of `Extra`. A star takes
    one out (#997, #993).
  - `Extra`: tiles alone too, one for each extra of the menu, with the first thing
    wrong in it or what is fine, the worst first. Those that are off come last.
    The extras are read one after another, and again every five minutes while the
    page is in sight (#993).
- **KubeAdjust applies a suggestion from its page.** `Apply…` shows a dry run
  first: the value now and after, how many pods restart and how, and what may put
  the old value back. The change is confirmed and recorded. It needs your own right
  to change that workload, and is refused if the workload changed in between or on
  a read-only cluster (#958).

### Changed

- **The page of a cluster fits one screen and a bit.** The nodes, the capacity and
  the workloads are at the top, in low tiles, and what is wrong is beside what
  restarted most, one line each, with the namespace. The page is called
  `Cluster` (#952). <!-- highlight -->
- **Seven extras are drawn anew, what is wrong first and in words.** The counts at
  the head of their lists are the filters, and what is well carries no badge.
  <!-- highlight -->
  - Cert Manager: each certificate is a seal that empties with its days (#970).
  - Storage Inspector: each claim is a disk filled to its share, and the lost and
    pending claims are among the counts (#971).
  - Redis viewer: each deployment is its memory modules, the primary at the
    top (#969).
  - Pod Debugging: each waiting pod is beside the nodes that refused it. A pod is
    under `Taints` for a control-plane node only where that is its one
    reason (#975).
  - Delivery Center: each Argo CD application is Git joined to its cluster, or cut
    from it. The groups by project are gone; the project filter stays (#973).
  - KubeCron: each CronJob is a clock, its rim the share of its runs that failed.
    The timeline draws the weeks that fit, with `Earlier` and `Later` (#974).
  - Kafka Explorer: the page of a cluster is aligned lines, its brokers then its
    topics, the worst first. The map of the topics is one press away (#957).
- **What is healthy is drawn in green in Postgres (CNPG) and Kafka Explorer.**
  Orange and red are left to problems, and a cluster in trouble is never all
  green (#956). <!-- highlight -->
- **The menu folds with an arrow, and its names are links.** `Cluster` opens the
  cluster's page, and the `Overview` row is gone. Favorites folds too. The box
  above the menu also finds a heading that has a page (#960).
- **The page of a Postgres cluster is one line for each instance**: its role, its
  node, its disks and its lag. A day of many backups shows its failures first
  (#954).
- **One way back on every page of a detail: an arrow, to the left of the title.**
  It leads where you came from, with the list's filter, or to the list when the
  page was opened from a link. In a run of KubeCron it leads back to the runs. It is
  larger to a finger (#976).
- **Each extra in Settings says what it is about**, in a few words under its name
  (#989).
- **The dependencies are updated**, among them a library that talks to AWS and
  the editor of the manifests (#1013).

### Fixed

- **The counts at the head of an extra are all in view on a phone.** They take
  several lines and no longer scroll sideways (#985).
- **The menu keeps its stars and its hidden kinds while a failed read is asked
  again**, and an open Arrange dialog no longer closes (#987).
- **A key pressed as a dialog changes goes to what is on the screen.** Escape could
  be answered by the screen before, and be lost (#993).
- **The extras' lists fit a phone.** Cert Manager, the Storage Inspector and a
  Postgres cluster no longer scroll sideways from 350 px, and Kafka Explorer,
  KubeCron and the Flux CD table draw fewer columns, the rest under the
  name (#998, #957, #973, #974).

## 0.11.1 — Smaller tiles, and the capacity first

### Changed

- **The Overview opens on the capacity again.** The capacity and its charts come
  first, then the workloads, as in 0.10.2. What is not in the state it should be
  in comes under them, one short line each, and the containers that restarted
  most after it: ten at a time, with how many there are beside the title (#936).
  <!-- highlight -->
- **Settings › Extra lists the extras in low tiles.** The 14 of them fit on one
  screen, and a phone draws one row each. An extra's name opens its About; on a
  phone the whole row does, and the star is in About. A custom extra has the
  same tile; its origin and its hash are in its About (#939). <!-- highlight -->
- **Postgres (CNPG) lists its clusters as small tiles.** At least four fit in a
  line at 1280 px, each with a small drawing of one plate for each instance,
  what is wrong in words, and one line of facts. The head is one line, and says
  once what is true of every cluster (#941). <!-- redone: cnpg -->
- **Kafka Explorer lists its clusters as small tiles too**, one plate for each
  broker (#942). <!-- redone: kafka -->
- **Every scrollbar of the console is thin and dark**, where there is a mouse
  (#945).

### Removed

- **`All extras` is gone from the menu, with its page.** The menu already lists
  the extras that are on. A saved address of the page opens the cluster's
  overview. The API loses `/x/{cluster}/events/home`, and the same route of
  `kafka` and `cnpg`: the three came with the page, in 0.11.0, and served only
  it (#935).

### Fixed

- **What's new shows only what you just installed.** After an update it draws
  the releases since the last one you saw, not all of them. Settings > Infos
  still opens every release. No sideways scrollbar is left, and the other one is
  thin and dark (#934).
  <!-- highlight -->
- **Five screens no longer scroll sideways on a desktop or a tablet**: Pod
  Debugging's `Node fit`, KubeAdjust's commands, Network Inspector's proposed
  policy, the Kubeconfig list of Settings › General, and a workload in Security
  Center. In their tables, a text too long for its column is cut, whole on
  hover (#944).

## 0.11.0 — What needs a look comes first

### Added

- **The extras have a home page.** `All extras`, first under Extra in the menu,
  shows each extra that is on with its emblem, what needs a look first. Those
  that are off are apart. Event Intelligence, Kafka Explorer and Postgres (CNPG)
  give one figure each, kept five minutes; an extra with no figure shows none.
  Where the read was cut short, the figure says `≥`; someone who may list only
  several namespaces then gets no number (#907). <!-- gone -->
- **Find an object by a part of its name.** The box above the menu lists the
  matching pods, workloads, services, ingresses, config maps, claims, namespaces
  and nodes, and Enter opens one. Only what you may list is searched, and the
  box says when it could not read a kind or shows only some matches (#871).

### Changed

- **Event Intelligence draws what broke after what changed.** The warnings lead,
  then one row for each change with the warnings that followed it, on one clock.
  A part of the window can be picked under the chart, and the rows follow. Each
  kind of change has a shape. A figure read from only some namespaces says `≥`,
  and one that was not read is never zero (#906). <!-- redone: events -->
- **Kafka Explorer draws each cluster, its brokers and its topics.** What needs
  a look comes first and larger. A broker is a stack as full as its disk, and
  the topics are a list, or a map where the surface is the size. A paused
  cluster is no longer counted as a failed one: `Paused` and `No status` are
  filters of their own, and `?show=notReady` leaves them out (#873).
  <!-- redone: kafka -->
- **Postgres (CNPG) draws each cluster, its disks and its backups.** What needs
  a look comes first and larger: a degraded cluster is a failure, and one whose
  WAL archive fails leads the page. An instance is a stack as full as its data
  disk, amber from 80 % and red from 90 %. `Backup failed`, `Cert expired` and
  `Not backed up` are new filters. Backups you may not list are `not read`,
  never late or absent (#885). <!-- redone: cnpg -->
- **The overview starts with what is broken.** The workloads and pods in trouble
  come first, with what is wrong written in full, then the workloads and the
  capacity. In the bar of pod phases, a phase opens the list of its pods, where
  the list can hold just those (#870).
- **Each extra has an emblem in Settings, Extra, drawn as what it does.** Lit
  while the extra is on, an outline while it is off. A custom extra gets one
  made from its name (#872).
- **What's new puts a release's extras first, each with its emblem.** A press
  opens the extra, or its switch while it is off. The other releases are one
  press away (#882).
- **Scale offers the count a stopped workload ran before.** A Deployment or a
  StatefulSet that an application's Stop left at zero is offered its own count
  again, from the annotation `kubetower.dev/stopped-replicas`. Scaling it up, or
  resuming a CronJob, removes that annotation (#865).
- **On a phone, an extra's filters are one line that scrolls**, in Postgres
  (CNPG) and Kafka Explorer (#885).
- **An EKS cluster uses a new `aws sso login` at its next refresh.** Credentials
  that are still good go on signing while new ones are asked for, and expired
  ones never sign. The AWS SDK's credentials modules are up to date (#817).

### Removed

- **The Applications page, with its Stop and Start.** Its saved addresses open
  the cluster's overview, and its switch in Settings is gone. The Events column
  of the lists stays (#865).

  **An application that is stopped stays stopped.** Start it before upgrading.
  Afterwards, use Scale on each Deployment and StatefulSet, and Resume on each
  CronJob. On a CronJob, `kubetower.dev/stopped-replicas: "true"` says that it
  was suspended before the Stop too; on a Deployment or a StatefulSet, `"0"`
  says that it was at zero. Scale does not take a count over 1000: set it in the
  manifest editor.
- **What the API kept for that page.** Everything under
  `/api/c/{cluster}/apps`, `/api/c/{cluster}/settings/apps`, the error code
  `not_enabled`, `entry` on a group of the menu, and `left`, `before` and
  `after` on a target of a plan (#865).
- **What nothing used in the API.** The terminal, exec and assistant sockets
  under `/kt-api/`, `POST /api/dock/terminals` with
  `capabilities.desktopTerminal` and the error code `cluster_disconnected`, and
  `POST /api/preferences/rail/place`. The dock's shells and assistant use the
  sockets under `/api/`, as before, and `cluster_disconnected` stays the reason
  a session or a cluster's state gives (#869).

### Fixed

On a phone or a tablet:

- **The tables of five extras fit on a tablet.** In KubeAdjust, Runtime
  Inspector, Cert Manager, Storage Inspector and Security Center, the columns
  a page is opened for are on the screen from 768 px. The others come back on a
  wider one (#868).
- **Four pages are no wider than a phone's screen.** Network Inspector, DNS, Pod
  Debugging and the settings moved sideways as a whole. Their lists scroll in
  their own frame, and what does not fit takes another line (#902, #912).
- **Cert Manager and KubeCron read better on a narrow screen.** On a phone a
  certificate's expiry is read without scrolling, and the labels of the next
  90 days no longer cover each other. In KubeCron, when a job last failed is
  one line on a tablet (#867).
- **A failed Postgres backup's error is read whole on a phone.** It was cut,
  with nothing there to show the rest (#895).
- **A CronJob's name is read on a phone.** On its page in KubeCron the buttons
  left it no room; they go under it, and the table of runs scrolls in its own
  frame (#930).
- **The Node shell's default image wraps in its card.** Its line in the settings
  widened the page on a phone, and ran over the next card on a desktop (#930).
- **A phone's list ends at its last row.** A few empty pixels were left under it
  (#904).

What the console says:

- **A read the cluster refuses you is no longer drawn as an outage.** KubeAdjust,
  KubeCron, Pod Debugging, Security Center, Runtime Inspector and Event
  Intelligence showed it in red as "The request failed (403)". They say
  "Refused", with why; a real failure stays red (#899).
- **A write refused for another reason than a missing right no longer reads as
  one.** An object that is not valid, too large, already there or gone was
  answered by the API as `rbac_denied`, with a 403. It now has its own code, with
  a 400, a 404 or a 409, and the cluster's sentence stays (#919).
- **A role with no rule says so.** A ClusterRole or a Role stored with an empty
  list of rules was shown as one that could not be read (#930).
- **A terminal that is refused keeps saying why.** When the cluster was
  disconnected just before a refused shell closed, that reason could take the
  place of "no shell in this container" (#918).
- **A custom extra's view says when Prometheus answered it in part.** It wears
  `Partial`, which opens Prometheus's warnings, and a partial answer with no
  series is no longer `No data` (#898).
- **Redis viewer says when the other members of a deployment are an old
  answer.** When reading them again fails, they stay under the time they were
  read, and the page's Read again reads them too (#875).
- **Kafka Explorer no longer loses groups with many members.** All those of a
  broker could be shown as not read, as if it did not answer (#887).

AWS:

- **A page no longer waits for another one's AWS credentials.** While AWS did
  not answer, each request waited for those before it, past its own deadline
  (#817).
- **An EKS cluster that refuses the console names the account that signed.**
  After a renewal of the credentials, the account shown could be the one
  before (#817).
- **An AWS profile that signs in through SSO is found where the AWS CLI finds
  it.** Where the SSO sign-in cannot be shared with a context's own home, a path
  in `AWS_CONFIG_FILE` that names another variable or another account's home was
  read as written, and the profile failed as an expired sign-in (#917).
- **Old AWS homes are cleaned up after a crash.** A console that was killed no
  longer stops the clean-up when another program gets its process ID (#874).

Everywhere:

- **Links are easier to read.** Their blue was too dark on the console's
  surfaces (#866).
- **Two quick presses on a filter both count.** In Kafka Explorer, Postgres and
  Network Inspector the second was lost when it came before the first was
  drawn (#895).
- **An object whose name holds a `\` opens.** Kubernetes admits one in the name
  of a ClusterRole, and its page answered that the address was refused (#880).

## 0.10.2 — Clearer AWS errors

### Fixed

- **The errors of an AWS profile are short.** When a profile's
  `credential_process` gives no usable credentials, the console says so in one
  sentence.
  <!-- highlight -->
- **An empty answer of the AWS sign-in portal is an error like the others.** The
  cluster's page says that the portal answered without credentials.

## 0.10.1 — Kafka Explorer's names on a tablet

### Fixed

- **Kafka Explorer's names are read on a tablet or a small window.** From 768 px
  of window, and again beside the menu, the names of the groups vanished and
  those of the topics were cut. The other columns now give way first (#861).
  <!-- highlight -->

## 0.10.0 — Kafka Explorer, and old answers that say so

### Added

- **Kafka Explorer shows the Kafka clusters Strimzi runs.** Brokers with their
  disk, the partitions they lead and the active controller; topics with their
  under-replicated partitions, size, offsets and settings. Off until it is
  turned on in Settings, Extra. It never writes. In a cluster, the Helm chart
  grants its reads from 0.10.0 (#836).
  <!-- extra: kafka -->
- **Kafka Explorer reads the messages of a topic.** The newest ones, from an
  offset or from a date, with a search in keys and values, shown as JSON, text,
  hexadecimal, base64 or an integer. Behind a setting of its own, Messages, off
  until it is turned on for a cluster in Settings, Extra, or for all of them by
  `KT_KAFKA_MESSAGES`. No consumer group is used (#837).
- **Kafka Explorer shows the consumer groups and their lag.** State, members and
  topics of each group, how far behind it is in all and on each partition, and on
  a topic, the groups that read it. Both group protocols are read. A lag nobody
  can know is a dash, and groups an ACL may hide are said. Members and committed
  offsets are left as they are (#838).
- **Kafka Explorer signs in as a KafkaUser, and lists the ACLs.** Listeners that
  ask for SCRAM-SHA-512 or a client certificate are read as the KafkaUser you
  pick, with its Secret, which you must be allowed to read; each read is
  recorded. A password is never sent without TLS, nor to a broker whose
  certificate was not checked. The ACLs are listed by principal, with the
  KafkaUser that declares each, and the super users apart (#839).

### Fixed

- **The macOS application says it needs macOS 13.** Its bundle still named
  macOS 11, which its binary has not run on since Go 1.27 (#847).
- **A phone list no longer cuts a value in half.** The restarts and the usage
  under a pod's status are drawn whole, or left to the panel a tap away (#846).
- **An extra's page says when its last answer is old.** Where a later read
  failed, Redis viewer, Storage Inspector, Cert Manager, KubeCron, Postgres
  (CNPG) and DNS kept their figures with nothing said; the failure and the time
  they were read are now above them. A Redis instance that stopped answering no
  longer reads `reachable` (#855). <!-- highlight -->

## 0.9.2 — Screens that follow a press, and files that stay yours

### Changed

- **The Kubernetes modules are at 0.38.0**, and react-query at 5.108.9. The
  source now asks for Go 1.27. On Windows and macOS the console still trusts
  the system's certificates, whatever `SSL_CERT_FILE` says (#814).

### Fixed

- **Postgres (CNPG) opens the database an application declares.** The databases
  are listed beside Connect, a declared one first where the cluster's own is the
  default `app`, for the statistics and the tables. The choice stays where one
  cannot be read, and a refused list of databases or roles is said (#831).
  <!-- highlight -->
- **The assistant's switch stays off when its file is unreadable, damaged or
  lost.** Turned off while `mcp.json` can be neither read nor replaced, it is
  still off once that file can be read. The second it was last turned off is
  also kept in `mcp-issued.json`, whose dates past the year 9999 are refused,
  and each console reads a switch set again whatever the time and size of its
  file (#812).
- **On a phone, an act of another day shows its outcome in Settings, Audit.**
  Its date is drawn over its time, so the row fits the screen and nothing
  scrolls sideways (#808).
- **An application rolling out in one of its namespaces reads progressing,
  whichever is read first.** One progressing only in the second namespace
  read showed as healthy (#810).
- **The Windows setup leaves alone a `kubetower.exe.old` that is not
  KubeTower's.** It removes an executable an update set aside, and no longer a
  person's own file under one of those names (#811).
- **A change to the extras is made on `extras.json` as it is now.** Where the
  file was edited, or written by another console on the same state directory,
  since it was last read, it is read again before the change, so a change made
  here no longer drops one made there before it; one that cannot be used is
  kept beside it before it is replaced. A start that finds the file empty
  names the copy kept beside it (#807). <!-- highlight -->
- **A press on an extra or on Applications updates every screen.** The extras,
  the Applications switch and the menus of every cluster are read again, where
  some kept their old state until a reload (#809). <!-- highlight -->
- **Saving a setting leaves alone a copy you made beside its file.** Only the
  temporary files of an interrupted save are removed, no longer every name that
  starts as the file does, such as `extras.json.bak` (#824).
- **The runtime view no longer takes a listing that stopped early for the whole
  one.** Where the search for a container's JVMs or Python processes ends with
  an error or reaches its time limit, the tab says so instead of "No JVM" or
  "No Python process" (#825).
- **An assistant's switch that cannot be turned on says so.** Where its file
  can be neither read nor replaced, Settings reads "The MCP server stays off:
  its file cannot be replaced", and the path is in the log only (#828).
- **The assistant's switch keeps its last switch-off.** Its time is also kept in
  `mcp-issued.json`, and each console follows it (#830).

## 0.9.1 — Lists, logs and dialogs a finger can use, and a signed image

### Changed

- **The rail's hotbars are paged with one number between two arrows.** The
  foot of the rail draws `‹ 2 ›` instead of one digit per bar: the arrows,
  and the left and right arrow keys, step through the bars that hold a tile
  and wrap, and the number is announced as `Hotbar 2 of 3` (#697).

### Fixed

- **A list's copy button stays whole in its cell, and takes a finger's tap
  around it.** A value with a badge beside it, a hostNetwork pod's IP and its
  `host`, no longer pushes the copy button out of a narrow column. Under a
  finger the tap area is 44x44, its border counted, and it reaches as far to
  the right of the button as to its other sides (#766, #767, #768).
- **A custom extra opened from a link on a shared console asks for nothing
  it would be refused.** Its list waits for the console's capabilities, so a
  shared console never requests it, loaded cold or not; until they answer,
  the page says it is reading, never that the extra is absent (#732). Every
  operation a `kubetower mcp` session can reach declares the 403 the
  assistant's switch answers with (#734).
- **Applications reads a long namespace selection once.** Past three namespaces,
  the list reads each kind once across the cluster, as the page of one
  application does, instead of every kind in every namespace; past ten, where a
  kind is too large to read across the cluster, it asks for fewer namespaces.
  What the list and the page read, and whether the page offers Stop or Start, is
  held 20 s for each person; a Stop or a Start reads again when it is asked for.
  The old ReplicaSets, ControllerRevisions and Jobs are kept without their pod
  templates. An address whose origin the console does not know reads No such
  application instead of loading for ever (#702).
- **A custom extra left open no longer fills the audit trail.** A view's
  read is recorded once per opening of the view, and again every ten
  minutes it stays open, instead of at every refresh; a draft's query and
  every read by your assistant are still recorded every time. Your assistant
  may propose at most 6 extras a minute, an invalid one not counted, and keep
  32 waiting for review, and its proposal never replaces one you made from a
  file. On the desktop, records the audit file refuses are counted and said
  in it (#705).
- **The python tool container respects a pod that runs as non-root.** It runs
  as root with `SYS_PTRACE`, so it is now refused where the target container
  runs with `runAsNonRoot: true` (its own value, else the pod's), and its plan
  marks the user `root`. The Pods terminal refuses every tool container,
  whatever the command, and a flame graph is never started in one that would
  end before the record (#708).
- **Stop is refused where Argo CD's label tracking or KEDA would undo it.**
  An object marked only with `app.kubernetes.io/instance` now counts as Argo
  CD's once the Application of that name lists it, and a workload a KEDA
  `ScaledObject` scales is refused unless KEDA is paused on it (#710). The
  label alone refuses no one: a person who may list Applications only in
  some namespaces, or nowhere, is refused only by an Application they can
  read that lists the object. An object Helm installed
  (`meta.helm.sh/release-name`) is not read as label-tracked, so an app
  moved from `helm install` to Argo CD that keeps the annotation is not
  caught. KEDA counts as paused only with `autoscaling.keda.sh/paused:
  "true"` and no `paused-replicas`; `paused-replicas` (even `"0"`) and
  `paused` written `"True"` or `"1"` are refused, by caution.
- **Settings say less and show more.** Settings › General draws badges and
  tooltips instead of paragraphs; Settings › Extra counts the extras that can
  open on the picked cluster, and draws one that is on but unavailable there
  neutral rather than green; Applications off says why it cannot be turned on
  as a badge. Every dialog keeps Tab inside it, a refused act's reason in the
  audit and an application's partial marks open on a tap as well as a hover,
  the MCP card names the proposals it may write, and the browser console no
  longer logs a failed request for custom extras on a shared console or for
  Flux CD where it is not installed (#711).
- **A custom extra opened again and again no longer pushes your older reads
  out of the audit trail.** Within ten minutes each person keeps at most 31
  openings apart, across every view; a view read under a further opening is
  recorded once for all of them (#727).
- **The security documents say what the assistant, custom extras and SQL
  reach.** The threat model has a section on `kubetower mcp` and custom extras:
  what a steered assistant can still do, what bounds it, and that the limits
  bind `kubetower mcp`, not an assistant holding your terminal. The Postgres
  pages say Connect and SQL read as the database's owner, through the owner's
  Secret; the MCP page and the README say an assistant also proposes custom
  extras, from 0.9.0; the extras page describes custom extras; and every
  operation the API refuses to another site declares its 403 (#721).
- **Lists and logs read on a phone.** A list whose panel is under 640px, on a
  phone or beside the drawer, draws each row as its name on a line of its own
  and the other columns' values below it, instead of every column cut to a
  letter. Under a finger every control of a list, the rail and the log dock is
  at least 44px. On a phone the log wraps from the start, and the dock goes to
  full height and back with one button (#714). <!-- highlight -->
- **Dialogs keep the keyboard, and a finger reaches what it presses.** Tab
  stays in a dialog when its confirm disables itself while the request runs,
  and skips hidden, inert and disabled controls. A badge in Settings ›
  General and on the MCP card shows its detail on a tap, not on a hover only.
  Under a finger, the pod drawer's tab, copy buttons and section toggles take
  44px, a copy button in a list takes a tap across its 44px row, every point
  of a list's tick reaches the tick, and Compact rows is not offered, as a row
  stays 44px. On a phone, a pod's name too long for its row ends in an
  ellipsis, so every row is as tall as the list counts and its end lands in
  one place (#729, #730, #733, #753, #754, #755, #756, #757).
  <!-- highlight -->
- **The console image takes helm and kubectl from their upstream releases.**
  helm 3.22.2 and kubectl 1.37.4, each checked against its published SHA-256,
  replace the Alpine packages. Alpine's helm was 3.19.0, which six helm security
  advisories concern. The release scan now reads the Go modules inside both
  tools (#719).
- **A release's console image is signed and attested.** Its digest is signed
  with cosign, keyless, and its build provenance is attested in the registry;
  [`docs/INSTALL.md`](docs/INSTALL.md) gives the command that verifies it
  (#715). <!-- highlight -->
- **Closing a dialog gives the keyboard back.** It returns to the control that
  opened the dialog; where that control is gone, it goes into the dialog or
  drawer still open, else to the list, and the key that closed the dialog acts
  on nothing else. A list also keeps the keyboard when several of its rows go
  while the window is in the background (#784).
- **An opened event reads whole on a phone.** A cause that follows a change no
  longer pushes the page sideways, and its summary has a line of its own.
  Opened, it shows its whole reason, objects and change, and each object takes
  two lines: its kind, namespace and count above its name. A cut objects word
  shows its full text on hover (#784).
- **Settings says what it read.** Extra › Custom says "Not refreshed" when its
  list cannot be read again. Audit writes a debug session's container in
  brackets after its pod on a wide screen, `[app]`, and keeps the arrow for the
  database of a `run_sql` statement (#784).
- **The manifest editor colors every unquoted key as a key.** Numbers, `true`
  and `null` included, with an anchor or a tag too (#784).
- **The clean-up at start and `--install` remove only KubeTower's own `.old`
  files.** On Windows at start, and in `--install`, a `.old` file beside
  KubeTower is removed only when it is a KubeTower executable. `--install` sets
  a running KubeTower aside under the first free name, never over a file already
  there (#781).
- **A session of `kubetower mcp` ends on time whatever the clock did.** After
  the MCP server was turned off while the computer's clock was ahead, later
  sessions could last far past `KT_SESSION_MAX`. They now end at the idle window
  or that cap, whichever is shorter, and turning the switch off ends every
  session this version opened before, even if the clock was set back in between.
  A refused SQL statement's audit record no longer names its database when the
  server is turned off while the statement is coming in, and the MCP guide says
  what `allowed` means there: the call was let through, not that it was answered
  (#782).
- **Consoles that share a state directory share one MCP server switch.** The
  switch set in one is the switch of all of them (#803).
- **The copy kept when an old extras file is converted is never lost.** An
  `extras.per-cluster.json` that cannot be read is left alone, and the converted
  file's original is kept as `extras.per-cluster.<time>.json`. A file holding
  only names this version does not know is kept before it is rewritten. A retry
  no longer piles up identical dated copies, and the log names each one written
  (#783).
- **An `extras.json` that cannot be read is no longer replaced.** The next
  change to an extra reads the file again and, if it can, the choices the file
  names come back with it; otherwise the file is set aside whole as
  `extras.unreadable.json`, or the change is refused with the reason. A second
  unreadable file no longer replaces the copy of the first: it takes a dated
  name, `extras.unreadable.<time>.json`, which the log gives (#796).
- **An SSO profile is looked for in the AWS config the exec block names.** With
  `USERPROFILE` set in a kubeconfig's exec block and `AWS_CONFIG_FILE` written
  with it, the console looked for the profile under your own home instead. The
  sign-in the health page offers names the profile the plugin uses: the last
  `AWS_PROFILE` when it is set twice, whatever the letter case of its name on
  Windows (#788).
- **Searching `@d` no longer finds nearly every pod.** What follows an `@` is
  compared with the digest a pod runs only when it is one: `sha256:` and its
  start, or at least 12 hexadecimal digits (#788).
- **A Job waiting for its next attempt counts the pods it wants.** It reads
  `0/1` after a failure, not `0/0`. When Stop or Start cannot read the count or
  state it kept, the reason names the annotation to correct, not
  `spec.replicas`; it offers to remove it only where the object is not already
  stopped (#785).
- **The Runtime Inspector says when a read ran out of time.** The Go view no
  longer answers "No process to read" or an unknown build for a read cut by the
  tool container's time limit, and the JVM tab says so for jcmd, the heap dump
  and recording downloads, and the performance file. A command stopped by a
  view's own time budget no longer says it ran for 30 s. A JVM under a path with
  a space is recognised, and one whose main thread has ended is no longer taken
  for a stopped one, though a tool container still does not find it. On Alpine,
  a container running only BusyBox programs is no longer said to run only a
  shell (#786).
- **Five extras say what they could not read.** The Network Inspector also says
  when another node, one it does not name, could not be read. The Redis viewer
  no longer shows the Redis Edge and Redis Raft images' own tag as Redis's
  version, nor takes the Redis Connect and Redis SRE Agent images for a server.
  KubeCron says its collector check covers the namespaces you may list. The
  Events column goes on to the namespaces left when checks time out.
  CloudNativePG names `PGSERVICE` when it is set and the temporary folder cannot
  be used (#787).
- **On Windows, the clean-up of old AWS folders at start knows which consoles
  run.** One that was killed or crashed no longer holds it back while another
  program still has its process open, and one KubeTower may not open, run as
  administrator, counts as running (#805).
- **The dependencies are updated.** The node shell's default image and the tools
  image too (#780).

## 0.9.0 — Custom extras from your assistant, and updates that follow the install

### Added

- **Custom extras can be built from your assistant.** An assistant connected
  to `kubetower mcp` proposes a custom extra with `extra_propose`, guided by
  the skill that ships with the binary (#529). It first reads which extras
  are installed, and at which version, with `extra_installed` (#537), and
  runs a draft's Prometheus queries on a cluster with `extra_query` before
  proposing it, so a query that matches nothing is caught while it is
  written; an update starts from what the installed version holds (#540).
  A proposal is never loaded until you install it. Desktop only.
- **Custom extras are reviewed and installed in Settings › Extra › Custom.**
  One card per extra with its version, state (`active`, `disabled`,
  `to review`, `modified`), origin and hash, and only the buttons its state
  allows: Review then Install, Update, Disable, Enable and Remove. The review
  lists the manifest's queries, kinds and views and, for an update, what it
  adds and drops; Install sends the reviewed version and hash, so a file
  replaced in between is not installed (#530). An update marks each view it
  adds or changes, and a series with no label is named after its query
  (#536).

### Changed

- **The Runtime Inspector's tool containers have a read-only root.** One added
  by an earlier version is not reused: in a pod where one still runs after the
  upgrade, a read that needs a tool container asks to add a new one, as on a
  pod that has none. The earlier one ends by itself within 15 minutes. A tool
  container's command is held to the deadline of the call it arrives by
  (#651).
- **KubeCron with no collector says so in one line.** A pod's KubeCron tab, a
  CronJob's page and the extra's page show one line and a Settings button,
  where the install commands are, instead of the whole guide (#542).

### Fixed

- **A Windows setup install updates where the registry names another
  folder.** An install whose folder was moved, or that is seen through
  another drive letter, updates in place: the console recognises the setup's
  own uninstaller beside it and tells the setup so. A copy of the install
  folder is not updated while the original is still there. A portable zip
  unpacked beside another product's `uninstall.exe` is updated as a zip
  (#692). <!-- highlight -->
- **An update that moves the install leaves no folder behind.** When an
  earlier KubeTower still ran from the old folder, what it ran is removed
  once it exits, and the folder with it, after any number of moves; the
  uninstall removes them too. An update through a `subst` drive or a
  junction keeps the install under the name the registry has (#692).
- **The uninstall waits for an earlier KubeTower an update set aside**, in
  the install folder or in any folder a move left. While one still runs (an
  assistant's `kubetower mcp`), the uninstall asks to close it; silently, it
  uninstalls nothing and exits with 2 (#692).
- **A zip update no longer deletes a file of yours.** A file or empty folder
  named `kubetower.exe.old` or `kubetower.exe.N.old` beside the executable is
  left alone; the update takes the first free name (#667).
- **Addresses sort as addresses, and search finds an image however it is
  written.** An address column puts IPv4 before IPv6, each by value, a
  compressed and a full IPv6 form alike, and addresses before text such as
  `<pending>`. `nginx:1.27`, `library/nginx:1.27` and
  `docker.io/library/nginx:1.27` find each other; a digest finds the pods
  running it; the start of an address (`10.244.1.`, `fd00:10:`) finds every
  object that carries one, a node's external address and an
  EndpointSlice's endpoints included (#688). <!-- highlight -->
- **An AWS config path written with `$HOME` is read in your own home.** An
  `AWS_CONFIG_FILE` or `AWS_SHARED_CREDENTIALS_FILE` starting with `$HOME`,
  `${HOME}`, `$USERPROFILE` or, on Windows, `%USERPROFILE%` - in your
  environment or in a kubeconfig exec block - used to be read under the
  private home the console gives each EKS context, where there is no config,
  so the context could not sign in. It is now your own home, as `~` already
  was; a variable the exec block sets itself is left to the AWS CLI (#642).
- **An exec block's variables are read as the AWS CLI gets them.** On
  Windows a name is matched in any case (`Aws_Profile`, `Aws_Config_File`),
  and on every platform the last of two entries wins: the profile a token is
  signed for, and the config files read, are the plugin's own (#642).
- **An application's Start puts back only the count its Stop kept.** A count
  past the scale's ceiling of 1000 is put back when it is the very one the
  annotation holds, as before; a count `spec.replicas` cannot hold reads
  unreadable and names the manifest editor. Stop is refused for a workload
  an Argo CD application heals by itself whose `RespectIgnoreDifferences=true`
  is written in another case or with spaces, which Argo CD does not honour
  (#683).
- **An application's health is bounded by the dates that exist.** Pods are
  aged by the API server's clock, not this machine's; a spec its controller
  has not observed for 10 minutes reads degraded rather than progressing for
  ever; a StatefulSet or DaemonSet rollout nothing can date reads unknown and
  names the ControllerRevision read (#685). A ReplicaSet orphaned from its
  Deployment stands for itself, and a rollback and a failing Job read as they
  are (#684).
- **A custom extra stays safe and drawn.** Two consoles on one state folder
  no longer write each other's pins away, and an update must be newer than a
  held version too (#640). Range selectors and subqueries are held to the
  one-week cap (#644). A partial or oddly shaped Prometheus answer is read,
  with a warning (#645). The page stays drawn, marked Not refreshed, when a
  refetch of the list fails (#649). Each conversion of the per-cluster file
  writes the file it converts (#643), and a different copy already there is
  kept first as `extras.per-cluster.<time>.json`. The guide, the skill and the tools name
  Settings › Extra › Custom, and say when a query's total is absent (#646,
  #687).
- **Every dialog is drawn over the whole page.** A confirmation opened in a
  phone's drawer, or from the selection bar's Delete and Evict, is no longer
  covered by the menu or held under the list (#539, #696).
- **An MCP handoff right after the switch went off and on opens**, and the
  sessions handed out before the switch-off stay refused. A statement that
  names no database is recorded with the cluster's own, and a statement
  still arriving when the switch goes off is refused (#652). The policy tool
  reads a namespaced policy, `namespace/name` (#695).
- **A path value that names no object is refused before any route.** An
  escaped `..`, an empty or `.` segment, or a namespace that is not a DNS
  label answers 400 (#656).
- **Events read and draw as they are.** A failed namespace probe reads `n+`
  rather than `?` (#657); a lasting failure is read again once every few
  seconds per scope, not on every poll (#658); a long reason wraps instead of
  pushing a phone's page sideways (#659); a quiet window draws no axis and no
  repeated tick (#670).
- **Network flows are capped over the flows you may see**, so hidden flows
  no longer cut the visible ones short (#664).
- **CloudNativePG's table window.** A frame bound written as a cast
  (`'1 day'::interval PRECEDING`) is accepted, and no `PG*` variable of the
  console's environment changes the connection (#661). The Run tooltip names
  `⌘Enter` on Apple platforms, and another table opens fresh (#662).
- **Redis module images** (`redisearch`, `redisgears`, `redisai`,
  `redisml`) read as Redis with no version, not as Redis 2.8 (#663).
- **KubeCron says what a narrowed Service list holds**: "no Service you may
  list" where it could not list them all (#660).
- **The Runtime Inspector reads more and says what it left.** The Go view's
  budget answers a timeout, not a failure (#653); a JVM started by another
  launcher is read and its files read through no link (#655); a flame graph
  counts deep samples as left out, and a cut py-spy header names no process
  (#665).
- **The message that ends a terminal session is the last one**: no late
  output or second reason replaces it (#690).
- **The keyboard stays in a list whose row just left**, on the row at the
  same place (#672).
- **The cause of a broken audit log is reached without a pointer**: its badge
  and line show it on focus, Enter, Space or a tap (#675).
- **A What's new title keeps its code spans whole** (#671).
- **A removed cluster stays disconnected** when a connect from another tab
  finds its mark (#648).
- **A second launch's native window is told it is one**, so a CloudNativePG
  table's ⧉ opens in it rather than in a browser sign-in page (#650).

## 0.8.0 — Applications, and pods found by their address

### Added

- **Applications, a new entry at the head of the menu.** One card per
  application the cluster runs - a Helm release, an Argo CD application,
  workloads labelled part of one system, or a namespace's leftovers - with its
  health, its pods ready of those wanted, its namespaces, its first entry
  point, what it uses and its last rollout (a new ReplicaSet or revision, never
  a scale). An application gathers its workloads and what they use: the
  Services that select their pods, the Ingresses in front of those, the
  volume claims and Secrets they mount, and a backup CronJob that mounts the
  same claim. Every name is read within its namespace, so two tenants'
  `part-of=redis` are two applications, and an object two applications use is
  marked shared. Everything is read with your own rights (#500). Filters for
  running, stopped and degraded, and the list's search box. A health that
  could not be read is drawn dashed, never as healthy; a cluster too large to
  read at once asks for a namespace (#501). An application's name opens its
  page: its workloads, Services, Ingresses and HTTPRoutes, volume claims,
  Secrets (by name), CronJobs, NetworkPolicies, Certificates and CloudNativePG
  clusters, each linking to its own page; its health over pods, rollouts,
  certificates and databases, a part that could not be read drawn as
  `unreadable`; its entry points, images and charts, CPU and memory (#502).
  Off until it is turned on, per cluster, in Settings › General: while it is
  off the menu has no entry, the page says "Not enabled",
  `GET /api/c/{cluster}/apps` answers 404 `not_enabled`, and nothing is read
  on the cluster's behalf. In a cluster, turning it on takes `use` on
  `extras.kubetower.dev/applications` (#520).
- **An application can be stopped and started from its page.** Stop scales
  its Deployments and StatefulSets to 0 and suspends its CronJobs, keeping
  what each held in the annotation `kubetower.dev/stopped-replicas`; Start puts
  back exactly that and removes it. The confirmation lists every object with
  its before and after; DaemonSets, bare pods, Jobs, CloudNativePG clusters, a
  workload another controller owns and one another application shares are
  left running, each with its reason. Both are refused before anything is
  written on a read-only cluster, where you or the console may not patch an
  object, where Argo CD's self-heal would undo it (unless the Application
  ignores the field through `ignoreDifferences` with
  `RespectIgnoreDifferences=true`), where a Flux Kustomization or HelmRelease
  is not suspended, or where the delivery tool cannot be read; the disabled
  button says why. An object whose kept value does not read is refused and
  named, at Stop as at Start, and the others go ahead. Each object goes
  through the console's own scale and suspend, with its review and audit
  record, and Settings › Audit ties them to the Stop or Start they belong to.
  Stop and Start are on an application's page only: the cards of the list
  have no buttons (#503).
- **The Pods list can show each pod's IP.** An IP column, offered in Columns
  and hidden by default, drawn before Node - or last, where the Pods columns
  were already reordered, until they are reset: both addresses of a
  dual-stack pod, a `host` badge on a pod of the node's network, and `—` with
  the reason on hover for a pod not scheduled, not given an address yet, or
  finished. In `kubetower mcp`, `list_resources` rows carry that badge in a
  `badges` map beside the cells (#490).
- **Each list's search box finds an address or an image.** An IPv4 or IPv6
  address finds the rows holding exactly that address - `10.0.1.7` no longer
  finds `10.0.1.70` - and a range such as `10.0.0.0/16` every address inside
  it, read from the objects themselves: pods, nodes, Services, Ingresses,
  Endpoints and EndpointSlices. On the workload lists every image of the pod
  spec is searched in full, registry included, init and ephemeral containers
  too. Anything else is the search it was (#491). A finished pod is not found
  by an address it has released, which a live pod may now hold (#516).
- **The menu's favorites can be put in order.** A favorite is dragged by its
  grip in the Favorites section, with the mouse or a finger, and a line shows
  where it will land; Alt+↑ and Alt+↓ move the focused one. Kinds and extras
  move in one list, the Overview's favorite extras follow it, and the order is
  kept per cluster where the favorites already were: the desktop's state file,
  or each person's store under the server profile (#471).

### Changed

- **A release's image is pushed once the release is approved.** The image
  `ghcr.io/thonicdev/kubetower:<version>` used to reach the registry before
  the release was approved and signed; it now appears there only once it is
  (#492).
- **The Events column asks fewer namespaces after a narrowed read.** When a
  read across every namespace came back narrowed to those you may list, the
  column asked every other namespace with a one-object read on every build.
  It now asks nothing where the read returned a row, keeps each answer a
  minute (a refusal five), and asks at most 60 a build; a namespace not asked
  yet reads partial (`n+`), never `0` (#514).
- **The desktop checks the custom extras pinned in its state folder.** A
  custom extra is a read-only `manifest.json` - the data it reads and the
  views that draw it - with a validator that names every reason a manifest is
  refused. At start the desktop checks each installed one against the sha256
  pinned in `custom-extras.json` and logs it active, modified, missing or
  invalid. Nothing installs or draws one yet (#494).

### Fixed

- **The Events column counts a recreated pod's own Warnings.** A pod deleted
  and recreated under the same name, a StatefulSet's `db-0`, no longer counts
  the earlier pod's Warnings, on its row as on its Activity tab; the
  workload's row still counts both. Where the pods could not be read, or were
  read narrowed away from the namespace, a pod row reads partial (`n+`)
  rather than an exact count. Where a counted Warning first occurred
  before the window, its hover says since when: `43 Warnings, since first
  seen 2 h ago` (#224).
- **Event Intelligence tells apart dotted names that share their start.** A
  cut lane keeps as many whole leading labels as fit, so
  `v1beta1.custom.metrics.k8s.io` and `v1beta1.external.metrics.k8s.io` read
  `v1beta1.cu…` and `v1beta1.ex…` on a narrow screen rather than alike; the
  full name is still the tooltip (#210).
- **What's new reads a backslash-escaped backtick in the changelog as text.**
  It no longer opens a code span, so a marker after it stays a marker, and a
  title keeps a code span's backslashes and underscores as written (#210).

## 0.7.1 — MCP reads that are recorded, or refused

### Changed

- **The Runtime Inspector's tool containers run BusyBox 1.38.0.** The
  console pins the kubetower-tools image built with it
  (`ghcr.io/thonicdev/kubetower-tools@sha256:98614c52…`), which ships its
  corresponding source and notices (#481).

### Fixed

- **A `kubetower mcp` read whose record is lost is refused.** When
  `audit.log` could not be reopened after it rotated, a read of
  `kubetower mcp` went through with no record, and a rotation that could not
  set the file aside emptied it. Now the read is refused, as `docs/MCP.md`
  says, the file keeps its records, and the console's log says why. Once that
  happens, every read of `kubetower mcp` is refused until KubeTower restarts
  (#470). <!-- highlight -->
- **Settings › Audit says when the `kubetower mcp` log is broken.** It
  answered as if the records were kept while every read of `kubetower mcp`
  was refused. It now shows a badge whose tooltip names the cause, over the
  records or over the line saying they could not be read. Settings › Audit
  no longer holds `audit.log` open while it decodes the records, which on
  Windows could stop the file from rotating, and a rotation tries a refused
  rename again for a moment (#486). <!-- highlight -->

## 0.7.0 — An audit view, and Windows updates that land

### Added

- **Settings › Audit lists what was done, and by whom.** The acts of the
  console's audit records, newest first: the time, the person and how they
  came (a sign-in method, or `kubetower mcp`), the act or the MCP tool, the
  cluster and the object, the decision and the outcome. Filters by source
  (the console's pages or `kubetower mcp`), by person, by tool and by
  cluster. On the desktop the records now go to `audit.log` beside
  `kubetower.log` in the data folder, a file nothing else writes to, so no
  logged text can be listed as an act; the tab reads it and its previous
  generation back. The records of `kubetower mcp` move there from
  `kubetower.log`, and the desktop now writes the records of its own writes,
  shells, port-forwards and reveals there too, never refusing an act whose
  record it cannot write. A file that could not be opened at start is shown
  as unreadable rather than empty. Under the server profile the records still
  go to standard output, which the console does not read back, and the tab
  says so. `GET /api/audit` answers the same list; a `kubetower mcp` session
  is refused it (403 `mcp_read_only`). A desktop record waits in a bounded
  queue for the file, so a stalled disk holds no act (#469).

### Changed

- **The image runs on Alpine 3.25, with kubectl 1.37** in its terminal, the
  Kubernetes release the console targets (#472).
- **A node shell runs `alpine:3.25` by default**, pinned by digest, instead
  of `alpine:3.24`. A cluster that pulls through a mirror or an allow-list
  needs the new image there. An image saved in Settings, or set through
  `KT_NODE_SHELL_IMAGE`, is kept as it is (#472).

### Fixed

- **A Windows update lands even while `kubetower.exe` is held.** An update
  from 0.6.x could restart into the old build and offer the same update again
  forever: the setup stopped, changing nothing, when `kubetower mcp` or a
  second instance held `kubetower.exe`, or when its folder was spelt otherwise
  than the registry has it. The setup now sets a held executable aside and
  installs, recognises the install folder under its short name, and still
  refuses a folder that belongs to something else; the zip install does the
  same. An update that still does not land ends as failed with the setup's
  own reason, and is not downloaded again on its own until you ask for it
  (#467). <!-- highlight -->
- **The binaries are built with Go 1.27.5 and golang.org/x/net 0.64.0**, which
  fix vulnerabilities in `net/http`, HTTP/2, `encoding/json` and
  `mime/multipart` (#475, #476).

### Known issues

- **A `kubetower mcp` call can go through unrecorded after a failed log
  rotation.** If `audit.log` cannot be reopened after it rotates, a read of
  `kubetower mcp` is let through with no record, where `docs/MCP.md` says it is
  refused. To be fixed in 0.7.1 (#470).

## 0.6.1 — Python stacks in the Runtime Inspector, and flow UIs in the browser

### Added

- **The Runtime Inspector's Python tab reads stacks and draws a flame graph.**
  py-spy, from a tool container of purpose `python` beside the container,
  added behind its plan on the first click: Stacks dumps every Python process
  of the container (at most 16, gunicorn workers included), threads with equal
  stacks and state on one row, running ones first; Flame graph samples the
  first Python process and its Python children for 10, 30 or 60 seconds,
  confirmed, at 50 samples a second, frames under 0.2 % left out, and a click
  on a frame zooms to it. Always `--nonblocking`: the process is never paused.
  That tool container runs as root with `SYS_PTRACE` only, whatever user the
  target runs as: a non-root container loses the capability when py-spy starts,
  and a node at `ptrace_scope` 1 refuses py-spy even a process of its own user.
  A namespace that enforces Pod Security `baseline` or `restricted` refuses
  it, and the tab names the level; a node at `ptrace_scope` 3 is named too
  (#454).

### Changed

- **A reveal made for `kubetower mcp` says so in its record.** Every audit
  record made for an assistant's session carries `"mcp":true`, and a reveal's
  log line carries `mcp=true`: the credential CloudNativePG, Argo CD and
  KubeCron read for the assistant is told from a reveal in a window by the
  record alone (#455).

### Fixed

- **Hubble UI and Whisker open in the browser from the desktop application.**
  On Windows Hubble UI's desktop window stayed blank. Each now has one button
  that opens the console's tunnel and becomes a link to the default browser,
  with no separate ↗. A CNPG table has no ⧉ in the desktop application: it
  stays in its dialog. The desktop draws no window of its own beside the
  console's any more (#461). <!-- highlight -->

- **A password of digits after a user name with a dot no longer shows.**
  `https://first.last:1234/x@git.example.com/r.git` kept `first.last:1234`
  in the Delivery Center and `kubetower mcp`. Digits after a colon, then a
  `/`, `?` or `#` and an `@`, are now read as a password after any name but
  `localhost` or an IPv4 address: such an address with a port and an `@` in
  its path, query or fragment, `http://gitea.example.com:3000/u@p`, shows
  from its `@` on, as `http://gitea:3000/u@p` already did. Reading a long
  text with many addresses no longer takes time growing with its square
  (#457).

## 0.6.0 — A Runtime Inspector with no tools in the image, an MCP server and SQL in CNPG

### Added

- **`kubetower mcp` lets your own assistant read your clusters.** A read-only
  MCP server on standard input and output, for an assistant you run yourself
  on this machine. It reads through the KubeTower already running here, with
  that console's access: list clusters, list resources of a kind, one
  resource's detail, events, the read views of the extras switched on (Argo CD
  and Flux, cert-manager, CloudNativePG, KubeAdjust, KubeCron, Network
  Inspector, Pod Debugging, Redis, Runtime Inspector, Security Center), a
  container's newest log lines (at most 500 lines and 64 KiB a read, 30 reads
  a minute, never followed, saying when older lines were cut), and one
  read-only SQL statement on a CloudNativePG cluster through the console's own
  statement route. Every answer about an object links to its page in the
  console. A Secret is returned with its key names and no value, and an
  extra's answer never carries an address's user or password. An extra
  switched off offers no tool; one that cannot run on a cluster says why
  there. Nothing an extra does that writes or runs a command in a container is
  offered, and a KubeCron run's stored log is left out. Off until turned on in
  Settings › General, desktop only; every read is recorded in the console's
  log, and a write, a terminal or a revealed value is refused. A few reads
  reach a backend with a credential: SQL and database statistics on
  CloudNativePG, Argo CD's diff of one object, and KubeCron's collector. There
  the console reads the token or password for you, reviewed and recorded as a
  reveal; it goes to that backend only and is never returned to the assistant
  or written anywhere. Text the cluster wrote - logs, events,
  annotations, SQL values, an extra's findings - comes back in fields labelled
  as data, and the server tells the assistant never to act on it.
  [`docs/MCP.md`](docs/MCP.md) is the guide: turning it on, connecting Claude
  Code, Claude Desktop or another client, example questions and
  troubleshooting; the MCP tile in Settings links to it (#430, #432, #435,
  #447).

- **The Runtime Inspector's Go tab reads the process without pprof.** A
  **Process** view shows a Go container's threads, memory, file descriptors
  against their limit, CPU time, its own TCP sockets, and the Go version and
  modules its binary was built with, from `/proc` and the binary's build
  information. Where pprof does not answer it replaces the greyed actions and
  is read on arrival; where pprof answers it sits below them, read on a
  click. A container with no shell is read from a tool container. Nothing is
  restarted, no signal is sent and the process's memory is never read (#419).

- **The JVM tab reaches a JVM with no JDK in its image, and never signals it
  unasked.** Before each attach, the JVM is read from `/proc`: an open attach
  socket is used as is; with none, opening one sends a `SIGQUIT`, which is sent
  only where the new per-cluster setting **JVM attach signal** is on and the
  person clicked **Send SIGQUIT**, one at a time, never to a JVM that does not
  catch it, never to a process that is not a JVM, and never to an OpenJ9 JVM
  whose attach API is closed.
  Inspect reads the performance file instead of asking. A container with no
  `jcmd` is reached through `jattach` from the tool container beside it. A
  thread dump, a class histogram and a heap dump say the pause they took,
  measured by the JVM's safepoint counter (#412, #426).

- **A container with no shell or no JDK is read from a tool container beside
  it.** The Runtime Inspector adds an ephemeral container from the
  kubetower-tools image next to the target container, on a confirmed click,
  as the target's user and group, with every capability dropped but its
  purpose's and no privilege escalation. It sleeps for its life, 5 minutes
  and at most 15, and one still running with more than a minute left is
  reused. The per-cluster **Tool containers** setting turns them off;
  Kubernetes keeps one in the pod until the pod is deleted (#409).

- **A CNPG table window runs one read-only SQL statement (Beta).** A SQL tab
  beside Rows, in the table window and the table page, runs one statement as
  the database's owner, in a read-only transaction with a 5 s timeout,
  prefilled with the table's `SELECT`; **Ctrl+Enter** or **Cmd+Enter** runs
  it. Up to 1,000 rows and 4 MiB are drawn in the same grid as the rows; a
  Postgres error names its line and column. Only reads are run: names resolve
  in `pg_catalog` alone, so a table is written with its schema, and only the
  functions of an allow-list are called. A statement is one flat query: no
  subquery in `FROM` and no `WITH`, at most 8 levels of parentheses, brackets
  and `CASE`; a subquery in `WHERE` or the column list runs. The left side of
  an `IN` list or a `BETWEEN` is a column, a value or a cast of one, and
  `BETWEEN SYMMETRIC` is not run. SQL is off, the rows still read, on a server
  older than PostgreSQL 16 or a database with its own casts, domains or
  operators (#380, #394).

- **The kubetower-tools image is built in the repository.** `tools/Dockerfile`
  makes the image the Runtime Inspector's tool container runs: busybox
  (twelve applets), jattach 2.2 and py-spy 0.4.4, static, for amd64 and arm64,
  each file checked against a sha256, run as 65532, with the licences and
  busybox's corresponding source in `/licenses`, and nothing else. py-spy is
  shipped in the image; no view of this release runs it. A workflow builds, runs and
  scans both platforms on each change, and, by hand, pushes by digest, signs
  with cosign and attests the provenance. The console runs it by default,
  pinned by digest (`ghcr.io/thonicdev/kubetower-tools@sha256:34e2c1d9…`);
  the Tools image setting or `KT_TOOLS_IMAGE` still replaces it (#427, #440).

- **A pod says how many ephemeral containers it holds.** The Containers
  heading of a pod's Details reads `2 ephemeral` where its spec keeps any, and
  its tooltip lists each one's name, image and state; Kubernetes cannot remove
  them. The Runtime Inspector's documentation now lists every verb it asks per
  language, the Pod Security level each tool container purpose passes, the
  tool container's budget, and every code it refuses with, which a test holds
  against the package (#428).

### Changed

- **Settings keeps a long kubeconfig list short.** The list is about five
  rows tall and scrolls inside its frame under a header that stays, with a
  fade while rows remain below; past five entries a field above it filters
  by context, cluster or file (#451).

- **One switch per extra, for every cluster.** Settings › Extra turns an extra
  on or off for every cluster at once, and a cluster added later sees it as it
  is. An extra that cannot run on the picked cluster - what it reads is not
  served there, or the person may not `use` it - carries an **Unavailable**
  badge whose tooltip names what is missing; it is left out of that cluster's
  menu and its page says so. Settings that name something of one cluster (a
  URL, a collector, a Secret, a relay) stay per cluster, under the cluster's
  name in the Edit window; the others are kept for every cluster. A state file
  written per cluster is converted once at start-up: an extra on for any
  cluster is on, and the original is kept beside it as
  `extras.per-cluster.json`. An earlier version reads the converted file as
  nothing turned on: to go back, put that copy back as `extras.json`. A state
  file that cannot be read is no longer replaced unseen: the first switch
  pressed keeps it as `extras.unreadable.json`. In a cluster the chart's `extras` value is the switch, and
  Settings draws it read-only (#417).

- **The Redis viewer shows each deployment's health and version on arrival.**
  Drawn as the Postgres (CNPG) page: a row of filter tiles (Degraded, Down,
  Redis, Valkey), then one tile per Redis or Valkey deployment with its health
  from its pods' readiness, its engine and version from their image, a ready
  ring and its topology. Nothing is probed any more: the server's own figures
  (memory, keys, connected clients, replicas) are on the instance page a tile
  opens (#354).

- **Reset columns is the last item of the Columns menu.** Under **Add
  column…**, below a separator, drawn only where the kind's columns are
  arranged; it forgets their widths, order and hidden columns (#356).

- **What's new covers every release since the last one seen, and Settings ›
  Infos opens the whole history.** After an upgrade over more than two
  releases, each shows three highlights instead of five, newest at the top;
  What's new from Settings › Infos lists every release, each under its
  version (#449).

### Fixed

- **⌥+← and ⌥+→ move by word in the terminal on a Mac.** They printed `;3D`
  and `;3C` into a zsh prompt; they now send what Terminal.app and iTerm2
  send, so bash and zsh move back and forward one word. Alt+arrow on Linux and
  Windows, and the characters ⌥ types on a Mac keyboard, are unchanged (#438).
- **A log follow says why it ended, even while it was still opening.** A
  sign-in that ended, or a review that now refuses, ends an open follow with
  that reason as its last event (#433).
- **A Storage Inspector read that failed once is not held for a minute.** One
  kubelet timing out showed an unreadable fill on every poll for 60 s (#420).
- **A debug plan counts down from the server's own life for it**, and an
  expired plan says so in the tab where it opened (#418).
- **Events date a rollout onto a renumbered revision when it became current**,
  and mark as partial only the rows a cut edit or a narrowed read concerns
  (#386, #395, #416).
- **AWS sign-in survives temp cleaners and a `~` in its paths.** The per-context
  AWS homes and the consoles' live markers moved to the user cache directory,
  and an `AWS_CONFIG_FILE` or `AWS_SHARED_CREDENTIALS_FILE` starting with `~`
  is expanded in your home (#411, #414).
- **A cluster removed during a reconnect stays disconnected** (#410).
- **A window opens for a cluster whose name holds a slash**, and every page
  window stays tracked through its sign-in (#408).
- **Network Inspector marks a Hubble node short only from the flows you may
  see** (#398).
- **The partial badge counts the columns the table draws**, not those hidden in
  this browser (#399).
- **KubeCron's tile names several collectors as its page does** (#387).
- **Settings › General draws kubeconfig files it could not survey as unreadable
  rows**, not as an empty kubeconfig (#357).
- **Close takes the focus when Remove's disconnect is refused** (#381).

- **Dialogs keep their title and buttons in view on a short window.** A
  dialog's body scrolls inside it, under a title that stays put, and its row
  of buttons stays at the bottom of that scroll: Add column's **Add column**
  and **Done** were below the bottom edge of a phone, and What's new after
  a jump of several releases kept **Close** below the window. On a Mac, the window opens no larger than the screen,
  menu bar and Dock taken away, and a size remembered from a larger screen is
  brought back inside it: a 13-inch MacBook opened it with its bottom under
  the Dock (#442).

- **The Delivery Center no longer shows a repository URL's credentials.** An
  Argo CD application whose repository URL carries a user and a token
  (`https://deploy:<token>@git.example/shop.git`) is drawn, and answered to
  the API, without them: in the list, an application's detail and history,
  and the cluster report (#453).

## 0.5.0 — A CNPG table window, kubeconfig contexts and one column layout

### Added

- **A CNPG table opens in a window, with filters and sort (Beta).** **Open ⤢**
  on a table's preview opens it over the page: filters per column (`=`, `≠`,
  `<`, `>`, `≤`, `≥`, contains, starts with, is null, is not null, up to ten),
  a sort on one column and pages, all done by Postgres. **⧉** opens the table
  alone at an address of its own; on the desktop, in a window of its own,
  signed in, and elsewhere in a browser tab. The window is marked Beta: its
  tooltip asks what you think. Rows are read in a read-only transaction, as
  the database's owner, and the table list is read the same way. A superuser
  credential is refused. So are a database's rows, though its table list is
  still shown, where a role other than the owner or a superuser owns an
  object, may create in the database or in one of its schemas, or is a member
  of the owner. On PostgreSQL 13 and 14, whose default lets every role create
  in `public`, that means until that grant is revoked (#317, #321).

- **Settings › General lists the kubeconfig's contexts.** Every context of
  every file, in precedence order, with its file, cluster, server and state; the
  current context is marked, and an entry an earlier file shadows is shown as
  such. Remove takes a cluster off the rail and disconnects it, as the rail's
  Remove does, so it stays disconnected across a restart; Add puts it back
  and connects it; no kubeconfig file is written. The list follows the files
  the console holds: a file that cannot be read is a row of its own and keeps
  its contexts listed beside it. A server written without a scheme shows its
  host. Local profile only, served by `GET /api/kubeconfig/contexts`
  (#324, #334).

- **The Argo CD column answers a Pod by its Deployment.** On Pods, ReplicaSets
  and Jobs, the column shows the sync state of the object at the top of the
  row's chain that an Application lists (`↑ Deployment · Synced`), names it and
  the Application in its tooltip, and links to its Argo CD tab. A Job or a Pod
  an Application lists itself keeps its own state unless an owner above it is
  listed too, and a Job to be pruned shows its prune on itself and its Pods
  rather than its CronJob's state. It is read from the lists' metadata, never
  one read per row (#323).

### Changed

- **Columns are one layout for every cluster again.** *This cluster only* is
  gone: a column hidden, moved, sized, renamed or added on one cluster's list
  is the same on every cluster's. A cluster's own layouts from 0.4.0 are
  folded when they are read: a kind's shared layout stays, and a kind with none
  takes the first cluster's by name, an empty layout never winning. The log
  names each one kept or dropped, on every start until the next column change,
  which saves the file without them. A layout the fold drops is lost, and
  going back to 0.4.0 once the file is saved does not bring the others back:
  export them from 0.4.0 first to keep them. A 0.4.0 export still imports,
  folded the same way. `POST /api/preferences/columns/scope` is gone, and
  the preferences no longer carry `columns.clusters`. Compact rows is a
  toggle beside Columns, and the `⋯` appears only on a table you arranged
  (#320, #332).

- **The CNPG cluster page draws its commands last.** Back up now, Restart,
  Reload, Promote and the `kubectl cnpg` lines now come after Conditions
  (#314).

### Fixed

- **A declared CNPG database is read as its owner.** For a database a
  `Database` resource declares, its tables were read with the bootstrap's
  role, which usually cannot select them, and the page said *No table*. It
  now uses the password Secret of the owner's `DatabaseRole`, else the
  cluster's managed role of that name; a person who may not read that Secret
  is refused, where they used to reach the database as the bootstrap's role.
  The database menu lists the declared databases too, and a role that may
  not read some tables says so: `0 tables · 3 not readable as app` (#315).
  <!-- highlight -->
- **A cluster that cannot be reached is drawn dark on the rail.** Its tile
  keeps its red diamond, and the background probe still asks it, so it comes
  back on its own. The menu follows the state: Disconnect then Reconnect when
  healthy, Reconnect first when failing, Connect alone when disconnected. A
  Connect that finds the cluster still down says so. A cluster removed from
  the rail is no longer asked after a restart (#318). <!-- highlight -->
- **A cluster removed from the rail stays removed when a reconnect lands at
  the same time.** Bringing back a cluster that then fails to connect is
  announced to screen readers as back on the rail, not connected, with the
  reason (#333).
- **The AWS sign-in caches are kept per user.** Each context's AWS home is
  under `$XDG_RUNTIME_DIR/kubetower/aws`, else `kubetower-aws-<uid>` in the
  temporary directory, instead of a shared `/tmp/kubetower-aws`, which is not
  removed. The directory must be this user's, private and not a link, or it
  is left alone and the context keeps the shared cache. Nothing changes on
  Windows, whose temporary directory is already each account's (#331).

## 0.4.0 — Custom columns, a cluster menu, DNS zones and live Hubble flows

### Added

- **A cluster can keep its own columns, and Settings › Columns lists them
  all.** *This cluster only*, in a list's `⋯` menu, gives that cluster a copy of
  the columns every cluster shares; what is changed there stays there, and its
  Reset gives the shared columns back. Settings › Columns lists every kind with
  its own columns, shared or one cluster's, opens its list, resets it, and
  saves them all to a file or reads one back, showing first what it changes.
  Nothing is written to a cluster. An older console started on the same state
  directory drops every cluster's own columns the first time it saves its
  columns: export them first to go back (#283).

- **A menu on each rail tile: Disconnect, Connect, Reconnect, Remove.** A
  right-click, a long press or Shift+F10 opens it. Disconnect closes what the
  console holds for the cluster - its clients, its open shells, assistant
  sessions, log follows and tunnels - and sends it nothing until Connect, which
  reads the kubeconfig again and builds the connection from scratch. A
  container file download or a log read that is not a follow, already under
  way, finishes: both are bounded and make no new round trip. A terminal
  window already open on this machine, or opening as the disconnect lands, is
  the person's own shell and keeps working. Remove takes the tile off the
  rail and disconnects it; Arrange brings it back, and the kubeconfig is never
  changed. On the desktop and container profiles; the server profile offers no
  menu, since a disconnect there would be every person's (#277).

- **Custom columns on any list.** *Add column…* in the Columns menu opens the
  fields of the kind's objects - their types and on how many objects each is
  set, never a value - and draws one as its value, a count, whether it is set
  or one value per container; a field an object lacks reads `—`. A custom
  resource's printer columns, the `-o wide` ones included, are added in one
  click. Every column, an extra's too, is renamed from the menu, and an extra's
  columns are placed, sized and hidden there like the others (#232).

- **StatefulSet and DaemonSet rollouts in Event Intelligence.** Their
  revisions, read from `controllerrevisions.apps`, are on the timeline with the
  image before and after, and the Warnings that follow are related to them as
  a Deployment's are. Without `list controllerrevisions` the page says the
  read was refused and shows the rest (#218).
- **Edits of HPAs, PDBs, NetworkPolicies, Ingresses and Services in Event
  Intelligence.** Each one's latest edit, read from `managedFields`, is on the
  timeline with who made it, and the Warnings that follow are related to it
  when it concerns their workload: an HPA's scale target, the pods a PDB's, a
  NetworkPolicy's or a Service's selector matches, an Ingress's backend
  Services. A refused list is said and narrows the page; an edit whose
  workloads come from a refused read says they are partial (#231).

- **An Events column on the Pods and workload lists.** Event Intelligence
  adds an Events column to the Pods, Deployments, StatefulSets, DaemonSets,
  ReplicaSets and Jobs lists: the Warnings of the last hour on the row's
  object and what it owns, amber when there are any, with the latest change
  on hover: a rollout, a new node, or an edit of a ConfigMap the workload
  references. It is hidden until ticked in Settings › Extra, and a whole list
  is one read, shared with the page (#215, #234).
- **QPS and SERVFAIL % columns for CoreDNS pods.** The DNS extra adds two
  columns to the Pods list, filled on the CoreDNS pods it reads, over 15
  minutes. SERVFAIL % is amber above 1 % and red above 5 %, and a cell links
  to the DNS page. Without figures, the cell says why, *Absent*, *Failed* or
  *No data*, with the reason on hover. Both are hidden until ticked in
  Settings › Extra (#213).
- **A table of DNS zones.** The DNS page lists each zone CoreDNS serves with
  its QPS, SERVFAIL share and p99, busiest first: ten rows, and the rest of
  up to 50 behind `+N`. Past 50 zones the heading reads *Partial* with how
  many were left out (#220).
- **Hubble flows live in a pod's Observed panel.** With Hubble, the panel
  shows the newest 2 000 flows Relay holds and reads them again every five
  seconds while it is open, with a Live badge and the time the read reaches
  back to. A read cut by its deadline shows what it read, that time in
  orange; a failed read stops following, keeps the last rows dimmed and
  offers a retry. With Calico the period buttons stay (#244).
- **A node's memory from node-exporter when Prometheus is the source.**
  Without metrics-server, a node that node-exporter covers reads its memory
  as MemTotal minus MemAvailable, the kubelet and the system included, where
  it read only its containers' working set; a node without an exporter keeps
  that sum. Hovering the memory cell names the source (#256).

### Changed

- **Updates are automatic or by hand, and either is one click.** Automatic, a
  newer release is downloaded and verified on its own and installed as
  KubeTower closes; as soon as it is ready, Settings says **Ready** and the
  version, with **Restart now** to install it sooner. By hand, **Download and
  restart** downloads, verifies, installs and restarts in one go, and goes on
  if Settings is closed meanwhile. What either button closes, terminals and
  port-forwards, is in its tooltip before the click. The *On quit* / *At once*
  choice is gone: a setting saved as *At once* reads as on quit. Changing the
  setting lets the automatic update try again a release it gave up on; one that
  failed to install on quit still waits for **Retry** (#290).

- **The kinds button shows whether the column is open.** It draws a side
  panel, pressed while the kinds column is open and plain once folded, at the
  foot of the rail, at the foot of the column and in the page's corner; its
  tooltip reads *Hide kinds* or *Show kinds*, with Ctrl+B (#252).

### Fixed

- **Security fixes in two dependencies.** The web app moves to react-router
  8.5.1 (GHSA-2rq8-3rm6-2w8f, GHSA-qhgm-jj2j-75wj), and the web build's
  toolchain to cross-spawn 7.1.2 (GHSA-ghv9-86vm-4v8m) (#310).
- **A debug session is no longer cut a minute in when its container is slow
  to start.** The shell could write its pid before the container's own
  process read its first line, which then erased it: the container ended
  after its one-minute grace, taking the shell with it, and closing the
  session earlier could leave the container running until then (#305).
- **A node's memory is no longer taken from another node's exporter by a
  shared short name.** With Prometheus as the source, an exporter known only
  by a bare name such as `node-a` was joined to `node-a.zone1.example` even
  when another node, one with no containers' figure, carries the same first
  label. Every node kube-state-metrics reports now counts: a short name two
  nodes share names neither, and each keeps its containers' sum. Likewise an
  exporter named `node-a.zone2.example`, itself a node with no figure, is no
  longer taken for a bare `node-a` (#304).
- **Event Intelligence relates an autoscaler of a ReplicaSet to its
  Deployment.** An HPA whose target is a Deployment's ReplicaSet now concerns
  the Deployment, as that ReplicaSet's pods do, so its edit is the latest
  change of the Deployment's Warnings; when the ReplicaSets of its namespace
  could not be read, the autoscaler names the ReplicaSet and says its
  workloads are partial. A rebuild is lighter on a busy cluster: only the 500
  newest edits' selectors are matched against the pods, an edit keeps the
  first 20 workloads it names, and a workload past those reads its changes
  as partial in the lists' Events column. For a person who may list only some
  namespaces the autoscalers, budgets, policies, Ingresses and Services are
  asked about per namespace only for the lists' Events column (#302).
- **A custom column's cell not read in time no longer looks empty.** Past the
  list read's time budget, such a cell draws an hourglass, the reason on
  hover, where it drew the em dash of a field the object lacks, and the list
  shows *partial* beside its count (#300).
- **A column change on a cluster whose own columns another tab took away is
  checked against the shared columns it lands on.** Hiding the last visible
  column is refused there, a shared layout it empties is forgotten, and at the
  bound on kept layouts the change is no longer refused (#300).
- **A disconnected cluster opens no terminal window, and Remove hides its tile
  even when the disconnect is refused.** A terminal on this machine is refused
  on a disconnected cluster with `cluster_disconnected`, before a session
  kubeconfig is written, so its first `kubectl` no longer reaches the cluster.
  Remove reads the rail again whatever its disconnect answers, and a refused
  disconnect says the tile is hidden and the cluster not disconnected (#294).
- **A Hubble read over a period keeps its newest flows.** A period holding
  more than 2 000 flows showed its oldest 2 000; it now shows the newest and
  says flows may be missing. A read cut by its deadline shows what it read,
  and the namespace view's *Observed* count turns orange with the reason on
  hover, as the pod's panel does (#253).
- **Hubble flows say which nodes are missing from a read.** A node Hubble
  Relay reports unavailable or in error now makes the read partial, the
  *Observed* count in orange with the node named on hover, where its flows
  were silently left out. Over a period, a node whose buffer covers only the
  end of it is named with the time it covers from, and the read no longer
  claims to reach further back. The reason for the orange count is also given
  to screen readers. A read ended early or cut by the cap no longer leaves a
  connection to Relay or Goldmane open behind it (#291).
- **A debug container ends with its session, even when its person has just
  lost exec.** The console's stop of a debug container, refused to a person
  whose access was taken away mid-session, is now made as the console on
  their behalf and recorded so, instead of leaving the container running in
  the pod. Shutting down waits for the debug sessions alone, a stop that
  starts late included, and no longer for a stuck terminal beside them. A
  debug or node-shell confirmation left open past its plan's two minutes
  offers *Ask again* instead of opening a tab that cannot connect (#286).
- **A reveal is refused when another site started it.** A Helm release's
  values and notes, and a masked value, are recorded in the person's audit
  trail when revealed; a request with a foreign `Origin` or a `Sec-Fetch-Site`
  other than `same-origin` or `none` is now refused before anything is read
  or recorded (#279).
- **Read-only clusters answer the same way in every runtime tab and in
  KubeCron.** On a cluster in `KT_READONLY_CLUSTERS`, the JVM tab's Inspect and
  its jcmd actions, the Go tab's pprof reads and the Node.js tab's inspector
  are disabled with the read-only tooltip, as Python's already were, and send
  nothing. KubeCron's check marks the refused port-forward as read-only, the
  cluster in its tooltip, without pointing to Settings, which cannot change
  it. A refused tunnel to a Service is recorded with no pod name and the
  Service as its target (#296).
- **Smaller fixes to What's new and Event Intelligence.** A release seen in
  another tab closes the dialog in this one, and on the desktop a dialog
  whose dismissal could not be saved comes back with *Not saved*. In Event
  Intelligence a whole share is drawn as that number rather than with `≈`, a
  cell's tooltip is exact, and two long node names that share a domain stay
  apart (#183).

## 0.3.1 — Security fixes, Postgres tables of any database, a sturdier shell

### Fixed

- **Security fixes in four dependencies.** The Postgres (CNPG) extra's SQL
  connection moves to pgx 5.9.2 (GHSA-j88v-2chj-qfwx), and the web build's
  toolchain to source-map-js 1.2.2, minimatch 11.0.9 and brace-expansion
  2.1.8 and 5.1.0 (GHSA-68fv-2mgg-jv7q, GHSA-g3hv-75wg-m249,
  GHSA-q2hr-2g5m-vwhr) (#193). <!-- highlight -->
- **A read-only cluster opens no Service tunnel.** On a cluster listed in
  `KT_READONLY_CLUSTERS`, an extension's tunnel to a Service is refused, as
  a tunnel to a pod already was, before it is opened, and the refusal is
  recorded. Postgres, Redis, KubeCron, the Argo CD diff and the Network
  Inspector's Hubble reads stop there; Redis and KubeCron say the cluster
  is read-only (#264).
- **The Node.js inspector opens on loopback only.** Before it signals a
  Node.js process, the runtime inspector reads where the debugger would
  listen, from the pod spec, the process's command line and its
  `NODE_OPTIONS`, and opens it only on a loopback address. A process it
  cannot read is not opened, and the confirmation names the address
  (#265).
- **A debug container ends with its session.** A debug container no longer
  keeps a terminal of its own open: it lives as long as the shell its
  session started, and ends a minute after it starts if no shell does.
  Closing the session, by `exit` or otherwise, ends it. Starting one goes
  through a confirmation that names the pod, the image and the target
  (#267).
- **An extension answers only the console's own pages.** A request to an
  extension that the browser marks as started by another site is refused,
  whatever its method, and sign-out is held to the same check. The JVM tab
  no longer runs anything when it opens, and the Python tab reads its
  processes and `/metrics` only on a click (#266).
- **An AWS SSO profile keeps its session on a host that cannot link it.**
  Whether a cluster's private AWS home needs the shared SSO token cache is
  read from its profile in `~/.aws/config`, no longer from `~/.aws/sso`
  existing. On a Windows host without the symlink privilege, an SSO profile
  that has never signed in keeps the shared cache, so its first
  `aws sso login` is seen without a restart; a profile without SSO still gets
  its own credential cache. A link that cannot be made is logged once per
  cluster, two clusters linked at once no longer leave a dangling link, and
  `aws.cmd` is recognised as the AWS CLI. Per-cluster AWS homes untouched for
  a week, those of 0.1.x GKE and AKS contexts included, are removed at
  start-up while no other console is running (#174).
- **golang.org/x/crypto 0.59.0.** The cryptography module moves past
  GO-2026-5932, with x/sys, x/term and x/text. The advisory concerns its
  `openpgp` package, which KubeTower does not use (#201).
- **Postgres tables of a cluster whose database is not `app`.** The Postgres
  (CNPG) page opens the database the cluster's bootstrap made (`initdb`,
  `recovery` or `pg_basebackup`), and reads the Secret that bootstrap names
  whichever method it is. A cluster bootstrapped with its own database and a
  Secret holding only a username and a password no longer answers that there
  is no database `app`, with neither its statistics nor its tables (#242). <!-- highlight -->
- **A page that fails to draw leaves the console around it.** A page that
  throws while it renders is drawn in the page slot: the rail, the menu and
  the dock, with their terminals, stay, and the next page draws normally. An
  extension's tab, the Activity view, the shortcut dialog and the Settings
  status draw one line in place of what failed, and a drawer whose subject
  failed closes by touch at every width (#202, #223). <!-- highlight -->
- **Lighter reads for many viewers, and a bounded Node.js inspector.** Event
  Intelligence and Storage hold a read per person, 45 and 60 seconds, and
  share one read among concurrent requests; the overview's extra tiles no
  longer read again on focus. A Node.js inspector message is capped at
  32 MiB, a CPU profile streams to the page instead of being held, and the
  inspector's held messages share one 128 MiB budget, past which a read is
  refused as busy (#205).

## 0.3.0 — Debug containers, Python, volume fill and Postgres tables

### Added

- **Debug containers.** A pod's Shell has a menu joined to it that starts a
  debug container: busybox, netshoot or another image, sharing the
  processes of one of its running containers or of none. Its shell opens in
  the dock. A Debug button stands beside Shell where a container probably
  has no shell: a distroless, Chainguard or scratch image, or a container
  whose Shell found none. The shell runs the container's own `sh`, wherever
  the image's PATH puts it. A debug container stays in the pod until the pod
  is deleted: the form says so, and the Containers tab lists it after the
  others, with the container whose processes it shares. It needs
  `patch pods/ephemeralcontainers` and `create pods/exec`. A read-only
  cluster, a refused verb, Pod Security, an admission webhook or a cluster
  without ephemeral containers refuses it, with the reason on hover. A
  reloaded debug tab does not start another container on its own (#146,
  #147, #188).
- **Python in the Runtime Inspector.** A Python pod's tab lists its Python
  processes, read out of /proc with nothing installed in the pod: the
  interpreter's version, memory and peak, threads and start time. Where the
  application serves prometheus_client's metrics, it adds the version, the
  garbage collector per generation and the process's memory, CPU and open
  files (#144).
- **Storage Inspector reads fill from Prometheus or VictoriaMetrics.** How
  full each mounted claim is comes from the kubelets' own
  `kubelet_volume_stats_*` series where the cluster's metrics backend holds
  them, read for the claims the person may list; the kubelets, through
  `nodes/proxy`, measure the claims it does not hold. A badge beside Mounts
  names what gave the figures, and a page where nothing could be read says No
  metrics available, with what grants the read on hover. Extras reach it
  through a new Host door, `VolumeFill` (#91).
- **Browse a Postgres (CNPG) cluster's tables page by page.** Connect now
  reads every database the cluster's user may open, with a database and
  schema picker and a table search; a table's rows come 100 at a time,
  forward and back, by primary key, by ctid or by offset for a view, each
  value drawn for its type, and a cell opens in full, JSON laid out. A
  schema or table name longer than Postgres allows is refused (#164, #171).

### Changed

- **An integration test compares VictoriaMetrics' answers with
  Prometheus', rates included.** It is part of the project's test suite, not
  a feature of KubeTower: run against a cluster holding both, on the same
  samples, it now holds a rate to the same series, in the same order, within
  ×10 of each other, and drops each `by` label in turn to show the bound sees
  it. It also checks a wrong path reached through a port-forward (#176).

### Fixed

- **Settings and the shell, within a keyboard's reach.** A card's switch
  keeps the focus while its write is pending and says its new state, a
  refusal on one cluster no longer follows the card to another, and an
  extra naming an icon the console lacks draws the extra glyph. Back from
  Settings puts the page's last scroll back, after Back, Forward and Back
  again. The unused kinds toggle says its state once. The reason for No
  metrics and an image's tag with its digest open on a press, the image's
  copy names its container, and the account's hover says an update (#155).
- **Network Inspector cells say what the policy engine would.** A
  BaselineAdminNetworkPolicy rule no longer colours a cell where a
  NetworkPolicy isolates that side, and a namespace's own cell is the
  engine's answer for every pair of its pods on every port that can differ:
  mixed where some flows pass and others are refused, partial where it is
  too large to ask in full. One deny among the namespaces in others reads
  partly denied, and an others whose ends were not counted is never taken as
  isolated. A host-network pod shows its flows, the enlarged graph keeps its
  size below 320 px, a flow UI link no longer takes the focus it was not
  asked for, and a namespace the person may not list is not asked of the
  flow source (#152). <!-- highlight -->
- **A Prometheus decoy beside VictoriaMetrics is no longer chosen.** On the
  desktop, Services claiming to be Prometheus in one namespace and
  VictoriaMetrics in another are now refused as two Prometheus Services in two
  namespaces already were, the detail naming both; in one namespace,
  Prometheus is still chosen. The source can be set in Settings › General
  (#133).
- **Updates: no install races left with automatic updates on.** A second
  KubeTower started during an install no longer removes the copy the first
  one is writing: the start-up sweep keeps a leftover younger than an hour.
  What a quit-time install cut short is swept on Linux too. No download
  removes the files of an earlier helper still waiting to install. A
  read-only filesystem says Not writable instead of failing, a locked rpm
  database no longer holds the start (nor lets a package be replaced as a
  tar.gz), and an update can no longer be asked
  to stop KubeTower before the stop is wired (#154).
- **No Redis tile on what is not a Redis.** The Redis viewer no longer marks a
  web port in front of a pod labelled redis, nor `ghcr.io/redis/nginx`, a web
  client or a `predis` label, and it finds a Redis behind a second port, beside
  an exporter, on its `--port`, or started by gosu, su-exec or a shell loop,
  past the shell's long options and `-o` names. A pod's tiles come from one
  read of its namespace, and the labels a pod's tile trusts are the server's
  (#151, #168).
- **Windows: a WebView2 failure refuses the window instead of ending
  KubeTower.** When the WebView2 runtime cannot create its environment or
  controller (a locked or full data folder, a policy), the library KubeTower
  draws its windows with called `log.Fatalf` and the whole console exited, its
  tunnels with it. A tool window is now refused (409) and its tunnel stays
  open; the console's own window falls back to a browser window, and the
  window that failed is closed rather than left blank on screen. The library
  is carried patched in `third_party/go-webview2` until upstream takes the
  change (#84).
- **macOS: a tool window asks before opening a link in the browser.** A
  sheet shows the link's host and address, with Open in browser and Cancel:
  WebKit cannot tell a person's click from a page script's, so a script
  could otherwise send the browser to an address of its choosing (#84).
- **Metrics: fewer wrong answers about the source.** A metrics backend behind
  an authenticating front (a 401 or a 5xx under the configured path) is now
  tried through a port-forward instead of being reported as a wrong path; a
  saved source never comes back with a probe of the one it replaced; the
  Metrics tab says when the person may not read the object rather than "No
  metrics available"; the Monitoring tile says why a failed read failed, on
  hover (#156).
- **A kubeconfig edited while KubeTower runs is read whole.** A file
  truncated while the merge was being read no longer drops its contexts for
  good; a file renamed away for a moment by an editor keeps its clusters and
  their connections; a Retry and the watcher no longer apply an older read
  after a newer one; and a context pointed at another server discovers its
  kinds there rather than reusing the old server's (#173).
- **Runtime Inspector: the program left running names the runtime.** In a
  shell chain the program exec'd decides unless it is plumbing itself, or
  else the last one that is not plumbing (`cd`, `wait`, `sleep`, `tail`,
  `echo`, `tee`, `cat`…) nor a fallback after `||`: `npx wait-on … &&
  /app/bin/start` with JAVA_HOME is Java, `python app.py & wait`, `cat x |
  node` and `node server.js & exec tail -f /dev/null` are read, and `bash
  -ceo pipefail` is read. Opening the JVM, Go, Node.js or Python tab, on a
  pod's page or in the Runtime Inspector, on a read-only cluster runs
  nothing and records no refusal; a switch is
  reviewed once, an old `jvm` grant that could not be reviewed answers 503
  and grants nothing, and a refusal is drawn on one line (#157).
- **Updates: no program found through PATH, and a way out of Not
  writable.** The updater starts powershell, explorer, xdg-open, open,
  pkexec and the package tools from the system's own folders. The Windows
  zip's swap retries the move while the old executable is still held. Not
  writable has Retry, and is kept across a restart rather than downloaded
  again at every start, until a newer release comes; a failure that only a
  restart clears offers no Retry (#178).
- **Storage and What's new polish.** A cluster with no claim no longer
  shows a "fill unread" badge, a claim that backs two volumes of a pod is
  listed once, and a Fixed entry is never shown ahead of a new extra in
  What's new (#182).

## 0.2.2 — Clearer What's new, automatic updates and VictoriaMetrics

### Added

- **What's new lists New and Fixed.** Each highlight is one line under New,
  with a blue +, or under Fixed, with a green check, in a short sentence taken
  from this changelog. An extra a release introduces comes first, as New extra
  and its name, even when the release lists it past the fifth highlight (#121,
  #123, #125, #126).
- **Updates install themselves, on quit by default.** Settings › Infos'
  "Install updates" becomes "Install updates automatically", on by default: a
  newer release is downloaded and verified on its own, then installed as
  KubeTower quits, starting nothing, or, set to At once, as soon as no
  terminal and no port-forward is open. A .deb or .rpm, which asks for a
  password, stops at Ready with Install. A folder KubeTower cannot write to
  shows Not writable once the download is verified (with the setting off, on
  Install, as before), and an install that fails on quit is said at the next
  start and not tried again until Retry. Off, Download and Install stay by
  hand; nothing installs on quit under `--unattended` (#122, #124).
- **VictoriaMetrics as a metrics source.** Discovery finds vmsingle and
  vmselect where no Prometheus runs, as vm-operator, the
  victoria-metrics-k8s-stack chart and the victoria-metrics-single and
  victoria-metrics-cluster charts install them, and `KT_PROMETHEUS_SERVICE`
  takes a path, `vm/vmselect-main:8481/select/0/prometheus`. VictoriaMetrics
  answers every query the console sends. Rate and increase values can differ
  from Prometheus', by 10 to 25 % on a point for CPU and network, and far more
  on a p99 latency or a counter that rarely moves. A container that just ended
  or restarted leaves VictoriaMetrics' sums at once, where Prometheus keeps it
  for five minutes. Everything else reads the same on the same data (#129,
  #131).
- **Monitoring in Settings › General.** A badge says what answers on the
  current cluster: Prometheus, VictoriaMetrics, metrics-server or no metrics.
  On a desktop that keeps its state, a field takes the Service,
  `namespace/service:port[/path]`, where no history source is found or one was
  set here; it is kept for that cluster whether the API is called with its
  context's name or its DNS-friendly form. Under the server profile it shows
  `KT_PROMETHEUS_SERVICE`, read only (#130, #134, #135, #140).
- **A container's image has a line of its own.** On a pod's Containers tab,
  the image moves under the container's name. The image's name stays whole and
  the path before it is cut at its end when the line is too short (a name too
  long on its own is cut too), then come the version badge and the copy of the
  exact reference, which go under the name when both do not fit (#136, #137).

### Fixed

- **Missing metrics read as one quiet line.** A metrics panel that is drawn
  when its read fails now says No metrics available in muted text, with the
  reason on hover (#127, #132).
  - The Overview's Over time (unreachable, unreadable, refused) and Most used
    (unreadable, refused), and a Node's or Pod's Metrics tab on its first read,
    drop the red boxed notice, its sentence written twice and its Try again
    button for that line, with a small retry icon where the reason says asking
    again could help. As before, Over time draws nothing when no metrics backend
    is installed, and Most used draws nothing when its backend is absent or
    unreachable.
  - KubeAdjust's red "not measured" pill and red sentence on a page nothing
    could measure, and the Runtime Inspector's "No Prometheus" and red
    "Prometheus unreadable" pills, become the same words as a neutral badge or
    line. They carry no retry icon; the Runtime Inspector keeps its Read again
    button.
  - A page built from the cluster's own refusal keeps that refusal's notice.
- **A refused Goldmane client certificate reads as a TLS failure.** Network
  Inspector could report Goldmane as not answering when it had refused the
  client certificate: the connection was reset before its TLS alert was read.
  It now reads Goldmane's first answer before sending anything, so the refusal
  is named reliably (#141).

## 0.2.1 — Welcome dialog, favorite extras and update fixes

### Added

- **Welcome and What's new in a dialog.** They open in the dialog an
  extra's About uses, instead of a band atop the page. Welcome shows the
  KubeTower mark and a card per view (Clusters, Overview, Network Inspector,
  Runtime Inspector, Event Intelligence, Extras), each opening its view, or
  Settings › Extra for this cluster where that extra is off. What's new marks
  each highlight Added or Fixed (#107, #112).
- **Favorite extras.** A star on each extra, in Settings › Extra and on its
  row of the menu, marks it a favorite of that cluster: it joins the menu's
  Favorites section beside the favorite kinds, in the order marked, and a
  link to it sits under the cluster's head on the Overview. Kept where the
  favorite kinds are (#111, #114).
- **An image's version is always visible.** Wherever a container's image is
  shown - a Pod's and a workload's containers, the Shell's container
  choice, the Runtime Inspector - its tag, or a short digest, is a badge of
  its own after a `:` or `@`, the repository is cut from the left
  (…/team/app), and the full reference is on hover, with a copy where there
  is room (#110, #113, #116).
- **Storage Inspector**, a new read-only extra (key `storage`): the
  PersistentVolumes, PersistentVolumeClaims and StorageClasses, their
  orphans, how full each mounted claim is (graded at 80 and 90 %), and each
  claim's last VolumeSnapshot; a Storage tab on claims and pods, and a tile
  on the Overview. Extras can now draw a tile on the Overview (#90, #95). <!-- extra: storage -->

### Fixed

- **Updates install from the Windows window.** Installing an update from the
  window asked KubeTower to stop, but the window ignored it: KubeTower never
  exited, the setup never ran, and "Installing…" spun for ever. The window
  now closes, the setup runs, and the new version starts. If KubeTower does
  not stop within 90 seconds, the install goes back to Ready with the reason,
  and Install is offered again. Check now no longer loses a downloaded
  update, its Install button or the "Install updates" setting. Each install's
  steps are written to `update-install.log` in the state folder (#96, #97).
  From 0.2.0 on Windows: close the window after Install; the setup then
  runs. <!-- highlight -->
- **Updates on Linux and macOS say what happened.** A console that did not
  stop after the new build was in place says the update is installed and
  KubeTower must be started again, rather than that nothing was installed. A
  password prompt for a .deb or .rpm left open is given up after 5 minutes.
  A refused or unanswered prompt goes back to Ready with the verified file
  kept, so Install needs no new download. A helper waiting to restart
  KubeTower is stopped with the install, and logs its steps to
  `update-install.log`. On Windows, a second Install closes the window too,
  and the window goes as soon as the update asks (#101, #106).
- **Updates: an install that never came back is said after a sleep.** Once
  the machine wakes, "Installing…" turns to Failed on the next read rather
  than up to three minutes later (#99, #108).
- **Runtime Inspector: a Node.js process that exited is said.** A chosen
  process that ended before its inspector opened shows `pid N exited` beside
  the ones left, or one line when none is, instead of an empty choice. A heap
  snapshot that holds no byte fails instead of saving an empty file (#100,
  #105).
- **Event Intelligence: the held count follows the namespace.** Filtered to a
  namespace, `N of M` counts its Warnings against its own tiles, not the
  cluster's (#100, #105).
- **What's new: "Not saved" is announced** to a screen reader (#100, #105).
- **The release notes link the signing key at the release's tag**, as they
  say, instead of on `main` (#100, #105).

## 0.2.0 — Runtime Inspector, Event Intelligence timeline and What's new

### Added

- **The Runtime Inspector detects each container's runtime**: Java, Go,
  Node.js or Python, from the pod's spec (the command line, then the
  environment, then the image), or the pod annotation `kubetower.io/runtime`
  (`python`, or `app=go,metrics=none` per container). The Runtime column
  names each runtime (`Java · Go`), and a pod gets one tab per runtime it
  runs, with the hints as badges. Diagnostics are Java's, Go's and
  Node.js's; Python is detected only (#19, #31, #81).
- **Go: goroutines and profiles through pprof**, on a click: goroutines
  grouped by state and stack, and the heap profile, a CPU profile (10, 30 or
  60 s) and a trace (5 or 10 s) as downloads. The port is the
  `kubetower.io/pprof-port` annotation, a container port named `pprof`, or
  6060. It goes through a tunnel to the pod, reviewed and recorded as
  `create pods/portforward`; no signal is sent and nothing attaches (#20,
  #21, #33, #35).
- **Node.js: the inspector on a confirmed click.** Opening it runs one fixed
  `node -e` script in the container (reviewed as `create pods/exec`,
  recorded), which calls `process._debugProcess`; the inspector then stays
  open until the process restarts. Through it: a heap snapshot (confirmed,
  at most 1 GiB), a CPU profile and the diagnostic report, with
  secret-looking environment values masked. A process started with
  `--disable-sigusr1` is never opened (#22, #36).
- **Event Intelligence: a readable timeline when many nodes join.** Node
  changes close in time are one marker (`+17`, `!1`), each workload is one
  row of density cells unfolding by reason, Warnings are shown first
  (`Normal` on a toggle), and the changes Warnings came after are cards
  above the timeline that light what they relate to. A cut answer shows a
  count (`2 012 of 2 058`) (#86, #89).
- **Hubble UI and Whisker in a window of their own**, in the desktop on
  Windows and macOS, with no console session in it; **↗** still opens the
  default browser. The window stays on the tunnel's address, closes the
  tunnel it opened, and closes with the console. Linux, a browser and a
  console in a cluster are unchanged (#65, #79). Not tried on a real Windows
  or macOS machine yet.
- **A welcome tour, and what's new after an upgrade.** A banner atop the
  console shows a tour of the main views, or the highlights of every release
  since the last one seen, read from this file built into the console.
  **Settings › Infos › What's new** opens it again (#80, #83).

### Changed

- **The JVM Inspector is the Runtime Inspector**, key `runtime`. Nothing to
  change on upgrade: `jvm` is still read wherever it was written -
  `KT_EXTRAS` and the chart's `extras`, the stored switch, bookmarks and tab
  links, API addresses under `/x/<cluster>/jvm/` (a 308 to `runtime`), and a
  ClusterRole granting `use` on `extras.kubetower.dev/jvm`. Grant `runtime`
  in new roles (#18, #27).
- **A cluster in `KT_READONLY_CLUSTERS` runs no diagnostic.** jcmd, pprof,
  the Node.js inspector and its snapshot answer `read_only` ("Read-only
  cluster") before any tunnel opens or command runs, and the refusal is now
  written to the audit log (#85, #87).

### Fixed

- **Runtime Inspector: a link from another site runs nothing.** The routes
  that run jcmd, open a tunnel or take a dump answer a POST from the console
  only; the JVM tab's tools list was a GET in 0.1.2 (#82, #87).
- **Runtime Inspector: `npm start` and a Python server are not read as
  Java** when `JAVA_HOME` is set or the image is a JDK, and npm's own
  process is not offered beside the application (#11, #19, #81, #87).
- **Postgres (CNPG): Read lag names a read-only cluster as one**, instead of
  "you may not run commands in this pod" (#11, #88).
- **Event Intelligence: the held badge shows only when the lists miss
  Warnings**, not "340 of 340" on an answer with nothing cut; and an Event
  dated after the answer was built (read during the read, or from a node
  whose clock runs ahead) stays in the last cell of its row (#86, #93).

## 0.1.2 — signed updates, Redis viewer and Network Inspector fixes

### Added

- **Releases are signed.** `checksums.txt` is published with an Ed25519
  signature, `checksums.txt.sig`, and the desktop verifies it against a key
  built into the binary before it trusts any hash (#46, #52).
- **The desktop updates itself.** Settings offers a newer release in two
  clicks: **Download** fetches the file for this installation from GitHub and
  keeps it only when its sha256 matches the signed `checksums.txt`; **Restart
  to update** installs it and starts KubeTower again, counting the terminals
  and port-forwards it ends. A badge on Settings, an update banner, the
  progress in place, and **Install updates** in Settings › Infos to turn it
  off (#45, #47, #48, #53, #55).
  - Windows: the setup, silently and per user, or the zip (#50, #57).
  - macOS: the app from the disk image, swapped in place, or the `.tar.gz`
    (#51, #64).
  - Linux: the AppImage and the `.tar.gz` in place, the `.deb` and `.rpm`
    through `pkexec` with `apt-get` or `dpkg -i`, `dnf`, `zypper` or
    `rpm -U` (#49, #56).
  - A folder that is not writable says **Not writable**, with **Open folder**
    on the verified file (#56, #57, #64).
  - Never in a cluster or a container, never a downgrade, never a file the
    signature does not vouch for.
  - The Windows and macOS installs have not been tried on a real machine
    yet.
- **Settings has a Back control** to the page it was opened from, its
  filters and open object included (#13, #30).
- **Settings › Extra reads at a glance.** Each extra has its icon, Edit and
  About sit side by side, and About only informs (#14, #29). An extra the
  cluster gives a reason to turn on carries a **Suggested** badge, the reason
  in its tooltip, and comes first (#62, #63).
- **Network Inspector: the namespace matrix stays readable on large
  clusters.** It draws the busiest namespaces and folds the rest into
  "others", with Find, an order and an Active filter kept in the address
  (#15, #25).
- **Network Inspector: a pod's network picture opens enlarged**, in the same
  dialog as its metrics (#16, #32).
- **Redis viewer: an ExternalName Service to a managed Redis is listed** as
  outside the cluster, and never connected to: a host that names Redis or
  Valkey, Amazon ElastiCache and MemoryDB, Azure Cache for Redis Enterprise,
  Redis Cloud, and Aiven when its name or port also says Redis (#43, #74,
  #75, #76).

### Fixed

- **Redis viewer: more Redis and Valkey are recognised.**
  - an image a private registry renamed (`infra-valkey`, `redis-cluster`)
    (#39, #40);
  - an `app` or `app.kubernetes.io/name` label that contains `redis` or
    `valkey`, on the Service or its pods (#42, #54);
  - a container that runs `redis-server` or `valkey-server` from an image of
    any name (#71, #72).

  A pod's label counts only for a port that reaches it, and more tools
  (dashboards, exporters, GUIs) are left out (#66, #68).
- **Redis viewer: a tile that could not be checked says so**, with a
  `not checked` badge and the reason in its tooltip, when the namespace cannot
  be read (#41, #44).
- **Redis viewer: its menu entry is back** once it is turned on (#23, #24).
- **Network Inspector: Hubble UI and Whisker open from the desktop window**,
  in the default browser, instead of failing (#26, #28).
- **Network Inspector: a rule open to everyone** no longer draws its
  namespace as refused in the matrix (#67, #69).
- **Event Intelligence: long names stay readable.** They are cut in the
  middle, keeping the part that tells pods apart, and the page keeps its
  width (#34, #37).
- **The unused kinds toggle says Show or Hide** by its state (#60, #61).
- **Credential plugins other than the AWS CLI keep their own state.** Only
  the AWS CLI runs under the private home; every other credential plugin
  sees the real one again (#10, #73).

## 0.1.1 — AWS sign-in fixes

### Fixed

- **`aws eks get-token` arguments are read as the AWS CLI reads them.**
  An abbreviated option such as `--role` now assumes the role it names,
  instead of being dropped and the token signed as the profile's own
  identity (a bare 401, shown as a lapsed session). `--opt=value`, the last
  occurrence and any unambiguous prefix read the same way; anything the CLI
  would refuse or read otherwise is left to the CLI (#6, #8).
- **An edited kubeconfig is used without a restart.** The desktop reads its
  kubeconfig files again when they change and on a cluster's Retry. Only the
  clusters whose entry changed are reconnected, and a save caught halfway
  (an empty file, no contexts) keeps the previous kubeconfig (#6, #8).
- **A first `aws sso login` after start is seen at once.** The private home
  an AWS CLI credential plugin and a dock terminal run under now links
  `~/.aws/sso` even when it did not exist yet, creating it for the AWS CLI
  only (#7, #9).

## 0.1.0 — first public release

### The console

- **One binary, two profiles.** A desktop window on the clusters in your
  kubeconfig (Windows, macOS, Linux), or a shared console inside a cluster
  behind OpenID Connect single sign-on (`--incluster`).
- **Your RBAC, enforced.** In a cluster, every read and every action is checked
  against the signed-in person's own permissions and recorded in an audit log.
- **Safe by construction.** The Go back end is the only Kubernetes client; no
  credential reaches the browser. Every write shows a dry run first.
- **Everything in one place.** Every kind, custom resources included; logs,
  shells, port-forwards, metrics, Helm releases, several clusters at once.
- **No telemetry.** The only call the desktop makes on its own is a check for a
  newer release (`KT_UPDATE_CHECK=off` turns it off).

### Extras, off by default, switched on per cluster

Argo CD (Delivery Center, Flux included), Cert Manager, DNS, Event
Intelligence, JVM Inspector, KubeAdjust, KubeCron, Network Inspector, Pod
Debugging, Postgres (CNPG), Redis viewer, Security Center. See
[`docs/EXTRAS.md`](docs/EXTRAS.md).

### Distribution

- Windows setup and zip, macOS disk images (Apple silicon and Intel), Linux
  `.deb`, `.rpm`, `.AppImage` and archives, every file listed in
  `checksums.txt`.
- Container image `ghcr.io/thonicdev/kubetower:0.1.0`, installed through the
  [Helm chart](https://github.com/thonicdev/kubetower-helm-charts). It carries
  no Claude Code binary.
- The Windows and macOS builds are not code-signed yet:
  [`docs/INSTALL.md`](docs/INSTALL.md) says how to check a download.

### License

GNU AGPL-3.0-only for the whole product, extras included. Copyright (C) 2026
The KubeTower Authors. Contributions are open to anyone; see
[`CONTRIBUTING.md`](CONTRIBUTING.md).
