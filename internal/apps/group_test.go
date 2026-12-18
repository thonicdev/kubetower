package apps

import (
	"strings"
	"testing"

	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/utils/ptr"
)

// part-of is within the object's namespace, like every name: two tenants
// whose charts both say part-of=redis are two applications. It outranks every
// other source on the object.
func TestPartOfIsPerNamespaceAndOutranksTheRest(t *testing.T) {
	got := grouped(t,
		deploy("shop", "web", kv(LabelPartOf+"=shop", LabelInstance+"=shop-web", LabelArgo+"=shop-argo"),
			kv(AnnotationRelease+"=shop-web"), nil, corev1.PodSpec{}),
		deploy("tenant-a", "redis", kv(LabelPartOf+"=redis"), nil, nil, corev1.PodSpec{}),
		deploy("tenant-b", "redis", nil, nil, kv(LabelPartOf+"=redis"), corev1.PodSpec{}),
	)
	sameLines(t, "part-of", layout(got), []string{
		"part-of:redis@tenant-a Deployment tenant-a/redis claim",
		"part-of:redis@tenant-b Deployment tenant-b/redis claim",
		"part-of:shop@shop Deployment shop/web claim",
	})
}

// instance is within one namespace: the same name in two namespaces is two
// applications, and it outranks a Helm release of another name and Argo.
func TestInstanceIsOneNamespacesAndOutranksHelmAndArgo(t *testing.T) {
	got := grouped(t,
		deploy("wiki", "wiki", kv(LabelInstance+"=wiki", LabelArgo+"=docs"), kv(AnnotationRelease+"=wiki-chart"), nil, corev1.PodSpec{}),
		deploy("wiki-staging", "wiki", kv(LabelInstance+"=wiki"), nil, nil, corev1.PodSpec{}),
	)
	sameLines(t, "instance", layout(got), []string{
		"instance:wiki@wiki Deployment wiki/wiki claim",
		"instance:wiki@wiki-staging Deployment wiki-staging/wiki claim",
	})
}

// helm is the release's name in the release's namespace, outranking Argo.
func TestHelmIsTheReleaseInItsNamespaceAndOutranksArgo(t *testing.T) {
	got := grouped(t,
		deploy("games", "valheim", kv(LabelArgo+"=games"), kv(AnnotationRelease+"=valheim"), nil, corev1.PodSpec{}),
		deploy("games-extra", "valheim-backup", nil,
			kv(AnnotationRelease+"=valheim", AnnotationReleaseNS+"=games"), nil, corev1.PodSpec{}),
	)
	sameLines(t, "helm", layout(got), []string{
		"helm:valheim@games Deployment games-extra/valheim-backup claim",
		"helm:valheim@games Deployment games/valheim claim",
	})
}

// argo reads the label, or the application named before the first ":" of
// the tracking annotation; like every name, within one namespace.
func TestArgoReadsTheLabelOrTheTrackingAnnotation(t *testing.T) {
	got := grouped(t,
		deploy("shop", "web", kv(LabelArgo+"=shop"), nil, nil, corev1.PodSpec{}),
		deploy("shop", "db", nil, kv(AnnotationTracking+"=shop:apps/Deployment:shop/db"), nil, corev1.PodSpec{}),
		deploy("shop-db", "db", nil, kv(AnnotationTracking+"=shop:apps/Deployment:shop-db/db"), nil, corev1.PodSpec{}),
	)
	sameLines(t, "argo", layout(got), []string{
		"argo:shop@shop Deployment shop/db claim",
		"argo:shop@shop Deployment shop/web claim",
		"argo:shop@shop-db Deployment shop-db/db claim",
	})
}

// A workload nothing claims belongs to its namespace.
func TestAWorkloadNothingClaimsFallsBackToItsNamespace(t *testing.T) {
	got := grouped(t,
		deploy("tools", "adminer", nil, nil, kv("app=adminer"), corev1.PodSpec{}),
		sts("tools", "cache", nil, kv("app=cache")),
		deploy("tools", "grafana", kv(LabelInstance+"=grafana"), nil, nil, corev1.PodSpec{}),
	)
	sameLines(t, "namespace fallback", layout(got), []string{
		"instance:grafana@tools Deployment tools/grafana claim",
		"namespace:tools@tools Deployment tools/adminer namespace",
		"namespace:tools@tools StatefulSet tools/cache namespace",
	})
}

// A Helm release and the instance of the same name in the same namespace are
// one application, badged helm: the chart's instance label is the release
// echoed, and an object the chart left unlabelled carries only the
// annotation. An instance of that name elsewhere is not the release.
func TestAHelmReleaseAndItsInstanceAreOneApplication(t *testing.T) {
	got := grouped(t,
		deploy("games", "valheim", kv(LabelInstance+"=valheim"), kv(AnnotationRelease+"=valheim"), nil, corev1.PodSpec{}),
		secret("games", "valheim-admin", nil, kv(AnnotationRelease+"=valheim", AnnotationReleaseNS+"=games")),
		deploy("other", "valheim", kv(LabelInstance+"=valheim"), nil, nil, corev1.PodSpec{}),
	)
	sameLines(t, "helm and instance", layout(got), []string{
		"helm:valheim@games Deployment games/valheim claim",
		"helm:valheim@games Secret games/valheim-admin claim",
		"instance:valheim@other Deployment other/valheim claim",
	})
}

// Services, ingresses, claims and Secrets attach to the workloads they serve;
// a pod a controller runs is its controller's; one nothing claims and nothing
// uses is in no application.
func TestSupportingObjectsAttachToTheWorkloadsTheyServe(t *testing.T) {
	bare := &corev1.Pod{ObjectMeta: om("mc", "debug", kv("run=debug"), nil), Spec: corev1.PodSpec{}}
	owned := &corev1.Pod{ObjectMeta: om("mc", "server-0", kv("app=mc"), nil)}
	owned.OwnerReferences = []metav1.OwnerReference{{APIVersion: "apps/v1", Kind: "StatefulSet", Name: "server",
		UID: "u1", Controller: ptr.To(true)}}
	got := grouped(t,
		sts("mc", "server", kv(LabelPartOf+"=minecraft"), kv("app=mc"), "world"),
		svc("mc", "server", nil, kv("app=mc")),
		svc("mc", "headless", nil, nil),
		ingress("mc", "map", "server", "map-tls"),
		pvc("mc", "world-server-0", nil),
		pvc("mc", "world-server-old", nil),
		pvc("mc", "backups", nil),
		secret("mc", "map-tls", nil, nil),
		secret("mc", "unused", nil, nil),
		cron("mc", "backup", nil, mounts("world-server-0")),
		owned, bare,
	)
	sameLines(t, "attachments", layout(got), []string{
		"part-of:minecraft@mc StatefulSet mc/server claim",
		"part-of:minecraft@mc CronJob mc/backup reference",
		"part-of:minecraft@mc Service mc/server selector",
		"part-of:minecraft@mc Ingress mc/map selector",
		"part-of:minecraft@mc PersistentVolumeClaim mc/world-server-0 reference",
		"part-of:minecraft@mc Secret mc/map-tls reference",
		"namespace:mc@mc Pod mc/debug namespace",
	})
}

// A Secret used by the workloads of two applications is a member of both,
// each naming the other; one claimed by its labels and used by another
// application is shared too. The workloads themselves are not.
func TestAnObjectTwoApplicationsClaimIsInBothAndFlagged(t *testing.T) {
	got := grouped(t,
		deploy("shop", "web", kv(LabelInstance+"=web"), nil, nil, usesSecret("db-creds")),
		deploy("shop", "worker", kv(LabelInstance+"=worker"), nil, nil, usesSecret("db-creds")),
		secret("shop", "db-creds", nil, nil),
		pvc("shop", "uploads", kv(LabelInstance+"=web")),
		deploy("shop", "thumbs", kv(LabelInstance+"=thumbs"), nil, nil, mounts("uploads")),
	)
	sameLines(t, "double claim", layout(got), []string{
		"instance:thumbs@shop Deployment shop/thumbs claim",
		"instance:thumbs@shop PersistentVolumeClaim shop/uploads reference shared-with instance:web@shop",
		"instance:web@shop Deployment shop/web claim",
		"instance:web@shop PersistentVolumeClaim shop/uploads claim shared-with instance:thumbs@shop",
		"instance:web@shop Secret shop/db-creds reference shared-with instance:worker@shop",
		"instance:worker@shop Deployment shop/worker claim",
		"instance:worker@shop Secret shop/db-creds reference shared-with instance:web@shop",
	})
}

// A CronJob with its own claim joins that application; one with none and no
// claim shared with a workload falls back to its namespace.
func TestACronJobIsPlacedByItsClaimOrItsNamespace(t *testing.T) {
	got := grouped(t,
		cron("ops", "report", kv(LabelPartOf+"=reports"), corev1.PodSpec{}),
		cron("ops", "cleanup", nil, mounts("scratch")),
	)
	sameLines(t, "cronjobs", layout(got), []string{
		"part-of:reports@ops CronJob ops/report claim",
		"namespace:ops@ops CronJob ops/cleanup namespace",
	})
}

// A Secret keeps only its name, labels and the claim annotations: its
// last-applied-configuration carries its data.
func TestASecretKeepsOnlyTheClaimAnnotations(t *testing.T) {
	o := objectsOf(t, secret("a", "s", nil, kv(AnnotationRelease+"=r",
		"kubectl.kubernetes.io/last-applied-configuration={\"data\":{\"k\":\"dg==\"}}")))[0]
	if len(o.annotations) != 1 || o.annotations[AnnotationRelease] != "r" {
		t.Errorf("annotations kept = %v, want the release name alone", o.annotations)
	}
}

// A key on a workload's pods never outranks the workload's own labels and
// annotations: a chart's Deployment is the release's even when its pods say
// part-of, and the chart's Service is not shared with a phantom application.
// The template is read when the workload itself carries nothing.
func TestAPodTemplateKeyNeverOutranksTheWorkloadsOwn(t *testing.T) {
	got := grouped(t,
		deploy("web", "foo", kv(LabelInstance+"=foo"), kv(AnnotationRelease+"=foo"),
			kv(LabelPartOf+"=bar", "app=foo"), corev1.PodSpec{}),
		svc("web", "foo", kv(LabelInstance+"=foo"), kv("app=foo")),
		deploy("web", "worker", kv("app=worker"), nil, kv(LabelPartOf+"=bar"), corev1.PodSpec{}),
	)
	sameLines(t, "template keys", layout(got), []string{
		"helm:foo@web Deployment web/foo claim",
		"helm:foo@web Service web/foo claim",
		"part-of:bar@web Deployment web/worker claim",
	})
}

// A Helm release whose objects sit outside the release namespace is one
// application, keyed by the release name and the release namespace the
// objects name, never split by the namespace an object sits in.
func TestAHelmReleaseOutsideItsNamespaceStaysOneApplication(t *testing.T) {
	release := kv(AnnotationRelease+"=foo", AnnotationReleaseNS+"=apps")
	got := grouped(t,
		deploy("apps", "foo", kv(LabelInstance+"=foo"), release, nil, corev1.PodSpec{}),
		deploy("edge", "foo-proxy", kv(LabelInstance+"=foo"), release, nil, corev1.PodSpec{}),
		deploy("edge", "foo-proxy-2", nil, release, nil, corev1.PodSpec{}),
	)
	sameLines(t, "release across namespaces", layout(got), []string{
		"helm:foo@apps Deployment apps/foo claim",
		"helm:foo@apps Deployment edge/foo-proxy claim",
		"helm:foo@apps Deployment edge/foo-proxy-2 claim",
	})
}

func controlled(ns, name, kind, owner string, labels map[string]string, spec corev1.PodSpec) *corev1.Pod {
	p := &corev1.Pod{ObjectMeta: om(ns, name, labels, nil), Spec: spec}
	p.OwnerReferences = []metav1.OwnerReference{{APIVersion: "v1", Kind: kind, Name: owner, UID: types.UID("u-" + owner),
		Controller: ptr.To(true)}}
	return p
}

// A pod whose controller is none of the kinds read is grouped as that
// controller, once, by the pod's claim or else its namespace. A pod a read
// workload runs is that workload's.
func TestAPodOfAControllerNotReadIsGroupedAsItsController(t *testing.T) {
	got := grouped(t,
		controlled("db", "pg-1", "Cluster", "pg", kv("cnpg.io/cluster=pg"), usesSecret("pg-app")),
		controlled("db", "pg-2", "Cluster", "pg", kv("cnpg.io/cluster=pg"), corev1.PodSpec{}),
		secret("db", "pg-app", nil, nil),
		controlled("shop", "migrate-x1", "Job", "migrate", kv(LabelPartOf+"=shop"), corev1.PodSpec{}),
		controlled("shop", "canary-7f9c-a", "ReplicaSet", "canary-7f9c", kv("rollouts-pod-template-hash=7f9c"), corev1.PodSpec{}),
		deploy("shop", "web", kv(LabelPartOf+"=shop"), nil, nil, corev1.PodSpec{}),
		controlled("shop", "web-5d8b-a", "ReplicaSet", "web-5d8b", kv("pod-template-hash=5d8b"), corev1.PodSpec{}),
		cron("shop", "nightly", kv(LabelPartOf+"=shop"), corev1.PodSpec{}),
		controlled("shop", "nightly-29000000-a", "Job", "nightly-29000000", nil, corev1.PodSpec{}),
		sts("shop", "cache", kv(LabelPartOf+"=shop"), nil),
		controlled("shop", "cache-0", "StatefulSet", "cache", nil, corev1.PodSpec{}),
	)
	sameLines(t, "controllers not read", layout(got), []string{
		"namespace:db@db Cluster db/pg namespace",
		"namespace:db@db Secret db/pg-app reference",
		"namespace:shop@shop ReplicaSet shop/canary-7f9c namespace",
		"part-of:shop@shop CronJob shop/nightly claim",
		"part-of:shop@shop Deployment shop/web claim",
		"part-of:shop@shop Job shop/migrate claim",
		"part-of:shop@shop StatefulSet shop/cache claim",
	})
}

// A pod whose covering kind was not read is left out: its workload is
// unknown, and grouping it apart would draw a second application. A
// Deployment's pod is not: its ReplicaSet's name says which Deployment.
func TestAPodWhoseWorkloadKindWasNotReadIsLeftOut(t *testing.T) {
	got := group(objectsOf(t,
		controlled("shop", "cache-0", "StatefulSet", "cache", nil, corev1.PodSpec{}),
		controlled("shop", "nightly-29000000-a", "Job", "nightly-29000000", nil, corev1.PodSpec{}),
		controlled("shop", "web-5d8b-a", "ReplicaSet", "web-5d8b", kv("pod-template-hash=5d8b"), corev1.PodSpec{}),
	), map[string]bool{KindStatefulSet: true, KindCronJob: true, KindDeployment: true}, now, nil)
	sameLines(t, "unread kinds", layout(got), []string{"namespace:shop@shop Deployment shop/web namespace"})
}

// A ReplicaSet without pod-template-hash (an Argo Rollout's) is never taken
// for a Deployment whose name it starts with: the canary stays its own
// application.
func TestARolloutReplicaSetIsNotTakenForADeploymentItsNameStartsWith(t *testing.T) {
	got := grouped(t,
		deploy("shop", "web", kv(LabelPartOf+"=shop"), nil, nil, corev1.PodSpec{}),
		controlled("shop", "web-canary-5c8d-a", "ReplicaSet", "web-canary-5c8d",
			kv(LabelPartOf+"=canary", "rollouts-pod-template-hash=5c8d"), corev1.PodSpec{}),
	)
	sameLines(t, "rollout", layout(got), []string{
		"part-of:canary@shop ReplicaSet shop/web-canary-5c8d claim",
		"part-of:shop@shop Deployment shop/web claim",
	})
}

// A ReplicaSet orphaned by a delete with --cascade=orphan, its Deployment
// gone while the Deployments of its namespace were read, stands for itself:
// no Deployment that does not exist is drawn.
func TestAnOrphanedReplicaSetIsNotDrawnAsItsGoneDeployment(t *testing.T) {
	got := grouped(t,
		deploy("shop", "other", nil, nil, nil, corev1.PodSpec{}),
		controlled("shop", "web-5d8b-a", "ReplicaSet", "web-5d8b", kv("pod-template-hash=5d8b"), corev1.PodSpec{}),
	)
	sameLines(t, "orphan", layout(got), []string{
		"namespace:shop@shop Deployment shop/other namespace",
		"namespace:shop@shop ReplicaSet shop/web-5d8b namespace",
	})
}

// Deployments read only where the person may list them: a namespace that
// holds one was read, so a ReplicaSet there whose Deployment is absent is
// orphaned; a namespace that holds none may not have been, so its
// ReplicaSet still stands for its Deployment.
func TestANarrowedReadKnowsAGoneDeploymentOnlyWhereItHoldsOne(t *testing.T) {
	rs := func(ns string) runtime.Object {
		return controlled(ns, "web-5d8b-a", "ReplicaSet", "web-5d8b", kv("pod-template-hash=5d8b"), corev1.PodSpec{})
	}
	got := group(objectsOf(t,
		deploy("shop", "other", nil, nil, nil, corev1.PodSpec{}),
		rs("shop"),
		rs("games"),
	), nil, now, map[string]bool{KindDeployment: true})
	sameLines(t, "narrowed", layout(got), []string{
		"namespace:games@games Deployment games/web namespace",
		"namespace:shop@shop Deployment shop/other namespace",
		"namespace:shop@shop ReplicaSet shop/web-5d8b namespace",
	})
}

// A Job next to a CronJob is the CronJob's only when named <cronjob>-<digits>,
// as the CronJob controller names them: a Job run by hand stays apart.
func TestABareJobNamedLikeACronJobIsKept(t *testing.T) {
	got := grouped(t,
		cron("ops", "backup", kv(LabelPartOf+"=backup"), corev1.PodSpec{}),
		controlled("ops", "backup-29000000-a", "Job", "backup-29000000", nil, corev1.PodSpec{}),
		controlled("ops", "backup-manual-a", "Job", "backup-manual", nil, corev1.PodSpec{}),
	)
	sameLines(t, "jobs", layout(got), []string{
		"namespace:ops@ops Job ops/backup-manual namespace",
		"part-of:backup@ops CronJob ops/backup claim",
	})
}

// The pods of one controller are one member, carrying the Secrets every pod
// references.
func TestTheSecretsOfEveryPodOfAControllerAttach(t *testing.T) {
	got := grouped(t,
		controlled("db", "pg-1", "Cluster", "pg", nil, usesSecret("pg-app")),
		controlled("db", "pg-2", "Cluster", "pg", nil, usesSecret("pg-replication")),
		secret("db", "pg-app", nil, nil),
		secret("db", "pg-replication", nil, nil),
	)
	sameLines(t, "secrets", layout(got), []string{
		"namespace:db@db Cluster db/pg namespace",
		"namespace:db@db Secret db/pg-app reference",
		"namespace:db@db Secret db/pg-replication reference",
	})
}

// Every reference a pod template makes to a Secret attaches it: a key, a
// projected volume, an image pull Secret, an init container's.
func TestEveryPodReferenceAttachesItsSecret(t *testing.T) {
	spec := corev1.PodSpec{
		InitContainers: []corev1.Container{{Name: "init", Env: []corev1.EnvVar{{Name: "A", ValueFrom: &corev1.EnvVarSource{
			SecretKeyRef: &corev1.SecretKeySelector{LocalObjectReference: corev1.LocalObjectReference{Name: "init-key"}, Key: "k"}}}}}},
		Containers: []corev1.Container{{Name: "main", Env: []corev1.EnvVar{{Name: "B", ValueFrom: &corev1.EnvVarSource{
			SecretKeyRef: &corev1.SecretKeySelector{LocalObjectReference: corev1.LocalObjectReference{Name: "key"}, Key: "k"}}}}}},
		Volumes: []corev1.Volume{
			{Name: "p", VolumeSource: corev1.VolumeSource{Projected: &corev1.ProjectedVolumeSource{Sources: []corev1.VolumeProjection{
				{Secret: &corev1.SecretProjection{LocalObjectReference: corev1.LocalObjectReference{Name: "projected"}}}}}}},
			{Name: "s", VolumeSource: corev1.VolumeSource{Secret: &corev1.SecretVolumeSource{SecretName: "volume"}}},
		},
		ImagePullSecrets: []corev1.LocalObjectReference{{Name: "pull"}},
	}
	got := grouped(t,
		deploy("app", "web", kv(LabelInstance+"=web"), nil, nil, spec),
		secret("app", "init-key", nil, nil), secret("app", "key", nil, nil), secret("app", "projected", nil, nil),
		secret("app", "volume", nil, nil), secret("app", "pull", nil, nil),
	)
	sameLines(t, "secret references", layout(got), []string{
		"instance:web@app Deployment app/web claim",
		"instance:web@app Secret app/init-key reference",
		"instance:web@app Secret app/key reference",
		"instance:web@app Secret app/projected reference",
		"instance:web@app Secret app/pull reference",
		"instance:web@app Secret app/volume reference",
	})
}

// An Ingress's default backend attaches it like a rule's.
func TestAnIngressDefaultBackendAttaches(t *testing.T) {
	in := &networkingv1.Ingress{ObjectMeta: om("app", "default", nil, nil), Spec: networkingv1.IngressSpec{
		DefaultBackend: &networkingv1.IngressBackend{Service: &networkingv1.IngressServiceBackend{Name: "web"}}}}
	got := grouped(t,
		deploy("app", "web", kv(LabelInstance+"=web"), nil, kv("app=web"), corev1.PodSpec{}),
		svc("app", "web", nil, kv("app=web")),
		in,
	)
	sameLines(t, "default backend", layout(got), []string{
		"instance:web@app Deployment app/web claim",
		"instance:web@app Ingress app/default selector",
		"instance:web@app Service app/web selector",
	})
}

// A selector and a backend are read in their own namespace: a Service never
// selects another namespace's pods, nor an Ingress another namespace's
// Service.
func TestSelectorsAndBackendsStayInTheirNamespace(t *testing.T) {
	got := grouped(t,
		deploy("b", "web", kv(LabelInstance+"=web"), nil, kv("app=web"), corev1.PodSpec{}),
		svc("b", "web", nil, kv("app=web")),
		svc("a", "web-lookalike", nil, kv("app=web")),
		ingress("a", "web", "web", ""),
	)
	sameLines(t, "namespaces", layout(got), []string{
		"instance:web@b Deployment b/web claim",
		"instance:web@b Service b/web selector",
	})
}

// SharedWith is sorted, whatever order the applications were met in.
func TestSharedWithIsSorted(t *testing.T) {
	got := grouped(t,
		deploy("app", "zeta", kv(LabelInstance+"=zeta"), nil, nil, usesSecret("common")),
		deploy("app", "alpha", kv(LabelInstance+"=alpha"), nil, nil, usesSecret("common")),
		deploy("app", "mid", kv(LabelInstance+"=mid"), nil, nil, usesSecret("common")),
		secret("app", "common", nil, nil),
	)
	for _, line := range layout(got) {
		if strings.HasPrefix(line, "instance:alpha@app Secret") &&
			!strings.HasSuffix(line, "shared-with instance:mid@app,instance:zeta@app") {
			t.Errorf("alpha's shared Secret = %q, want the others sorted", line)
		}
	}
	if n := len(layout(got)); n != 6 {
		t.Errorf("members = %d, want 3 workloads and the Secret in each of 3", n)
	}
}
