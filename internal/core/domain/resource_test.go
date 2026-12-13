package domain

import (
	"strings"
	"testing"
)

func kinds() []ResourceKind {
	list := []string{"get", "list", "watch"}
	return []ResourceKind{
		{Version: "v1", Name: "pods", Singular: "pod", Kind: "Pod", ShortNames: []string{"po"}, Namespaced: true, Verbs: list},
		{Version: "v1", Name: "services", Singular: "service", Kind: "Service", ShortNames: []string{"svc"}, Namespaced: true, Verbs: list},
		{Version: "v1", Name: "events", Singular: "event", Kind: "Event", ShortNames: []string{"ev"}, Namespaced: true, Verbs: list},
		{Group: "events.k8s.io", Version: "v1", Name: "events", Singular: "event", Kind: "Event", ShortNames: []string{"ev"}, Namespaced: true, Verbs: list},
		{Group: "apps", Version: "v1", Name: "deployments", Singular: "deployment", Kind: "Deployment", ShortNames: []string{"deploy"}, Namespaced: true, Verbs: list},
		{Group: "apps", Version: "v1", Name: "replicasets", Singular: "replicaset", Kind: "ReplicaSet", ShortNames: []string{"rs"}, Namespaced: true, Verbs: list},
		{Version: "v1", Name: "nodes", Singular: "node", Kind: "Node", ShortNames: []string{"no"}, Verbs: list},
		{Group: "authorization.k8s.io", Version: "v1", Name: "selfsubjectaccessreviews", Kind: "SelfSubjectAccessReview", Verbs: []string{"create"}},
		{Group: "example.org", Version: "v1", Name: "widgets", Singular: "widget", Kind: "Widget", Namespaced: true, Verbs: list},
	}
}

func TestResolveKind(t *testing.T) {
	for _, tc := range []struct{ word, want string }{
		{"pods", "pods"},
		{"po", "pods"},
		{"Pod", "pods"},
		{"svc", "services"},
		{"deploy", "deployments.apps"},
		{"deployments.apps", "deployments.apps"},
		{"replicaset.apps", "replicasets.apps"},
		{"events", "events"}, // two groups serve it: the core group wins
		{"events.events.k8s.io", "events.events.k8s.io"},
		{"widgets", "widgets.example.org"},
		{"widget", "widgets.example.org"},
		{"node", "nodes"},
	} {
		k, ok := ResolveKind(kinds(), tc.word)
		if !ok || k.Qualified() != tc.want {
			t.Errorf("%q: got %q %v, want %q", tc.word, k.Qualified(), ok, tc.want)
		}
	}
	if _, ok := ResolveKind(kinds(), "selfsubjectaccessreviews"); ok {
		t.Error("a kind with no list verb is not browsable")
	}
	if _, ok := ResolveKind(kinds(), "nothing"); ok {
		t.Error("an unknown word resolved")
	}
	if _, ok := ResolveKind(kinds(), ""); ok {
		t.Error("an empty word resolved")
	}
}

func TestSuggest(t *testing.T) {
	names := func(ks []ResourceKind) string {
		var out []string
		for _, k := range ks {
			out = append(out, k.Qualified())
		}
		return strings.Join(out, " ")
	}
	if got := names(Suggest(kinds(), "po", 0)); got != "pods" {
		t.Errorf("po: %s", got)
	}
	if got := names(Suggest(kinds(), "e", 0)); !strings.HasPrefix(got, "events events.events.k8s.io ") {
		t.Errorf("e: %s", got)
	}
	if got := names(Suggest(kinds(), "", 3)); got != "events nodes pods" {
		t.Errorf("empty, limit 3: %s", got)
	}
	if got := names(Suggest(kinds(), "set", 0)); got != "replicasets.apps" {
		t.Errorf("a name containing the word comes after prefixes: %s", got)
	}
	if got := Suggest(kinds(), "zzz", 0); len(got) != 0 {
		t.Errorf("zzz: %v", got)
	}
}

func TestStatusHealth(t *testing.T) {
	for cell, want := range map[string]Health{
		"Running": HealthOK, "Bound": HealthOK, "Active": HealthOK, "True": HealthOK, "Complete": HealthOK, "Ready": HealthOK,
		"3/3": HealthOK, "1/2": HealthWarn, "0/1": HealthBad, "0/0": HealthUnknown,
		"Pending": HealthWarn, "ContainerCreating": HealthWarn, "Terminating": HealthWarn, "Init:0/2": HealthWarn, "Init:1/3": HealthWarn,
		"CrashLoopBackOff": HealthBad, "Init:CrashLoopBackOff": HealthBad, "ImagePullBackOff": HealthBad, "Error": HealthBad,
		"False": HealthBad, "OOMKilled": HealthBad, "Evicted": HealthBad, "Failed": HealthBad, "Lost": HealthBad, "Signal:9": HealthBad,
		"": HealthUnknown, "<none>": HealthUnknown, "something else": HealthUnknown, "NotReady": HealthBad,
	} {
		if got := StatusHealth(cell); got != want {
			t.Errorf("%q: %v, want %v", cell, got, want)
		}
	}
}

func TestRowHealth(t *testing.T) {
	tbl := ResourceTable{Columns: []string{"Name", "Ready", "Status", "Restarts"}}
	for _, tc := range []struct {
		cells []string
		want  Health
	}{
		{[]string{"a", "1/1", "Running", "0"}, HealthOK},
		{[]string{"a", "0/1", "Running", "0"}, HealthWarn}, // running, not ready: still starting
		{[]string{"a", "0/1", "CrashLoopBackOff", "9"}, HealthBad},
		{[]string{"a", "0/1", "Pending", "0"}, HealthWarn},
	} {
		if got := tbl.RowHealth(ResourceRow{Cells: tc.cells}); got != tc.want {
			t.Errorf("%v: %v, want %v", tc.cells, got, tc.want)
		}
	}
	noStatus := ResourceTable{Columns: []string{"Name", "Age"}}
	if noStatus.RowHealth(ResourceRow{Cells: []string{"x", "3d"}}) != HealthUnknown {
		t.Error("a table with no status column has no health")
	}
	deploy := ResourceTable{Columns: []string{"Name", "Ready", "Up-to-date", "Available"}}
	if got := deploy.RowHealth(ResourceRow{Cells: []string{"d", "1/2", "2", "1"}}); got != HealthWarn {
		t.Errorf("a deployment with 1/2 ready: %v", got)
	}
}

func TestTruncated(t *testing.T) {
	if !(ResourceTable{Total: 5, Rows: make([]ResourceRow, 3)}).Truncated() || (ResourceTable{Total: 3, Rows: make([]ResourceRow, 3)}).Truncated() {
		t.Error("Truncated")
	}
}
