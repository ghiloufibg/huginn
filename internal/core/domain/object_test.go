package domain

import (
	"encoding/json"
	"strings"
	"testing"
)

func decode(t *testing.T, s string) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal([]byte(s), &m); err != nil {
		t.Fatal(err)
	}
	return m
}

func objectOf(t *testing.T, kind ResourceKind, s string) Object {
	t.Helper()
	return ObjectFromFields(kind, decode(t, s))
}

var (
	podKind     = ResourceKind{Version: "v1", Name: "pods", Singular: "pod", Kind: "Pod", Namespaced: true}
	svcKind     = ResourceKind{Version: "v1", Name: "services", Kind: "Service", Namespaced: true}
	ingKind     = ResourceKind{Group: "networking.k8s.io", Version: "v1", Name: "ingresses", Kind: "Ingress", Namespaced: true}
	pvcKind     = ResourceKind{Version: "v1", Name: "persistentvolumeclaims", Kind: "PersistentVolumeClaim", Namespaced: true}
	pvKind      = ResourceKind{Version: "v1", Name: "persistentvolumes", Kind: "PersistentVolume"}
	nodeKind    = ResourceKind{Version: "v1", Name: "nodes", Kind: "Node"}
	deployKind  = ResourceKind{Group: "apps", Version: "v1", Name: "deployments", Kind: "Deployment", Namespaced: true}
	eventKind   = ResourceKind{Version: "v1", Name: "events", Kind: "Event", Namespaced: true}
	bindingKind = ResourceKind{Group: "rbac.authorization.k8s.io", Version: "v1", Name: "rolebindings", Kind: "RoleBinding", Namespaced: true}
	hpaKind     = ResourceKind{Group: "autoscaling", Version: "v2", Name: "horizontalpodautoscalers", Kind: "HorizontalPodAutoscaler", Namespaced: true}
)

func TestObjectFromFields(t *testing.T) {
	o := objectOf(t, podKind, `{"apiVersion":"v1","kind":"Pod","metadata":{"name":"p","namespace":"n","creationTimestamp":"2026-01-02T03:04:05Z",
	"labels":{"app":"x"},"annotations":{"a":"b"},"deletionTimestamp":"2026-01-03T00:00:00Z",
	"ownerReferences":[{"apiVersion":"apps/v1","kind":"ReplicaSet","name":"rs-1","controller":true}]},
	"status":{"conditions":[{"type":"Ready","status":"True"},{"type":"PodScheduled","status":"False","reason":"Unschedulable","message":"no nodes"}]}}`)
	if o.Ref.Name != "p" || o.Ref.Namespace != "n" || o.Kind != "Pod" || !o.Deleting || o.Labels["app"] != "x" || o.Annotations["a"] != "b" {
		t.Errorf("metadata: %+v", o)
	}
	if o.Created.Year() != 2026 || len(o.Owners) != 1 || o.Owners[0].Name != "rs-1" || !o.Owners[0].Controller {
		t.Errorf("created/owners: %+v", o)
	}
	if len(o.Conditions) != 2 || o.Conditions[1].Reason != "Unschedulable" || o.Conditions[1].Message != "no nodes" {
		t.Errorf("conditions: %+v", o.Conditions)
	}
	if o.YAML() == "" {
		t.Error("YAML")
	}
}

func rel(rs []Relation, label, name string) bool {
	for _, r := range rs {
		if r.Label == label && (r.Name == name || name == "*") {
			return true
		}
	}
	return false
}

func TestPodRelations(t *testing.T) {
	o := objectOf(t, podKind, `{"kind":"Pod","metadata":{"name":"p","namespace":"n","ownerReferences":[{"apiVersion":"apps/v1","kind":"ReplicaSet","name":"rs-1"}]},
	"spec":{"nodeName":"node-a","serviceAccountName":"sa",
	"volumes":[{"persistentVolumeClaim":{"claimName":"data"}},{"configMap":{"name":"cm1"}},{"secret":{"secretName":"s1"}},
	  {"projected":{"sources":[{"configMap":{"name":"cm2"}},{"secret":{"name":"s2"}}]}}],
	"initContainers":[{"envFrom":[{"configMapRef":{"name":"cm3"}}]}],
	"containers":[{"envFrom":[{"secretRef":{"name":"s3"}}],"env":[{"valueFrom":{"configMapKeyRef":{"name":"cm4"}}},{"valueFrom":{"secretKeyRef":{"name":"s4"}}},{"value":"x"}]}]}}`)
	rs := Relations(o)
	for _, w := range []struct{ label, name string }{
		{"owner", "rs-1"},
		{"node", "node-a"},
		{"service account", "sa"},
		{"PVC", "data"},
		{"config map", "cm1"},
		{"config map", "cm2"},
		{"config map", "cm3"},
		{"config map", "cm4"},
		{"secret", "s1"},
		{"secret", "s2"},
		{"secret", "s3"},
		{"secret", "s4"},
	} {
		if !rel(rs, w.label, w.name) {
			t.Errorf("missing %s %s in %+v", w.label, w.name, rs)
		}
	}
	if rs[0].Label != "owner" || rs[0].Kind != "replicaset.apps" {
		t.Errorf("the owner comes first and resolves by its group: %+v", rs[0])
	}
	if again := Relations(o); len(again) != len(rs) {
		t.Error("not stable")
	}
	bare := objectOf(t, podKind, `{"kind":"Pod","metadata":{"name":"p"},"spec":{"containers":[{"env":[{"valueFrom":{}}]}]}}`)
	if r := Relations(bare); len(r) != 0 {
		t.Errorf("a pod with no links: %+v", r)
	}
}

func TestServiceAndIngressRelations(t *testing.T) {
	svc := objectOf(t, svcKind, `{"kind":"Service","metadata":{"name":"s","namespace":"n"},"spec":{"selector":{"app":"x"}}}`)
	rs := Relations(svc)
	if len(rs) != 1 || rs[0].Kind != "pods" || rs[0].Selector["app"] != "x" || !rs[0].Down {
		t.Errorf("service: %+v", rs)
	}
	headless := objectOf(t, svcKind, `{"kind":"Service","metadata":{"name":"s"},"spec":{}}`)
	if len(Relations(headless)) != 0 {
		t.Error("a service without selector selects nothing")
	}
	ing := objectOf(t, ingKind, `{"kind":"Ingress","metadata":{"name":"i"},"spec":{"defaultBackend":{"service":{"name":"d"}},
	"rules":[{"http":{"paths":[{"backend":{"service":{"name":"a"}}},{"backend":{"service":{"name":"b"}}}]}},{}],
	"tls":[{"secretName":"cert"}]}}`)
	rs = Relations(ing)
	for _, n := range []string{"d", "a", "b"} {
		if !rel(rs, "service", n) {
			t.Errorf("ingress → service %s: %+v", n, rs)
		}
	}
	if !rel(rs, "secret", "cert") {
		t.Errorf("ingress tls: %+v", rs)
	}
}

func TestStorageNodeAndOtherRelations(t *testing.T) {
	pvc := objectOf(t, pvcKind, `{"kind":"PersistentVolumeClaim","metadata":{"name":"c","namespace":"n"},"spec":{"volumeName":"pv-1","storageClassName":"fast"}}`)
	rs := Relations(pvc)
	if !rel(rs, "volume", "pv-1") || !rel(rs, "storage class", "fast") {
		t.Errorf("pvc: %+v", rs)
	}
	pv := objectOf(t, pvKind, `{"kind":"PersistentVolume","metadata":{"name":"pv-1"},"spec":{"storageClassName":"fast","claimRef":{"namespace":"n","name":"c"}}}`)
	rs = Relations(pv)
	if !rel(rs, "claim", "c") || rs[len(rs)-1].Namespace != "n" || !rel(rs, "storage class", "fast") {
		t.Errorf("pv: %+v", rs)
	}
	node := objectOf(t, nodeKind, `{"kind":"Node","metadata":{"name":"node-a"}}`)
	rs = Relations(node)
	if len(rs) != 1 || rs[0].OnNode != "node-a" || rs[0].Kind != "pods" {
		t.Errorf("node: %+v", rs)
	}
	dep := objectOf(t, deployKind, `{"kind":"Deployment","metadata":{"name":"d","namespace":"n"},"spec":{"selector":{"matchLabels":{"app":"x"}}}}`)
	if rs = Relations(dep); len(rs) != 1 || rs[0].Selector["app"] != "x" {
		t.Errorf("deployment: %+v", rs)
	}
	hpa := objectOf(t, hpaKind, `{"kind":"HorizontalPodAutoscaler","metadata":{"name":"h"},"spec":{"scaleTargetRef":{"apiVersion":"apps/v1","kind":"Deployment","name":"d"}}}`)
	if rs = Relations(hpa); len(rs) != 1 || rs[0].Kind != "deployment.apps" || rs[0].Name != "d" {
		t.Errorf("hpa: %+v", rs)
	}
	ev := objectOf(t, eventKind, `{"kind":"Event","metadata":{"name":"e","namespace":"n"},"involvedObject":{"apiVersion":"v1","kind":"Pod","name":"p","namespace":"n"}}`)
	if rs = Relations(ev); len(rs) != 1 || rs[0].Kind != "pod" || rs[0].Name != "p" || rs[0].Namespace != "n" {
		t.Errorf("event: %+v", rs)
	}
	rb := objectOf(t, bindingKind, `{"kind":"RoleBinding","metadata":{"name":"b","namespace":"n"},"roleRef":{"kind":"ClusterRole","name":"view"},
	"subjects":[{"kind":"ServiceAccount","name":"sa","namespace":"n"},{"kind":"User","name":"bob"}]}`)
	rs = Relations(rb)
	if len(rs) != 2 || rs[0].Kind != "clusterroles" || rs[1].Kind != "serviceaccounts" {
		t.Errorf("binding: %+v", rs)
	}
}

func TestOwnedBy(t *testing.T) {
	dep := ObjectRef{Kind: deployKind, Namespace: "n", Name: "d"}
	child := ObjectMeta{Ref: ObjectRef{Namespace: "n", Name: "rs"}, Owners: []OwnerRef{{Kind: "Deployment", Name: "d"}}}
	if !OwnedBy(child, dep) {
		t.Error("owned")
	}
	child.Ref.Namespace = "other"
	if OwnedBy(child, dep) {
		t.Error("another namespace")
	}
	child.Ref.Namespace, child.Owners[0].Name = "n", "e"
	if OwnedBy(child, dep) {
		t.Error("another name")
	}
}

func TestFieldHelpers(t *testing.T) {
	m := decode(t, `{"a":{"b":{"c":"x","n":3,"l":[1],"m":{"k":"v","z":1}}}}`)
	if FieldString(m, "a", "b", "c") != "x" || FieldString(m, "a", "x", "c") != "" || FieldInt(m, "a", "b", "n") != 3 ||
		len(FieldList(m, "a", "b", "l")) != 1 || FieldStrings(m, "a", "b", "m")["k"] != "v" || len(FieldStrings(m, "nope")) != 0 {
		t.Error("field helpers")
	}
	if FieldString(m, "a", "b", "c", "d") != "" {
		t.Error("a path through a string")
	}
}

func TestFieldValuesAndConfiguredRelations(t *testing.T) {
	f := decode(t, `{"spec":{"deploymentRef":{"name":"web"},"targets":[{"name":"a"},{"name":"b"},{"x":1},{"name":""}],"n":3}}`)
	for path, want := range map[string]string{
		"spec.deploymentRef.name": "web", "spec.targets.*.name": "a,b", "spec.n": "", "spec.missing.name": "", "spec.deploymentRef.name.x": "",
	} {
		if got := strings.Join(FieldValues(f, path), ","); got != want {
			t.Errorf("%s: %q, want %q", path, got, want)
		}
	}
	widget := ResourceKind{Group: "demo.example.dev", Version: "v1", Name: "widgets", Singular: "widget", Kind: "Widget", Namespaced: true}
	o := ObjectFromFields(widget, map[string]any{"kind": "Widget", "metadata": map[string]any{"name": "w", "namespace": "n"}, "spec": f["spec"]})
	extra := []ConfiguredRelation{
		{Kind: "widgets", Field: "spec.deploymentRef.name", To: "deployments.apps", Label: "deployment"},
		{Kind: "widget.demo.example.dev", Field: "spec.targets.*.name", To: "services"},
		{Kind: "gadgets", Field: "spec.deploymentRef.name", To: "deployments.apps"}, // another kind: not applied
	}
	rs := RelationsWith(o, extra)
	var got []string
	for _, r := range rs {
		got = append(got, r.Label+":"+r.Kind+"/"+r.Name)
	}
	if want := "deployment:deployments.apps/web,services:services/a,services:services/b"; strings.Join(got, ",") != want {
		t.Errorf("%v, want %s", got, want)
	}
	if again := RelationsWith(o, append(extra, extra...)); len(again) != len(rs) {
		t.Errorf("a link configured twice appears once: %d", len(again))
	}
	if len(RelationsWith(o, nil)) != 0 {
		t.Error("a custom resource has no link without configuration")
	}
}
