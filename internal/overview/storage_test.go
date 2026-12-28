package overview

import (
	"reflect"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	storagev1 "k8s.io/api/storage/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/thonicdev/kubetower/internal/resources"
)

// The page of the Storage heading.

var storageKinds = []GroupKind{
	{Slug: claimsSlug, Question: resources.InNamespace("", "v1", claimsSlug, "")},
	{Slug: "persistentvolumes", Question: resources.ClusterScoped("", "v1", "persistentvolumes")},
	{Slug: classesSlug, Question: resources.ClusterScoped("storage.k8s.io", "v1", classesSlug)},
}

func claim(namespace, name string, phase corev1.PersistentVolumeClaimPhase, class *string) *corev1.PersistentVolumeClaim {
	meta := in(namespace, name)
	meta.CreationTimestamp = metav1.NewTime(time.Now().Add(-2 * time.Hour))
	return &corev1.PersistentVolumeClaim{ObjectMeta: meta, Spec: corev1.PersistentVolumeClaimSpec{StorageClassName: class},
		Status: corev1.PersistentVolumeClaimStatus{Phase: phase}}
}

func storageClassOf(name string, mode storagev1.VolumeBindingMode, byDefault bool) *storagev1.StorageClass {
	out := &storagev1.StorageClass{ObjectMeta: in("", name), VolumeBindingMode: &mode}
	if byDefault {
		out.Annotations = map[string]string{"storageclass.kubernetes.io/is-default-class": "true"}
	}
	return out
}

func mounting(namespace, name string, phase corev1.PodPhase, source corev1.VolumeSource) *corev1.Pod {
	return &corev1.Pod{ObjectMeta: in(namespace, name), Spec: corev1.PodSpec{Volumes: []corev1.Volume{{Name: "data", VolumeSource: source}}},
		Status: corev1.PodStatus{Phase: phase}}
}

func byClaim(name string) corev1.VolumeSource {
	return corev1.VolumeSource{PersistentVolumeClaim: &corev1.PersistentVolumeClaimVolumeSource{ClaimName: name}}
}

func warned(namespace, name, reason string, ago time.Duration) *corev1.Event {
	return &corev1.Event{ObjectMeta: in(namespace, name+reason), Type: corev1.EventTypeWarning, Reason: reason,
		InvolvedObject: corev1.ObjectReference{Kind: "PersistentVolumeClaim", Namespace: namespace, Name: name},
		LastTimestamp:  metav1.NewTime(time.Now().Add(-ago))}
}

func volume(name string, phase corev1.PersistentVolumePhase, policy corev1.PersistentVolumeReclaimPolicy, reason string) *corev1.PersistentVolume {
	at := metav1.NewTime(time.Now().Add(-3 * time.Hour))
	return &corev1.PersistentVolume{ObjectMeta: in("", name),
		Spec:   corev1.PersistentVolumeSpec{PersistentVolumeReclaimPolicy: policy, Capacity: list("storage", "100Gi")},
		Status: corev1.PersistentVolumeStatus{Phase: phase, Reason: reason, LastPhaseTransitionTime: &at}}
}

func storage() *apiLists {
	later, now, gone, byHand := "later", "now", "fast", ""
	return holding(map[string][]metav1.Object{
		claimsSlug: {
			claim("shop", "bound", corev1.ClaimBound, &now),
			claim("shop", "lost", corev1.ClaimLost, &now),
			claim("shop", "failing", corev1.ClaimPending, &now),
			claim("shop", "no-class", corev1.ClaimPending, &gone),
			claim("shop", "by-hand", corev1.ClaimPending, &byHand),
			claim("shop", "nobody-waits", corev1.ClaimPending, &later),
			claim("shop", "nobody-waits-by-default", corev1.ClaimPending, nil),
			claim("shop", "finished-with", corev1.ClaimPending, &later),
			claim("shop", "awaited", corev1.ClaimPending, &later),
			claim("shop", "batch-data", corev1.ClaimPending, &later),
			claim("billing", "awaited-elsewhere", corev1.ClaimPending, &later),
		},
		"persistentvolumes": {
			volume("pv-fine", corev1.VolumeBound, corev1.PersistentVolumeReclaimRetain, ""),
			volume("pv-failed", corev1.VolumeFailed, corev1.PersistentVolumeReclaimDelete, "VolumeFailedDelete"),
			volume("pv-kept", corev1.VolumeReleased, corev1.PersistentVolumeReclaimRetain, ""),
			volume("pv-going", corev1.VolumeReleased, corev1.PersistentVolumeReclaimDelete, ""),
		},
		classesSlug: {storageClassOf("later", storagev1.VolumeBindingWaitForFirstConsumer, true), storageClassOf("now", storagev1.VolumeBindingImmediate, false)},
		"pods": {
			mounting("shop", "web", corev1.PodPending, byClaim("awaited")),
			mounting("shop", "batch", corev1.PodPending, corev1.VolumeSource{Ephemeral: &corev1.EphemeralVolumeSource{}}),
			mounting("shop", "done", corev1.PodSucceeded, byClaim("finished-with")),
			// Of another namespace: no claim of billing is what it waits for.
			mounting("shop", "other", corev1.PodPending, byClaim("awaited-elsewhere")),
		},
		"events": {
			warned("shop", "failing", "ProvisioningFailed", time.Minute),
			warned("shop", "failing", "Older", time.Hour),
		},
	})
}

var storageTrouble = map[string]string{
	"PersistentVolumeClaim shop/lost":       "Lost · its volume is gone",
	"PersistentVolumeClaim shop/failing":    "Pending · ProvisioningFailed",
	"PersistentVolumeClaim shop/no-class":   "Pending · class fast not found",
	"PersistentVolumeClaim shop/by-hand":    "Pending",
	"PersistentVolumeClaim shop/awaited":    "Pending · WaitForFirstConsumer",
	"PersistentVolumeClaim shop/batch-data": "Pending · WaitForFirstConsumer",
	"PersistentVolume /pv-failed":           "Failed · VolumeFailedDelete",
	"PersistentVolume /pv-kept":             "Released · 100 GiB kept",
}

// without is the page's rows, some left out.
func without(rows map[string]string, names ...string) map[string]string {
	out := map[string]string{}
	for row, why := range rows {
		out[row] = why
	}
	for _, name := range names {
		delete(out, name)
	}
	return out
}

func TestTheStoragePageSaysWhichClaimsAndVolumesAreStuck(t *testing.T) {
	got := pageFrom(t, StorageGroup, storageKinds, storage(), anyone)
	if rows := details(got); !reflect.DeepEqual(rows, storageTrouble) {
		t.Errorf("rows: %v; want %v", rows, storageTrouble)
	}
	for _, row := range got.Trouble {
		if dated := row.Age != ""; dated == (row.Word == "lost") {
			t.Errorf("%s %s: age %q; want a date for all but the loss, which Kubernetes does not date", row.Kind, row.Name, row.Age)
		}
	}
	if tile := tileOf(t, got, claimsSlug); tile.Total != 11 || !reflect.DeepEqual(tile.Wrong, []WrongCount{{1, "lost", ClassBad}, {5, "pending", ClassWarn}}) {
		t.Errorf("claims: %+v", tile)
	}
	if tile := tileOf(t, got, "persistentvolumes"); tile.Total != 4 || !reflect.DeepEqual(tile.Wrong, []WrongCount{{1, "failed", ClassBad}, {1, "released", ClassWarn}}) {
		t.Errorf("volumes: %+v", tile)
	}
	if tile := tileOf(t, got, classesSlug); tile.Total != 2 || tile.Note != "later by default" {
		t.Errorf("classes: %+v", tile)
	}
	if got.Partial {
		t.Error("everything was read, and the page says it may hold more")
	}
}

func TestTheStorageTilesSayWhatIsBoundAndItsRoom(t *testing.T) {
	class := "now"
	sized := func(name, size string, phase corev1.PersistentVolumeClaimPhase) *corev1.PersistentVolumeClaim {
		out := claim("shop", name, phase, &class)
		if size != "" {
			out.Status.Capacity = list("storage", size)
		}
		return out
	}
	free := volume("pv-free", corev1.VolumeAvailable, corev1.PersistentVolumeReclaimRetain, "")
	for want, held := range map[string][]metav1.Object{
		"2 bound · 214 GiB": {sized("a", "200Gi", corev1.ClaimBound), sized("b", "14Gi", corev1.ClaimBound), sized("c", "50Gi", corev1.ClaimPending)},
		"1 bound":           {sized("a", "", corev1.ClaimBound)},
		"":                  {sized("a", "", corev1.ClaimPending)},
	} {
		got := pageFrom(t, StorageGroup, storageKinds, holding(map[string][]metav1.Object{claimsSlug: held,
			"persistentvolumes": {free, volume("pv", corev1.VolumeBound, corev1.PersistentVolumeReclaimRetain, "")}}), anyone)
		if note := tileOf(t, got, claimsSlug).Note; note != want {
			t.Errorf("claims: %q; want %q", note, want)
		}
		if note := tileOf(t, got, "persistentvolumes").Note; note != "1 bound" {
			t.Errorf("volumes: %q; want the one that is bound", note)
		}
	}
}

func TestPodsAndEventsAreReadOnlyForAClaimThatIsPending(t *testing.T) {
	held := storage()
	class := "now"
	held.held[claimsSlug] = []metav1.Object{claim("shop", "bound", corev1.ClaimBound, &class)}
	pageFrom(t, StorageGroup, storageKinds, held, anyone)
	if held.asked["pods"] || held.asked["events"] {
		t.Errorf("no claim is pending: asked %v", held.asked)
	}
}

// What the person may not read takes its own verdicts, and nobody is accused.
func TestAClaimIsNotAccusedOnWhatCouldNotBeRead(t *testing.T) {
	for _, tc := range []struct {
		refused string
		want    map[string]string
		partial bool
	}{
		// Nobody can be seen waiting.
		{"pods", without(storageTrouble, "PersistentVolumeClaim shop/awaited", "PersistentVolumeClaim shop/batch-data"), true},
		// Any claim may be one that waits for its first pod.
		{classesSlug, without(storageTrouble, "PersistentVolumeClaim shop/failing", "PersistentVolumeClaim shop/no-class"), true},
	} {
		if tc.refused == classesSlug {
			// Awaited, and why is not known.
			tc.want["PersistentVolumeClaim shop/awaited"], tc.want["PersistentVolumeClaim shop/batch-data"] = "Pending", "Pending"
		}
		got := pageFrom(t, StorageGroup, storageKinds, storage(), func(resource, _ string) bool { return resource != tc.refused })
		if rows := details(got); !reflect.DeepEqual(rows, tc.want) || got.Partial != tc.partial {
			t.Errorf("%s refused: %v, partial %v; want %v, %v", tc.refused, rows, got.Partial, tc.want, tc.partial)
		}
		said := map[string]string{"pods": "pods not read", classesSlug: "classes not read"}[tc.refused]
		if tile := tileOf(t, got, claimsSlug); tile.Unread != said {
			t.Errorf("%s refused: the claims say %q; want %q", tc.refused, tile.Unread, said)
		}
	}
	// Without the events the reason is missing, and not the claim.
	want := without(storageTrouble)
	want["PersistentVolumeClaim shop/failing"] = "Pending"
	if got := pageFrom(t, StorageGroup, storageKinds, storage(), func(resource, _ string) bool { return resource != "events" }); !reflect.DeepEqual(details(got), want) {
		t.Errorf("events refused: %v; want %v", details(got), want)
	}
	got := pageFrom(t, StorageGroup, storageKinds, storage(), func(string, string) bool { return false })
	for _, tile := range got.Tiles {
		if !refusedTile(t, got, tile.Slug) {
			t.Errorf("%s: total %d, error %v; want the refusal", tile.Slug, tile.Total, tile.Err)
		}
	}
	if !got.Partial || len(got.Trouble) != 0 {
		t.Errorf("nothing may be read: partial %v, rows %v", got.Partial, details(got))
	}
}
