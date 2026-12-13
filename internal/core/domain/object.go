package domain

import (
	"sort"
	"strings"
	"time"
)

// Field returns the value at a path of keys in a decoded JSON tree, nil
// when any step is missing or is not a map.
func Field(m map[string]any, path ...string) any {
	var cur any = m
	for _, p := range path {
		mm, ok := cur.(map[string]any)
		if !ok {
			return nil
		}
		cur = mm[p]
	}
	return cur
}

// FieldString is Field as a string ("" when it is not one).
func FieldString(m map[string]any, path ...string) string {
	s, _ := Field(m, path...).(string)
	return s
}

// FieldMap is Field as a map (nil when it is not one).
func FieldMap(m map[string]any, path ...string) map[string]any {
	mm, _ := Field(m, path...).(map[string]any)
	return mm
}

// FieldList is Field as a list (nil when it is not one).
func FieldList(m map[string]any, path ...string) []any {
	l, _ := Field(m, path...).([]any)
	return l
}

// FieldInt is Field as an integer (0 when it is not a number).
func FieldInt(m map[string]any, path ...string) int64 {
	switch n := Field(m, path...).(type) {
	case float64:
		return int64(n)
	case int64:
		return n
	case int:
		return int64(n)
	}
	return 0
}

// FieldStrings reads a map of strings ({"app": "x"}).
func FieldStrings(m map[string]any, path ...string) map[string]string {
	src := FieldMap(m, path...)
	if len(src) == 0 {
		return nil
	}
	out := make(map[string]string, len(src))
	for k, v := range src {
		if s, ok := v.(string); ok {
			out[k] = s
		}
	}
	return out
}

// ObjectFromFields builds an Object from the tree the API returned: the
// metadata, the owners and the conditions are read into typed fields; the
// tree is kept as it is.
func ObjectFromFields(kind ResourceKind, fields map[string]any) Object {
	o := Object{
		Kind:        FieldString(fields, "kind"),
		APIVersion:  FieldString(fields, "apiVersion"),
		Labels:      FieldStrings(fields, "metadata", "labels"),
		Annotations: FieldStrings(fields, "metadata", "annotations"),
		Fields:      fields,
	}
	if o.Kind == "" {
		o.Kind = kind.Kind
	}
	o.Ref = ObjectRef{Kind: kind, Namespace: FieldString(fields, "metadata", "namespace"), Name: FieldString(fields, "metadata", "name")}
	o.Created = ParseTime(FieldString(fields, "metadata", "creationTimestamp"))
	o.Deleting = FieldString(fields, "metadata", "deletionTimestamp") != ""
	o.Owners = OwnersOf(FieldMap(fields, "metadata"))
	for _, c := range FieldList(fields, "status", "conditions") {
		cm, ok := c.(map[string]any)
		if !ok {
			continue
		}
		o.Conditions = append(o.Conditions, Condition{
			Type: FieldString(cm, "type"), Status: FieldString(cm, "status"),
			Reason: FieldString(cm, "reason"), Message: FieldString(cm, "message"),
		})
	}
	return o
}

// OwnersOf reads metadata.ownerReferences from a metadata map.
func OwnersOf(meta map[string]any) []OwnerRef {
	var out []OwnerRef
	for _, r := range FieldList(meta, "ownerReferences") {
		rm, ok := r.(map[string]any)
		if !ok {
			continue
		}
		ctl, _ := rm["controller"].(bool)
		out = append(out, OwnerRef{
			APIVersion: FieldString(rm, "apiVersion"), Kind: FieldString(rm, "kind"),
			Name: FieldString(rm, "name"), Controller: ctl,
		})
	}
	return out
}

// ParseTime reads an RFC 3339 time, zero when it is not one.
func ParseTime(s string) time.Time {
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		return time.Time{}
	}
	return t
}

// A Relation is a link from an object to another one, or to a set of them,
// that a person follows with the keyboard. Kind is a word ResolveKind
// understands. Exactly one of Name, Selector and OnNode is set.
type Relation struct {
	Label     string // what the link is: "node", "owner", "PVC"
	Kind      string // "nodes", "persistentvolumeclaims", "replicaset.apps"
	Namespace string // "" means the object's own namespace (or none, for a cluster kind)
	Name      string // one object
	Selector  map[string]string
	OnNode    string // the pods running on this node
	// Down is true for links that lead to what the object owns or selects,
	// false for those that lead to what it depends on or belongs to.
	Down bool
}

// Relations lists the links of an object that the shape of the Kubernetes
// API gives, by kind: owners from metadata, then the table of core links
// (docs/plan/M28-resource-browser.md §6.3). Each row of the table is tested.
// The result has no duplicates and a stable order.
func Relations(o Object) []Relation {
	var out []Relation
	seen := map[string]bool{}
	add := func(r Relation) {
		id := r.Label + "|" + r.Kind + "|" + r.Namespace + "|" + r.Name + "|" + r.OnNode + "|" + selectorString(r.Selector)
		if !seen[id] && (r.Name != "" || len(r.Selector) > 0 || r.OnNode != "") {
			seen[id] = true
			out = append(out, r)
		}
	}
	for _, ow := range o.Owners {
		add(Relation{Label: "owner", Kind: ownerWord(ow), Name: ow.Name})
	}
	spec := FieldMap(o.Fields, "spec")
	switch o.Ref.Kind.Kind {
	case "Pod":
		podRelations(spec, add)
	case "Service":
		add(Relation{Label: "pods", Kind: "pods", Selector: FieldStrings(spec, "selector"), Down: true})
	case "Ingress":
		ingressRelations(spec, add)
	case "PersistentVolumeClaim":
		add(Relation{Label: "volume", Kind: "persistentvolumes", Name: FieldString(spec, "volumeName")})
		add(Relation{Label: "storage class", Kind: "storageclasses", Name: FieldString(spec, "storageClassName")})
	case "PersistentVolume":
		add(Relation{Label: "storage class", Kind: "storageclasses", Name: FieldString(spec, "storageClassName")})
		add(Relation{Label: "claim", Kind: "persistentvolumeclaims", Namespace: FieldString(spec, "claimRef", "namespace"), Name: FieldString(spec, "claimRef", "name")})
	case "Node":
		add(Relation{Label: "pods on this node", Kind: "pods", OnNode: o.Ref.Name, Down: true})
	case "Deployment", "StatefulSet", "DaemonSet", "ReplicaSet", "ReplicationController", "Job":
		add(Relation{Label: "pods", Kind: "pods", Selector: FieldStrings(spec, "selector", "matchLabels"), Down: true})
	case "HorizontalPodAutoscaler":
		add(Relation{Label: "target", Kind: refWord(FieldString(spec, "scaleTargetRef", "apiVersion"), FieldString(spec, "scaleTargetRef", "kind")), Name: FieldString(spec, "scaleTargetRef", "name")})
	case "RoleBinding", "ClusterRoleBinding":
		bindingRelations(o, spec, add)
	case "Event":
		inv := FieldMap(o.Fields, "involvedObject")
		add(Relation{
			Label: "object", Kind: refWord(FieldString(inv, "apiVersion"), FieldString(inv, "kind")),
			Namespace: FieldString(inv, "namespace"), Name: FieldString(inv, "name"),
		})
	case "EndpointSlice", "Endpoints":
		add(Relation{Label: "service", Kind: "services", Name: o.Labels["kubernetes.io/service-name"]})
		if o.Ref.Kind.Kind == "Endpoints" {
			add(Relation{Label: "service", Kind: "services", Name: o.Ref.Name})
		}
	}
	return out
}

// bindingRelations links a binding to the role it grants and to its
// service account subjects. The spec of a binding is at the top level.
func bindingRelations(o Object, _ map[string]any, add func(Relation)) {
	ref := FieldMap(o.Fields, "roleRef")
	kind := "roles"
	if FieldString(ref, "kind") == "ClusterRole" {
		kind = "clusterroles"
	}
	add(Relation{Label: "role", Kind: kind, Name: FieldString(ref, "name")})
	for _, s := range FieldList(o.Fields, "subjects") {
		sm, ok := s.(map[string]any)
		if !ok || FieldString(sm, "kind") != "ServiceAccount" {
			continue
		}
		ns := FieldString(sm, "namespace")
		add(Relation{Label: "subject", Kind: "serviceaccounts", Namespace: ns, Name: FieldString(sm, "name")})
	}
}

func podRelations(spec map[string]any, add func(Relation)) {
	add(Relation{Label: "node", Kind: "nodes", Name: FieldString(spec, "nodeName")})
	add(Relation{Label: "service account", Kind: "serviceaccounts", Name: FieldString(spec, "serviceAccountName")})
	for _, v := range FieldList(spec, "volumes") {
		vm, ok := v.(map[string]any)
		if !ok {
			continue
		}
		add(Relation{Label: "PVC", Kind: "persistentvolumeclaims", Name: FieldString(vm, "persistentVolumeClaim", "claimName")})
		add(Relation{Label: "config map", Kind: "configmaps", Name: FieldString(vm, "configMap", "name")})
		add(Relation{Label: "secret", Kind: "secrets", Name: FieldString(vm, "secret", "secretName")})
		for _, src := range FieldList(vm, "projected", "sources") {
			sm, ok := src.(map[string]any)
			if !ok {
				continue
			}
			add(Relation{Label: "config map", Kind: "configmaps", Name: FieldString(sm, "configMap", "name")})
			add(Relation{Label: "secret", Kind: "secrets", Name: FieldString(sm, "secret", "name")})
		}
	}
	for _, list := range []string{"initContainers", "containers"} {
		for _, c := range FieldList(spec, list) {
			cm, ok := c.(map[string]any)
			if !ok {
				continue
			}
			for _, ef := range FieldList(cm, "envFrom") {
				em, _ := ef.(map[string]any)
				add(Relation{Label: "config map", Kind: "configmaps", Name: FieldString(em, "configMapRef", "name")})
				add(Relation{Label: "secret", Kind: "secrets", Name: FieldString(em, "secretRef", "name")})
			}
			for _, e := range FieldList(cm, "env") {
				em, _ := e.(map[string]any)
				add(Relation{Label: "config map", Kind: "configmaps", Name: FieldString(em, "valueFrom", "configMapKeyRef", "name")})
				add(Relation{Label: "secret", Kind: "secrets", Name: FieldString(em, "valueFrom", "secretKeyRef", "name")})
			}
		}
	}
}

func ingressRelations(spec map[string]any, add func(Relation)) {
	add(Relation{Label: "service", Kind: "services", Name: FieldString(spec, "defaultBackend", "service", "name"), Down: true})
	for _, r := range FieldList(spec, "rules") {
		rm, _ := r.(map[string]any)
		for _, p := range FieldList(FieldMap(rm, "http"), "paths") {
			pm, _ := p.(map[string]any)
			add(Relation{Label: "service", Kind: "services", Name: FieldString(pm, "backend", "service", "name"), Down: true})
		}
	}
	for _, t := range FieldList(spec, "tls") {
		tm, _ := t.(map[string]any)
		add(Relation{Label: "secret", Kind: "secrets", Name: FieldString(tm, "secretName")})
	}
}

// ownerWord is the word that resolves an owner's kind: "replicaset.apps".
func ownerWord(o OwnerRef) string { return refWord(o.APIVersion, o.Kind) }

// refWord writes "kind.group" from an apiVersion and a kind ("apps/v1",
// "Deployment" → "deployment.apps"; "v1", "Pod" → "pod").
func refWord(apiVersion, kind string) string {
	if kind == "" {
		return ""
	}
	group, _, found := strings.Cut(apiVersion, "/")
	if !found {
		return strings.ToLower(kind)
	}
	return strings.ToLower(kind) + "." + group
}

func selectorString(s map[string]string) string {
	keys := make([]string, 0, len(s))
	for k := range s {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var b strings.Builder
	for _, k := range keys {
		b.WriteString(k + "=" + s[k] + ",")
	}
	return b.String()
}

// OwnedKinds are the words of the kinds scanned, in the environment's
// namespaces, to find what an object owns (it has no list of its children:
// each child points to its owner).
var OwnedKinds = []string{"replicaset.apps", "pods", "job.batch", "controllerrevision.apps"}

// OwnedBy reports whether meta names the object as its owner.
func OwnedBy(meta ObjectMeta, owner ObjectRef) bool {
	if meta.Ref.Namespace != owner.Namespace && owner.Namespace != "" {
		return false
	}
	for _, ow := range meta.Owners {
		if ow.Name == owner.Name && strings.EqualFold(ow.Kind, owner.Kind.Kind) {
			return true
		}
	}
	return false
}

// ConfiguredRelation is a link a team declares for a kind the core table does
// not know (a custom resource): on objects of Kind, the value at Field (a
// dotted path; a "*" segment walks every element of a list) names an object
// of kind To, in the object's namespace.
type ConfiguredRelation struct {
	Kind  string // a word ResolveKind understands: "widgets.demo.example.dev"
	Field string // "spec.deploymentRef.name", "spec.targets.*.name"
	To    string // the kind it points to: "deployments.apps"
	Label string // what the link is called on screen; default: To
}

// FieldValues reads the strings at a dotted path; a "*" segment walks the
// elements of a list.
func FieldValues(m map[string]any, path string) []string {
	var out []string
	var walk func(cur any, parts []string)
	walk = func(cur any, parts []string) {
		if len(parts) == 0 {
			if s, ok := cur.(string); ok && s != "" {
				out = append(out, s)
			}
			return
		}
		switch t := cur.(type) {
		case map[string]any:
			walk(t[parts[0]], parts[1:])
		case []any:
			if parts[0] == "*" {
				for _, e := range t {
					walk(e, parts[1:])
				}
			}
		}
	}
	walk(m, strings.Split(path, "."))
	return out
}

// RelationsWith is Relations plus the links a team configured for the
// object's kind.
func RelationsWith(o Object, extra []ConfiguredRelation) []Relation {
	out := Relations(o)
	for _, c := range extra {
		if !o.Ref.Kind.Is(c.Kind) {
			continue
		}
		label := c.Label
		if label == "" {
			label = c.To
		}
		for _, name := range FieldValues(o.Fields, c.Field) {
			dup := false
			for _, r := range out {
				if r.Kind == c.To && r.Name == name && r.Label == label {
					dup = true
				}
			}
			if !dup {
				out = append(out, Relation{Label: label, Kind: c.To, Name: name})
			}
		}
	}
	return out
}
