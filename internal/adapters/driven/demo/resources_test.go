package demo

import (
	"context"
	"strings"
	"testing"

	"github.com/ghiloufibg/huginn/internal/core/domain"
	"github.com/ghiloufibg/huginn/internal/core/ports"
	"github.com/ghiloufibg/huginn/internal/core/ports/portstest"
)

func TestResourceReaderContract(t *testing.T) {
	portstest.RunResourceReaderContract(t, func(t *testing.T) portstest.ResourceFixture {
		c, _ := newTest(t)
		return portstest.ResourceFixture{Reader: c, Scope: recScope, Kind: "pods", Secrets: "secrets"}
	})
}

// The production environment's role cannot read the cluster-scoped kinds.
func TestResourceReaderContractNarrowRole(t *testing.T) {
	portstest.RunResourceReaderContract(t, func(t *testing.T) portstest.ResourceFixture {
		c, _ := newTest(t)
		return portstest.ResourceFixture{
			Reader: c, Scope: ports.Scope{Env: "prd", Namespaces: []string{"app-prd"}}, Kind: "deploy", Forbidden: "nodes",
		}
	})
}

func TestDemoResourcesAgreeWithTheServices(t *testing.T) {
	c, _ := newTest(t)
	ctx := context.Background()
	pods, err := c.ListPods(ctx, recScope, nil)
	if err != nil {
		t.Fatal(err)
	}
	tbl, err := c.List(ctx, recScope, kPod, ports.ListOptions{})
	if err != nil || len(tbl.Rows) != len(pods) {
		t.Fatalf("%d pod rows for %d pods: %v", len(tbl.Rows), len(pods), err)
	}
	failing := 0
	for _, r := range tbl.Rows {
		if tbl.RowHealth(r) == domain.HealthBad {
			failing++
		}
	}
	if failing == 0 {
		t.Error("the demo has no failing pod to show")
	}
	// Every kind of the demo lists without error in rec.
	for _, k := range demoKinds {
		if _, err := c.List(ctx, recScope, k, ports.ListOptions{}); err != nil {
			t.Errorf("%s: %v", k.Name, err)
		}
	}
	// A custom resource has the server's default columns.
	w, _ := c.List(ctx, recScope, kWidget, ports.ListOptions{})
	if strings.Join(w.Columns, ",") != "Name,Created At" || len(w.Rows) != 2 {
		t.Errorf("widgets: %v %d", w.Columns, len(w.Rows))
	}
}

func TestDemoSecretsShowNoValue(t *testing.T) {
	c, _ := newTest(t)
	objs, err := c.Objects(context.Background(), recScope, kSecret, 0)
	if err != nil || len(objs) == 0 {
		t.Fatal(err, len(objs))
	}
	for _, o := range objs {
		if y := o.YAML(); strings.Contains(y, "aHVudGVy") || strings.Contains(y, "ZGVtby10") {
			t.Errorf("a secret value is in the YAML of %s:\n%s", o.Ref, y)
		}
	}
}

func TestDemoReportFindsWhatIsPlanted(t *testing.T) {
	c, _ := newTest(t)
	ctx := context.Background()
	in := domain.LintInput{}
	for _, e := range []struct {
		k   domain.ResourceKind
		set func([]domain.Object)
	}{
		{kPod, func(o []domain.Object) { in.Pods = o }},
		{kDeploy, func(o []domain.Object) { in.Workloads = o }},
		{kService, func(o []domain.Object) { in.Services = o }},
		{kEndpoint, func(o []domain.Object) { in.Endpoints = o }},
		{kPVC, func(o []domain.Object) { in.PVCs = o }},
		{kConfig, func(o []domain.Object) { in.ConfigMaps = o }},
		{kSecret, func(o []domain.Object) { in.Secrets = o }},
		{kIngress, func(o []domain.Object) { in.Ingresses = o }},
	} {
		objs, err := c.Objects(ctx, recScope, e.k, 0)
		if err != nil {
			t.Fatal(err)
		}
		e.set(objs)
	}
	got := map[string]bool{}
	for _, f := range domain.Lint(in, domain.LintConfig{}).Findings {
		got[f.Rule] = true
	}
	for _, want := range []string{"HG-V-001", "HG-K-001"} { // the pending claim and the orphan config map
		if !got[want] {
			t.Errorf("the demo plants no %s finding (found %v)", want, got)
		}
	}
}
