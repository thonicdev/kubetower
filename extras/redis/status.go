package redis

import (
	"regexp"
	"sort"
	"strings"

	corev1 "k8s.io/api/core/v1"
)

// The health of a deployment, from its server pods' readiness. Sentinels are
// apart: they hold no keys.
const (
	healthHealthy  = "healthy"
	healthDegraded = "degraded"
	healthDown     = "down"
	// healthUnknown: what is behind a Service, or a pod behind it, could not
	// be read. Never folded into down.
	healthUnknown = "unknown"
)

// The state of one server pod.
const (
	stateReady    = "ready"
	stateNotReady = "notready"
	stateUnread   = "unknown"
)

// status is what a deployment's pods say about it, read with the inventory:
// no tunnel, no server asked.
type status struct {
	Health string
	// Ready and Total count the server pods, each once, however many
	// Services reach it.
	Ready int
	Total int
	// Engine is Redis or Valkey; EngineFrom says whether the pods' image
	// (`image`) or the Helm chart's name (`chart`) said it.
	Engine     string
	EngineFrom string
	// Version is the image tag's major.minor; several, when the pods run
	// different ones (a rolling upgrade), joined by " / ".
	Version string
	// Image is the first server pod's server image, as its spec names it.
	Image string
	// Primary is the primary's pod, when one member is the primary and runs
	// one pod.
	Primary string
	Nodes   []podNode
}

// podNode is one server pod, for the topology.
type podNode struct {
	Name  string
	Role  string
	State string
}

func statusOf(group []*node, chart string) status {
	var out status
	byName := map[string]*podNode{}
	objects := map[string]*corev1.Pod{}
	unreadSlices := false
	for _, n := range group {
		if n.m.Sentinel {
			continue
		}
		if len(n.m.Backend.Pods) == 0 && !n.m.Backend.Endpointless {
			unreadSlices = true
		}
		role := ""
		if n.m.Role == rolePrimary || n.m.Role == roleReplica {
			role = n.m.Role
		}
		if role == rolePrimary && len(n.m.Backend.Pods) == 1 {
			out.Primary = n.m.Backend.Pods[0]
		}
		for _, name := range n.m.Backend.Pods {
			p, ok := byName[name]
			if !ok {
				p = &podNode{Name: name, State: stateUnread}
				byName[name] = p
			}
			if p.Role == "" {
				p.Role = role
			}
			if pod := n.found[name]; pod != nil {
				objects[name] = pod
				if podReady(pod) {
					p.State = stateReady
				} else {
					p.State = stateNotReady
				}
			}
		}
	}

	unread := false
	for _, p := range byName {
		out.Nodes = append(out.Nodes, *p)
		switch p.State {
		case stateReady:
			out.Ready++
		case stateUnread:
			unread = true
		}
	}
	out.Total = len(out.Nodes)
	sort.Slice(out.Nodes, func(i, j int) bool {
		a, b := out.Nodes[i], out.Nodes[j]
		if (a.Role == rolePrimary) != (b.Role == rolePrimary) {
			return a.Role == rolePrimary
		}
		return a.Name < b.Name
	})

	switch {
	case unreadSlices || unread:
		out.Health = healthUnknown
	case out.Total == 0 || out.Ready == 0:
		out.Health = healthDown
	case out.Ready < out.Total:
		out.Health = healthDegraded
	default:
		out.Health = healthHealthy
	}

	names := make([]string, 0, len(objects))
	for name := range objects {
		names = append(names, name)
	}
	sort.Strings(names)
	var versions []string
	for _, name := range names {
		image, engine, module := serverImage(objects[name])
		if image == "" {
			continue
		}
		if out.Image == "" {
			out.Image, out.Engine, out.EngineFrom = image, engine, "image"
		}
		if module {
			// A module image's tag is the module's version, not the server's.
			continue
		}
		if v := imageVersion(image); v != "" && !contains(versions, v) {
			versions = append(versions, v)
		}
	}
	sort.Strings(versions)
	out.Version = strings.Join(versions, " / ")
	if out.Engine == "" {
		switch name := chartName(chart); {
		case strings.HasPrefix(name, "valkey"):
			out.Engine, out.EngineFrom = "Valkey", "chart"
		case strings.HasPrefix(name, "redis"):
			out.Engine, out.EngineFrom = "Redis", "chart"
		}
	}
	return out
}

// serverImage is the image of the pod's first container that runs a Redis or
// a Valkey server, the engine it names, and whether it is one of Redis's
// module images, whose tag is the module's version.
func serverImage(pod *corev1.Pod) (string, string, bool) {
	for _, c := range pod.Spec.Containers {
		segment, ok := redisImage(c.Image)
		if !ok {
			continue
		}
		if strings.Contains(segment, "valkey") {
			return c.Image, "Valkey", false
		}
		return c.Image, "Redis", moduleImages[segment]
	}
	return "", "", false
}

// The major is one or two digits: a date tag (`20240101`) is not a version.
var versionTag = regexp.MustCompile(`^v?(\d{1,2})(?:\.(\d+))?(?:[^\d]|$)`)

// imageVersion is an image tag's major.minor (`7.4.2-alpine` → `7.4`), its
// major alone when that is all it says (`8-alpine` → `8`), or empty: no tag, a
// digest only, or a tag that is not a version (`latest`).
func imageVersion(image string) string {
	if at := strings.IndexByte(image, '@'); at >= 0 {
		image = image[:at]
	}
	last := image[strings.LastIndexByte(image, '/')+1:]
	colon := strings.IndexByte(last, ':')
	if colon < 0 {
		return ""
	}
	m := versionTag.FindStringSubmatch(last[colon+1:])
	if m == nil {
		return ""
	}
	if m[2] == "" {
		return m[1]
	}
	return m[1] + "." + m[2]
}
