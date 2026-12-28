package overview

import (
	"context"
	"fmt"
	"slices"

	corev1 "k8s.io/api/core/v1"
	storagev1 "k8s.io/api/storage/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/thonicdev/kubetower/internal/access"
	"github.com/thonicdev/kubetower/internal/cluster"
	"github.com/thonicdev/kubetower/internal/resources"
)

const claimsSlug, volumesSlug, classesSlug = "persistentvolumeclaims", "persistentvolumes", "storageclasses"

// StorageGroup reads the page of the menu's Storage heading: the claims that are
// lost or still wait, and the volumes that failed or were released and kept. The
// pods and the events are read only where a claim is pending: they say whether
// anything waits for it, and why it is not bound.
func StorageGroup(ctx context.Context, gate *access.Gate, client *cluster.Client, scope resources.Scope, kinds []GroupKind) (Group, error) {
	var (
		claims  []corev1.PersistentVolumeClaim
		volumes []corev1.PersistentVolume
		classes []storagev1.StorageClass
	)
	namespace := ""
	g, err := readGroup(ctx, gate, client, scope, kinds, func(r resources.Reader, ns string) map[string]groupList {
		namespace = ns
		return map[string]groupList{
			claimsSlug: shown(&claims, scope, func(p *corev1.PersistentVolumeClaim) string { return p.Namespace },
				func() ([]corev1.PersistentVolumeClaim, access.Visible, error) {
					return resources.Listed(ctx, r, resources.InNamespace("", "v1", claimsSlug, ns), all(),
						r.Clients.CoreV1().PersistentVolumeClaims(ns).List,
						func(l *corev1.PersistentVolumeClaimList) []corev1.PersistentVolumeClaim { return l.Items })
				}),
			volumesSlug: shown(&volumes, scope, nil,
				func() ([]corev1.PersistentVolume, access.Visible, error) {
					return resources.Listed(ctx, r, resources.ClusterScoped("", "v1", volumesSlug), all(),
						r.Clients.CoreV1().PersistentVolumes().List,
						func(l *corev1.PersistentVolumeList) []corev1.PersistentVolume { return l.Items })
				}),
			classesSlug: shown(&classes, scope, nil,
				func() ([]storagev1.StorageClass, access.Visible, error) {
					return resources.Listed(ctx, r, resources.ClusterScoped("storage.k8s.io", "v1", classesSlug), all(),
						r.Clients.StorageV1().StorageClasses().List,
						func(l *storagev1.StorageClassList) []storagev1.StorageClass { return l.Items })
				}),
		}
	})
	if err != nil {
		return Group{}, err
	}

	g.answered(claimsSlug, func(t *GroupTile) []Trouble {
		found, unread := g.claimTrouble(ctx, namespace, claims, volumes, classes)
		t.Total, t.Wrong, t.Unread, t.Note = len(claims), byWord(found, rowWord), unread, claimNote(claims)
		return found
	})
	g.answered(volumesSlug, func(t *GroupTile) []Trouble {
		var found []Trouble
		for i := range volumes {
			if row, wrong := volumeTrouble(&volumes[i]); wrong {
				since := row.Since
				found = append(found, dated(row, since, g.Collected))
			}
		}
		t.Total, t.Wrong = len(volumes), byWord(found, rowWord)
		bound := 0
		for i := range volumes {
			if volumes[i].Status.Phase == corev1.VolumeBound {
				bound++
			}
		}
		if bound > 0 {
			t.Note = fmt.Sprintf("%d bound", bound)
		}
		return found
	})
	g.answered(classesSlug, func(t *GroupTile) []Trouble {
		t.Total = len(classes)
		if byDefault := resources.DefaultStorageClass(classes); byDefault != nil {
			t.Note = byDefault.Name + " by default"
		}
		return nil
	})
	return g.done(), nil
}

// claimNote is how many claims have their volume, and the room those give.
func claimNote(claims []corev1.PersistentVolumeClaim) string {
	bound, room := 0, int64(0)
	for i := range claims {
		if claims[i].Status.Phase == corev1.ClaimBound {
			size := claims[i].Status.Capacity[corev1.ResourceStorage]
			bound, room = bound+1, room+size.Value()
		}
	}
	switch {
	case bound == 0:
		return ""
	case room == 0:
		return fmt.Sprintf("%d bound", bound)
	}
	return fmt.Sprintf("%d bound · %s", bound, formatBytes(room))
}

// claimKey names a claim, and the claim a pod mounts.
type claimKey struct{ namespace, name string }

// claimTrouble is the claims that lost their volume, and those pending that
// something waits for. unread is what kept one of them from being judged.
func (g *groupReading) claimTrouble(ctx context.Context, namespace string, claims []corev1.PersistentVolumeClaim,
	volumes []corev1.PersistentVolume, classes []storagev1.StorageClass) (out []Trouble, unread string) {
	var pending []*corev1.PersistentVolumeClaim
	for i := range claims {
		switch p := &claims[i]; p.Status.Phase {
		case corev1.ClaimLost:
			// Kubernetes keeps no date of the loss.
			out = append(out, Trouble{Kind: "PersistentVolumeClaim", Namespace: p.Namespace, Name: p.Name,
				Word: "lost", Detail: "Lost · its volume is gone", Class: ClassBad})
		case corev1.ClaimPending:
			pending = append(pending, p)
		}
	}
	if len(pending) == 0 {
		return out, ""
	}

	var (
		pods            []corev1.Pod
		events          []corev1.Event
		podsSeen        access.Visible
		podErr, eventEr error
	)
	gather(
		guard(&podErr, "the pods that wait for a claim", func() { pods, podsSeen, podErr = listPods(ctx, g.r, namespace) }),
		// Without the events a pending claim is still one, with no reason of its own.
		guard(&eventEr, "the events of the claims", func() {
			options := all()
			options.FieldSelector = "involvedObject.kind=PersistentVolumeClaim,type=Warning"
			events, _, eventEr = resources.Listed(ctx, g.r, resources.InNamespace("", "v1", "events", namespace), options,
				g.r.Clients.CoreV1().Events(namespace).List, func(l *corev1.EventList) []corev1.Event { return l.Items })
		}),
	)
	awaited, podsIn := map[claimKey]bool{}, map[string]bool{}
	for i := range pods {
		podsIn[pods[i].Namespace] = true
		if pods[i].Status.Phase != corev1.PodPending {
			continue
		}
		for _, volume := range pods[i].Spec.Volumes {
			switch {
			case volume.PersistentVolumeClaim != nil:
				awaited[claimKey{pods[i].Namespace, volume.PersistentVolumeClaim.ClaimName}] = true
			case volume.Ephemeral != nil:
				awaited[claimKey{pods[i].Namespace, pods[i].Name + "-" + volume.Name}] = true
			}
		}
	}
	reasons := claimReasons(events)

	for _, p := range pending {
		of := claimKey{p.Namespace, p.Name}
		why, waitsForPod := g.unbound(p, volumes, classes)
		if waitsForPod && !awaited[of] {
			// Nobody asked for it yet, or nobody could be seen asking.
			if podErr != nil || (podsSeen.Filtered() && !podsIn[p.Namespace]) {
				g.Partial, unread = true, "pods not read"
			}
			continue
		}
		if why == "" {
			why = reasons[of]
		}
		if why == "" && waitsForPod && !g.unread(classesSlug) {
			why = string(storagev1.VolumeBindingWaitForFirstConsumer)
		}
		row := Trouble{Kind: "PersistentVolumeClaim", Namespace: p.Namespace, Name: p.Name, Word: "pending", Detail: "Pending", Class: ClassWarn}
		if why != "" {
			row.Detail += " · " + why
		}
		// A claim is created pending, so it has been since then.
		out = append(out, dated(row, p.CreationTimestamp.Time, g.Collected))
	}
	switch {
	case g.unread(classesSlug):
		unread = "classes not read"
	case g.unread(volumesSlug) && slices.ContainsFunc(pending, func(p *corev1.PersistentVolumeClaim) bool { return p.Spec.VolumeName != "" }):
		unread = "volumes not read"
	}
	return out, unread
}

// unbound is what the volumes and the classes say of a pending claim: why it
// cannot be bound, and whether it only waits for its first pod. Where the classes
// could not be read it may be waiting for one, and is not accused. One that names
// its volume waits for that volume and never for a pod, whatever its class says.
func (g *groupReading) unbound(p *corev1.PersistentVolumeClaim, volumes []corev1.PersistentVolume, classes []storagev1.StorageClass) (why string, waitsForPod bool) {
	if p.Spec.VolumeName != "" {
		if g.unread(volumesSlug) {
			return "", false
		}
		return unfit(p, volumes), false
	}
	_, beta := p.Annotations[corev1.BetaStorageClassAnnotation]
	asked := classOf(p.Annotations, p.Spec.StorageClassName)
	named := beta || p.Spec.StorageClassName != nil
	if named && asked == "" {
		// Bound by hand, to a volume that is not there.
		return "", false
	}
	if g.unread(classesSlug) {
		return "", true
	}
	class := resources.DefaultStorageClass(classes)
	if named {
		class = nil
		for i := range classes {
			if classes[i].Name == asked {
				class = &classes[i]
			}
		}
		if class == nil {
			return "class " + asked + " not found", false
		}
	}
	if class == nil {
		return "no default class", false
	}
	return "", class.VolumeBindingMode != nil && *class.VolumeBindingMode == storagev1.VolumeBindingWaitForFirstConsumer
}

// unfit is why the volume a claim names cannot be its own, by the checks of the
// controller that binds them; empty where nothing stands in the way.
func unfit(p *corev1.PersistentVolumeClaim, volumes []corev1.PersistentVolume) string {
	name := "volume " + p.Spec.VolumeName
	i := slices.IndexFunc(volumes, func(v corev1.PersistentVolume) bool { return v.Name == p.Spec.VolumeName })
	if i < 0 {
		return name + " not found"
	}
	v := &volumes[i]
	if v.DeletionTimestamp != nil {
		return name + " is being deleted"
	}
	if of := v.Spec.ClaimRef; of != nil {
		// A claim made again under the same name is another one.
		if of.Namespace != p.Namespace || of.Name != p.Name || (of.UID != "" && of.UID != p.UID) {
			return name + " is kept for another claim"
		}
	}
	asked, size := p.Spec.Resources.Requests[corev1.ResourceStorage], v.Spec.Capacity[corev1.ResourceStorage]
	switch {
	case size.Cmp(asked) < 0:
		return name + " is too small"
	case classOf(p.Annotations, p.Spec.StorageClassName) != classOf(v.Annotations, &v.Spec.StorageClassName):
		return name + " is of another class"
	case modeOf(p.Spec.VolumeMode) != modeOf(v.Spec.VolumeMode):
		return name + " has another volume mode"
	case slices.ContainsFunc(p.Spec.AccessModes, func(mode corev1.PersistentVolumeAccessMode) bool { return !slices.Contains(v.Spec.AccessModes, mode) }):
		return name + " lacks an access mode"
	}
	return ""
}

// classOf is the class of a claim or a volume, the beta annotation first as the
// controller reads it.
func classOf(annotations map[string]string, class *string) string {
	if beta, ok := annotations[corev1.BetaStorageClassAnnotation]; ok {
		return beta
	}
	if class == nil {
		return ""
	}
	return *class
}

func modeOf(mode *corev1.PersistentVolumeMode) corev1.PersistentVolumeMode {
	if mode == nil {
		return corev1.PersistentVolumeFilesystem
	}
	return *mode
}

// claimReasons is the newest warning of each claim, in one word.
func claimReasons(events []corev1.Event) map[claimKey]string {
	out, newest := map[claimKey]string{}, map[claimKey]metav1.Time{}
	for i := range events {
		e := &events[i]
		if e.InvolvedObject.Kind != "PersistentVolumeClaim" || e.Type != corev1.EventTypeWarning {
			continue
		}
		at := e.LastTimestamp
		if at.IsZero() {
			at = metav1.Time{Time: e.EventTime.Time}
		}
		of := claimKey{e.InvolvedObject.Namespace, e.InvolvedObject.Name}
		if held, seen := newest[of]; !seen || held.Before(&at) {
			out[of], newest[of] = e.Reason, at
		}
	}
	return out
}

// volumeTrouble is a volume that failed, or that was released and is kept: its
// data is there, and no claim can have it. One that is about to be deleted is
// doing what it was asked.
func volumeTrouble(p *corev1.PersistentVolume) (Trouble, bool) {
	row := Trouble{Kind: "PersistentVolume", Name: p.Name}
	if p.Status.LastPhaseTransitionTime != nil {
		row.Since = p.Status.LastPhaseTransitionTime.Time
	}
	switch {
	case p.Status.Phase == corev1.VolumeFailed:
		row.Word, row.Detail, row.Class = "failed", "Failed", ClassBad
		if p.Status.Reason != "" {
			row.Detail += " · " + p.Status.Reason
		}
	case p.Status.Phase == corev1.VolumeReleased && p.Spec.PersistentVolumeReclaimPolicy == corev1.PersistentVolumeReclaimRetain:
		row.Word, row.Detail, row.Class = "released", "Released", ClassWarn
		if size, ok := p.Spec.Capacity[corev1.ResourceStorage]; ok {
			row.Detail += " · " + formatBytes(size.Value()) + " kept"
		}
	default:
		return Trouble{}, false
	}
	return row, true
}
