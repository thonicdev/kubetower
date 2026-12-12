package apps

import (
	"testing"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/utils/ptr"
)

// part-of names a system that may span namespaces: two namespaces' workloads
// are one application, and it outranks every other source on the object.
func TestPartOfGroupsAcrossNamespacesAndOutranksTheRest(t *testing.T) {
	got := group(objectsOf(t,
		deploy("shop", "web", kv(LabelPartOf+"=shop", LabelInstance+"=shop-web", LabelArgo+"=shop-argo"),
			kv(AnnotationRelease+"=shop-web"), nil, corev1.PodSpec{}),
		deploy("shop-db", "postgres", nil, nil, kv(LabelPartOf+"=shop"), corev1.PodSpec{}),
	))
	sameLines(t, "part-of", layout(got), []string{
		"part-of:shop Deployment shop-db/postgres claim",
		"part-of:shop Deployment shop/web claim",
	})
	if len(got) != 1 || len(got[0].Namespaces) != 2 || got[0].Namespaces[0] != "shop" || got[0].Namespaces[1] != "shop-db" {
		t.Errorf("namespaces = %+v, want one application over shop and shop-db", got)
	}
}

// instance is within one namespace: the same name in two namespaces is two
// applications, and it outranks a Helm release of another name and Argo.
func TestInstanceIsOneNamespacesAndOutranksHelmAndArgo(t *testing.T) {
	got := group(objectsOf(t,
		deploy("wiki", "wiki", kv(LabelInstance+"=wiki", LabelArgo+"=docs"), kv(AnnotationRelease+"=wiki-chart"), nil, corev1.PodSpec{}),
		deploy("wiki-staging", "wiki", kv(LabelInstance+"=wiki"), nil, nil, corev1.PodSpec{}),
	))
	sameLines(t, "instance", layout(got), []string{
		"instance:wiki@wiki Deployment wiki/wiki claim",
		"instance:wiki@wiki-staging Deployment wiki-staging/wiki claim",
	})
}

// helm is the release's name in the release's namespace, outranking Argo.
func TestHelmIsTheReleaseInItsNamespaceAndOutranksArgo(t *testing.T) {
	got := group(objectsOf(t,
		deploy("games", "valheim", kv(LabelArgo+"=games"), kv(AnnotationRelease+"=valheim"), nil, corev1.PodSpec{}),
		deploy("games-extra", "valheim-backup", nil,
			kv(AnnotationRelease+"=valheim", AnnotationReleaseNS+"=games"), nil, corev1.PodSpec{}),
	))
	sameLines(t, "helm", layout(got), []string{
		"helm:valheim@games Deployment games-extra/valheim-backup claim",
		"helm:valheim@games Deployment games/valheim claim",
	})
}

// argo reads the label, or the application named before the first ":" of
// the tracking annotation; both name one cluster-wide application.
func TestArgoReadsTheLabelOrTheTrackingAnnotation(t *testing.T) {
	got := group(objectsOf(t,
		deploy("shop", "web", kv(LabelArgo+"=shop"), nil, nil, corev1.PodSpec{}),
		deploy("shop-db", "db", nil, kv(AnnotationTracking+"=shop:apps/Deployment:shop-db/db"), nil, corev1.PodSpec{}),
	))
	sameLines(t, "argo", layout(got), []string{
		"argo:shop Deployment shop-db/db claim",
		"argo:shop Deployment shop/web claim",
	})
}

// A workload nothing claims belongs to its namespace.
func TestAWorkloadNothingClaimsFallsBackToItsNamespace(t *testing.T) {
	got := group(objectsOf(t,
		deploy("tools", "adminer", nil, nil, kv("app=adminer"), corev1.PodSpec{}),
		sts("tools", "cache", nil, kv("app=cache")),
		deploy("tools", "grafana", kv(LabelInstance+"=grafana"), nil, nil, corev1.PodSpec{}),
	))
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
	got := group(objectsOf(t,
		deploy("games", "valheim", kv(LabelInstance+"=valheim"), kv(AnnotationRelease+"=valheim"), nil, corev1.PodSpec{}),
		secret("games", "valheim-admin", nil, kv(AnnotationRelease+"=valheim", AnnotationReleaseNS+"=games")),
		deploy("other", "valheim", kv(LabelInstance+"=valheim"), nil, nil, corev1.PodSpec{}),
	))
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
	got := group(objectsOf(t,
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
	))
	sameLines(t, "attachments", layout(got), []string{
		"part-of:minecraft StatefulSet mc/server claim",
		"part-of:minecraft CronJob mc/backup reference",
		"part-of:minecraft Service mc/server selector",
		"part-of:minecraft Ingress mc/map selector",
		"part-of:minecraft PersistentVolumeClaim mc/world-server-0 reference",
		"part-of:minecraft Secret mc/map-tls reference",
		"namespace:mc@mc Pod mc/debug namespace",
	})
}

// A Secret used by the workloads of two applications is a member of both,
// each naming the other; one claimed by its labels and used by another
// application is shared too. The workloads themselves are not.
func TestAnObjectTwoApplicationsClaimIsInBothAndFlagged(t *testing.T) {
	got := group(objectsOf(t,
		deploy("shop", "web", kv(LabelInstance+"=web"), nil, nil, usesSecret("db-creds")),
		deploy("shop", "worker", kv(LabelInstance+"=worker"), nil, nil, usesSecret("db-creds")),
		secret("shop", "db-creds", nil, nil),
		pvc("shop", "uploads", kv(LabelInstance+"=web")),
		deploy("shop", "thumbs", kv(LabelInstance+"=thumbs"), nil, nil, mounts("uploads")),
	))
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
	got := group(objectsOf(t,
		cron("ops", "report", kv(LabelPartOf+"=reports"), corev1.PodSpec{}),
		cron("ops", "cleanup", nil, mounts("scratch")),
	))
	sameLines(t, "cronjobs", layout(got), []string{
		"part-of:reports CronJob ops/report claim",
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
