package domain

import (
	"strings"
	"testing"
)

func sectionText(secs []Section, title string) string {
	for _, s := range secs {
		if s.Title == title {
			return strings.Join(s.Lines, "\n")
		}
	}
	return ""
}

func TestDescribePod(t *testing.T) {
	o := objectOf(t, podKind, `{"kind":"Pod","metadata":{"name":"p","namespace":"n","labels":{"app":"x","b":"y"},"annotations":{"a":"1"}},
	"spec":{"nodeName":"node-a","serviceAccountName":"sa","initContainers":[{"name":"init","image":"i:1"}],
	  "containers":[{"name":"app","image":"r/x:v1","resources":{"requests":{"cpu":"200m","memory":"256Mi"},"limits":{"memory":"512Mi"}}}]},
	"status":{"phase":"Running","podIP":"10.0.0.1","conditions":[{"type":"Ready","status":"False","reason":"ContainersNotReady","message":"x"}],
	"containerStatuses":[{"name":"app","ready":false,"restartCount":3,"state":{"waiting":{"reason":"CrashLoopBackOff"}}}]}}`)
	secs := Describe(o)
	if got := sectionText(secs, "POD"); !strings.Contains(got, "node: node-a") || !strings.Contains(got, "ip: 10.0.0.1") || !strings.Contains(got, "phase: Running") {
		t.Errorf("POD:\n%s", got)
	}
	c := sectionText(secs, "CONTAINERS")
	for _, want := range []string{"init init  i:1", "app  r/x:v1  waiting: CrashLoopBackOff  restarts 3", "requests cpu 200m, memory 256Mi   limits memory 512Mi"} {
		if !strings.Contains(c, want) {
			t.Errorf("CONTAINERS missing %q:\n%s", want, c)
		}
	}
	if got := sectionText(secs, "CONDITIONS"); got != "Ready False (ContainersNotReady): x" {
		t.Errorf("CONDITIONS: %q", got)
	}
	if got := sectionText(secs, "LABELS"); got != "app=x\nb=y" {
		t.Errorf("LABELS: %q", got)
	}
	if sectionText(secs, "ANNOTATIONS") != "a=1" {
		t.Error("ANNOTATIONS")
	}
}

func TestDescribeNodeClaimServiceWorkloadIngress(t *testing.T) {
	node := Describe(objectOf(t, nodeKind, `{"kind":"Node","metadata":{"name":"n"},"spec":{"unschedulable":true,"taints":[{"key":"k","value":"v","effect":"NoSchedule"}]},
	"status":{"capacity":{"cpu":"4","memory":"16Gi","pods":"110"},"allocatable":{"cpu":"3920m","memory":"13Gi","pods":"110"},"nodeInfo":{"kubeletVersion":"v1.31"}}}`))
	if got := sectionText(node, "CAPACITY"); !strings.Contains(got, "cpu") || !strings.Contains(got, "capacity 4 ") || !strings.Contains(got, "allocatable 3920m") {
		t.Errorf("CAPACITY:\n%s", got)
	}
	if got := sectionText(node, "NODE"); !strings.Contains(got, "taint: k=v:NoSchedule") || !strings.Contains(got, "cordoned") || !strings.Contains(got, "kubelet: v1.31") {
		t.Errorf("NODE:\n%s", got)
	}
	pvc := Describe(objectOf(t, pvcKind, `{"kind":"PersistentVolumeClaim","metadata":{"name":"c"},"spec":{"storageClassName":"fast","volumeName":"pv","accessModes":["ReadWriteOnce"],"resources":{"requests":{"storage":"10Gi"}}},"status":{"phase":"Bound","capacity":{"storage":"10Gi"}}}`))
	if got := sectionText(pvc, "CLAIM"); !strings.Contains(got, "phase: Bound") || !strings.Contains(got, "access modes: ReadWriteOnce") || !strings.Contains(got, "volume: pv") {
		t.Errorf("CLAIM:\n%s", got)
	}
	svc := Describe(objectOf(t, svcKind, `{"kind":"Service","metadata":{"name":"s"},"spec":{"type":"ClusterIP","clusterIP":"10.1.1.1","selector":{"app":"x"},"ports":[{"port":80,"targetPort":8080,"protocol":"TCP"}]}}`))
	if got := sectionText(svc, "SERVICE"); !strings.Contains(got, "port: 80 → 8080/TCP") || !strings.Contains(got, "selector: app=x") {
		t.Errorf("SERVICE:\n%s", got)
	}
	dep := Describe(objectOf(t, deployKind, `{"kind":"Deployment","metadata":{"name":"d"},"spec":{"replicas":3,"strategy":{"type":"RollingUpdate"},"selector":{"matchLabels":{"app":"x"}},
	"template":{"spec":{"containers":[{"name":"app","image":"r/x:v1"}]}}},"status":{"readyReplicas":2,"availableReplicas":2,"updatedReplicas":3}}`))
	if got := sectionText(dep, "WORKLOAD"); !strings.Contains(got, "3 wanted, 2 ready, 2 available, 3 updated") || !strings.Contains(got, "container app  r/x:v1") {
		t.Errorf("WORKLOAD:\n%s", got)
	}
	ing := Describe(objectOf(t, ingKind, `{"kind":"Ingress","metadata":{"name":"i"},"spec":{"ingressClassName":"nginx","rules":[{"host":"a.example","http":{"paths":[{"path":"/","backend":{"service":{"name":"s"}}}]}}]}}`))
	if got := sectionText(ing, "RULES"); !strings.Contains(got, "a.example/ → s") || !strings.Contains(got, "class: nginx") {
		t.Errorf("RULES:\n%s", got)
	}
}

func TestDescribeDataNeverHoldsASecretValue(t *testing.T) {
	cm := Describe(objectOf(t, cmKind, `{"kind":"ConfigMap","metadata":{"name":"c"},"data":{"short":"v","long":"`+strings.Repeat("x", 100)+`","multi":"a\nb"}}`))
	got := sectionText(cm, "DATA")
	if !strings.Contains(got, "short: v") || !strings.Contains(got, "long: (100 bytes)") || !strings.Contains(got, "multi: (3 bytes)") {
		t.Errorf("DATA:\n%s", got)
	}
	f := decode(t, `{"apiVersion":"v1","kind":"Secret","metadata":{"name":"s"},"data":{"password":"aHVudGVyMg=="}}`)
	StripSensitive(secretKind, f)
	sec := Describe(ObjectFromFields(secretKind, f))
	if got := sectionText(sec, "DATA"); got != "password: <7 bytes>" {
		t.Errorf("DATA of a secret: %q", got)
	}
}

func TestRuleLinesAndBindings(t *testing.T) {
	role := decode(t, `{"rules":[
	 {"apiGroups":[""],"resources":["pods","pods/log"],"verbs":["get","list","watch"]},
	 {"apiGroups":["apps"],"resources":["deployments"],"verbs":["get"],"resourceNames":["web"]},
	 {"apiGroups":["*"],"resources":["*"],"verbs":["*"]},
	 {"nonResourceURLs":["/healthz"],"verbs":["get"]},
	 {"verbs":["get"]}]}`)
	got := RuleLines(FieldList(role, "rules"))
	want := []string{"get, list, watch on pods, pods/log", "get on deployments (apps) named web", "* on * (any group)", "get on URLs /healthz"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("rules:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	rb := Describe(objectOf(t, bindingKind, `{"kind":"RoleBinding","metadata":{"name":"b","namespace":"n"},"roleRef":{"kind":"Role","name":"r"},"subjects":[{"kind":"User","name":"bob"},{"kind":"ServiceAccount","name":"sa","namespace":"n"}]}`))
	if got := sectionText(rb, "BINDING"); got != "grants Role r\nto User bob\nto ServiceAccount sa (n)" {
		t.Errorf("BINDING:\n%s", got)
	}
}
