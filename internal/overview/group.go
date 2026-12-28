package overview

import (
	"context"
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/thonicdev/kubetower/internal/access"
	"github.com/thonicdev/kubetower/internal/cluster"
	"github.com/thonicdev/kubetower/internal/resources"
)

// Group is what the page of one of the menu's headings holds: a tile per kind,
// and every object that is not in the state it should be in, worst first.
type Group struct {
	Collected time.Time
	Tiles     []GroupTile
	Trouble   []Trouble
	// Partial is a kind Trouble comes from that was not read, or that the person
	// may not list everywhere: there may be more than Trouble says.
	Partial bool
	Access  access.Visible
}

// GroupTile is one kind's reading. Err is a list that could not be read: the
// tile then has no figure, and is never read as zero.
type GroupTile struct {
	Slug  string
	Total int
	// More is a count that stopped at its bound: Total is what was counted.
	More bool
	// Wrong is what is wrong, counted by word, the worst and the most first.
	Wrong []WrongCount
	// Note is what is worth a word when nothing is wrong.
	Note string
	// Unread is a list the tile is also judged by, and that was not read or not
	// whole: there may be more wrong than Wrong says.
	Unread string
	Err    error
}

// WrongCount is how many objects of a kind share one word.
type WrongCount struct {
	Count int
	Word  string
	Class string
}

// GroupKind is one kind the page draws, and the question its list is reviewed
// with.
type GroupKind struct {
	Slug     string
	Question resources.Question
}

// WorkloadsGroup reads the page of the Workloads heading: the lists the
// cluster's page grades, graded by the same functions, and a count of every
// other kind. No metrics backend is asked, and no list takes another's tile
// with it, the pods' included.
func WorkloadsGroup(ctx context.Context, gate *access.Gate, client *cluster.Client, scope resources.Scope, kinds []GroupKind) (Group, error) {
	if client == nil || client.Clients == nil {
		return Group{}, fmt.Errorf("no client for this cluster")
	}
	r := resources.ReaderFor(gate, client)
	// One namespace is asked of the cluster; several are kept out of one list of
	// every namespace, rather than read one after the other.
	namespaces, namespace := scope.Chosen, ""
	if len(namespaces) == 1 {
		namespace = namespaces[0]
	}
	out := Group{Collected: time.Now(), Tiles: make([]GroupTile, len(kinds))}

	var (
		pods         []corev1.Pod
		deployments  []appsv1.Deployment
		statefulSets []appsv1.StatefulSet
		daemonSets   []appsv1.DaemonSet
		jobs         []batchv1.Job
		cronJobs     []batchv1.CronJob
		seen         = make([]access.Visible, len(kinds))
	)
	at := make(map[string]*GroupTile, len(kinds))
	tasks := make([]task, 0, len(kinds))
	for i, kind := range kinds {
		tile, visible := &out.Tiles[i], &seen[i]
		tile.Slug = kind.Slug
		at[kind.Slug] = tile
		var read func()
		switch kind.Slug {
		case "pods":
			read = func() { pods, *visible, tile.Err = listPods(ctx, r, namespace) }
		case "deployments":
			read = func() { deployments, *visible, tile.Err = listDeployments(ctx, r, namespace) }
		case "statefulsets":
			read = func() { statefulSets, *visible, tile.Err = listStatefulSets(ctx, r, namespace) }
		case "daemonsets":
			read = func() { daemonSets, *visible, tile.Err = listDaemonSets(ctx, r, namespace) }
		case "jobs":
			read = func() { jobs, *visible, tile.Err = listJobs(ctx, r, namespace) }
		case "cronjobs":
			read = func() { cronJobs, *visible, tile.Err = listCronJobs(ctx, r, namespace) }
		default:
			read = func() {
				tile.Total, tile.More, *visible, tile.Err = resources.CountObjects(ctx, r, kind.Question, scope)
			}
		}
		tasks = append(tasks, guard(&tile.Err, "the list of "+kind.Slug, read))
	}
	gather(tasks...)
	if len(namespaces) > 1 {
		pods = within(pods, namespaces, podNamespace)
		deployments = within(deployments, namespaces, func(d *appsv1.Deployment) string { return d.Namespace })
		statefulSets = within(statefulSets, namespaces, func(s *appsv1.StatefulSet) string { return s.Namespace })
		daemonSets = within(daemonSets, namespaces, func(d *appsv1.DaemonSet) string { return d.Namespace })
		jobs = within(jobs, namespaces, func(j *batchv1.Job) string { return j.Namespace })
		cronJobs = within(cronJobs, namespaces, func(c *batchv1.CronJob) string { return c.Namespace })
	}
	out.settle(ctx, r, scope, kinds, seen, map[string]int{
		"pods": len(pods), "deployments": len(deployments), "statefulsets": len(statefulSets),
		"daemonsets": len(daemonSets), "jobs": len(jobs),
	}, map[string]int{"cronjobs": len(cronJobs)})

	// answered runs fill for a kind that is on the page and was read.
	answered := func(slug string, fill func(*GroupTile)) {
		if tile := at[slug]; tile != nil && tile.Err == nil {
			fill(tile)
		}
	}
	answered("deployments", func(t *GroupTile) {
		found := deploymentTrouble(deployments, out.Collected)
		t.summed(deploymentSummary(deployments))
		out.Trouble = append(out.Trouble, found...)
	})
	answered("statefulsets", func(t *GroupTile) {
		found := statefulSetTrouble(statefulSets, pods, out.Collected)
		t.summed(statefulSetSummary(statefulSets))
		out.Trouble = append(out.Trouble, found...)
	})
	answered("daemonsets", func(t *GroupTile) {
		found := daemonSetTrouble(daemonSets, pods, out.Collected)
		t.summed(daemonSetSummary(daemonSets))
		out.Trouble = append(out.Trouble, found...)
	})
	answered("jobs", func(t *GroupTile) {
		found := jobTrouble(jobs, out.Collected)
		t.summed(jobSummary(jobs))
		out.Trouble = append(out.Trouble, found...)
	})
	answered("cronjobs", func(t *GroupTile) {
		t.summed(cronJobSummary(cronJobs))
	})
	answered("pods", func(t *GroupTile) {
		found := podTrouble(pods)
		t.Total, t.Wrong, t.Note = len(pods), byWord(found, podWord), podNote(pods)
		out.Trouble = withPodReasons(out.Trouble, pods, found)
	})
	sortTrouble(out.Trouble)
	return out, nil
}

// settle closes the reading. A list narrowed to nothing is a refusal where the
// person may list the kind in none of the namespaces shown, and never a zero.
// graded and others are how many of each whole list the page holds, by slug:
// graded where Trouble comes from it.
func (g *Group) settle(ctx context.Context, r resources.Reader, scope resources.Scope, kinds []GroupKind,
	seen []access.Visible, graded, others map[string]int) {
	tasks := make([]task, 0, len(kinds))
	for i, kind := range kinds {
		held, listed := graded[kind.Slug]
		if !listed {
			held, listed = others[kind.Slug]
		}
		tile := &g.Tiles[i]
		if !listed || held > 0 || tile.Err != nil || !seen[i].Narrowed {
			continue
		}
		tasks = append(tasks, guard(&tile.Err, "where "+kind.Slug+" may be listed", func() {
			_, _, tile.Err = resources.Listable(ctx, r, kind.Question, scope)
		}))
	}
	gather(tasks...)
	for i, kind := range kinds {
		g.Access = g.Access.Merge(seen[i])
		if _, ok := graded[kind.Slug]; ok && (g.Tiles[i].Err != nil || seen[i].Filtered()) {
			g.Partial = true
		}
	}
}

// within keeps the items of some namespaces. A new slice: the pods are shared
// with the other readers of the same list.
func within[T any](items []T, namespaces []string, namespaceOf func(*T) string) []T {
	kept := make([]T, 0, len(items))
	for i := range items {
		if slices.Contains(namespaces, namespaceOf(&items[i])) {
			kept = append(kept, items[i])
		}
	}
	return kept
}

// summed takes a kind's figures from the summary the cluster's page prints, so
// the two pages say the same count in the same words. What is said in gray there
// is no fault, and a note here.
func (t *GroupTile) summed(s KindSummary) {
	t.Total = s.Total
	if s.Class == ClassMuted {
		t.Note = s.Note
		return
	}
	if count := s.Total - s.Healthy; count > 0 {
		word := strings.TrimPrefix(s.Note, strconv.Itoa(count)+" ")
		t.Wrong = []WrongCount{{Count: count, Word: word, Class: s.Class}}
	}
}

// byWord groups rows by a word, the worst class first, then the most, then by
// the word, so two reads of the same cluster draw the same tile.
func byWord(rows []Trouble, word func(Trouble) string) []WrongCount {
	var out []WrongCount
	at := map[string]int{}
	for _, row := range rows {
		said := word(row)
		i, ok := at[said]
		if !ok {
			i = len(out)
			at[said] = i
			out = append(out, WrongCount{Word: said, Class: row.Class})
		}
		out[i].Count++
		if rank(row.Class) < rank(out[i].Class) {
			out[i].Class = row.Class
		}
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if ra, rb := rank(a.Class), rank(b.Class); ra != rb {
			return ra < rb
		}
		if a.Count != b.Count {
			return a.Count > b.Count
		}
		return a.Word < b.Word
	})
	return out
}

// podWord is a pod's status as a tile counts it. A status with no shorter word
// is said as the Pods list says it.
func podWord(row Trouble) string {
	switch row.Detail {
	case "CrashLoopBackOff", "Init:CrashLoopBackOff":
		return "crash looping"
	case string(corev1.PodPending):
		return "pending"
	case string(corev1.PodFailed):
		return "failed"
	case notReadyStatus:
		return "not ready"
	}
	return row.Detail
}

// podNote is how the pods that are well divide: running, and completed.
func podNote(pods []corev1.Pod) string {
	running, completed := 0, 0
	for i := range pods {
		switch {
		case !podHealthy(&pods[i]):
		case pods[i].Status.Phase == corev1.PodSucceeded:
			completed++
		default:
			running++
		}
	}
	switch {
	case running > 0 && completed > 0:
		return fmt.Sprintf("%d running · %d completed", running, completed)
	case completed > 0:
		return fmt.Sprintf("%d completed", completed)
	case running > 0:
		return fmt.Sprintf("%d running", running)
	}
	return ""
}

// withPodReasons folds the pods' rows into their workload's: a workload already
// listed says why its pods are down, and those pods have no row of their own. A
// pod whose workload is not listed, or that has none, keeps its row. The row
// takes the worse of the two grades: a pod that loops is as red folded as alone.
func withPodReasons(rows []Trouble, pods []corev1.Pod, found []Trouble) []Trouble {
	type key struct{ kind, namespace, name string }
	listed := make(map[key]int, len(rows))
	for i, row := range rows {
		listed[key{row.Kind, row.Namespace, row.Name}] = i
	}
	owners := make(map[key]key, len(pods))
	for i := range pods {
		if kind, name := workloadOf(&pods[i]); kind != "" {
			owners[key{"Pod", pods[i].Namespace, pods[i].Name}] = key{kind, pods[i].Namespace, name}
		}
	}
	worst := map[int]Trouble{}
	for _, pod := range found {
		i, ok := listed[owners[key{"Pod", pod.Namespace, pod.Name}]]
		if !ok {
			rows = append(rows, pod)
			continue
		}
		if held, ok := worst[i]; !ok || rank(pod.Class) < rank(held.Class) {
			worst[i] = pod
		}
	}
	for i, pod := range worst {
		if rank(pod.Class) < rank(rows[i].Class) {
			rows[i].Class = pod.Class
		}
		// A Job already says why it failed, and "not ready" repeats the count.
		if rows[i].Kind != "Job" && pod.Detail != notReadyStatus {
			rows[i].Detail += " · " + pod.Detail
		}
	}
	return rows
}

// workloadOf is the workload a pod belongs to. A Deployment is reached through
// its ReplicaSet's name, which is the Deployment's and the pod's template hash.
func workloadOf(pod *corev1.Pod) (kind, name string) {
	owner := metav1.GetControllerOf(pod)
	if owner == nil {
		return "", ""
	}
	if owner.Kind != "ReplicaSet" {
		return owner.Kind, owner.Name
	}
	suffix := "-" + pod.Labels[appsv1.DefaultDeploymentUniqueLabelKey]
	if len(suffix) > 1 && len(owner.Name) > len(suffix) && owner.Name[len(owner.Name)-len(suffix):] == suffix {
		return "Deployment", owner.Name[:len(owner.Name)-len(suffix)]
	}
	return owner.Kind, owner.Name
}
