package apps

import (
	"testing"

	appsv1 "k8s.io/api/apps/v1"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/utils/ptr"
)

// A page of ReplicaSets, ControllerRevisions or Jobs keeps what the card
// reads of each (signals.go) and none of its pod template.
func TestSignalPagesKeepNoTemplate(t *testing.T) {
	template := corev1.PodTemplateSpec{Spec: corev1.PodSpec{Containers: []corev1.Container{{Name: "c", Image: "big"}}}}
	managed := []metav1.ManagedFieldsEntry{{Manager: "kube-controller-manager"}}
	m := metav1.ObjectMeta{Name: "x", Namespace: "shop", ManagedFields: managed,
		Annotations: map[string]string{revisionAnnotation: "4"}}

	rs := replicaSetItems(&appsv1.ReplicaSetList{Items: []appsv1.ReplicaSet{{ObjectMeta: *m.DeepCopy(),
		Spec: appsv1.ReplicaSetSpec{Template: template}}}})
	if rs[0].Spec.Template.Spec.Containers != nil || rs[0].ManagedFields != nil ||
		rs[0].Annotations[revisionAnnotation] != "4" {
		t.Errorf("ReplicaSet = %+v, want its revision and no template", rs[0])
	}
	cr := revisionItems(&appsv1.ControllerRevisionList{Items: []appsv1.ControllerRevision{{ObjectMeta: *m.DeepCopy(),
		Revision: 7, Data: runtime.RawExtension{Raw: []byte(`{"spec":{}}`)}}}})
	if cr[0].Data.Raw != nil || cr[0].ManagedFields != nil || cr[0].Revision != 7 {
		t.Errorf("ControllerRevision = %+v, want revision 7 and no data", cr[0])
	}
	jobs := jobItems(&batchv1.JobList{Items: []batchv1.Job{{ObjectMeta: *m.DeepCopy(),
		Spec:   batchv1.JobSpec{Completions: ptr.To(int32(3)), Template: template},
		Status: batchv1.JobStatus{Succeeded: 2}}}})
	if jobs[0].Spec.Template.Spec.Containers != nil || jobs[0].ManagedFields != nil ||
		jobs[0].Spec.Completions == nil || *jobs[0].Spec.Completions != 3 || jobs[0].Status.Succeeded != 2 {
		t.Errorf("Job = %+v, want its completions and status, no template", jobs[0])
	}
}
