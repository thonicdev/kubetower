package overview

import (
	"reflect"
	"strconv"
	"testing"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/thonicdev/kubetower/internal/resources"
)

func phasePod(phase corev1.PodPhase, reason, waiting string) corev1.Pod {
	pod := corev1.Pod{Status: corev1.PodStatus{Phase: phase, Reason: reason}}
	if waiting != "" {
		pod.Spec.Containers = []corev1.Container{{Name: "app"}}
		pod.Status.ContainerStatuses = []corev1.ContainerStatus{{Name: "app",
			State: corev1.ContainerState{Waiting: &corev1.ContainerStateWaiting{Reason: waiting}}}}
	}
	return pod
}

// A slice's words list its own pods and no other: counted again here through
// the Status column's own word, as the list's filter does.
func TestASliceIsListedExactlyOrNotAtAll(t *testing.T) {
	leaving := phasePod(corev1.PodPending, "", "")
	leaving.DeletionTimestamp = &metav1.Time{}
	failedLeaving := phasePod(corev1.PodFailed, "", "")
	failedLeaving.DeletionTimestamp = &metav1.Time{}
	many := []corev1.Pod{}
	for i := 0; i <= maxStatuses; i++ {
		many = append(many, phasePod(corev1.PodFailed, "Reason"+strconv.Itoa(i), ""))
	}

	for name, c := range map[string]struct {
		pods []corev1.Pod
		want map[string][]string
	}{
		"each phase under its own words": {
			[]corev1.Pod{
				phasePod(corev1.PodRunning, "", ""),
				phasePod(corev1.PodRunning, "", "CrashLoopBackOff"),
				phasePod(corev1.PodFailed, "Evicted", ""), phasePod(corev1.PodFailed, "Evicted", ""), phasePod(corev1.PodFailed, "", ""),
				phasePod(corev1.PodPending, "", ""), phasePod(corev1.PodPending, "", "ImagePullBackOff"),
			},
			map[string][]string{"Running": {"Running"}, "Not ready": {"CrashLoopBackOff"},
				"Failed": {"Evicted", "Failed"}, "Pending": {"ImagePullBackOff", "Pending"}},
		},
		"a word two phases share": {
			[]corev1.Pod{leaving, failedLeaving, phasePod(corev1.PodFailed, "Evicted", "")},
			map[string][]string{"Pending": nil, "Failed": nil},
		},
		"the same word in another case": {
			[]corev1.Pod{phasePod(corev1.PodPending, "lost", ""), phasePod(corev1.PodFailed, "Lost", "")},
			map[string][]string{"Pending": nil, "Failed": nil},
		},
		"a phase the bar does not draw shares it": {
			[]corev1.Pod{phasePod("", "Evicted", ""), phasePod(corev1.PodFailed, "Evicted", "")},
			map[string][]string{"Failed": nil},
		},
		"a word the filter would trim": {
			[]corev1.Pod{phasePod(corev1.PodFailed, "Evicted ", "")},
			map[string][]string{"Failed": nil},
		},
		"more words than an address should hold": {many, map[string][]string{"Failed": nil}},
	} {
		got := map[string][]string{}
		for _, slice := range phaseBreakdown(c.pods) {
			got[slice.Label] = slice.Statuses
			if slice.Statuses == nil {
				continue
			}
			listed := 0
			for i := range c.pods {
				for _, word := range slice.Statuses {
					if resources.PodStatus(&c.pods[i]) == word {
						listed++
					}
				}
			}
			if listed != slice.Value {
				t.Errorf("%s: %s counts %d and its words list %d", name, slice.Label, slice.Value, listed)
			}
		}
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: %v, want %v", name, got, c.want)
		}
	}
}
