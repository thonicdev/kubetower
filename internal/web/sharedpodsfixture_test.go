package web

import "time"

type obj = map[string]any

// sharedPodsFixture is a small cluster whose pods use every field the four
// extras of a round read (podFields), each where it changes an answer.
func sharedPodsFixture(now time.Time) map[string][]any {
	ago := func(d time.Duration) string { return now.Add(-d).Format(time.RFC3339) }
	owned := func(kind, name string) []any {
		return []any{obj{"apiVersion": "apps/v1", "kind": kind, "name": name, "uid": "u-" + name, "controller": true}}
	}
	res := func(cpu, memory string) obj {
		return obj{"requests": obj{"cpu": cpu, "memory": memory, "ephemeral-storage": "1Gi"}, "limits": obj{"cpu": cpu, "memory": memory, "ephemeral-storage": "2Gi"}}
	}
	container := func(name string, resources obj) obj {
		return obj{"name": name, "image": "registry.example.com/" + name, "resources": resources,
			"ports": []any{obj{"name": "http", "containerPort": 8080, "protocol": "TCP"}}}
	}
	running := func(name string) obj {
		return obj{"name": name, "ready": true, "restartCount": 0, "state": obj{"running": obj{"startedAt": ago(50 * time.Hour)}}, "lastState": obj{}}
	}
	pod := func(name string, spec, status obj, metadata obj) any {
		m := obj{"name": name, "namespace": "shop", "uid": "u-" + name, "creationTimestamp": ago(50 * time.Hour),
			"labels": obj{"app": name, "pod-template-hash": "7d9f"}, "managedFields": []any{obj{"manager": "left-out"}}}
		for k, v := range metadata {
			m[k] = v
		}
		s := obj{"nodeName": "node-1", "serviceAccountName": "default", "containers": []any{container("app", res("250m", "256Mi"))}}
		for k, v := range spec {
			s[k] = v
		}
		st := obj{"phase": "Running", "podIP": "10.0.0.1", "qosClass": "Burstable", "startTime": ago(50 * time.Hour), "containerStatuses": []any{running("app")}}
		for k, v := range status {
			st[k] = v
		}
		return obj{"apiVersion": "v1", "kind": "Pod", "metadata": m, "spec": s, "status": st}
	}
	ended := func(reason string, before time.Duration) obj {
		return obj{"terminated": obj{"reason": reason, "exitCode": 137, "startedAt": ago(before + time.Hour), "finishedAt": ago(before)}}
	}
	pods := []any{
		pod("api-0", obj{
			"overhead":       obj{"cpu": "100m", "memory": "64Mi"},
			"initContainers": []any{obj{"name": "mesh", "restartPolicy": "Always", "resources": res("200m", "128Mi")}, obj{"name": "setup", "resources": res("3", "4Gi")}},
			"volumes": []any{obj{"name": "data", "persistentVolumeClaim": obj{"claimName": "data"}},
				obj{"name": "scratch", "ephemeral": obj{"volumeClaimTemplate": obj{"spec": obj{}}}},
				obj{"name": "tmp", "emptyDir": obj{"sizeLimit": "1Gi"}}, obj{"name": "conf", "configMap": obj{"name": "left-out"}}},
		}, obj{"initContainerStatuses": []any{obj{"name": "mesh", "restartCount": 4, "state": obj{"running": obj{"startedAt": ago(time.Hour)}}, "lastState": ended("OOMKilled", time.Hour)}}},
			obj{"ownerReferences": owned("ReplicaSet", "api-7d9f")}),
		pod("loop-0", nil, obj{"containerStatuses": []any{obj{"name": "app", "restartCount": 7,
			"state": obj{"waiting": obj{"reason": "CrashLoopBackOff"}}, "lastState": ended("Error", 2*time.Minute)}}}, obj{"ownerReferences": owned("StatefulSet", "loop")}),
		pod("killed-0", nil, obj{"containerStatuses": []any{obj{"name": "app", "restartCount": 1, "state": ended("OOMKilled", 20*time.Minute), "lastState": obj{}}}}, nil),
		pod("killed-long-ago-0", nil, obj{"containerStatuses": []any{obj{"name": "app", "restartCount": 1,
			"state": obj{"running": obj{"startedAt": ago(40 * time.Hour)}}, "lastState": ended("OOMKilled", 40*time.Hour)}}}, nil),
		pod("host-0", obj{"hostNetwork": true, "nodeName": "node-2", "resources": res("2", "2Gi")}, obj{"podIP": "192.0.2.4"}, obj{"ownerReferences": owned("DaemonSet", "host")}),
		pod("young-0", nil, obj{"startTime": ago(time.Minute), "qosClass": "Guaranteed"}, nil),
		pod("leaving-0", nil, nil, obj{"deletionTimestamp": ago(time.Minute)}),
		pod("done-0", nil, obj{"phase": "Succeeded"}, nil),
		pod("waiting-0", obj{"nodeName": ""}, obj{"phase": "Pending"}, nil),
	}
	usage, measured := []any{}, []any{}
	for _, p := range pods {
		name := p.(obj)["metadata"].(obj)["name"]
		usage = append(usage, obj{"metadata": obj{"name": name, "namespace": "shop"}, "timestamp": ago(0), "window": "15s",
			"containers": []any{obj{"name": "app", "usage": obj{"cpu": "10m", "memory": "240Mi"}}, obj{"name": "mesh", "usage": obj{"cpu": "10m", "memory": "20Mi"}}}})
		measured = append(measured, obj{"podRef": obj{"name": name, "namespace": "shop", "uid": "u"},
			"containers": []any{obj{"name": "app", "rootfs": obj{"usedBytes": 900 << 20}, "logs": obj{"usedBytes": 1 << 20}}},
			"volume": []any{obj{"name": "data", "usedBytes": 9 << 30, "capacityBytes": 10 << 30, "pvcRef": obj{"name": "data", "namespace": "shop"}},
				obj{"name": "tmp", "usedBytes": 900 << 20, "capacityBytes": 100 << 30}}})
	}
	node := func(name string) any {
		room := obj{"cpu": "4", "memory": "8Gi", "pods": "110", "ephemeral-storage": "100Gi"}
		return obj{"metadata": obj{"name": name, "creationTimestamp": ago(90 * time.Hour)}, "status": obj{"capacity": room, "allocatable": room,
			"conditions": []any{obj{"type": "Ready", "status": "True"}}}}
	}
	nodeUsage := func(name string) any {
		return obj{"metadata": obj{"name": name}, "timestamp": ago(0), "window": "15s", "usage": obj{"cpu": "1", "memory": "4Gi"}}
	}
	claim := func(name string, owners ...any) any {
		return obj{"metadata": obj{"name": name, "namespace": "shop", "uid": "u-" + name, "ownerReferences": owners}, "spec": obj{"accessModes": []any{"ReadWriteOnce"}, "volumeName": "pv-" + name,
			"resources": obj{"requests": obj{"storage": "10Gi"}}}, "status": obj{"phase": "Bound", "capacity": obj{"storage": "10Gi"}}}
	}
	policy := obj{"metadata": obj{"name": "to-http", "namespace": "shop"}, "spec": obj{"podSelector": obj{"matchLabels": obj{"app": "api-0"}}, "policyTypes": []any{"Ingress"},
		"ingress": []any{obj{"from": []any{obj{"podSelector": obj{"matchLabels": obj{"app": "loop-0"}}}}, "ports": []any{obj{"port": "http", "protocol": "TCP"}}}}}}
	resources := func(group string, names ...string) obj {
		list := []any{}
		for _, n := range names {
			list = append(list, obj{"name": n, "namespaced": n != "nodes" && n != "persistentvolumes" && n != "namespaces" && n != "storageclasses", "kind": n, "verbs": []any{"get", "list"}})
		}
		return obj{"kind": "APIResourceList", "groupVersion": group, "resources": list}
	}
	group := func(name, version string) obj {
		v := obj{"groupVersion": name + "/" + version, "version": version}
		return obj{"name": name, "versions": []any{v}, "preferredVersion": v}
	}
	stats := obj{"node": obj{"nodeName": "node-1", "fs": obj{"capacityBytes": 100 << 30, "usedBytes": 50 << 30}}, "pods": measured}
	none := []any{}
	return map[string][]any{
		"/api/v1/pods": pods, "/api/v1/nodes": {node("node-1"), node("node-2")}, "/api/v1/persistentvolumeclaims": {claim("data"), claim("api-0-scratch", obj{"apiVersion": "v1", "kind": "Pod", "name": "api-0", "uid": "u-api-0", "controller": true})},
		"/api/v1/namespaces": {obj{"metadata": obj{"name": "shop"}, "status": obj{"phase": "Active"}}},
		"/api/v1/events": {obj{"metadata": obj{"name": "e", "namespace": "shop"}, "involvedObject": obj{"kind": "Pod", "namespace": "shop", "name": "loop-0", "uid": "u-loop-0"},
			"reason": "BackOff", "type": "Warning", "message": "Back-off restarting failed container", "count": 3, "firstTimestamp": ago(30 * time.Minute), "lastTimestamp": ago(time.Minute),
			"source": obj{"component": "kubelet", "host": "node-1"}}},
		"/api/v1/persistentvolumes": none, "/api/v1/configmaps": none, "/api/v1/services": none, "/api/v1/limitranges": none, "/api/v1/resourcequotas": none,
		"/apis/apps/v1/replicasets": {obj{"metadata": obj{"name": "api-7d9f", "namespace": "shop", "uid": "u-api-7d9f", "creationTimestamp": ago(50 * time.Hour),
			"ownerReferences": owned("Deployment", "api")}, "spec": obj{"replicas": 1, "template": obj{"spec": obj{"containers": []any{container("app", res("250m", "256Mi"))}}}}}},
		"/apis/apps/v1/deployments": none, "/apis/apps/v1/statefulsets": none, "/apis/apps/v1/daemonsets": none, "/apis/apps/v1/controllerrevisions": none,
		"/apis/batch/v1/jobs": none, "/apis/batch/v1/cronjobs": none, "/apis/networking.k8s.io/v1/networkpolicies": {policy}, "/apis/networking.k8s.io/v1/ingresses": none,
		"/apis/storage.k8s.io/v1/storageclasses": none, "/apis/autoscaling/v2/horizontalpodautoscalers": none, "/apis/policy/v1/poddisruptionbudgets": none,
		"/apis/metrics.k8s.io/v1beta1/pods": usage, "/apis/metrics.k8s.io/v1beta1/nodes": {nodeUsage("node-1"), nodeUsage("node-2")},
		"=/api":     {obj{"kind": "APIVersions", "versions": []any{"v1"}}},
		"=/version": {obj{"major": "1", "minor": "37", "gitVersion": "v1.37.0"}},
		"=/apis": {obj{"kind": "APIGroupList", "apiVersion": "v1", "groups": []any{group("apps", "v1"), group("batch", "v1"), group("networking.k8s.io", "v1"),
			group("storage.k8s.io", "v1"), group("autoscaling", "v2"), group("policy", "v1"), group("metrics.k8s.io", "v1beta1")}}},
		"=/api/v1":                                  {resources("v1", "pods", "nodes", "namespaces", "events", "persistentvolumeclaims", "persistentvolumes", "configmaps", "services", "limitranges", "resourcequotas")},
		"=/apis/apps/v1":                            {resources("apps/v1", "replicasets", "deployments", "statefulsets", "daemonsets", "controllerrevisions")},
		"=/apis/batch/v1":                           {resources("batch/v1", "jobs", "cronjobs")},
		"=/apis/networking.k8s.io/v1":               {resources("networking.k8s.io/v1", "networkpolicies", "ingresses")},
		"=/apis/storage.k8s.io/v1":                  {resources("storage.k8s.io/v1", "storageclasses")},
		"=/apis/autoscaling/v2":                     {resources("autoscaling/v2", "horizontalpodautoscalers")},
		"=/apis/policy/v1":                          {resources("policy/v1", "poddisruptionbudgets")},
		"=/apis/metrics.k8s.io/v1beta1":             {resources("metrics.k8s.io/v1beta1", "pods", "nodes")},
		"=/api/v1/nodes/node-1/proxy/stats/summary": {stats},
		"=/api/v1/nodes/node-2/proxy/stats/summary": {stats},
	}
}
