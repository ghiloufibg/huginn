package domain

import (
	"fmt"
	"sort"
	"strings"
)

// Section is one titled block of the object detail: plain lines, drawn by
// the screen.
type Section struct {
	Title string
	Lines []string
}

// Describe reads an object into the sections of its detail
// (docs/plan/M28-resource-browser.md §6.2): the generic ones for any kind
// (conditions, labels, annotations), and a few typed ones where the API's
// shape makes them worth it (a pod's containers, a node's capacity…). It
// reads the fields the API fixes, never an application's.
func Describe(o Object) []Section {
	var out []Section
	add := func(title string, lines ...string) {
		if len(lines) > 0 {
			out = append(out, Section{title, lines})
		}
	}
	switch o.Ref.Kind.Kind {
	case "Pod":
		add("POD", podFacts(o)...)
		add("CONTAINERS", podContainers(o)...)
	case "Node":
		add("CAPACITY", nodeCapacity(o)...)
		add("NODE", nodeFacts(o)...)
	case "PersistentVolumeClaim":
		add("CLAIM", claimFacts(o)...)
	case "PersistentVolume":
		add("VOLUME", volumeFacts(o)...)
	case "StorageClass":
		add("STORAGE CLASS", fieldLines(o, [][2]string{{"provisioner", "provisioner"}, {"reclaimPolicy", "reclaim policy"}, {"volumeBindingMode", "binding mode"}})...)
	case "Service":
		add("SERVICE", serviceFacts(o)...)
	case "Deployment", "StatefulSet", "DaemonSet", "ReplicaSet":
		add("WORKLOAD", workloadFacts(o)...)
	case "Ingress":
		add("RULES", ingressRules(o)...)
	case "ConfigMap":
		add("DATA", dataKeys(o, "data", false)...)
	case "Secret":
		add("DATA", dataKeys(o, "data", true)...)
	case "Role", "ClusterRole":
		add("RULES", RuleLines(FieldList(o.Fields, "rules"))...)
	case "RoleBinding", "ClusterRoleBinding":
		add("BINDING", bindingFacts(o)...)
	}
	if len(o.Conditions) > 0 {
		var l []string
		for _, c := range o.Conditions {
			s := c.Type + " " + c.Status
			if c.Reason != "" {
				s += " (" + c.Reason + ")"
			}
			if c.Message != "" {
				s += ": " + c.Message
			}
			l = append(l, s)
		}
		add("CONDITIONS", l...)
	}
	add("LABELS", mapLines(o.Labels)...)
	add("ANNOTATIONS", mapLines(o.Annotations)...)
	return out
}

func mapLines(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	out := make([]string, len(keys))
	for i, k := range keys {
		out[i] = k + "=" + m[k]
	}
	return out
}

func fieldLines(o Object, pairs [][2]string) []string {
	var out []string
	for _, p := range pairs {
		if v := FieldString(o.Fields, p[0]); v != "" {
			out = append(out, p[1]+": "+v)
		}
	}
	return out
}

func podFacts(o Object) []string {
	var out []string
	if v := FieldString(o.Fields, "status", "phase"); v != "" {
		out = append(out, "phase: "+v)
	}
	if v := FieldString(o.Fields, "spec", "nodeName"); v != "" {
		out = append(out, "node: "+v)
	}
	if v := FieldString(o.Fields, "status", "podIP"); v != "" {
		out = append(out, "ip: "+v)
	}
	if v := FieldString(o.Fields, "spec", "serviceAccountName"); v != "" {
		out = append(out, "service account: "+v)
	}
	if v := FieldString(o.Fields, "status", "qosClass"); v != "" {
		out = append(out, "qos: "+v)
	}
	return out
}

func podContainers(o Object) []string {
	status := map[string]map[string]any{}
	for _, c := range FieldList(o.Fields, "status", "containerStatuses") {
		if cm, ok := c.(map[string]any); ok {
			status[FieldString(cm, "name")] = cm
		}
	}
	var out []string
	for _, list := range []struct{ key, tag string }{{"initContainers", "init "}, {"containers", ""}} {
		for _, c := range FieldList(o.Fields, "spec", list.key) {
			cm, ok := c.(map[string]any)
			if !ok {
				continue
			}
			name := FieldString(cm, "name")
			line := list.tag + name + "  " + FieldString(cm, "image")
			if st := status[name]; st != nil {
				line += "  " + containerState(st)
				if n := FieldInt(st, "restartCount"); n > 0 {
					line += fmt.Sprintf("  restarts %d", n)
				}
			}
			out = append(out, line)
			if res := resourcesText(cm); res != "" {
				out = append(out, "    "+res)
			}
		}
	}
	return out
}

func containerState(st map[string]any) string {
	switch {
	case FieldMap(st, "state", "waiting") != nil:
		return "waiting: " + FieldString(st, "state", "waiting", "reason")
	case FieldMap(st, "state", "terminated") != nil:
		return "terminated: " + FieldString(st, "state", "terminated", "reason")
	}
	if r, _ := st["ready"].(bool); r {
		return "ready"
	}
	return "running, not ready"
}

func resourcesText(c map[string]any) string {
	var parts []string
	for _, kind := range []string{"requests", "limits"} {
		m := FieldStrings(c, "resources", kind)
		if len(m) == 0 {
			continue
		}
		var items []string
		for _, r := range []string{"cpu", "memory"} {
			if v := m[r]; v != "" {
				items = append(items, r+" "+v)
			}
		}
		if len(items) > 0 {
			parts = append(parts, kind+" "+strings.Join(items, ", "))
		}
	}
	return strings.Join(parts, "   ")
}

func nodeCapacity(o Object) []string {
	cap, alloc := FieldStrings(o.Fields, "status", "capacity"), FieldStrings(o.Fields, "status", "allocatable")
	var out []string
	for _, r := range []string{"cpu", "memory", "pods", "ephemeral-storage"} {
		if cap[r] == "" && alloc[r] == "" {
			continue
		}
		out = append(out, fmt.Sprintf("%-18s capacity %-12s allocatable %s", r, cap[r], alloc[r]))
	}
	return out
}

func nodeFacts(o Object) []string {
	var out []string
	for _, p := range [][2]string{{"kubeletVersion", "kubelet"}, {"osImage", "os"}, {"containerRuntimeVersion", "runtime"}, {"architecture", "architecture"}} {
		if v := FieldString(o.Fields, "status", "nodeInfo", p[0]); v != "" {
			out = append(out, p[1]+": "+v)
		}
	}
	for _, t := range FieldList(o.Fields, "spec", "taints") {
		tm, _ := t.(map[string]any)
		out = append(out, "taint: "+FieldString(tm, "key")+"="+FieldString(tm, "value")+":"+FieldString(tm, "effect"))
	}
	if u, _ := Field(o.Fields, "spec", "unschedulable").(bool); u {
		out = append(out, "unschedulable (cordoned)")
	}
	return out
}

func claimFacts(o Object) []string {
	var out []string
	add := func(label, v string) {
		if v != "" {
			out = append(out, label+": "+v)
		}
	}
	add("phase", FieldString(o.Fields, "status", "phase"))
	add("capacity", FieldString(o.Fields, "status", "capacity", "storage"))
	add("requested", FieldString(o.Fields, "spec", "resources", "requests", "storage"))
	add("storage class", FieldString(o.Fields, "spec", "storageClassName"))
	add("volume", FieldString(o.Fields, "spec", "volumeName"))
	if l := FieldList(o.Fields, "spec", "accessModes"); len(l) > 0 {
		out = append(out, "access modes: "+joinAny(l))
	}
	return out
}

func volumeFacts(o Object) []string {
	var out []string
	add := func(label, v string) {
		if v != "" {
			out = append(out, label+": "+v)
		}
	}
	add("phase", FieldString(o.Fields, "status", "phase"))
	add("capacity", FieldString(o.Fields, "spec", "capacity", "storage"))
	add("reclaim policy", FieldString(o.Fields, "spec", "persistentVolumeReclaimPolicy"))
	add("storage class", FieldString(o.Fields, "spec", "storageClassName"))
	if ref := FieldMap(o.Fields, "spec", "claimRef"); ref != nil {
		add("claim", FieldString(ref, "namespace")+"/"+FieldString(ref, "name"))
	}
	if l := FieldList(o.Fields, "spec", "accessModes"); len(l) > 0 {
		out = append(out, "access modes: "+joinAny(l))
	}
	return out
}

func joinAny(l []any) string {
	parts := make([]string, 0, len(l))
	for _, v := range l {
		parts = append(parts, fmt.Sprint(v))
	}
	return strings.Join(parts, ", ")
}

func serviceFacts(o Object) []string {
	var out []string
	add := func(label, v string) {
		if v != "" {
			out = append(out, label+": "+v)
		}
	}
	add("type", FieldString(o.Fields, "spec", "type"))
	add("cluster ip", FieldString(o.Fields, "spec", "clusterIP"))
	if sel := FieldStrings(o.Fields, "spec", "selector"); len(sel) > 0 {
		add("selector", strings.Join(mapLines(sel), ","))
	}
	for _, p := range FieldList(o.Fields, "spec", "ports") {
		pm, _ := p.(map[string]any)
		s := fmt.Sprintf("%d", FieldInt(pm, "port"))
		if t := Field(pm, "targetPort"); t != nil {
			s += fmt.Sprintf(" → %v", jsonNumber(t))
		}
		if pr := FieldString(pm, "protocol"); pr != "" {
			s += "/" + pr
		}
		out = append(out, "port: "+s)
	}
	return out
}

func jsonNumber(v any) any {
	if f, ok := v.(float64); ok {
		return int64(f)
	}
	return v
}

func workloadFacts(o Object) []string {
	var out []string
	st := FieldMap(o.Fields, "status")
	if v := Field(o.Fields, "spec", "replicas"); v != nil {
		out = append(out, fmt.Sprintf("replicas: %d wanted, %d ready, %d available, %d updated",
			FieldInt(o.Fields, "spec", "replicas"), FieldInt(st, "readyReplicas"), FieldInt(st, "availableReplicas"), FieldInt(st, "updatedReplicas")))
	}
	if s := FieldString(o.Fields, "spec", "strategy", "type"); s != "" {
		out = append(out, "strategy: "+s)
	}
	if sel := FieldStrings(o.Fields, "spec", "selector", "matchLabels"); len(sel) > 0 {
		out = append(out, "selector: "+strings.Join(mapLines(sel), ","))
	}
	for _, c := range containersOf(FieldMap(o.Fields, "spec", "template", "spec")) {
		line := "container " + FieldString(c, "name") + "  " + FieldString(c, "image")
		out = append(out, line)
		if res := resourcesText(c); res != "" {
			out = append(out, "    "+res)
		}
	}
	return out
}

func ingressRules(o Object) []string {
	var out []string
	if cls := FieldString(o.Fields, "spec", "ingressClassName"); cls != "" {
		out = append(out, "class: "+cls)
	}
	for _, r := range FieldList(o.Fields, "spec", "rules") {
		rm, _ := r.(map[string]any)
		host := FieldString(rm, "host")
		if host == "" {
			host = "*"
		}
		for _, p := range FieldList(FieldMap(rm, "http"), "paths") {
			pm, _ := p.(map[string]any)
			out = append(out, fmt.Sprintf("%s%s → %s", host, FieldString(pm, "path"), FieldString(pm, "backend", "service", "name")))
		}
	}
	return out
}

// dataKeys lists the keys of a config map or secret with the size of each
// value; for a secret, the value is already only a size.
func dataKeys(o Object, field string, secret bool) []string {
	data := FieldMap(o.Fields, field)
	keys := make([]string, 0, len(data))
	for k := range data {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var out []string
	for _, k := range keys {
		s, _ := data[k].(string)
		switch {
		case secret:
			out = append(out, k+": "+s) // "<12 bytes>"
		case len(s) > 80 || strings.Contains(s, "\n"):
			out = append(out, fmt.Sprintf("%s: (%d bytes)", k, len(s)))
		default:
			out = append(out, k+": "+s)
		}
	}
	return out
}

func bindingFacts(o Object) []string {
	var out []string
	ref := FieldMap(o.Fields, "roleRef")
	out = append(out, "grants "+FieldString(ref, "kind")+" "+FieldString(ref, "name"))
	for _, s := range FieldList(o.Fields, "subjects") {
		sm, _ := s.(map[string]any)
		line := "to " + FieldString(sm, "kind") + " " + FieldString(sm, "name")
		if ns := FieldString(sm, "namespace"); ns != "" {
			line += " (" + ns + ")"
		}
		out = append(out, line)
	}
	return out
}

// RuleLines writes the rules of a Role or ClusterRole in words: "get, list,
// watch on pods, pods/log" (with the API group when it is not the core).
func RuleLines(rules []any) []string {
	var out []string
	for _, r := range rules {
		rm, ok := r.(map[string]any)
		if !ok {
			continue
		}
		verbs, resources := stringsOf(FieldList(rm, "verbs")), stringsOf(FieldList(rm, "resources"))
		groups := stringsOf(FieldList(rm, "apiGroups"))
		urls := stringsOf(FieldList(rm, "nonResourceURLs"))
		var target string
		switch {
		case len(resources) > 0:
			target = strings.Join(resources, ", ")
			if g := groupsText(groups); g != "" {
				target += " (" + g + ")"
			}
			if names := stringsOf(FieldList(rm, "resourceNames")); len(names) > 0 {
				target += " named " + strings.Join(names, ", ")
			}
		case len(urls) > 0:
			target = "URLs " + strings.Join(urls, ", ")
		default:
			continue
		}
		out = append(out, strings.Join(verbs, ", ")+" on "+target)
	}
	return out
}

func groupsText(groups []string) string {
	var named []string
	for _, g := range groups {
		switch g {
		case "":
		case "*":
			named = append(named, "any group")
		default:
			named = append(named, g)
		}
	}
	return strings.Join(named, ", ")
}

func stringsOf(l []any) []string {
	var out []string
	for _, v := range l {
		if s, ok := v.(string); ok {
			out = append(out, s)
		}
	}
	return out
}
