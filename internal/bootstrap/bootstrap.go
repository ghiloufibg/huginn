package bootstrap

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"runtime/pprof"
	"slices"
	"syscall"
	"time"

	"github.com/ghiloufibg/huginn/examples"
	"github.com/ghiloufibg/huginn/internal/adapters/driven/clipboard"
	"github.com/ghiloufibg/huginn/internal/adapters/driven/clock"
	"github.com/ghiloufibg/huginn/internal/adapters/driven/filesink"
	"github.com/ghiloufibg/huginn/internal/adapters/driven/sops"
	"github.com/ghiloufibg/huginn/internal/adapters/driving/cli"
	"github.com/ghiloufibg/huginn/internal/adapters/driving/tui"
	"github.com/ghiloufibg/huginn/internal/buildinfo"
	"github.com/ghiloufibg/huginn/internal/config"
	"github.com/ghiloufibg/huginn/internal/core/app"
	"github.com/ghiloufibg/huginn/internal/core/domain"
	"github.com/ghiloufibg/huginn/internal/core/ports"
	"github.com/ghiloufibg/huginn/internal/diag"
)

// Exit codes.
const (
	ExitError  = 1 // runtime error
	ExitConfig = 2 // the config folder is missing or invalid, or no terminal to run in
	// ExitPartial: huginn trace printed what it found, but some containers could not be read (M25 F-10).
	ExitPartial = 3
)

// shutdownSignals end the program the way q does: the screens leave the alternate screen, the mouse and paste modes
// and show the cursor. SIGHUP is one of them: a kill -HUP from outside (the terminal and its user still there)
// killed the process with the terminal left in the alternate screen with the mouse on (M25 T-5).
var shutdownSignals = []os.Signal{os.Interrupt, syscall.SIGTERM, syscall.SIGHUP}

// Main runs Huginn with the given arguments and returns the exit code.
func Main(args []string, stdout, stderr io.Writer) int {
	ctx, stop := signal.NotifyContext(context.Background(), shutdownSignals...)
	defer stop()
	cmd := cli.NewRootCommand(cli.Handlers{Run: run, KafkaCheck: kafkaCheckCommand, KafkaRead: kafkaReadCommand, Trace: traceCommand}, buildinfo.String())
	cmd.SetArgs(args)
	cmd.SetOut(stdout)
	cmd.SetErr(stderr)
	if err := cmd.ExecuteContext(ctx); err != nil {
		fmt.Fprintln(stderr, "huginn:", err)
		return exitCode(err)
	}
	return 0
}

// exitCode maps an error to the documented exit code: 2 for a config problem or no terminal, 3 for a search that
// read only part of its containers, 1 for anything else (a runtime error, a bad argument).
func exitCode(err error) int {
	var ce *config.Error
	var nc noConfigError
	var pe *PartialError
	switch {
	case errors.As(err, &pe):
		return ExitPartial
	case errors.As(err, &ce), errors.As(err, &nc), errors.Is(err, tui.ErrNoTerminal):
		return ExitConfig
	}
	return ExitError
}

// App is everything run needs, resolved from options and configuration.
type App struct {
	Config  *config.Config
	Env     domain.Env
	Cluster Cluster
	UI      tui.Options
	Log     *slog.Logger
}

// Env is how Build reaches the process environment (injected for tests).
type Env struct {
	Getenv        func(string) string
	UserConfigDir func() (string, error)
	// UserHomeDir expands ~/ in Kafka profiles (nil: no home folder).
	UserHomeDir func() (string, error)
}

// SystemEnv is the process environment.
func SystemEnv() Env {
	return Env{Getenv: os.Getenv, UserConfigDir: os.UserConfigDir, UserHomeDir: os.UserHomeDir}
}

// noConfigError reports a config folder that cannot be found or read.
type noConfigError struct{ error }

func (e noConfigError) Unwrap() error { return e.error }

// LoadConfig reads the config folder: --config, else (with --demo) the
// embedded example folder, else HUGINN_CONFIG or the user config
// directory. The problems found while compiling it (layout templates,
// keymap) are reported with the load problems, all at once.
func LoadConfig(o cli.Options, e Env) (*config.Config, error) {
	var c *config.Config
	var err error
	if o.Demo && o.ConfigPath == "" {
		c, err = config.LoadFS(examples.Demo(), "examples/config (embedded, --demo)")
	} else {
		dir, lerr := config.Locate(o.ConfigPath, e.Getenv, e.UserConfigDir)
		if lerr != nil {
			return nil, noConfigError{lerr}
		}
		c, err = config.LoadDir(dir)
	}
	var ce *config.Error
	switch {
	case err != nil && !errors.As(err, &ce):
		return nil, noConfigError{err}
	case err != nil:
		ce.Problems = append(ce.Problems, compileProblems(c)...)
		return nil, ce
	}
	if probs := compileProblems(c); len(probs) > 0 {
		return nil, &config.Error{Dir: c.Dir, Problems: probs}
	}
	return c, nil
}

// compileProblems checks what only the adapters can: layout templates and
// the keymap.
func compileProblems(c *config.Config) []config.Problem {
	_, probs := compileLayouts(c)
	if _, err := tui.NewKeymap(c.UI.Keymap); err != nil {
		probs = append(probs, c.Problem(config.FileUI, "keymap", "%v", err))
	}
	return probs
}

// Build resolves options and configuration into an App without starting
// the UI, so the wiring can be tested. Problems found while compiling the
// folder (layout templates, keymap) are reported like load problems.
func Build(o cli.Options, e Env, log *slog.Logger) (*App, error) {
	c, err := LoadConfig(o, e)
	if err != nil {
		return nil, err
	}
	log.Info("configuration loaded", "folder", c.Dir)
	lp, probs := logParts(c)
	if len(probs) > 0 {
		return nil, &config.Error{Dir: c.Dir, Problems: probs}
	}
	keys, err := tui.NewKeymap(c.UI.Keymap)
	if err != nil {
		return nil, err
	}
	env, err := ResolveEnv(o, e.Getenv, c)
	if err != nil {
		return nil, err
	}
	w := c.Huginn.Windows
	window, err := domain.ParseTimeWindow(w.Default, w.TailLines, w.HeadLines)
	if err != nil {
		return nil, err
	}
	mode, err := domain.ParseContainerMode(c.Containers.DefaultMode)
	if err != nil {
		return nil, err
	}
	if o.Containers != "" {
		if mode, err = domain.ParseContainerMode(o.Containers); err != nil {
			return nil, fmt.Errorf("--containers: %w", err)
		}
	}
	if o.Since != "" {
		if window, err = domain.ParseTimeWindow(o.Since, w.TailLines, w.HeadLines); err != nil {
			return nil, fmt.Errorf("--since: %w", err)
		}
	}
	clientName := "kubernetes"
	if o.Demo {
		clientName = "demo"
	}
	factory, err := clusterRegistry().Lookup(clientName)
	if err != nil {
		return nil, err
	}
	clk := clock.New()
	if o.From != "" { // an absolute range: typed in the machine's time zone
		if window, err = domain.ParseTimeRange(o.From, o.To, clk.Now(), time.Local); err != nil {
			return nil, fmt.Errorf("--from/--to: %w", err)
		}
	}
	cluster, err := factory(c, clk, log)
	if err != nil {
		return nil, err
	}
	themeName := ResolveTheme(o.Theme, e.Getenv, c)
	auto := themeName == "auto"
	if auto {
		themeName = BackgroundGuess(e.Getenv) // the TUI asks the terminal and switches (D-051)
	}
	frame := firstNonEmpty(o.Frame, c.UI.Frame)
	if _, err := tui.ParseFrame(frame); err != nil {
		return nil, fmt.Errorf("--frame: %w", err)
	}
	theme, err := tui.NewTheme(themeName, c.UI.PaintBackground)
	if err != nil {
		return nil, err
	}
	filter := containerFilter(c)
	fields, err := correlationFields(c, nil, "") // validated with the folder
	if err != nil {
		return nil, err
	}
	sc := scopes(c, &sops.Provider{Dir: c.Dir})
	envs := make([]tui.EnvInfo, 0, len(c.Environments.Names))
	var current tui.EnvInfo
	for _, name := range c.Environments.Names {
		ce := c.Environments.ByName[name]
		info := tui.EnvInfo{Name: name, Context: ce.Context, Namespaces: ce.Namespaces, Production: ce.Production, NoCommit: ce.GitLab == nil}
		envs = append(envs, info)
		if name == env.String() {
			current = info
		}
	}
	redactor, err := domain.NewRedactor(c.UI.Redact) // validated with the folder
	if err != nil {
		return nil, err
	}
	browseRedactor, err := domain.NewRedactor(append(slices.Clone(c.UI.Redact), c.Browse.Redact...))
	if err != nil {
		return nil, err
	}
	home := ""
	if e.UserHomeDir != nil {
		home, _ = e.UserHomeDir()
	}
	kl := c.Huginn.Kafka.Limits()
	releases, notice := newReleases(c, clientName, cluster, clk, log)
	// One upstream watch of the services serves the services screen and the
	// usage screen, whichever is open.
	catalog := &app.SharedCatalog{Upstream: newCatalog(c, sc, cluster, clk, filter, log)}
	return &App{
		Config: c, Env: env, Cluster: cluster, Log: log,
		UI: tui.Options{
			Env: current, Envs: envs, Theme: theme, Keys: keys, Source: clientName, Repo: o.Repo,
			Catalog: catalog, Usage: newUsage(c, sc, catalog, cluster, clk, filter, log), UsageThresholds: c.UI.Usage.ShareThresholds(), UsageNumbers: c.UI.Usage.View == "numbers", Filter: filter,
			Sessions:    newLogSessions(c, sc, cluster, clk, filter, lp.decoders, log),
			Correlation: newCorrelation(c, sc, cluster, clk, filter, lp.decoders, fields, log), CorrelationWindow: correlationWindow(c),
			CorrelationFields:       fields,
			CorrelationConfirmAbove: c.Huginn.Correlation.ConfirmAboveContainers,
			Events:                  newPodEvents(sc, cluster),
			Browse:                  newBrowser(c, sc, cluster, filter), BrowseRefresh: c.Browse.RefreshEvery(), BrowseRows: c.Browse.Rows(), BrowseRedactor: browseRedactor,
			Releases: releases, Notice: notice,
			Layouts: lp.layouts, Layout: lp.fallback, Columns: lp.columns,
			Windows: windows(c), Window: window, ContainerMode: mode,
			BufferLines: c.Huginn.Logs.BufferLines, KeyBar: c.UI.KeyBar, Frame: frame, Version: buildinfo.String(), LogColumns: c.UI.LogColumns,
			ClipboardOSC52: c.UI.Clipboard == "auto" || c.UI.Clipboard == "osc52",
			Clipboard:      systemClipboard(c.UI.Clipboard), CopyMaxBytes: c.UI.Copy.MaxBytes,
			Files: filesink.Dir{Path: c.UI.Save.Dir}, Redactor: redactor, Mouse: c.UI.Mouse == nil || *c.UI.Mouse,
			AutoTheme: auto, PaintBackground: c.UI.PaintBackground,
			Kafka:     newKafka(c, clientName, clk, home, e.Getenv, log),
			KafkaTail: kl.TailRecords, KafkaMaxRecords: kl.MaxRecords, KafkaMaxBytes: int(kl.MaxBufferBytes),
			KafkaReadCommitted: kl.ReadCommitted,
		},
	}, nil
}

// systemClipboard is the system clipboard of ui.yaml clipboard, nil when
// it is not used. In auto mode it is used only when a clipboard command is
// installed: over SSH or in a container the terminal (OSC 52) is enough,
// and a missing command is not worth a warning on every copy.
func systemClipboard(mode string) ports.Clipboard {
	switch mode {
	case "system":
		return &clipboard.System{}
	case "auto":
		if s := (&clipboard.System{}); s.Tool() != "" {
			return s
		}
	}
	return nil
}

// windows returns the presets of keys 1…7 followed by the tail window
// (key 0) and the head window (key 9).
func windows(c *config.Config) []domain.TimeWindow {
	w := c.Huginn.Windows
	var out []domain.TimeWindow
	for _, p := range w.Presets {
		if tw, err := domain.ParseTimeWindow(p, w.TailLines, w.HeadLines); err == nil {
			out = append(out, tw)
		}
	}
	return append(out, domain.TimeWindow{Tail: w.TailLines}, domain.TimeWindow{Head: w.HeadLines})
}

func run(ctx context.Context, o cli.Options) error {
	log, closer, _, err := diag.Open(diag.Options{Level: o.LogLevel, Debug: os.Getenv(diag.EnvDebug), Dir: cacheDir()})
	if err != nil {
		return err
	}
	defer func() { _ = closer.Close() }()
	app, err := Build(o, SystemEnv(), log)
	if err != nil {
		return err
	}
	log.Info("starting", "version", buildinfo.String(), "env", app.Env, "cluster", app.UI.Source)
	stopProfile, err := startCPUProfile(os.Getenv(EnvCPUProfile))
	if err != nil {
		return err
	}
	defer stopProfile()
	err = tui.Run(ctx, app.UI)
	if errors.Is(err, context.Canceled) {
		return nil
	}
	return err
}

// EnvCPUProfile names a file receiving a CPU profile of the whole session
// (go tool pprof), to diagnose performance on a user's machine.
const EnvCPUProfile = "HUGINN_CPUPROFILE"

func startCPUProfile(path string) (func(), error) {
	if path == "" {
		return func() {}, nil
	}
	f, err := os.Create(path)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", EnvCPUProfile, err)
	}
	if err := pprof.StartCPUProfile(f); err != nil {
		_ = f.Close()
		return nil, fmt.Errorf("%s: %w", EnvCPUProfile, err)
	}
	return func() { pprof.StopCPUProfile(); _ = f.Close() }, nil
}

func cacheDir() string {
	dir, err := os.UserCacheDir()
	if err != nil {
		dir = os.TempDir()
	}
	return filepath.Join(dir, "huginn")
}
