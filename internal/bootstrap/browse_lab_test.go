package bootstrap

import (
	"os"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/ghiloufibg/huginn/internal/adapters/driving/cli"
	"github.com/ghiloufibg/huginn/internal/adapters/driving/tui"
	"github.com/ghiloufibg/huginn/internal/diag"
)

// TestLabResourceBrowser drives the whole program (real kubeconfig, real API
// server, the lab's folder) through the resource screens:
//
//	deploy/lab/up.sh && kubectl apply -f deploy/lab/browse.yaml  (twice)
//	HUGINN_LAB=1 go test ./internal/bootstrap -run TestLabResourceBrowser -v
func TestLabResourceBrowser(t *testing.T) {
	if os.Getenv("HUGINN_LAB") == "" {
		t.Skip("set HUGINN_LAB=1 to run against the lab cluster (deploy/lab/up.sh)")
	}
	app, err := Build(cli.Options{ConfigPath: "../../deploy/lab/config", EnvArg: "rec"}, SystemEnv(), diag.Discard())
	if err != nil {
		t.Fatal(err)
	}
	app.UI.BrowseRefresh = -1
	var m tea.Model = tui.NewModel(app.UI)
	m.Update(tea.WindowSizeMsg{Width: 160, Height: 44})
	drive(m, m.Init(), time.Second)
	deadline := time.Now().Add(30 * time.Second)
	for !strings.Contains(screen(m), "payment-service") && time.Now().Before(deadline) {
		time.Sleep(100 * time.Millisecond)
		drive(m, m.Init(), 200*time.Millisecond)
	}
	const wait = 20 * time.Second
	open := func(word string) string {
		press(m, wait, ":")
		for _, r := range word {
			press(m, wait, string(r))
		}
		press(m, wait, "enter")
		return screen(m)
	}
	check := func(what, out string, wants ...string) {
		t.Helper()
		for _, w := range wants {
			if !strings.Contains(out, w) {
				t.Errorf("%s lacks %q:\n%s", what, w, out)
			}
		}
	}
	out := open("pods")
	check(":pods", out, "NAME", "READY", "STATUS", "payment-service", "✗", "✓", "catalog-indexer", "document-renderer", "FAILING") // the words of the status are the server's: Error, CrashLoopBackOff, ErrImagePull, ImagePullBackOff
	t.Log("\n" + out)
	press(m, wait, "esc")

	out = open("wdg")
	check(":wdg", out, "widgets", "SIZE", "large", "blue-widget")
	press(m, wait, "enter")
	out = screen(m)
	check("a widget", out, "RELATED", "deployment", "deployments.apps payment-service") // deploy/lab/config/browse.yaml
	t.Log("\n" + out)
	press(m, wait, "esc", "esc")

	out = open("gadgets")
	check(":gadgets", out, "gizmo", "AGE")
	press(m, wait, "esc")

	out = open("ing")
	check(":ing", out, "payments", "payments.lab.example")
	press(m, wait, "x")
	out = screen(m)
	check("the tree of an ingress", out, "Ingress payments", "Service payment-service", "Deployment payment-service", "ReplicaSet payment-service", "Pod payment-service")
	t.Log("\n" + out)
	press(m, wait, "esc", "esc")

	out = open("nodes")
	check(":nodes", out, "huginn-control-plane", "STATUS")
	press(m, wait, "enter")
	out = screen(m)
	check("a node", out, "CAPACITY", "cpu", "memory", "pods on this node")
	press(m, wait, "esc", "esc")

	out = open("events")
	check(":events", out, "LAST SEEN", "REASON")
	press(m, wait, "w")
	t.Log("\n" + screen(m))
	press(m, wait, "esc")

	out = open("secrets")
	check(":secrets", out, "payment-db", "Opaque")
	press(m, wait, "enter", "p")
	out = screen(m)
	if strings.Contains(out, "lab-only") || strings.Contains(out, "bGFiLW9ubHk") {
		t.Errorf("a secret value on screen:\n%s", out)
	}
	check("a secret's YAML", out, "kind: Secret", "<")
	press(m, wait, "esc", "esc")

	press(m, wait, "P")
	out = screen(m)
	check("the overview", out, "OVERVIEW", "PODS", "failing", "EVENTS", "VOLUMES", "pending", "NODES", "ready")
	t.Log("\n" + out)
	press(m, wait, "esc", "Z")
	out = screen(m)
	check("the report", out, "REPORT", "HG-P-002", "HG-V-001", "HG-K-001", "old-feature-flags", "scratch-data")
	t.Log("\n" + out)
}

// With the lab's read-only identity (rbac.yaml: pods, events, deployments,
// replica sets, stateful sets of app-rec; nothing cluster-wide, no secrets):
// each screen says what it cannot read and the others work.
func TestLabResourceBrowserRestricted(t *testing.T) {
	if os.Getenv("HUGINN_LAB") == "" {
		t.Skip("set HUGINN_LAB=1 to run against the lab cluster (deploy/lab/up.sh)")
	}
	app, err := Build(cli.Options{ConfigPath: "../../deploy/lab/config", EnvArg: "restricted"}, SystemEnv(), diag.Discard())
	if err != nil {
		t.Fatal(err)
	}
	app.UI.BrowseRefresh = -1
	var m tea.Model = tui.NewModel(app.UI)
	m.Update(tea.WindowSizeMsg{Width: 160, Height: 44})
	drive(m, m.Init(), time.Second)
	deadline := time.Now().Add(30 * time.Second)
	for !strings.Contains(screen(m), "payment-service") && time.Now().Before(deadline) {
		time.Sleep(100 * time.Millisecond)
		drive(m, m.Init(), 200*time.Millisecond)
	}
	const wait = 20 * time.Second
	open := func(word string) string {
		press(m, wait, ":")
		for _, r := range word {
			press(m, wait, string(r))
		}
		press(m, wait, "enter")
		return screen(m)
	}
	for _, c := range []struct{ word, want string }{
		{"nodes", "No access to nodes"}, {"secrets", "No access to secrets"}, {"cm", "No access to configmaps"}, {"pv", "No access to persistentvolumes"},
	} {
		if out := open(c.word); !strings.Contains(out, c.want) || !strings.Contains(out, "forbidden") {
			t.Errorf(":%s:\n%s", c.word, out)
		}
		press(m, wait, "esc")
	}
	// what the role may read works, in app-rec; app-dev is forbidden and named
	out := open("pods")
	if !strings.Contains(out, "payment-service") || !strings.Contains(out, "app-dev") || !strings.Contains(out, "forbidden") {
		t.Errorf("pods with one forbidden namespace:\n%s", out)
	}
	press(m, wait, "esc", "P")
	out = screen(m)
	if !strings.Contains(out, "no access: forbidden") || !strings.Contains(out, "PODS") {
		t.Errorf("the overview:\n%s", out)
	}
	press(m, wait, "esc", "Z")
	out = screen(m)
	if !strings.Contains(out, "not read:") || !strings.Contains(out, "HG-") {
		t.Errorf("the report names what it could not read:\n%s", out)
	}
	t.Log("\n" + out)
}
