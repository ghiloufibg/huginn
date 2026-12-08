package bootstrap

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/ghiloufibg/huginn/internal/adapters/driving/cli"
	"github.com/ghiloufibg/huginn/internal/config"
	"github.com/ghiloufibg/huginn/internal/core/domain"
	"github.com/ghiloufibg/huginn/internal/core/ports"
	"github.com/ghiloufibg/huginn/internal/diag"
)

func env(m map[string]string) func(string) string { return func(k string) string { return m[k] } }

// demoConfig is the embedded example folder, as --demo loads it.
func demoConfig(t testing.TB) *config.Config {
	t.Helper()
	c, err := LoadConfig(cli.Options{Demo: true}, noFiles())
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// noFiles is an environment without HUGINN_CONFIG whose user config
// directory has no huginn folder.
func noFiles() Env {
	return Env{Getenv: func(string) string { return "" }, UserConfigDir: func() (string, error) { return "/none", nil }}
}

func TestResolveEnv(t *testing.T) {
	c := demoConfig(t)
	tests := []struct {
		name    string
		o       cli.Options
		vars    map[string]string
		want    string
		wantErr string
	}{
		{"default", cli.Options{}, nil, "rec", ""},
		{"env var", cli.Options{}, map[string]string{EnvEnv: "dev"}, "dev", ""},
		{"positional beats env var", cli.Options{EnvArg: "prd"}, map[string]string{EnvEnv: "dev"}, "prd", ""},
		{"flag", cli.Options{EnvFlag: "prprd"}, nil, "prprd", ""},
		{"same twice", cli.Options{EnvFlag: "prd", EnvArg: "prd"}, nil, "prd", ""},
		{"conflict", cli.Options{EnvFlag: "prd", EnvArg: "dev"}, nil, "", "given twice"},
		{"unknown", cli.Options{EnvArg: "qa"}, nil, "", `unknown environment "qa" (environments.yaml has: dev, rec, prprd, prd)`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := ResolveEnv(tt.o, env(tt.vars), c)
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("err = %v, want %q", err, tt.wantErr)
				}
				return
			}
			if err != nil || got.String() != tt.want {
				t.Fatalf("got %q, %v", got, err)
			}
		})
	}
}

func TestResolveTheme(t *testing.T) {
	c := demoConfig(t)
	if got := ResolveTheme("", env(nil), c); got != "auto" {
		t.Errorf("default: %s", got)
	}
	if got := ResolveTheme("", env(map[string]string{EnvNoColor: "1", EnvTheme: "classic"}), c); got != "none" {
		t.Errorf("NO_COLOR: %s", got)
	}
	if got := ResolveTheme("classic", env(map[string]string{EnvNoColor: "1"}), c); got != "classic" {
		t.Errorf("flag: %s", got)
	}
	if got := ResolveTheme("", env(map[string]string{EnvTheme: "accessible"}), c); got != "accessible" {
		t.Errorf("HUGINN_THEME: %s", got)
	}
}

func TestBuildDemo(t *testing.T) {
	app, err := Build(cli.Options{EnvArg: "prd", Demo: true, Since: "1h"}, noFiles(), diag.Discard())
	if err != nil {
		t.Fatal(err)
	}
	if app.UI.Source != "demo" || !app.UI.Env.Production || app.UI.Env.Namespaces[0] != "app-prd" {
		t.Fatalf("unexpected app: %+v", app.UI)
	}
	ws, err := app.Cluster.ListWorkloads(t.Context(), scopeOf(app))
	if err != nil || len(ws) == 0 {
		t.Fatalf("demo cluster not wired: %d, %v", len(ws), err)
	}
}

func TestBuildRejectsBadSince(t *testing.T) {
	_, err := Build(cli.Options{Demo: true, Since: "soon"}, noFiles(), diag.Discard())
	if err == nil || !strings.Contains(err.Error(), "--since") {
		t.Fatalf("err = %v", err)
	}
}

func TestBuildRange(t *testing.T) {
	app, err := Build(cli.Options{Demo: true, From: "2026-01-02 03:04", To: "2026-01-02 03:09"}, noFiles(), diag.Discard())
	if err != nil {
		t.Fatal(err)
	}
	w := app.UI.Window
	if !w.Closed() || w.To.Sub(w.From) != 5*time.Minute {
		t.Fatalf("--from/--to must open a closed range of 5m: %+v", w)
	}
	app, err = Build(cli.Options{Demo: true, From: "now-30m"}, noFiles(), diag.Discard())
	if err != nil || !app.UI.Window.IsRange() || app.UI.Window.Closed() {
		t.Fatalf("--from alone is an open range: %+v, %v", app.UI.Window, err)
	}
	for _, o := range []cli.Options{{From: "soon"}, {From: "now-1h", To: "later"}, {From: "2099-01-01"}} {
		o.Demo = true
		if _, err := Build(o, noFiles(), diag.Discard()); err == nil || !strings.Contains(err.Error(), "--from/--to") {
			t.Errorf("%+v: err = %v", o, err)
		}
	}
}

func TestMainVersion(t *testing.T) {
	var out, errOut bytes.Buffer
	if code := Main([]string{"--version"}, &out, &errOut); code != 0 || !strings.HasPrefix(out.String(), "huginn ") {
		t.Fatalf("version: %d %q %q", code, out.String(), errOut.String())
	}
}

func TestMissingFolderExitsWithTheStructure(t *testing.T) {
	var out, errOut bytes.Buffer
	code := Main([]string{"--config", filepath.Join(t.TempDir(), "nope")}, &out, &errOut)
	if code != ExitConfig || !strings.Contains(errOut.String(), "formats/*.yaml") {
		t.Fatalf("code %d, stderr %q", code, errOut.String())
	}
}

func TestInvalidFolderListsEveryProblem(t *testing.T) {
	dir := t.TempDir()
	if err := os.CopyFS(dir, os.DirFS("../../examples/config")); err != nil {
		t.Fatal(err)
	}
	write := func(name, data string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("layouts/spring.yaml", "version: 1\nstream:\n  columns:\n    - {name: time, show: \"{tme}\"}\n")
	write("ui.yaml", "version: 1\nkeymap: {folow: [f]}\n")
	var out, errOut bytes.Buffer
	code := Main([]string{"--config", dir}, &out, &errOut)
	msg := strings.Join(strings.Fields(errOut.String()), " ") // alignment is not part of the contract
	for _, want := range []string{
		"has 2 errors",
		`layouts/spring.yaml:4:20  stream.columns[0].show: unknown field "tme"`,
		`ui.yaml:2:1  keymap: unknown action "folow"`,
	} {
		if !strings.Contains(msg, strings.Join(strings.Fields(want), " ")) {
			t.Errorf("missing %q in:\n%s", want, errOut.String())
		}
	}
	if code != ExitConfig {
		t.Fatalf("exit code %d, want %d", code, ExitConfig)
	}
}

func TestMainReportsErrors(t *testing.T) {
	var out, errOut bytes.Buffer
	if code := Main([]string{"rec", "prd"}, &out, &errOut); code != 1 || !strings.Contains(errOut.String(), "huginn:") {
		t.Fatalf("code %d, stderr %q", code, errOut.String())
	}
}

// scopeOf returns the cluster scope of the app's environment.
func scopeOf(a *App) ports.Scope {
	e := a.Config.Environments.ByName[a.Env.String()]
	return ports.Scope{Env: a.Env, Context: e.Context, Namespaces: e.Namespaces}
}

func TestContainersFlag(t *testing.T) {
	app, err := Build(cli.Options{Demo: true, Containers: "all"}, noFiles(), diag.Discard())
	if err != nil || app.UI.ContainerMode != domain.ContainersAll {
		t.Fatalf("--containers all: %v", err)
	}
	if _, err := Build(cli.Options{Demo: true, Containers: "sidecars"}, noFiles(), diag.Discard()); err == nil || !strings.Contains(err.Error(), "--containers") {
		t.Fatalf("bad value: %v", err)
	}
}

func TestSystemClipboardByMode(t *testing.T) {
	if systemClipboard("off") != nil || systemClipboard("osc52") != nil {
		t.Error("off and osc52 use no system clipboard")
	}
	if systemClipboard("system") == nil {
		t.Error("system always uses it, and reports a missing command on copy")
	}
}

func TestBackgroundGuess(t *testing.T) {
	for v, want := range map[string]string{"": "dark", "15;0": "dark", "0;15": "light", "0;default;7": "light", "12;8": "dark", "garbage": "dark"} {
		if got := BackgroundGuess(env(map[string]string{"COLORFGBG": v})); got != want {
			t.Errorf("COLORFGBG=%q: %s, want %s", v, got, want)
		}
	}
}

// M25 T-5: SIGHUP ends the program through the same path as SIGTERM, so that the terminal is restored.
func TestShutdownSignalsRestoreTheTerminalOnHangup(t *testing.T) {
	for _, want := range []os.Signal{os.Interrupt, syscall.SIGTERM, syscall.SIGHUP} {
		if !slices.Contains(shutdownSignals, want) {
			t.Errorf("shutdownSignals lacks %v: the terminal would not be restored", want)
		}
	}
}
