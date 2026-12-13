package domain

import (
	"slices"
	"strings"
	"testing"
)

var (
	cmKind     = ResourceKind{Version: "v1", Name: "configmaps", Kind: "ConfigMap", Namespaced: true}
	secretKind = ResourceKind{Version: "v1", Name: "secrets", Kind: "Secret", Namespaced: true}
	epKind     = ResourceKind{Version: "v1", Name: "endpoints", Kind: "Endpoints", Namespaced: true}
)

// rules returns the ids of the findings, sorted.
func rules(r Report) string {
	var ids []string
	for _, f := range r.Findings {
		ids = append(ids, f.Rule)
	}
	slices.Sort(ids)
	return strings.Join(ids, " ")
}

const goodContainer = `{"name":"app","image":"r/x:v1","resources":{"requests":{"cpu":"1"},"limits":{"memory":"1Gi"}},"readinessProbe":{},"livenessProbe":{}}`

func deployObject(t *testing.T, container string, extra string) Object {
	t.Helper()
	return objectOf(t, deployKind, `{"kind":"Deployment","metadata":{"name":"d","namespace":"n"},"spec":{`+extra+`"template":{"spec":{"containers":[`+container+`]}}},"status":{"readyReplicas":1}}`)
}

func TestLintContainerRules(t *testing.T) {
	good := Lint(LintInput{Workloads: []Object{deployObject(t, goodContainer, `"replicas":1,`)}}, LintConfig{})
	if len(good.Findings) != 0 {
		t.Errorf("a well configured deployment: %v", good.Findings)
	}
	for _, tc := range []struct{ name, container, want string }{
		{"no memory limit", `{"name":"a","image":"r/x:v1","resources":{"requests":{"cpu":"1"}},"readinessProbe":{},"livenessProbe":{}}`, "HG-C-001"},
		{"no requests", `{"name":"a","image":"r/x:v1","resources":{"limits":{"memory":"1Gi"}},"readinessProbe":{},"livenessProbe":{}}`, "HG-C-002"},
		{"no readiness", `{"name":"a","image":"r/x:v1","resources":{"requests":{"cpu":"1"},"limits":{"memory":"1Gi"}},"livenessProbe":{}}`, "HG-C-003"},
		{"no liveness", `{"name":"a","image":"r/x:v1","resources":{"requests":{"cpu":"1"},"limits":{"memory":"1Gi"}},"readinessProbe":{}}`, "HG-C-004"},
		{"latest", `{"name":"a","image":"r/x:latest","resources":{"requests":{"cpu":"1"},"limits":{"memory":"1Gi"}},"readinessProbe":{},"livenessProbe":{}}`, "HG-C-005"},
		{"no tag", `{"name":"a","image":"registry:5000/x","resources":{"requests":{"cpu":"1"},"limits":{"memory":"1Gi"}},"readinessProbe":{},"livenessProbe":{}}`, "HG-C-005"},
		{"privileged", `{"name":"a","image":"r/x:v1","securityContext":{"privileged":true},"resources":{"requests":{"cpu":"1"},"limits":{"memory":"1Gi"}},"readinessProbe":{},"livenessProbe":{}}`, "HG-C-006"},
		{"root", `{"name":"a","image":"r/x:v1","securityContext":{"runAsUser":0},"resources":{"requests":{"cpu":"1"},"limits":{"memory":"1Gi"}},"readinessProbe":{},"livenessProbe":{}}`, "HG-C-007"},
	} {
		got := rules(Lint(LintInput{Workloads: []Object{deployObject(t, tc.container, `"replicas":1,`)}}, LintConfig{}))
		if got != tc.want {
			t.Errorf("%s: %q, want %q", tc.name, got, tc.want)
		}
	}
	// a digest pins the image; a tag that the team allows is fine
	pinned := `{"name":"a","image":"r/x@sha256:abc","resources":{"requests":{"cpu":"1"},"limits":{"memory":"1Gi"}},"readinessProbe":{},"livenessProbe":{}}`
	if got := rules(Lint(LintInput{Workloads: []Object{deployObject(t, pinned, `"replicas":1,`)}}, LintConfig{})); got != "" {
		t.Errorf("pinned: %q", got)
	}
	latest := strings.Replace(pinned, "r/x@sha256:abc", "r/x:latest", 1)
	if got := rules(Lint(LintInput{Workloads: []Object{deployObject(t, latest, `"replicas":1,`)}}, LintConfig{AllowedImageTags: []string{"latest"}})); got != "" {
		t.Errorf("allowed tag: %q", got)
	}
}

func TestLintLeavesSidecarsOut(t *testing.T) {
	both := `{"name":"app","image":"r/x:v1","resources":{"requests":{"cpu":"1"},"limits":{"memory":"1Gi"}},"readinessProbe":{},"livenessProbe":{}},{"name":"istio-proxy","image":"istio/proxyv2:1.24"}`
	d := deployObject(t, both, `"replicas":1,`)
	if got := rules(Lint(LintInput{Workloads: []Object{d}}, LintConfig{})); !strings.Contains(got, "HG-C-001") {
		t.Fatalf("without a filter the proxy is judged: %q", got)
	}
	skip := func(name, image string) bool { return name == "istio-proxy" }
	if got := rules(Lint(LintInput{Workloads: []Object{d}}, LintConfig{Sidecar: skip})); got != "" {
		t.Errorf("a sidecar is not judged: %q", got)
	}
}

func TestLintJobsNeedNoProbes(t *testing.T) {
	job := objectOf(t, ResourceKind{Group: "batch", Version: "v1", Name: "cronjobs", Kind: "CronJob", Namespaced: true},
		`{"kind":"CronJob","metadata":{"name":"c","namespace":"n"},"spec":{"jobTemplate":{"spec":{"template":{"spec":{"containers":[{"name":"a","image":"r/x:v1","resources":{"requests":{"cpu":"1"},"limits":{"memory":"1Gi"}}}]}}}}}}`)
	if got := rules(Lint(LintInput{Workloads: []Object{job}}, LintConfig{})); got != "" {
		t.Errorf("cron job: %q", got)
	}
}

func TestLintWorkloadReplicas(t *testing.T) {
	zero := deployObject(t, goodContainer, `"replicas":0,`)
	if got := rules(Lint(LintInput{Workloads: []Object{zero}}, LintConfig{})); got != "HG-W-001" {
		t.Errorf("zero: %q", got)
	}
	short := deployObject(t, goodContainer, `"replicas":3,`) // readyReplicas is 1
	r := Lint(LintInput{Workloads: []Object{short}}, LintConfig{})
	if rules(r) != "HG-W-002" || !strings.Contains(r.Findings[0].Message, "1 of 3") {
		t.Errorf("short: %q %v", rules(r), r.Findings)
	}
}

func podObject(t *testing.T, body string) Object {
	t.Helper()
	return objectOf(t, podKind, `{"kind":"Pod","metadata":{"name":"p","namespace":"n","labels":{"app":"x"}`+body)
}

func TestLintPodRules(t *testing.T) {
	crash := podObject(t, `},"spec":{"containers":[`+goodContainer+`]},"status":{"containerStatuses":[{"name":"app","restartCount":9,"state":{"waiting":{"reason":"CrashLoopBackOff"}}}]}}`)
	if got := rules(Lint(LintInput{Pods: []Object{crash}}, LintConfig{})); got != "HG-P-001 HG-P-002" {
		t.Errorf("crash: %q", got)
	}
	if got := rules(Lint(LintInput{Pods: []Object{crash}}, LintConfig{Restarts: 20, Disable: []string{"HG-P-002"}})); got != "" {
		t.Errorf("a higher threshold and a disabled rule: %q", got)
	}
	pending := podObject(t, `},"spec":{"containers":[`+goodContainer+`]},"status":{"phase":"Pending","conditions":[{"type":"PodScheduled","status":"False","reason":"Unschedulable","message":"0/6 nodes are available"}]}}`)
	r := Lint(LintInput{Pods: []Object{pending}}, LintConfig{})
	if rules(r) != "HG-P-003" || !strings.Contains(r.Findings[0].Message, "0/6 nodes") {
		t.Errorf("pending: %q", rules(r))
	}
	// a pod a workload controls is judged through the workload: no container rule twice
	owned := podObject(t, `,"ownerReferences":[{"kind":"ReplicaSet","name":"rs","controller":true}]},"spec":{"containers":[{"name":"a","image":"x"}]}}`)
	if got := rules(Lint(LintInput{Pods: []Object{owned}}, LintConfig{})); got != "" {
		t.Errorf("owned: %q", got)
	}
	bare := podObject(t, `},"spec":{"containers":[{"name":"a","image":"x"}]}}`)
	if got := rules(Lint(LintInput{Pods: []Object{bare}}, LintConfig{})); !strings.Contains(got, "HG-C-001") {
		t.Errorf("bare pod: %q", got)
	}
}

func TestLintServices(t *testing.T) {
	svc := objectOf(t, svcKind, `{"kind":"Service","metadata":{"name":"s","namespace":"n"},"spec":{"selector":{"app":"x"}}}`)
	ep := func(addresses string) Object {
		return objectOf(t, epKind, `{"kind":"Endpoints","metadata":{"name":"s","namespace":"n"},"subsets":[{"addresses":`+addresses+`}]}`)
	}
	if got := rules(Lint(LintInput{Services: []Object{svc}, Endpoints: []Object{ep(`[]`)}}, LintConfig{})); got != "HG-S-001" {
		t.Errorf("no endpoint: %q", got)
	}
	if got := rules(Lint(LintInput{Services: []Object{svc}, Endpoints: []Object{ep(`[{"ip":"1.2.3.4"}]`)}}, LintConfig{})); got != "" {
		t.Errorf("an endpoint: %q", got)
	}
	// with no endpoints read, the pods say whether the selector selects anything
	pod := podObject(t, `},"spec":{"containers":[`+goodContainer+`]}}`)
	other := objectOf(t, podKind, `{"kind":"Pod","metadata":{"name":"q","namespace":"n","labels":{"app":"y"}},"spec":{"containers":[]}}`)
	if got := rules(Lint(LintInput{Services: []Object{svc}, Pods: []Object{other}}, LintConfig{})); got != "HG-S-002" {
		t.Errorf("selects nothing: %q", got)
	}
	if got := rules(Lint(LintInput{Services: []Object{svc}, Pods: []Object{pod}}, LintConfig{})); strings.Contains(got, "HG-S-002") {
		t.Errorf("selects a pod: %q", got)
	}
	ext := objectOf(t, svcKind, `{"kind":"Service","metadata":{"name":"e","namespace":"n"},"spec":{"type":"ExternalName"}}`)
	if got := rules(Lint(LintInput{Services: []Object{ext}, Endpoints: []Object{}}, LintConfig{})); got != "" {
		t.Errorf("external name: %q", got)
	}
}

func TestLintIngressClaimsAndConfigs(t *testing.T) {
	svc := objectOf(t, svcKind, `{"kind":"Service","metadata":{"name":"s","namespace":"n"},"spec":{}}`)
	ing := objectOf(t, ingKind, `{"kind":"Ingress","metadata":{"name":"i","namespace":"n"},"spec":{"rules":[{"http":{"paths":[{"backend":{"service":{"name":"s"}}},{"backend":{"service":{"name":"gone"}}}]}}]}}`)
	r := Lint(LintInput{Services: []Object{svc}, Ingresses: []Object{ing}}, LintConfig{})
	if rules(r) != "HG-I-001" || !strings.Contains(r.Findings[0].Message, `"gone"`) {
		t.Errorf("ingress: %q %v", rules(r), r.Findings)
	}
	pvc := func(phase string) Object {
		return objectOf(t, pvcKind, `{"kind":"PersistentVolumeClaim","metadata":{"name":"c","namespace":"n"},"status":{"phase":"`+phase+`"}}`)
	}
	for phase, want := range map[string]string{"Pending": "HG-V-001", "Lost": "HG-V-001", "Bound": ""} {
		if got := rules(Lint(LintInput{PVCs: []Object{pvc(phase)}}, LintConfig{})); got != want {
			t.Errorf("claim %s: %q", phase, got)
		}
	}
	pod := podObject(t, `},"spec":{"volumes":[{"configMap":{"name":"used"}}],"containers":[`+goodContainer+`]}}`)
	cm := func(name string) Object {
		return objectOf(t, cmKind, `{"kind":"ConfigMap","metadata":{"name":"`+name+`","namespace":"n"}}`)
	}
	sec := func(name, typ string) Object {
		return objectOf(t, secretKind, `{"kind":"Secret","metadata":{"name":"`+name+`","namespace":"n"},"type":"`+typ+`"}`)
	}
	in := LintInput{
		Pods:       []Object{pod},
		ConfigMaps: []Object{cm("used"), cm("orphan"), cm("kube-root-ca.crt")},
		Secrets:    []Object{sec("orphan-secret", "Opaque"), sec("registry", "kubernetes.io/dockerconfigjson"), sec("token", "kubernetes.io/service-account-token")},
	}
	r = Lint(in, LintConfig{})
	if rules(r) != "HG-K-001 HG-K-002" {
		t.Errorf("configs: %q", rules(r))
	}
	// a workload's template counts as a use
	dep := deployObject(t, goodContainer, `"replicas":1,"x":0,`)
	dep.Fields["spec"].(map[string]any)["template"].(map[string]any)["spec"].(map[string]any)["volumes"] = []any{map[string]any{"configMap": map[string]any{"name": "orphan"}}}
	in.Workloads = []Object{dep}
	in.Secrets = nil
	if got := rules(Lint(in, LintConfig{})); got != "" {
		t.Errorf("used by a workload: %q", got)
	}
}

func TestLintExcludeSortAndCount(t *testing.T) {
	a := objectOf(t, cmKind, `{"kind":"ConfigMap","metadata":{"name":"a","namespace":"n"}}`)
	b := objectOf(t, cmKind, `{"kind":"ConfigMap","metadata":{"name":"b","namespace":"m"}}`)
	crash := podObject(t, `},"spec":{"containers":[`+goodContainer+`]},"status":{"containerStatuses":[{"name":"app","state":{"waiting":{"reason":"ErrImagePull"}}}]}}`)
	in := LintInput{Pods: []Object{crash}, ConfigMaps: []Object{a, b}}
	r := Lint(in, LintConfig{})
	if len(r.Findings) != 3 || r.Findings[0].Severity != LintError || r.Findings[1].Ref.Namespace != "m" {
		t.Errorf("order (severity, then namespace): %v", r.Findings)
	}
	if r.Count(LintInfo) != 2 || r.Count(LintError) != 1 || r.Rules != len(LintRules) {
		t.Errorf("counts: %d %d rules %d", r.Count(LintInfo), r.Count(LintError), r.Rules)
	}
	r = Lint(in, LintConfig{Exclude: []LintExclude{{Namespace: "m"}, {Kind: "config*", Name: "a"}}, Disable: []string{"HG-P-002"}})
	if len(r.Findings) != 0 || r.Excluded != 2 || r.Rules != len(LintRules)-1 {
		t.Errorf("excluded %d, findings %v, rules %d", r.Excluded, r.Findings, r.Rules)
	}
}

func TestEveryRuleHasATestAndADescription(t *testing.T) {
	seen := map[string]bool{}
	for _, r := range LintRules {
		if seen[r.ID] || r.Summary == "" || !strings.HasPrefix(r.ID, "HG-") {
			t.Errorf("rule %+v", r)
		}
		seen[r.ID] = true
	}
	// The tests above each name the ids they trigger; this list is the
	// contract: adding a rule means adding it here, with its test.
	tested := []string{
		"HG-C-001", "HG-C-002", "HG-C-003", "HG-C-004", "HG-C-005", "HG-C-006", "HG-C-007",
		"HG-P-001", "HG-P-002", "HG-P-003", "HG-W-001", "HG-W-002", "HG-S-001", "HG-S-002",
		"HG-I-001", "HG-V-001", "HG-K-001", "HG-K-002",
	}
	for id := range seen {
		if !slices.Contains(tested, id) {
			t.Errorf("rule %s has no test", id)
		}
	}
	if len(tested) != len(seen) {
		t.Errorf("%d tested, %d rules", len(tested), len(seen))
	}
}

func TestImageTagOf(t *testing.T) {
	for image, want := range map[string]string{"x": "", "x:v1": "v1", "r:5000/x": "", "r:5000/x:v2": "v2", "x:latest": "latest"} {
		if got, pinned := imageTagOf(image); got != want || pinned {
			t.Errorf("%s: %q %v", image, got, pinned)
		}
	}
	if _, pinned := imageTagOf("x:v1@sha256:abc"); !pinned {
		t.Error("digest")
	}
}
