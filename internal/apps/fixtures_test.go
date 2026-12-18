package apps

import (
	"fmt"
	"sort"
	"strings"
	"testing"

	appsv1 "k8s.io/api/apps/v1"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
)

// kv builds a map from "k=v" pairs.
func kv(pairs ...string) map[string]string {
	if len(pairs) == 0 {
		return nil
	}
	m := map[string]string{}
	for _, p := range pairs {
		k, v, _ := strings.Cut(p, "=")
		m[k] = v
	}
	return m
}

func om(ns, name string, labels, annotations map[string]string) metav1.ObjectMeta {
	return metav1.ObjectMeta{Namespace: ns, Name: name, Labels: labels, Annotations: annotations}
}

func podTemplate(labels map[string]string, spec corev1.PodSpec) corev1.PodTemplateSpec {
	if spec.Containers == nil {
		spec.Containers = []corev1.Container{{Name: "main", Image: "busybox"}}
	}
	return corev1.PodTemplateSpec{ObjectMeta: metav1.ObjectMeta{Labels: labels}, Spec: spec}
}

func deploy(ns, name string, labels, annotations, pods map[string]string, spec corev1.PodSpec) *appsv1.Deployment {
	return &appsv1.Deployment{ObjectMeta: om(ns, name, labels, annotations),
		Spec: appsv1.DeploymentSpec{Template: podTemplate(pods, spec)}}
}

func sts(ns, name string, labels, pods map[string]string, claimTemplates ...string) *appsv1.StatefulSet {
	s := &appsv1.StatefulSet{ObjectMeta: om(ns, name, labels, nil),
		Spec: appsv1.StatefulSetSpec{Template: podTemplate(pods, corev1.PodSpec{})}}
	for _, t := range claimTemplates {
		s.Spec.VolumeClaimTemplates = append(s.Spec.VolumeClaimTemplates,
			corev1.PersistentVolumeClaim{ObjectMeta: metav1.ObjectMeta{Name: t}})
	}
	return s
}

func cron(ns, name string, labels map[string]string, spec corev1.PodSpec) *batchv1.CronJob {
	return &batchv1.CronJob{ObjectMeta: om(ns, name, labels, nil), Spec: batchv1.CronJobSpec{
		Schedule: "0 3 * * *", JobTemplate: batchv1.JobTemplateSpec{Spec: batchv1.JobSpec{Template: podTemplate(nil, spec)}}}}
}

func svc(ns, name string, labels, selector map[string]string) *corev1.Service {
	return &corev1.Service{ObjectMeta: om(ns, name, labels, nil), Spec: corev1.ServiceSpec{Selector: selector}}
}

func ingress(ns, name, service, tlsSecret string) *networkingv1.Ingress {
	in := &networkingv1.Ingress{ObjectMeta: om(ns, name, nil, nil), Spec: networkingv1.IngressSpec{
		Rules: []networkingv1.IngressRule{{IngressRuleValue: networkingv1.IngressRuleValue{HTTP: &networkingv1.HTTPIngressRuleValue{
			Paths: []networkingv1.HTTPIngressPath{{Path: "/", Backend: networkingv1.IngressBackend{
				Service: &networkingv1.IngressServiceBackend{Name: service}}}}}}}}}}
	if tlsSecret != "" {
		in.Spec.TLS = []networkingv1.IngressTLS{{SecretName: tlsSecret}}
	}
	return in
}

func pvc(ns, name string, labels map[string]string) *corev1.PersistentVolumeClaim {
	return &corev1.PersistentVolumeClaim{ObjectMeta: om(ns, name, labels, nil)}
}

func secret(ns, name string, labels, annotations map[string]string) *corev1.Secret {
	return &corev1.Secret{ObjectMeta: om(ns, name, labels, annotations), Data: map[string][]byte{"k": []byte("v")}}
}

func usesSecret(name string) corev1.PodSpec {
	return corev1.PodSpec{Containers: []corev1.Container{{Name: "main", EnvFrom: []corev1.EnvFromSource{
		{SecretRef: &corev1.SecretEnvSource{LocalObjectReference: corev1.LocalObjectReference{Name: name}}}}}}}
}

func mounts(claim string) corev1.PodSpec {
	return corev1.PodSpec{Volumes: []corev1.Volume{{Name: "data", VolumeSource: corev1.VolumeSource{
		PersistentVolumeClaim: &corev1.PersistentVolumeClaimVolumeSource{ClaimName: claim}}}}}
}

// objectsOf converts fixtures as Discover converts what it read.
func objectsOf(t *testing.T, in ...runtime.Object) []*object {
	t.Helper()
	var out []*object
	for _, o := range in {
		var got *object
		switch v := o.(type) {
		case *appsv1.Deployment:
			got = fromDeployment(v)
		case *appsv1.StatefulSet:
			got = fromStatefulSet(v)
		case *appsv1.DaemonSet:
			got = fromDaemonSet(v)
		case *batchv1.CronJob:
			got = fromCronJob(v)
		case *corev1.Pod:
			got = fromPod(v)
		case *corev1.Service:
			got = fromService(v)
		case *networkingv1.Ingress:
			got = fromIngress(v)
		case *corev1.PersistentVolumeClaim:
			got = fromPVC(v)
		case *corev1.Secret:
			got = fromSecret(&metav1.PartialObjectMetadata{ObjectMeta: v.ObjectMeta})
		case *batchv1.Job:
			got = fromJob(v)
		case *appsv1.ReplicaSet:
			got = fromReplicaSet(v)
		case *appsv1.ControllerRevision:
			got = fromControllerRevision(v)
		case *networkingv1.NetworkPolicy:
			got = fromNetworkPolicy(v)
		case *unstructured.Unstructured:
			switch v.GetKind() {
			case KindHTTPRoute:
				got = fromHTTPRoute(v)
			case KindCertificate:
				got = fromCertificate(v)
			case KindDatabase:
				got = fromDatabase(v)
			default:
				t.Fatalf("no fixture conversion for a %s", v.GetKind())
			}
		default:
			t.Fatalf("no fixture conversion for %T", o)
		}
		if got != nil {
			out = append(out, got)
		}
	}
	return out
}

// grouped is the applications the fixtures make, every kind read, at now.
func grouped(t *testing.T, in ...runtime.Object) []App {
	t.Helper()
	return group(objectsOf(t, in...), nil, now, nil)
}

// layout is the applications as lines, one per member, for a test to compare
// against: "<origin>:<name>[@<ns>] <Kind> <ns>/<name> <via>[ shared]".
func layout(apps []App) []string {
	var out []string
	for _, a := range apps {
		for _, m := range a.Members {
			line := fmt.Sprintf("%s %s %s/%s %s", keyString(a.Key), m.Kind, m.Namespace, m.Name, m.Via)
			if m.Shared() {
				var others []string
				for _, k := range m.SharedWith {
					others = append(others, keyString(k))
				}
				line += " shared-with " + strings.Join(others, ",")
			}
			out = append(out, line)
		}
	}
	sort.Strings(out)
	return out
}

func keyString(k Key) string {
	s := string(k.Origin) + ":" + k.Name
	if k.Namespace != "" {
		s += "@" + k.Namespace
	}
	return s
}

func appKeys(apps []App) []string {
	var out []string
	for _, a := range apps {
		out = append(out, keyString(a.Key))
	}
	return out
}

func sameLines(t *testing.T, what string, got, want []string) {
	t.Helper()
	sort.Strings(want)
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("%s:\ngot:\n  %s\nwant:\n  %s", what, strings.Join(got, "\n  "), strings.Join(want, "\n  "))
	}
}
