package bootstrap

import (
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/ghiloufibg/huginn/internal/adapters/driving/cli"
	"github.com/ghiloufibg/huginn/internal/adapters/driving/tui"
	"github.com/ghiloufibg/huginn/internal/diag"
)

// drive runs a command and feeds its message back to the model, following
// batches; a command that waits (a timer, a watch) is abandoned after wait.
func drive(m tea.Model, cmd tea.Cmd, wait time.Duration) {
	if cmd == nil {
		return
	}
	done := make(chan tea.Msg, 1)
	go func() { done <- cmd() }()
	select {
	case msg := <-done:
		if batch, ok := msg.(tea.BatchMsg); ok {
			for _, c := range batch {
				drive(m, c, wait)
			}
			return
		}
		if msg == nil {
			return
		}
		_, next := m.Update(msg)
		drive(m, next, wait)
	case <-time.After(wait):
	}
}

func press(m tea.Model, wait time.Duration, keys ...string) {
	for _, k := range keys {
		var msg tea.KeyPressMsg
		switch k {
		case "enter":
			msg = tea.KeyPressMsg{Code: tea.KeyEnter}
		case "esc":
			msg = tea.KeyPressMsg{Code: tea.KeyEscape}
		default:
			msg = tea.KeyPressMsg{Code: []rune(k)[0], Text: k}
		}
		_, cmd := m.Update(msg)
		drive(m, cmd, wait)
	}
}

func screen(m tea.Model) string {
	m.Update(tea.WindowSizeMsg{Width: 150, Height: 40})
	return ansi.Strip(m.(interface{ View() tea.View }).View().Content)
}

// TestDemoResourceBrowser drives the real wiring (demo cluster, example
// config folder, use cases, screens) through the screens of the browser.
func TestDemoResourceBrowser(t *testing.T) {
	app, err := Build(cli.Options{EnvArg: "rec", Demo: true}, noFiles(), diag.Discard())
	if err != nil {
		t.Fatal(err)
	}
	if app.UI.Browse == nil {
		t.Fatal("the browser is not wired")
	}
	app.UI.BrowseRefresh = -1
	var m tea.Model = tui.NewModel(app.UI)
	m.Update(tea.WindowSizeMsg{Width: 150, Height: 40})
	drive(m, m.Init(), 300*time.Millisecond)
	// wait for the services snapshot
	deadline := time.Now().Add(10 * time.Second)
	for !strings.Contains(screen(m), "payment-service") && time.Now().Before(deadline) {
		time.Sleep(50 * time.Millisecond)
		drive(m, m.Init(), 100*time.Millisecond)
	}
	const wait = 3 * time.Second

	press(m, wait, ":", "p", "o", "enter")
	out := screen(m)
	for _, want := range []string{"services › pods", "NAME", "READY", "STATUS", "CrashLoopBackOff", "payment-service"} {
		if !strings.Contains(out, want) {
			t.Errorf(":pods lacks %q:\n%s", want, out)
		}
	}
	// the first failing row is a real pod of the demo
	press(m, wait, "enter")
	out = screen(m)
	for _, want := range []string{"RELATED", "owner", "node", "CONTAINERS", "EVENTS"} {
		if !strings.Contains(out, want) {
			t.Errorf("a pod lacks %q:\n%s", want, out)
		}
	}
	t.Log("\n" + out)
	press(m, wait, "p")
	if out = screen(m); !strings.Contains(out, "kind: Pod") || !strings.Contains(out, "apiVersion: v1") {
		t.Errorf("YAML:\n%s", out)
	}
	press(m, wait, "p", "x")
	out = screen(m)
	for _, want := range []string{"Deployment", "ReplicaSet", "Pod", "Node", "Service"} {
		if !strings.Contains(out, want) {
			t.Errorf("tree lacks %q:\n%s", want, out)
		}
	}
	t.Log("\n" + out)
	press(m, wait, "esc", "esc", "esc")

	for word, wants := range map[string][]string{
		"svc":      {"services › services", "CLUSTER-IP"},
		"deploy":   {"deployments", "UP-TO-DATE"},
		"cm":       {"configmaps", "DATA"},
		"pvc":      {"persistentvolumeclaims", "Pending"},
		"events":   {"events", "LAST SEEN", "BackOff"},
		"widgets":  {"widgets", "AGE", "blue-widget"},
		"ing":      {"ingresses", "HOSTS"},
		"secrets":  {"secrets", "Opaque"},
		"rolebind": {"rolebindings", "ROLE", "GROUPS", "developers", "SERVICEACCOUNTS"},
		"sc":       {"storageclasses", "standard"},
		"pv":       {"persistentvolumes", "RECLAIM POLICY"},
		"node":     {"nodes", "STATUS"},
	} {
		press(m, wait, ":")
		for _, r := range word {
			press(m, wait, string(r))
		}
		press(m, wait, "enter")
		out = screen(m)
		for _, want := range wants {
			if !strings.Contains(out, want) {
				t.Errorf(":%s lacks %q:\n%s", word, want, out)
			}
		}
		press(m, wait, "esc")
	}

	press(m, wait, "P")
	out = screen(m)
	for _, want := range []string{"OVERVIEW", "PODS", "WORKLOADS", "EVENTS", "VOLUMES", "NODES"} {
		if !strings.Contains(out, want) {
			t.Errorf("pulse lacks %q:\n%s", want, out)
		}
	}
	press(m, wait, "esc", "Z")
	out = screen(m)
	for _, want := range []string{"REPORT", "HG-", "findings"} {
		if !strings.Contains(out, want) {
			t.Errorf("report lacks %q:\n%s", want, out)
		}
	}
	t.Log("\n" + out)
}

// The production environment's role cannot read the nodes: that screen says
// so, the rest works.
func TestDemoResourceBrowserNoAccessInProduction(t *testing.T) {
	app, err := Build(cli.Options{EnvArg: "prd", Demo: true}, noFiles(), diag.Discard())
	if err != nil {
		t.Fatal(err)
	}
	app.UI.BrowseRefresh = -1
	var m tea.Model = tui.NewModel(app.UI)
	m.Update(tea.WindowSizeMsg{Width: 150, Height: 40})
	drive(m, m.Init(), 300*time.Millisecond)
	deadline := time.Now().Add(10 * time.Second)
	for !strings.Contains(screen(m), "payment-service") && time.Now().Before(deadline) {
		time.Sleep(50 * time.Millisecond)
		drive(m, m.Init(), 100*time.Millisecond)
	}
	press(m, 3*time.Second, ":", "n", "o", "d", "e", "enter")
	out := screen(m)
	if !strings.Contains(out, "No access to nodes") || !strings.Contains(out, "PRODUCTION") {
		t.Errorf("nodes in production:\n%s", out)
	}
	press(m, 3*time.Second, "esc", "P")
	if out = screen(m); !strings.Contains(out, "no access: forbidden") {
		t.Errorf("the overview says what it cannot read:\n%s", out)
	}
}

// A custom resource gets its link from browse.yaml, and enter follows it to
// the deployment, then the tree goes down to its pods.
func TestDemoConfiguredRelationOfACustomResource(t *testing.T) {
	app, err := Build(cli.Options{EnvArg: "rec", Demo: true}, noFiles(), diag.Discard())
	if err != nil {
		t.Fatal(err)
	}
	app.UI.BrowseRefresh = -1
	var m tea.Model = tui.NewModel(app.UI)
	m.Update(tea.WindowSizeMsg{Width: 150, Height: 40})
	drive(m, m.Init(), 300*time.Millisecond)
	deadline := time.Now().Add(10 * time.Second)
	for !strings.Contains(screen(m), "payment-service") && time.Now().Before(deadline) {
		time.Sleep(50 * time.Millisecond)
		drive(m, m.Init(), 100*time.Millisecond)
	}
	const wait = 3 * time.Second
	press(m, wait, ":", "w", "i", "d", "enter", "enter")
	out := screen(m)
	if !strings.Contains(out, "blue-widget") || !strings.Contains(out, "deployment") || !strings.Contains(out, "deployments.apps payment-service") {
		t.Fatalf("the widget has no link to its deployment:\n%s", out)
	}
	// the cursor starts on the first link: enter follows it
	press(m, wait, "enter")
	out = screen(m)
	if !strings.Contains(out, "services › widgets › blue-widget › payment-service") && !strings.Contains(out, "deployments › payment-service") {
		t.Errorf("enter did not open the deployment:\n%s", out)
	}
	if !strings.Contains(out, "WORKLOAD") {
		t.Errorf("the deployment's detail:\n%s", out)
	}
}
