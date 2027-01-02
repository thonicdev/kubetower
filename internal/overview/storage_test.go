package overview

import (
	"reflect"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	storagev1 "k8s.io/api/storage/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"

	"github.com/thonicdev/kubetower/internal/resources"
)

// The page of the Storage heading.

var storageKinds = []GroupKind{
	{Slug: claimsSlug, Question: resources.InNamespace("", "v1", claimsSlug, "")},
	{Slug: volumesSlug, Question: resources.ClusterScoped("", "v1", volumesSlug)},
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
		volumesSlug: {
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
	if tile := tileOf(t, got, volumesSlug); tile.Total != 4 || !reflect.DeepEqual(tile.Wrong, []WrongCount{{1, "failed", ClassBad}, {1, "released", ClassWarn}}) {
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
			volumesSlug: {free, volume("pv", corev1.VolumeBound, corev1.PersistentVolumeReclaimRetain, "")}}), anyone)
		if note := tileOf(t, got, claimsSlug).Note; note != want {
			t.Errorf("claims: %q; want %q", note, want)
		}
		if note := tileOf(t, got, volumesSlug).Note; note != "1 bound" {
			t.Errorf("volumes: %q; want the one that is bound", note)
		}
	}
}

// The class of each waits for a first pod, and no pod is there: only the volume
// that was named says why the claim is stuck.
func TestAClaimThatNamesItsVolumeSaysWhatIsWrongWithThatVolume(t *testing.T) {
	later, block, files := "later", corev1.PersistentVolumeBlock, corev1.PersistentVolumeFilesystem
	var claims, volumes []metav1.Object
	pair := func(name string, change func(*corev1.PersistentVolumeClaim, *corev1.PersistentVolume)) {
		p, v := claim("shop", name, corev1.ClaimPending, &later), volume("pv-"+name, corev1.VolumeAvailable, corev1.PersistentVolumeReclaimRetain, "")
		p.UID, p.Spec.VolumeName, p.Spec.Resources.Requests = "now", v.Name, list("storage", "100Gi")
		p.Spec.AccessModes = []corev1.PersistentVolumeAccessMode{corev1.ReadWriteOnce}
		v.Spec.StorageClassName, v.Spec.AccessModes = later, p.Spec.AccessModes
		change(p, v)
		claims, volumes = append(claims, p), append(volumes, v)
	}
	kept := func(namespace, name, uid string) *corev1.ObjectReference {
		return &corev1.ObjectReference{Namespace: namespace, Name: name, UID: types.UID(uid)}
	}
	pair("absent", func(p *corev1.PersistentVolumeClaim, _ *corev1.PersistentVolume) { p.Spec.VolumeName = "pv-gone" })
	pair("taken", func(_ *corev1.PersistentVolumeClaim, v *corev1.PersistentVolume) {
		v.Spec.ClaimRef = kept("shop", "other", "")
	})
	pair("again", func(_ *corev1.PersistentVolumeClaim, v *corev1.PersistentVolume) {
		v.Spec.ClaimRef = kept("shop", "again", "before")
	})
	pair("elsewhere", func(_ *corev1.PersistentVolumeClaim, v *corev1.PersistentVolume) {
		v.Spec.ClaimRef = kept("billing", "elsewhere", "")
	})
	pair("going", func(_ *corev1.PersistentVolumeClaim, v *corev1.PersistentVolume) {
		at := metav1.Now()
		v.DeletionTimestamp, v.Finalizers = &at, []string{"kubernetes.io/pv-protection"}
	})
	// The annotation is read before the field, on both sides.
	pair("beta", func(p *corev1.PersistentVolumeClaim, _ *corev1.PersistentVolume) {
		p.Annotations = map[string]string{corev1.BetaStorageClassAnnotation: "now"}
	})
	// No mode is the mode of a file system.
	pair("no-mode", func(p *corev1.PersistentVolumeClaim, _ *corev1.PersistentVolume) { p.Spec.VolumeMode = &files })
	pair("small", func(_ *corev1.PersistentVolumeClaim, v *corev1.PersistentVolume) {
		v.Spec.Capacity = list("storage", "99Gi")
	})
	pair("class", func(_ *corev1.PersistentVolumeClaim, v *corev1.PersistentVolume) { v.Spec.StorageClassName = "now" })
	pair("mode", func(_ *corev1.PersistentVolumeClaim, v *corev1.PersistentVolume) { v.Spec.VolumeMode = &block })
	pair("access", func(p *corev1.PersistentVolumeClaim, _ *corev1.PersistentVolume) {
		p.Spec.AccessModes = []corev1.PersistentVolumeAccessMode{corev1.ReadWriteMany}
	})
	pair("fits", func(_ *corev1.PersistentVolumeClaim, v *corev1.PersistentVolume) {
		v.Spec.ClaimRef = kept("shop", "fits", "")
	})
	held := func() *apiLists {
		return holding(map[string][]metav1.Object{claimsSlug: claims, volumesSlug: volumes,
			classesSlug: {storageClassOf("later", storagev1.VolumeBindingWaitForFirstConsumer, true)}})
	}
	want := map[string]string{}
	for name, why := range map[string]string{
		"absent": " · volume pv-gone not found", "taken": " · volume pv-taken is kept for another claim", "again": " · volume pv-again is kept for another claim",
		"small": " · volume pv-small is too small", "class": " · volume pv-class is of another class", "mode": " · volume pv-mode has another volume mode",
		"access": " · volume pv-access lacks an access mode", "fits": "",
		"elsewhere": " · volume pv-elsewhere is kept for another claim", "going": " · volume pv-going is being deleted",
		"beta": " · volume pv-beta is of another class", "no-mode": "",
	} {
		want["PersistentVolumeClaim shop/"+name] = "Pending" + why
	}
	if rows := details(pageFrom(t, StorageGroup, storageKinds, held(), anyone)); !reflect.DeepEqual(rows, want) {
		t.Errorf("rows: %v; want %v", rows, want)
	}
	// The volumes are not to be read: the claims are stuck, and why is not known.
	for row := range want {
		want[row] = "Pending"
	}
	refused := pageFrom(t, StorageGroup, storageKinds, held(), func(resource, _ string) bool { return resource != volumesSlug })
	if rows := details(refused); !reflect.DeepEqual(rows, want) {
		t.Errorf("volumes refused: %v; want %v", rows, want)
	}
	if tile := tileOf(t, refused, claimsSlug); tile.Unread != "volumes not read" {
		t.Errorf("volumes refused: the claims' tile says %q was not read", tile.Unread)
	}
}

func TestAPendingClaimIsJudgedByTheClassItGets(t *testing.T) {
	later, none := "later", ""
	annotated := func(name, beta string, class *string) *corev1.PersistentVolumeClaim {
		out := claim("shop", name, corev1.ClaimPending, class)
		out.Annotations = map[string]string{corev1.BetaStorageClassAnnotation: beta}
		return out
	}
	got := pageFrom(t, StorageGroup, storageKinds, holding(map[string][]metav1.Object{
		claimsSlug: {
			claim("shop", "no-default", corev1.ClaimPending, nil),
			annotated("beta-gone", "old", &later),
			annotated("beta-waits", "later", &none),
			annotated("beta-by-hand", "", &later),
		},
		classesSlug: {storageClassOf("later", storagev1.VolumeBindingWaitForFirstConsumer, false)},
	}), anyone)
	want := map[string]string{
		"PersistentVolumeClaim shop/no-default":   "Pending · no default class",
		"PersistentVolumeClaim shop/beta-gone":    "Pending · class old not found",
		"PersistentVolumeClaim shop/beta-by-hand": "Pending",
	}
	if rows := details(got); !reflect.DeepEqual(rows, want) {
		t.Errorf("rows: %v; want %v", rows, want)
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

// A list of pods that fails is not a list where nobody waits.
func TestAClaimLeftOutForPodsThatFailedIsSaid(t *testing.T) {
	held := storage()
	held.failing = "pods"
	got := pageFrom(t, StorageGroup, storageKinds, held, anyone)
	want := without(storageTrouble, "PersistentVolumeClaim shop/awaited", "PersistentVolumeClaim shop/batch-data")
	if rows := details(got); !reflect.DeepEqual(rows, want) || !got.Partial {
		t.Errorf("%v, partial %v; want %v, and that there may be more", rows, got.Partial, want)
	}
	if tile := tileOf(t, got, claimsSlug); tile.Unread != "pods not read" {
		t.Errorf("the claims say %q; want that the pods were not read", tile.Unread)
	}
}

// An event of the newer API has no last time, only the one it was made at.
func TestTheReasonOfAClaimIsItsNewestWarning(t *testing.T) {
	made := func(reason string, ago time.Duration) corev1.Event {
		out := *warned("shop", "failing", reason, 0)
		out.LastTimestamp, out.EventTime = metav1.Time{}, metav1.NewMicroTime(time.Now().Add(-ago))
		return out
	}
	last := *warned("shop", "failing", "Between", time.Hour)
	newest, oldest := made("Newest", time.Minute), made("Oldest", 2*time.Hour)
	for _, events := range [][]corev1.Event{{newest, last, oldest}, {oldest, last, newest}, {last, newest, oldest}} {
		if got := claimReasons(events)[claimKey{"shop", "failing"}]; got != "Newest" {
			t.Errorf("%q; want the newest, whatever their order", got)
		}
	}
}
