package apps

import (
	"strconv"
	"strings"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// This file reads, out of each kind, the few fields the grouping needs. Only
// names, labels and a handful of annotations outlive it: no pod spec, and
// nothing of a Secret beyond its name, labels and the claim annotations.

// claimAnnotations are the annotations a claim is read from; every other
// annotation is dropped (a Secret's last-applied-configuration carries its
// data).
var claimAnnotations = []string{AnnotationRelease, AnnotationReleaseNS, AnnotationTracking}

func keptAnnotations(in map[string]string) map[string]string {
	var out map[string]string
	for _, k := range claimAnnotations {
		if v, ok := in[k]; ok {
			if out == nil {
				out = map[string]string{}
			}
			out[k] = v
		}
	}
	return out
}

func meta(kind string, m *metav1.ObjectMeta) *object {
	return &object{kind: kind, namespace: m.Namespace, name: m.Name,
		labels: m.Labels, annotations: keptAnnotations(m.Annotations)}
}

// workload is an object running the pods of template.
func workload(kind string, m *metav1.ObjectMeta, template *corev1.PodTemplateSpec) *object {
	o := meta(kind, m)
	o.workload = true
	o.template = template.Labels
	o.secrets, o.claims = references(&template.Spec)
	o.images = imagesOf(&template.Spec)
	o.specAt = specWritten(m)
	return o
}

// specWritten is the last time a manager wrote a workload's spec, as its
// managedFields record it (a scale through the scale subresource included,
// the status left out); zero when none says.
func specWritten(m *metav1.ObjectMeta) time.Time {
	var at time.Time
	for _, f := range m.ManagedFields {
		if f.Subresource == "status" || f.Time == nil || f.FieldsV1 == nil {
			continue
		}
		if strings.Contains(f.FieldsV1.GetRawString(), `"f:spec"`) {
			at = later(at, f.Time.Time)
		}
	}
	return at
}

// references is the Secrets and the PersistentVolumeClaims a pod spec names:
// as a volume (also projected), an env valueFrom, an envFrom, an image pull
// Secret. Each once.
func references(spec *corev1.PodSpec) (secrets, claims []string) {
	seenS, seenC := map[string]bool{}, map[string]bool{}
	secret := func(name string) {
		if name != "" && !seenS[name] {
			seenS[name] = true
			secrets = append(secrets, name)
		}
	}
	for _, v := range spec.Volumes {
		if v.Secret != nil {
			secret(v.Secret.SecretName)
		}
		if v.Projected != nil {
			for _, s := range v.Projected.Sources {
				if s.Secret != nil {
					secret(s.Secret.Name)
				}
			}
		}
		if v.PersistentVolumeClaim != nil && !seenC[v.PersistentVolumeClaim.ClaimName] {
			seenC[v.PersistentVolumeClaim.ClaimName] = true
			claims = append(claims, v.PersistentVolumeClaim.ClaimName)
		}
	}
	containers := append(append([]corev1.Container(nil), spec.InitContainers...), spec.Containers...)
	for _, c := range containers {
		for _, e := range c.Env {
			if e.ValueFrom != nil && e.ValueFrom.SecretKeyRef != nil {
				secret(e.ValueFrom.SecretKeyRef.Name)
			}
		}
		for _, f := range c.EnvFrom {
			if f.SecretRef != nil {
				secret(f.SecretRef.Name)
			}
		}
	}
	for _, p := range spec.ImagePullSecrets {
		secret(p.Name)
	}
	return secrets, claims
}

func fromDeployment(d *appsv1.Deployment) *object {
	o := workload(KindDeployment, &d.ObjectMeta, &d.Spec.Template)
	o.scalable = scalableOf(KindDeployment, &d.ObjectMeta, strconv.Itoa(replicas(d.Spec.Replicas)))
	o.run = deploymentRun(d)
	o.check = deploymentRollout(d)
	o.rolled = rolledOf(d)
	return o
}

func fromStatefulSet(s *appsv1.StatefulSet) *object {
	o := workload(KindStatefulSet, &s.ObjectMeta, &s.Spec.Template)
	o.scalable = scalableOf(KindStatefulSet, &s.ObjectMeta, strconv.Itoa(replicas(s.Spec.Replicas)))
	for _, t := range s.Spec.VolumeClaimTemplates {
		o.claimTpls = append(o.claimTpls, t.Name)
	}
	o.run = statefulSetRun(s)
	o.check = statefulSetRollout(s)
	return o
}

func fromDaemonSet(d *appsv1.DaemonSet) *object {
	o := workload(KindDaemonSet, &d.ObjectMeta, &d.Spec.Template)
	o.run = daemonSetRun(d)
	o.check = daemonSetRollout(d)
	return o
}

func fromCronJob(c *batchv1.CronJob) *object {
	o := workload(KindCronJob, &c.ObjectMeta, &c.Spec.JobTemplate.Spec.Template)
	o.scalable = scalableOf(KindCronJob, &c.ObjectMeta, strconv.FormatBool(c.Spec.Suspend != nil && *c.Spec.Suspend))
	o.state = c.Spec.Schedule
	if c.Spec.Suspend != nil && *c.Spec.Suspend {
		o.state += " · suspended"
	}
	return o
}

// fromPod is a pod: grouped itself when no controller owns it, otherwise
// as its controller when that controller is none of the kinds read (owners).
// scalableOf is what Stop and Start read of a Deployment, a StatefulSet or a
// CronJob (stop.go), value being the field they write as it is in effect.
func scalableOf(kind string, m *metav1.ObjectMeta, value string) *Scalable {
	s := &Scalable{Kind: kind, Namespace: m.Namespace, Name: m.Name, Value: value,
		Marks: MarksOf(m.Labels, m.Annotations)}
	s.Kept, s.Has = m.Annotations[StoppedAnnotation]
	if c := metav1.GetControllerOf(m); c != nil {
		s.Owner = c.Kind + " " + c.Name
	}
	return s
}

func fromPod(p *corev1.Pod) *object {
	o := workload(KindPod, &p.ObjectMeta, &corev1.PodTemplateSpec{ObjectMeta: p.ObjectMeta, Spec: p.Spec})
	o.run = podRun(p)
	if c := metav1.GetControllerOf(p); c != nil {
		o.ctrlKind, o.ctrlName = c.Kind, c.Name
		o.podHash = p.Labels["pod-template-hash"]
	}
	return o
}

func fromService(s *corev1.Service) *object {
	o := meta(KindService, &s.ObjectMeta)
	o.selector = s.Spec.Selector
	o.run.entries = serviceEntries(s)
	o.state = serviceState(s)
	return o
}

func fromIngress(in *networkingv1.Ingress) *object {
	o := meta(KindIngress, &in.ObjectMeta)
	seen := map[string]bool{}
	backend := func(b *networkingv1.IngressBackend) {
		if b != nil && b.Service != nil && b.Service.Name != "" && !seen[b.Service.Name] {
			seen[b.Service.Name] = true
			o.backends = append(o.backends, b.Service.Name)
		}
	}
	backend(in.Spec.DefaultBackend)
	for _, r := range in.Spec.Rules {
		if r.HTTP == nil {
			continue
		}
		for i := range r.HTTP.Paths {
			backend(&r.HTTP.Paths[i].Backend)
		}
	}
	tls := map[string]bool{}
	for _, t := range in.Spec.TLS {
		if t.SecretName != "" && !tls[t.SecretName] {
			tls[t.SecretName] = true
			o.secrets = append(o.secrets, t.SecretName)
		}
	}
	o.run.entries = ingressEntries(in)
	o.hosts = ingressHosts(in)
	return o
}

func fromPVC(p *corev1.PersistentVolumeClaim) *object {
	o := meta(KindPVC, &p.ObjectMeta)
	o.state = claimState(p)
	return o
}

func fromSecret(s *metav1.PartialObjectMetadata) *object {
	return meta(KindSecret, &s.ObjectMeta)
}
