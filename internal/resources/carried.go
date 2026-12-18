package resources

import (
	appsv1 "k8s.io/api/apps/v1"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	discoveryv1 "k8s.io/api/discovery/v1"
	networkingv1 "k8s.io/api/networking/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// carried is what the box searches on an object beyond what its row shows
// (#491): every address it has and every image it runs, read from the object
// rather than from a cell, so a capped cell, a hidden registry or an address
// no column draws is still found.
type carried struct {
	// addressed is true for a kind that has addresses (pods, nodes, services,
	// ingresses, Endpoints, EndpointSlices), even when this object has none yet:
	// on such a kind an address typed in the box is compared to addresses
	// only. On any other kind it is searched as words, as before.
	addressed bool
	// addresses as the API wrote them; parsed when an address is searched.
	addresses []string
	// images is every container's full reference, registry included, init
	// containers included.
	images []string
	// running is, for a pod, the image each container runs as its status
	// writes it (`imageID`). Compared only with a box that reads as a digest
	// (digestOf): its 64 hexadecimal characters, drawn nowhere, would
	// otherwise match most short words.
	running []string
}

// carriedBy reads what an object carries. A kind it does not know carries
// nothing, and its rows are searched as they were before.
func carriedBy(object metav1.Object) carried {
	switch o := object.(type) {
	case *corev1.Pod:
		return carried{addressed: true, addresses: podAddresses(o), images: podImages(&o.Spec), running: runningImages(o)}
	case *corev1.Node:
		return carried{addressed: true, addresses: nodeAddresses(o)}
	case *corev1.Service:
		return carried{addressed: true, addresses: serviceAddresses(o)}
	case *networkingv1.Ingress:
		return carried{addressed: true, addresses: publishedAddresses(o)}
	case *corev1.Endpoints:
		return carried{addressed: true, addresses: endpointsAddresses(o)}
	case *discoveryv1.EndpointSlice:
		return carried{addressed: true, addresses: sliceAddresses(o)}
	case *appsv1.Deployment:
		return carried{images: podImages(&o.Spec.Template.Spec)}
	case *appsv1.StatefulSet:
		return carried{images: podImages(&o.Spec.Template.Spec)}
	case *appsv1.DaemonSet:
		return carried{images: podImages(&o.Spec.Template.Spec)}
	case *appsv1.ReplicaSet:
		return carried{images: podImages(&o.Spec.Template.Spec)}
	case *corev1.ReplicationController:
		if o.Spec.Template == nil {
			return carried{}
		}
		return carried{images: podImages(&o.Spec.Template.Spec)}
	case *batchv1.Job:
		return carried{images: podImages(&o.Spec.Template.Spec)}
	case *batchv1.CronJob:
		return carried{images: podImages(&o.Spec.JobTemplate.Spec.Template.Spec)}
	}
	return carried{}
}

// podImages is every image a pod spec runs: init containers, containers and
// ephemeral ones, in full.
func podImages(spec *corev1.PodSpec) []string {
	images := make([]string, 0, len(spec.InitContainers)+len(spec.Containers)+len(spec.EphemeralContainers))
	for _, c := range spec.InitContainers {
		images = append(images, c.Image)
	}
	for _, c := range spec.Containers {
		images = append(images, c.Image)
	}
	for _, c := range spec.EphemeralContainers {
		images = append(images, c.Image)
	}
	return images
}

// runningImages is the image each of a pod's containers runs, as its status
// writes it (`imageID`): the digest the node pulled, which a spec naming a tag
// does not carry.
func runningImages(p *corev1.Pod) []string {
	var images []string
	for _, statuses := range [][]corev1.ContainerStatus{
		p.Status.InitContainerStatuses, p.Status.ContainerStatuses, p.Status.EphemeralContainerStatuses,
	} {
		for _, s := range statuses {
			if s.ImageID != "" {
				images = append(images, s.ImageID)
			}
		}
	}
	return images
}

// podAddresses is every address of a pod: each family's, and the legacy
// single field in case only it is set. A finished pod has none: the network
// released them and may have given them to a live pod, which alone is found by
// them (the IP column draws the same pod with no address).
func podAddresses(p *corev1.Pod) []string {
	if p.Status.Phase == corev1.PodSucceeded || p.Status.Phase == corev1.PodFailed {
		return nil
	}
	addresses := make([]string, 0, len(p.Status.PodIPs)+1)
	for _, ip := range p.Status.PodIPs {
		addresses = append(addresses, ip.IP)
	}
	return append(addresses, p.Status.PodIP)
}

// nodeAddresses is a node's internal and external addresses. Its hostname and
// DNS names are not addresses.
func nodeAddresses(n *corev1.Node) []string {
	addresses := make([]string, 0, len(n.Status.Addresses))
	for _, a := range n.Status.Addresses {
		if a.Type == corev1.NodeInternalIP || a.Type == corev1.NodeExternalIP {
			addresses = append(addresses, a.Address)
		}
	}
	return addresses
}

// serviceAddresses is every cluster address (each family's), every external
// one, and what a load balancer was given.
func serviceAddresses(s *corev1.Service) []string {
	addresses := make([]string, 0, len(s.Spec.ClusterIPs)+len(s.Spec.ExternalIPs)+len(s.Status.LoadBalancer.Ingress)+1)
	addresses = append(addresses, s.Spec.ClusterIP)
	addresses = append(addresses, s.Spec.ClusterIPs...)
	addresses = append(addresses, s.Spec.ExternalIPs...)
	for _, in := range s.Status.LoadBalancer.Ingress {
		addresses = append(addresses, in.IP)
	}
	return addresses
}

// publishedAddresses is what the ingress controller published for it.
func publishedAddresses(i *networkingv1.Ingress) []string {
	addresses := make([]string, 0, len(i.Status.LoadBalancer.Ingress))
	for _, in := range i.Status.LoadBalancer.Ingress {
		addresses = append(addresses, in.IP)
	}
	return addresses
}

// endpointsAddresses is every address of every subset, ready or not.
func endpointsAddresses(e *corev1.Endpoints) []string {
	var addresses []string
	for _, s := range e.Subsets {
		for _, a := range s.Addresses {
			addresses = append(addresses, a.IP)
		}
		for _, a := range s.NotReadyAddresses {
			addresses = append(addresses, a.IP)
		}
	}
	return addresses
}

// sliceAddresses is every address of every endpoint in the slice. An FQDN
// slice's names are not addresses and never match one.
func sliceAddresses(s *discoveryv1.EndpointSlice) []string {
	var addresses []string
	for _, e := range s.Endpoints {
		addresses = append(addresses, e.Addresses...)
	}
	return addresses
}
