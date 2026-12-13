package demo

import (
	"context"
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/ghiloufibg/huginn/internal/core/domain"
	"github.com/ghiloufibg/huginn/internal/core/ports"
)

// The demo's resource reader (docs/plan/M28-resource-browser.md): objects
// are generated from the demo world's workloads and pods, so the services
// screen and the resource screens agree on what exists and how it is. It
// serves the kinds a cluster has, plus one custom resource, and refuses what a
// narrow role would refuse (the nodes of the production environment).

var (
	kPod      = rk("", "v1", "pods", "pod", "Pod", true, "po")
	kService  = rk("", "v1", "services", "service", "Service", true, "svc")
	kEndpoint = rk("", "v1", "endpoints", "endpoints", "Endpoints", true, "ep")
	kConfig   = rk("", "v1", "configmaps", "configmap", "ConfigMap", true, "cm")
	kSecret   = rk("", "v1", "secrets", "secret", "Secret", true)
	kPVC      = rk("", "v1", "persistentvolumeclaims", "persistentvolumeclaim", "PersistentVolumeClaim", true, "pvc")
	kPV       = rk("", "v1", "persistentvolumes", "persistentvolume", "PersistentVolume", false, "pv")
	kNode     = rk("", "v1", "nodes", "node", "Node", false, "no")
	kEvent    = rk("", "v1", "events", "event", "Event", true, "ev")
	kSA       = rk("", "v1", "serviceaccounts", "serviceaccount", "ServiceAccount", true, "sa")
	kDeploy   = rk("apps", "v1", "deployments", "deployment", "Deployment", true, "deploy")
	kRS       = rk("apps", "v1", "replicasets", "replicaset", "ReplicaSet", true, "rs")
	kIngress  = rk("networking.k8s.io", "v1", "ingresses", "ingress", "Ingress", true, "ing")
	kSClass   = rk("storage.k8s.io", "v1", "storageclasses", "storageclass", "StorageClass", false, "sc")
	kRole     = rk("rbac.authorization.k8s.io", "v1", "roles", "role", "Role", true)
	kRoleBind = rk("rbac.authorization.k8s.io", "v1", "rolebindings", "rolebinding", "RoleBinding", true)
	kCRole    = rk("rbac.authorization.k8s.io", "v1", "clusterroles", "clusterrole", "ClusterRole", false)
	kCRoleBnd = rk("rbac.authorization.k8s.io", "v1", "clusterrolebindings", "clusterrolebinding", "ClusterRoleBinding", false)
	kWidget   = rk("demo.example.dev", "v1", "widgets", "widget", "Widget", true, "wd")

	demoKinds = []domain.ResourceKind{
		kPod, kService, kEndpoint, kConfig, kSecret, kPVC, kPV, kNode, kEvent, kSA, kDeploy, kRS,
		kIngress, kSClass, kRole, kRoleBind, kCRole, kCRoleBnd, kWidget,
	}
)

func rk(group, version, name, singular, kind string, namespaced bool, short ...string) domain.ResourceKind {
	return domain.ResourceKind{
		Group: group, Version: version, Name: name, Singular: singular, Kind: kind, ShortNames: short,
		Namespaced: namespaced, Verbs: []string{"get", "list", "watch"},
	}
}

type m = map[string]any

// Kinds implements ports.ResourceReader.
func (c *Cluster) Kinds(context.Context, ports.Scope) ([]domain.ResourceKind, error) {
	return slices.Clone(demoKinds), nil
}

// cannotRead is what the production environment's role refuses: the
// cluster-scoped kinds.
func cannotRead(scope ports.Scope, k domain.ResourceKind) error {
	if !k.Namespaced && scope.Env == "prd" {
		return domain.KindError(domain.ErrForbidden, fmt.Sprintf(`%s is forbidden: User "reader@demo" cannot list resource "%s" in API group "%s" at the cluster scope`, k.Name, k.Name, k.Group))
	}
	return nil
}

func (c *Cluster) scopeNamespaces(scope ports.Scope) []string {
	if len(scope.Namespaces) > 0 {
		return scope.Namespaces
	}
	return []string{c.opts.Namespaces[scope.Env]}
}

// generated holds the objects of one environment, built from the world.
type generated struct {
	now     time.Time
	byKind  map[string][]m // kind name → objects
	nodes   []string
	podRows map[string]domain.Pod
}

func ago(now, t time.Time) string {
	d := max(now.Sub(t), 0)
	switch {
	case d < 2*time.Minute:
		return strconv.Itoa(int(d.Seconds())) + "s"
	case d < 3*time.Hour:
		return strconv.Itoa(int(d.Minutes())) + "m"
	case d < 48*time.Hour:
		return strconv.Itoa(int(d.Hours())) + "h"
	}
	return strconv.Itoa(int(d.Hours()/24)) + "d"
}

func stamp(t time.Time) string { return t.UTC().Format(time.RFC3339) }

func meta(name, ns string, created time.Time, labels map[string]string, owners ...m) m {
	md := m{"name": name, "creationTimestamp": stamp(created), "uid": fmt.Sprintf("%016x", hashOf(name, ns))}
	if ns != "" {
		md["namespace"] = ns
	}
	if len(labels) > 0 {
		l := m{}
		for k, v := range labels {
			l[k] = v
		}
		md["labels"] = l
	}
	if len(owners) > 0 {
		var os []any
		for _, o := range owners {
			os = append(os, o)
		}
		md["ownerReferences"] = os
	}
	return md
}

func owner(apiVersion, kind, name string) m {
	return m{"apiVersion": apiVersion, "kind": kind, "name": name, "controller": true, "uid": fmt.Sprintf("%016x", hashOf(kind, name))}
}

// build generates every object of an environment.
func (c *Cluster) build(env domain.Env) *generated {
	c.advance()
	c.mu.Lock()
	defer c.mu.Unlock()
	now := c.opts.Clock.Now()
	g := &generated{now: now, byKind: map[string][]m{}, podRows: map[string]domain.Pod{}}
	put := func(k domain.ResourceKind, o m) {
		o["apiVersion"], o["kind"] = k.APIVersion(), k.Kind
		g.byKind[k.Name] = append(g.byKind[k.Name], o)
	}
	nodes := map[string]bool{}
	pods := c.world.pods[env]
	rsSeen := map[string]bool{}
	for _, w := range c.world.workloads[env] {
		ns, name := w.Ref.Namespace, w.Ref.Name
		selector := map[string]any{}
		for k, v := range w.Selector {
			selector[k] = v
		}
		var mine []domain.Pod
		for _, p := range pods {
			if w.Owns(p) {
				mine = append(mine, p)
			}
		}
		template := m{"metadata": m{"labels": toAny(w.Selector)}, "spec": podSpec2(name, mine, hashOf(name)%3 == 0)}
		dep := m{
			"metadata": meta(name, ns, w.Created, w.Labels),
			"spec":     m{"replicas": float64(w.DesiredReplicas), "selector": m{"matchLabels": selector}, "template": template},
			"status": m{
				"replicas": float64(len(mine)), "readyReplicas": float64(w.ReadyReplicas), "availableReplicas": float64(w.ReadyReplicas),
				"updatedReplicas": float64(w.UpdatedReplicas), "conditions": []any{
					m{"type": "Available", "status": boolStr(w.ReadyReplicas > 0)},
					m{"type": "Progressing", "status": "True", "reason": "NewReplicaSetAvailable"},
				},
			},
		}
		wk := kDeploy
		if w.Ref.Kind != domain.KindDeployment {
			wk = rk("apps", "v1", strings.ToLower(string(w.Ref.Kind))+"s", strings.ToLower(string(w.Ref.Kind)), string(w.Ref.Kind), true)
		}
		if w.Ref.Kind == domain.KindDeployment {
			put(kDeploy, dep)
		}
		for _, p := range mine {
			g.podRows[ns+"/"+p.Name] = p
			if p.Node != "" {
				nodes[p.Node] = true
			}
			var own m
			if w.Ref.Kind == domain.KindDeployment {
				rs := name + "-" + firstNonEmpty(p.Revision, "7d9f4c")
				if !rsSeen[ns+"/"+rs] {
					rsSeen[ns+"/"+rs] = true
					put(kRS, m{
						"metadata": meta(rs, ns, p.Created, w.Selector, owner("apps/v1", "Deployment", name)),
						"spec":     m{"replicas": float64(w.DesiredReplicas), "selector": m{"matchLabels": selector}},
						"status":   m{"replicas": float64(w.DesiredReplicas), "readyReplicas": float64(w.ReadyReplicas)},
					})
				}
				own = owner("apps/v1", "ReplicaSet", rs)
			} else {
				own = owner(wk.APIVersion(), wk.Kind, name)
			}
			put(kPod, podObject(p, name, own, hashOf(name)%3 == 0))
		}
		put(kService, m{
			"metadata": meta(name, ns, w.Created, w.Labels),
			"spec":     m{"type": "ClusterIP", "clusterIP": ip(name), "selector": selector, "ports": []any{m{"port": float64(80), "targetPort": float64(8080), "protocol": "TCP"}}},
		})
		var addrs []any
		for _, p := range mine {
			if podReady(p) {
				addrs = append(addrs, m{"ip": podIP(p.Name), "nodeName": p.Node})
			}
		}
		subset := m{"ports": []any{m{"port": float64(8080)}}}
		if len(addrs) > 0 {
			subset["addresses"] = addrs
		}
		put(kEndpoint, m{"metadata": meta(name, ns, w.Created, nil), "subsets": []any{subset}})
		put(kConfig, m{"metadata": meta(name+"-config", ns, w.Created, nil), "data": m{"LOG_LEVEL": "info", "FEATURE_FLAGS": "a,b"}})
		put(kSecret, m{
			"metadata": meta(name+"-secret", ns, w.Created, nil), "type": "Opaque",
			"data": m{"password": "aHVudGVyMi1kZW1v", "token": "ZGVtby10b2tlbi12YWx1ZQ=="},
		})
		put(kSA, m{"metadata": meta(name, ns, w.Created, nil)})
		if hashOf(name)%3 == 0 {
			phase, vol := "Bound", name+"-pv"
			put(kPVC, m{
				"metadata": meta(name+"-data", ns, w.Created, nil),
				"spec":     m{"accessModes": []any{"ReadWriteOnce"}, "storageClassName": "standard", "volumeName": vol, "resources": m{"requests": m{"storage": "10Gi"}}},
				"status":   m{"phase": phase, "capacity": m{"storage": "10Gi"}},
			})
			put(kPV, m{
				"metadata": meta(vol, "", w.Created, nil),
				"spec": m{
					"capacity": m{"storage": "10Gi"}, "accessModes": []any{"ReadWriteOnce"}, "persistentVolumeReclaimPolicy": "Delete",
					"storageClassName": "standard", "claimRef": m{"namespace": ns, "name": name + "-data"},
				},
				"status": m{"phase": "Bound"},
			})
		}
		if hashOf(name)%2 == 0 {
			put(kIngress, m{
				"metadata": meta(name, ns, w.Created, nil),
				"spec": m{"ingressClassName": "nginx", "rules": []any{m{"host": name + ".demo.example", "http": m{"paths": []any{
					m{"path": "/", "pathType": "Prefix", "backend": m{"service": m{"name": name, "port": m{"number": float64(80)}}}},
				}}}}},
			})
		}
		put(kRole, m{"metadata": meta(name+"-reader", ns, w.Created, nil), "rules": []any{
			m{"apiGroups": []any{""}, "resources": []any{"pods", "pods/log", "services"}, "verbs": []any{"get", "list", "watch"}},
			m{"apiGroups": []any{"apps"}, "resources": []any{"deployments"}, "verbs": []any{"get", "list"}},
		}})
		put(kRoleBind, m{
			"metadata": meta(name+"-reader", ns, w.Created, nil),
			"roleRef":  m{"apiGroup": "rbac.authorization.k8s.io", "kind": "Role", "name": name + "-reader"},
			"subjects": []any{m{"kind": "ServiceAccount", "name": name, "namespace": ns}, m{"kind": "Group", "name": "developers"}},
		})
	}
	ns := c.opts.Namespaces[env]
	t0 := c.world.start.Add(-30 * 24 * time.Hour)
	put(kConfig, m{"metadata": meta("kube-root-ca.crt", ns, t0, nil), "data": m{"ca.crt": "-----BEGIN CERTIFICATE-----"}})
	put(kConfig, m{"metadata": meta("old-feature-flags", ns, t0, nil), "data": m{"flags": "legacy"}}) // used by nothing: a finding
	put(kSecret, m{"metadata": meta("regcred", ns, t0, nil), "type": "kubernetes.io/dockerconfigjson", "data": m{".dockerconfigjson": "e30="}})
	put(kPVC, m{
		"metadata": meta("scratch-data", ns, t0.Add(20*24*time.Hour), nil),
		"spec":     m{"accessModes": []any{"ReadWriteOnce"}, "storageClassName": "fast", "resources": m{"requests": m{"storage": "50Gi"}}},
		"status":   m{"phase": "Pending"},
	})
	put(kSClass, m{"metadata": meta("standard", "", t0, nil), "provisioner": "pd.csi.storage.gke.io", "reclaimPolicy": "Delete", "volumeBindingMode": "WaitForFirstConsumer"})
	put(kSClass, m{"metadata": meta("fast", "", t0, nil), "provisioner": "pd.csi.storage.gke.io", "reclaimPolicy": "Retain", "volumeBindingMode": "Immediate"})
	// Widgets are a custom resource; blue-widget names a deployment, which the
	// relations of examples/config/browse.yaml turn into a link.
	put(kWidget, m{"metadata": meta("blue-widget", ns, t0, nil), "spec": m{"size": "large", "deploymentRef": m{"name": "payment-service"}}})
	put(kWidget, m{"metadata": meta("red-widget", ns, t0, nil), "spec": m{"size": "small"}})
	put(kCRole, m{"metadata": meta("demo-view", "", t0, nil), "rules": []any{
		m{"apiGroups": []any{"*"}, "resources": []any{"*"}, "verbs": []any{"get", "list", "watch"}},
	}})
	put(kCRoleBnd, m{
		"metadata": meta("demo-view-binding", "", t0, nil),
		"roleRef":  m{"apiGroup": "rbac.authorization.k8s.io", "kind": "ClusterRole", "name": "demo-view"},
		"subjects": []any{m{"kind": "Group", "name": "developers"}},
	})
	for n := range nodes {
		g.nodes = append(g.nodes, n)
	}
	sort.Strings(g.nodes)
	for _, n := range g.nodes {
		put(kNode, m{
			"metadata": meta(n, "", t0, m2("kubernetes.io/role", "worker")),
			"status": m{
				"capacity": m{"cpu": "4", "memory": "16Gi", "pods": "110"}, "allocatable": m{"cpu": "3920m", "memory": "13Gi", "pods": "110"},
				"nodeInfo": m{"kubeletVersion": "v1.31.4-gke.1"}, "conditions": []any{m{"type": "Ready", "status": "True"}},
			},
		})
	}
	// Events: warnings for pods that fail or wait, a few normal ones.
	for _, p := range pods {
		var reason, msg, typ string
		switch {
		case p.Phase == domain.PodPending:
			typ, reason, msg = "Warning", "FailedScheduling", "0/3 nodes are available: 3 Insufficient memory."
		case p.Restarts() > 3:
			typ, reason, msg = "Warning", "BackOff", "Back-off restarting failed container app in pod "+p.Name
		case podReady(p):
			typ, reason, msg = "Normal", "Started", "Started container app"
		default:
			continue
		}
		put(kEvent, m{
			"metadata": meta(p.Name+"."+strings.ToLower(reason), p.Namespace, p.Created, nil),
			"type":     typ, "reason": reason, "message": msg, "count": float64(1 + p.Restarts()),
			"lastTimestamp":  stamp(now.Add(-time.Duration(1+hashOf(p.Name)%50) * time.Minute)),
			"involvedObject": m{"apiVersion": "v1", "kind": "Pod", "name": p.Name, "namespace": p.Namespace},
		})
	}
	return g
}

func m2(k, v string) map[string]string { return map[string]string{k: v} }

func toAny(s map[string]string) m {
	out := m{}
	for k, v := range s {
		out[k] = v
	}
	return out
}

func boolStr(b bool) string {
	if b {
		return "True"
	}
	return "False"
}

func firstNonEmpty(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

func ip(seed string) string {
	h := hashOf(seed)
	return fmt.Sprintf("10.%d.%d.%d", 1+h%200, (h>>8)%250, 2+(h>>16)%250)
}

func podIP(name string) string { return ip("pod-" + name) }

// podSpec2 is the spec of a pod made from a workload's pods: containers as
// the first pod shows them, a config map, a secret and sometimes a claim.
func podSpec2(workload string, pods []domain.Pod, withClaim bool) m {
	spec := m{"serviceAccountName": workload, "containers": []any{}}
	var ctrs []any
	if len(pods) > 0 {
		first := true // the application container is the first that is not an init container
		for _, c := range pods[0].Containers {
			if c.Init {
				continue
			}
			res := m{}
			req, lim := m{}, m{}
			if c.Resources.CPURequest != "" {
				req["cpu"] = c.Resources.CPURequest
			}
			if c.Resources.MemoryRequest != "" {
				req["memory"] = c.Resources.MemoryRequest
			}
			if c.Resources.MemoryLimit != "" {
				lim["memory"] = c.Resources.MemoryLimit
			}
			if c.Resources.CPULimit != "" {
				lim["cpu"] = c.Resources.CPULimit
			}
			if len(req) > 0 {
				res["requests"] = req
			}
			if len(lim) > 0 {
				res["limits"] = lim
			}
			ct := m{"name": c.Name, "image": c.Image, "resources": res}
			if first {
				first = false
				ct["readinessProbe"] = m{"httpGet": m{"path": "/ready", "port": float64(8080)}}
				ct["livenessProbe"] = m{"httpGet": m{"path": "/live", "port": float64(8080)}}
				ct["envFrom"] = []any{m{"configMapRef": m{"name": workload + "-config"}}}
				ct["env"] = []any{m{"name": "DB_PASSWORD", "valueFrom": m{"secretKeyRef": m{"name": workload + "-secret", "key": "password"}}}}
			}
			ctrs = append(ctrs, ct)
		}
	}
	spec["containers"] = ctrs
	var vols []any
	vols = append(vols, m{"name": "config", "configMap": m{"name": workload + "-config"}})
	if withClaim {
		vols = append(vols, m{"name": "data", "persistentVolumeClaim": m{"claimName": workload + "-data"}})
	}
	spec["volumes"] = vols
	return spec
}

// podObject builds a pod from the demo world's pod.
func podObject(p domain.Pod, workload string, own m, withClaim bool) m {
	spec := podSpec2(workload, []domain.Pod{p}, withClaim)
	spec["nodeName"] = p.Node
	var statuses []any
	ready := true
	for _, c := range p.Containers {
		if c.Init {
			continue
		}
		state := m{"running": m{"startedAt": stamp(p.Created)}}
		if c.State == domain.ContainerWaiting {
			state = m{"waiting": m{"reason": c.Reason}}
		}
		if !c.Ready {
			ready = false
		}
		statuses = append(statuses, m{"name": c.Name, "ready": c.Ready, "restartCount": float64(c.Restarts), "state": state, "image": c.Image})
	}
	conds := []any{
		m{"type": "PodScheduled", "status": boolStr(p.Node != ""), "reason": map[bool]string{true: "", false: "Unschedulable"}[p.Node != ""]},
		m{"type": "Ready", "status": boolStr(ready && p.Phase == domain.PodRunning)},
		m{"type": "ContainersReady", "status": boolStr(ready && p.Phase == domain.PodRunning)},
	}
	if p.Node == "" {
		conds[0].(m)["message"] = firstNonEmpty(p.Message, "0/3 nodes are available: 3 Insufficient memory.")
	}
	return m{
		"metadata": meta(p.Name, p.Namespace, p.Created, p.Labels, own),
		"spec":     spec,
		"status":   m{"phase": string(p.Phase), "podIP": podIP(p.Name), "conditions": conds, "containerStatuses": statuses},
	}
}

func (c *Cluster) objectsOf(scope ports.Scope, k domain.ResourceKind) ([]m, *generated, error) {
	if err := cannotRead(scope, k); err != nil {
		return nil, nil, err
	}
	g := c.build(scope.Env)
	var out []m
	nss := c.scopeNamespaces(scope)
	for _, o := range g.byKind[k.Name] {
		if k.Namespaced && !slices.Contains(nss, domain.FieldString(o, "metadata", "namespace")) {
			continue
		}
		out = append(out, o)
	}
	sort.Slice(out, func(i, j int) bool {
		return domain.FieldString(out[i], "metadata", "name") < domain.FieldString(out[j], "metadata", "name")
	})
	return out, g, nil
}

func labelsOf(o m) map[string]string { return domain.FieldStrings(o, "metadata", "labels") }

func matches(sel, labels map[string]string) bool {
	for k, v := range sel {
		if labels[k] != v {
			return false
		}
	}
	return true
}

// List implements ports.ResourceReader.
func (c *Cluster) List(_ context.Context, scope ports.Scope, k domain.ResourceKind, opt ports.ListOptions) (domain.ResourceTable, error) {
	objs, g, err := c.objectsOf(scope, k)
	if err != nil {
		return domain.ResourceTable{}, err
	}
	var kept []m
	for _, o := range objs {
		if len(opt.Selector) > 0 && !matches(opt.Selector, labelsOf(o)) {
			continue
		}
		if name, ok := strings.CutPrefix(opt.Field, "involvedObject.name="); ok {
			name, _, _ = strings.Cut(name, ",")
			if domain.FieldString(o, "involvedObject", "name") != name {
				continue
			}
		}
		kept = append(kept, o)
	}
	cols, cells := tablePrinter(k, opt.Wide)
	t := domain.ResourceTable{Kind: k, Columns: cols}
	for _, o := range kept {
		md := domain.FieldMap(o, "metadata")
		t.Rows = append(t.Rows, domain.ResourceRow{
			Ref:     domain.ObjectRef{Kind: k, Namespace: domain.FieldString(md, "namespace"), Name: domain.FieldString(md, "name")},
			Cells:   cells(o, g),
			Created: domain.ParseTime(domain.FieldString(md, "creationTimestamp")),
			Labels:  domain.FieldStrings(md, "labels"), Owners: domain.OwnersOf(md),
		})
	}
	t.Total = len(t.Rows)
	if opt.MaxRows > 0 && len(t.Rows) > opt.MaxRows {
		t.Rows = t.Rows[:opt.MaxRows]
	}
	return t, nil
}

// Metadata implements ports.ResourceReader.
func (c *Cluster) Metadata(_ context.Context, scope ports.Scope, k domain.ResourceKind) ([]domain.ObjectMeta, error) {
	objs, _, err := c.objectsOf(scope, k)
	if err != nil {
		return nil, err
	}
	var out []domain.ObjectMeta
	for _, o := range objs {
		md := domain.FieldMap(o, "metadata")
		out = append(out, domain.ObjectMeta{
			Ref:    domain.ObjectRef{Kind: k, Namespace: domain.FieldString(md, "namespace"), Name: domain.FieldString(md, "name")},
			Labels: domain.FieldStrings(md, "labels"), Owners: domain.OwnersOf(md), Created: domain.ParseTime(domain.FieldString(md, "creationTimestamp")),
		})
	}
	return out, nil
}

// Objects implements ports.ResourceReader.
func (c *Cluster) Objects(_ context.Context, scope ports.Scope, k domain.ResourceKind, max int) ([]domain.Object, error) {
	objs, _, err := c.objectsOf(scope, k)
	if err != nil {
		return nil, err
	}
	var out []domain.Object
	for _, o := range objs {
		cp := deepCopy(o)
		domain.StripSensitive(k, cp)
		out = append(out, domain.ObjectFromFields(k, cp))
		if max > 0 && len(out) >= max {
			break
		}
	}
	return out, nil
}

// Get implements ports.ResourceReader.
func (c *Cluster) Get(_ context.Context, scope ports.Scope, ref domain.ObjectRef) (domain.Object, error) {
	objs, _, err := c.objectsOf(scope, ref.Kind)
	if err != nil {
		return domain.Object{}, err
	}
	for _, o := range objs {
		md := domain.FieldMap(o, "metadata")
		if domain.FieldString(md, "name") == ref.Name && domain.FieldString(md, "namespace") == ref.Namespace {
			cp := deepCopy(o)
			domain.StripSensitive(ref.Kind, cp)
			return domain.ObjectFromFields(ref.Kind, cp), nil
		}
	}
	return domain.Object{}, domain.KindError(domain.ErrNotFound, fmt.Sprintf(`%s "%s" not found`, ref.Kind.Name, ref.Name))
}

func deepCopy(o m) m {
	out := m{}
	for k, v := range o {
		switch t := v.(type) {
		case m:
			out[k] = deepCopy(t)
		case []any:
			l := make([]any, len(t))
			for i, e := range t {
				if em, ok := e.(m); ok {
					l[i] = deepCopy(em)
				} else {
					l[i] = e
				}
			}
			out[k] = l
		default:
			out[k] = v
		}
	}
	return out
}

// tablePrinter returns the columns of a kind and a function printing one
// object's cells: what the server would print.
func tablePrinter(k domain.ResourceKind, wide bool) ([]string, func(o m, g *generated) []string) {
	age := func(o m, g *generated) string {
		return ago(g.now, domain.ParseTime(domain.FieldString(o, "metadata", "creationTimestamp")))
	}
	name := func(o m) string { return domain.FieldString(o, "metadata", "name") }
	switch k.Name {
	case "pods":
		cols := []string{"Name", "Ready", "Status", "Restarts", "Age"}
		if wide {
			cols = append(cols, "IP", "Node")
		}
		return cols, func(o m, g *generated) []string {
			p := g.podRows[domain.FieldString(o, "metadata", "namespace")+"/"+name(o)]
			ready, total := 0, 0
			status := string(p.Phase)
			for _, c := range p.Containers {
				if c.Init {
					continue
				}
				total++
				if c.Ready {
					ready++
				}
				if c.State == domain.ContainerWaiting && c.Reason != "" {
					status = c.Reason
				}
			}
			cells := []string{name(o), fmt.Sprintf("%d/%d", ready, total), status, strconv.Itoa(p.Restarts()), age(o, g)}
			if wide {
				cells = append(cells, domain.FieldString(o, "status", "podIP"), firstNonEmpty(p.Node, "<none>"))
			}
			return cells
		}
	case "deployments":
		return []string{"Name", "Ready", "Up-to-date", "Available", "Age"}, func(o m, g *generated) []string {
			want := domain.FieldInt(o, "spec", "replicas")
			return []string{
				name(o), fmt.Sprintf("%d/%d", domain.FieldInt(o, "status", "readyReplicas"), want), strconv.FormatInt(domain.FieldInt(o, "status", "updatedReplicas"), 10),
				strconv.FormatInt(domain.FieldInt(o, "status", "availableReplicas"), 10), age(o, g),
			}
		}
	case "replicasets":
		return []string{"Name", "Desired", "Current", "Ready", "Age"}, func(o m, g *generated) []string {
			return []string{
				name(o), strconv.FormatInt(domain.FieldInt(o, "spec", "replicas"), 10), strconv.FormatInt(domain.FieldInt(o, "status", "replicas"), 10),
				strconv.FormatInt(domain.FieldInt(o, "status", "readyReplicas"), 10), age(o, g),
			}
		}
	case "services":
		return []string{"Name", "Type", "Cluster-IP", "External-IP", "Port(s)", "Age"}, func(o m, g *generated) []string {
			return []string{name(o), domain.FieldString(o, "spec", "type"), domain.FieldString(o, "spec", "clusterIP"), "<none>", "80/TCP", age(o, g)}
		}
	case "endpoints":
		return []string{"Name", "Endpoints", "Age"}, func(o m, g *generated) []string {
			var eps []string
			for _, s := range domain.FieldList(o, "subsets") {
				sm := s.(m)
				for _, a := range domain.FieldList(sm, "addresses") {
					eps = append(eps, domain.FieldString(a.(m), "ip")+":8080")
				}
			}
			return []string{name(o), firstNonEmpty(strings.Join(eps, ","), "<none>"), age(o, g)}
		}
	case "ingresses":
		return []string{"Name", "Class", "Hosts", "Address", "Ports", "Age"}, func(o m, g *generated) []string {
			host := ""
			if rules := domain.FieldList(o, "spec", "rules"); len(rules) > 0 {
				host = domain.FieldString(rules[0].(m), "host")
			}
			return []string{name(o), "nginx", host, "34.120.0.9", "80", age(o, g)}
		}
	case "configmaps":
		return []string{"Name", "Data", "Age"}, func(o m, g *generated) []string {
			return []string{name(o), strconv.Itoa(len(domain.FieldMap(o, "data"))), age(o, g)}
		}
	case "secrets":
		return []string{"Name", "Type", "Data", "Age"}, func(o m, g *generated) []string {
			return []string{name(o), domain.FieldString(o, "type"), strconv.Itoa(len(domain.FieldMap(o, "data"))), age(o, g)}
		}
	case "persistentvolumeclaims":
		return []string{"Name", "Status", "Volume", "Capacity", "Access Modes", "StorageClass", "Age"}, func(o m, g *generated) []string {
			return []string{
				name(o), domain.FieldString(o, "status", "phase"), domain.FieldString(o, "spec", "volumeName"), domain.FieldString(o, "status", "capacity", "storage"),
				"RWO", domain.FieldString(o, "spec", "storageClassName"), age(o, g),
			}
		}
	case "persistentvolumes":
		return []string{"Name", "Capacity", "Access Modes", "Reclaim Policy", "Status", "Claim", "StorageClass", "Age"}, func(o m, g *generated) []string {
			claim := domain.FieldString(o, "spec", "claimRef", "namespace") + "/" + domain.FieldString(o, "spec", "claimRef", "name")
			return []string{
				name(o), domain.FieldString(o, "spec", "capacity", "storage"), "RWO", domain.FieldString(o, "spec", "persistentVolumeReclaimPolicy"),
				domain.FieldString(o, "status", "phase"), claim, domain.FieldString(o, "spec", "storageClassName"), age(o, g),
			}
		}
	case "storageclasses":
		return []string{"Name", "Provisioner", "ReclaimPolicy", "VolumeBindingMode", "Age"}, func(o m, g *generated) []string {
			return []string{name(o), domain.FieldString(o, "provisioner"), domain.FieldString(o, "reclaimPolicy"), domain.FieldString(o, "volumeBindingMode"), age(o, g)}
		}
	case "nodes":
		return []string{"Name", "Status", "Roles", "Age", "Version"}, func(o m, g *generated) []string {
			return []string{name(o), "Ready", "<none>", age(o, g), domain.FieldString(o, "status", "nodeInfo", "kubeletVersion")}
		}
	case "events":
		return []string{"Last Seen", "Type", "Reason", "Object", "Message"}, func(o m, g *generated) []string {
			return []string{
				ago(g.now, domain.ParseTime(domain.FieldString(o, "lastTimestamp"))), domain.FieldString(o, "type"), domain.FieldString(o, "reason"),
				"pod/" + domain.FieldString(o, "involvedObject", "name"), domain.FieldString(o, "message"),
			}
		}
	case "serviceaccounts":
		return []string{"Name", "Secrets", "Age"}, func(o m, g *generated) []string { return []string{name(o), "0", age(o, g)} }
	case "rolebindings", "clusterrolebindings":
		cols := []string{"Name", "Role", "Age"}
		if wide {
			cols = append(cols, "Users", "Groups", "ServiceAccounts")
		}
		return cols, func(o m, g *generated) []string {
			cells := []string{name(o), domain.FieldString(o, "roleRef", "kind") + "/" + domain.FieldString(o, "roleRef", "name"), age(o, g)}
			if wide {
				var users, groups, sas []string
				for _, s := range domain.FieldList(o, "subjects") {
					sm, _ := s.(m)
					switch domain.FieldString(sm, "kind") {
					case "User":
						users = append(users, domain.FieldString(sm, "name"))
					case "Group":
						groups = append(groups, domain.FieldString(sm, "name"))
					case "ServiceAccount":
						sas = append(sas, domain.FieldString(sm, "namespace")+"/"+domain.FieldString(sm, "name"))
					}
				}
				cells = append(cells, strings.Join(users, ","), strings.Join(groups, ","), strings.Join(sas, ","))
			}
			return cells
		}
	}
	// roles, clusterroles and the custom resource: the server's default.
	return []string{"Name", "Age"}, func(o m, g *generated) []string {
		return []string{name(o), age(o, g)}
	}
}
