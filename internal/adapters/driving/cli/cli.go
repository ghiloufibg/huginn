// Package cli is the command-line driving adapter: it parses arguments and
// flags into Options and hands them to the handlers supplied by the
// composition root. It knows nothing about how the application is built.
package cli

import (
	"context"
	"fmt"
	"io"

	"github.com/spf13/cobra"
)

// Options are the parsed launch options.
type Options struct {
	// EnvArg is the positional environment ("huginn prd"), EnvFlag the
	// value of -e/--env; the composition root resolves precedence.
	EnvArg, EnvFlag string
	Repo            string
	Since           string
	// From and To are the bounds of an absolute range (--from, --to); To
	// empty is an open end.
	From, To   string
	Containers string
	ConfigPath string
	Demo       bool
	Theme      string
	Frame      string
	LogLevel   string
}

// KafkaOptions are the options of the kafka subcommands.
type KafkaOptions struct {
	Options
	Repo, Topic string
	// Since is a window such as 15m; Tail the records per partition
	// otherwise (0: the kafka.tail_records of huginn.yaml).
	Since string
	// From and To are the bounds of an absolute range (--from, --to).
	From, To  string
	Tail      int
	Follow    bool
	Committed bool
	// Raw prints each value as received, one per line (for jq), instead
	// of a line per record.
	Raw bool
	// NoDecode leaves records written by Schema Registry serializers as
	// their bytes, even when the profile names a registry.
	NoDecode bool
}

// TraceOptions are the options of "huginn trace".
type TraceOptions struct {
	Options
	// ID is the correlation id to follow.
	ID string
	// Since is a window such as 1h; From and To are the bounds of an
	// absolute range. Without any, the window of the correlation section
	// of huginn.yaml is used.
	Since, From, To string
	// Namespaces narrows the search to some namespaces of the environment.
	Namespaces []string
	// IDFields adds fields that carry the id to correlation.id_fields, and
	// IDPattern replaces correlation.id_pattern, for this run.
	IDFields  []string
	IDPattern string
	// Yes confirms a search that the TUI would ask about: a production
	// environment, or many containers.
	Yes bool
	// Raw prints each line as received, one per line (for jq), without the
	// origin.
	Raw bool
}

// Handlers are supplied by the composition root.
type Handlers struct {
	// Run starts the TUI.
	Run func(ctx context.Context, o Options) error
	// KafkaCheck resolves a repository's Kafka profile and lists its
	// topics; KafkaRead prints the records of one topic. Both write to w.
	KafkaCheck func(ctx context.Context, o KafkaOptions, w io.Writer) error
	KafkaRead  func(ctx context.Context, o KafkaOptions, w io.Writer) error
	// Trace prints the lines of one correlation id across the namespaces
	// of an environment, in time order.
	Trace func(ctx context.Context, o TraceOptions, w io.Writer) error
}

// NewRootCommand builds the huginn command tree.
func NewRootCommand(h Handlers, version string) *cobra.Command {
	var o Options
	root := &cobra.Command{
		Use:   "huginn [env]",
		Short: "Read-only terminal UI for Kubernetes pod logs",
		Long: "Huginn — Odin's raven of thought: it flies out to your pods and brings back what they are saying.\n\n" +
			"A keyboard-driven, read-only log viewer for application pods on Kubernetes (GKE).\n" +
			"The environment can be given as an argument (huginn prd) or with -e/--env.",
		Example: "  huginn --config ~/work/acme-huginn rec\n  huginn prd                         # config folder from $HUGINN_CONFIG or the user config directory\n" +
			"  huginn -e dev --repo payment-service --since 1h\n  huginn --demo                      # synthetic cluster and the embedded example folder",
		Version:       version,
		Args:          cobra.MaximumNArgs(1),
		SilenceUsage:  true,
		SilenceErrors: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) == 1 {
				o.EnvArg = args[0]
			}
			if err := checkRangeFlags(cmd, o.Since != "", o.From, o.To); err != nil {
				return err
			}
			return h.Run(cmd.Context(), o)
		},
	}
	f := root.Flags()
	f.StringVarP(&o.EnvFlag, "env", "e", "", "environment to open: a name of environments.yaml")
	f.StringVar(&o.Repo, "repo", "", "open the logs of this repository directly")
	f.StringVar(&o.Since, "since", "", "initial time window, e.g. 15m, 1h, 2d, tail (last lines) or head (first lines); tail:N and head:N set the size")
	f.StringVar(&o.From, "from", "", "start of an absolute time range, e.g. \"2026-11-01 14:30\", 14:30 or now-90m (local time; an RFC 3339 time keeps its zone); with --to or alone")
	f.StringVar(&o.To, "to", "", "end of the range (exclusive); without it the range runs to now and follows")
	f.StringVar(&o.Containers, "containers", "", "containers the logs open on: app (application) or all (sidecars too); default from containers.yaml")
	f.StringVar(&o.ConfigPath, "config", "", "config folder (default: $HUGINN_CONFIG, else <user config dir>/huginn); see docs/CONFIG.md")
	f.BoolVar(&o.Demo, "demo", false, "use a synthetic in-memory cluster and, without --config, the embedded example folder")
	f.StringVar(&o.Theme, "theme", "", "color theme: auto (from the terminal's background), light, dark, accessible, classic or none (NO_COLOR forces none)")
	f.StringVar(&o.Frame, "frame", "", "screen layout: classic (header, status bar, key bar) or dense (one bar on top, no key bar); default from ui.yaml; f3 switches")
	f.StringVar(&o.LogLevel, "log-level", "", "write Huginn's diagnostic log at this level (debug, info, warn, error)")
	root.SetVersionTemplate("huginn {{.Version}}\n")
	root.AddCommand(kafkaCommand(h))
	root.AddCommand(traceCommand(h))
	return root
}

// kafkaCommand is "huginn kafka": the Kafka screens' reading, without the
// TUI and without a Kubernetes cluster, to check a profile or read a topic
// from a shell. Read only, like the screens.
func kafkaCommand(h Handlers) *cobra.Command {
	var o KafkaOptions
	k := &cobra.Command{
		Use:   "kafka",
		Short: "Check a repository's Kafka profile or read a topic, read only (no TUI, no Kubernetes)",
		Long: "Reads Kafka the way the Kafka screens do (docs/CONFIG.md, kafka/): never joins a consumer group, never\n" +
			"commits, never produces. Useful to check a profile, or to read a topic from a shell or a script.",
	}
	pf := k.PersistentFlags()
	pf.StringVarP(&o.EnvFlag, "env", "e", "", "environment: a name of environments.yaml (default: default_env)")
	pf.StringVar(&o.ConfigPath, "config", "", "config folder (default: $HUGINN_CONFIG, else <user config dir>/huginn)")
	pf.BoolVar(&o.Demo, "demo", false, "generated records and, without --config, the embedded example folder")
	pf.StringVar(&o.LogLevel, "log-level", "", "write Huginn's diagnostic log at this level (debug, info, warn, error)")
	check := &cobra.Command{
		Use:     "check <repo>",
		Short:   "Show which profile applies to a repository and whether each of its topics can be read",
		Example: "  huginn kafka check payment-service -e rec",
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			o.Repo = args[0]
			return h.KafkaCheck(cmd.Context(), o, cmd.OutOrStdout())
		},
	}
	read := &cobra.Command{
		Use:   "read <repo> <topic>",
		Short: "Print the records of a topic: the last of each partition, a window, or live ones",
		Example: "  huginn kafka read payment-service payments.requested --tail 20\n" +
			"  huginn kafka read payment-service payments.requested --since 1h --raw | jq .\n" +
			"  huginn kafka read payment-service payments.requested --follow",
		Args: cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			o.Repo, o.Topic = args[0], args[1]
			if o.Since != "" && cmd.Flags().Changed("tail") {
				return fmt.Errorf("--since and --tail: give one of them")
			}
			if o.From != "" && cmd.Flags().Changed("tail") {
				return fmt.Errorf("--from and --tail: give one of them")
			}
			if err := checkRangeFlags(cmd, o.Since != "", o.From, o.To); err != nil {
				return err
			}
			return h.KafkaRead(cmd.Context(), o, cmd.OutOrStdout())
		},
	}
	rf := read.Flags()
	rf.StringVar(&o.Since, "since", "", "records since this long ago, e.g. 15m, 1h, 2d")
	rf.StringVar(&o.From, "from", "", "records from this time, e.g. \"2026-11-01 14:30\", 14:30 or now-90m (local time)")
	rf.StringVar(&o.To, "to", "", "records before this time; without it, up to now")
	rf.IntVar(&o.Tail, "tail", 0, "last records of each partition (default: kafka.tail_records)")
	rf.BoolVarP(&o.Follow, "follow", "f", false, "keep printing new records until interrupted")
	rf.BoolVar(&o.Committed, "committed", false, "committed records only (read_committed isolation)")
	rf.BoolVar(&o.Raw, "raw", false, "print each value as received, one per line: line breaks inside a value are written \\n, a tombstone null, control characters escaped on a terminal (values decoded with the Schema Registry print as their JSON)")
	rf.BoolVar(&o.NoDecode, "no-decode", false, "leave records written by Schema Registry serializers as their bytes, even when the profile has schema_registry")
	k.AddCommand(check, read)
	return k
}

// checkRangeFlags rejects the combinations of --since, --from and --to that
// mean nothing: a window and a range together, or an end without a start.
func checkRangeFlags(cmd *cobra.Command, since bool, from, to string) error {
	switch {
	case since && from != "":
		return fmt.Errorf("--since and --from: give one of them")
	case since && to != "":
		return fmt.Errorf("--since and --to: give one of them (--from and --to make a range)")
	case from == "" && to != "":
		return fmt.Errorf("--to needs --from: the range has no start")
	}
	return nil
}

// traceCommand is "huginn trace": the aggregated view of the TUI, from a
// shell. It reads the logs of the environment's namespaces and prints the
// lines of one correlation id in time order; nothing is written anywhere.
func traceCommand(h Handlers) *cobra.Command {
	var o TraceOptions
	c := &cobra.Command{
		Use:   "trace <correlation-id>",
		Short: "Print every line of one correlation id across the namespaces of an environment, in time order (no TUI)",
		Long: "Reads the application containers of every namespace of the environment over a window and prints, in time\n" +
			"order, the lines whose trace_id (as mapped by the log formats), or a field of correlation.id_fields, is the id,\n" +
			"each line once, with its namespace/service.\n" +
			"Filtering is done here: nothing is searched or written on the cluster. Notices (a container cut, a namespace\n" +
			"that cannot be read, lines that mention the id but have no mapped trace_id) go to stderr.\n\n" +
			"A production environment, or a search over many containers (correlation.confirm_above_containers), is\n" +
			"refused unless --yes is given, as the TUI asks first.\n\n" +
			"Containers it cannot read (forbidden, unreachable, an expired credential) do not stop the search: the others are\n" +
			"read and their lines printed, each failure is named on stderr, and the exit code says the result is partial.\n" +
			"Exit codes: 0 every container read and a line found; 1 no line found (or another error); 2 config or no terminal;\n" +
			"3 partial: some containers could not be read, so lines may be missing (when nothing was found, the id may be in one).",
		Example: "  huginn trace 3f2a91c4-1b7e-4d0a-9c55-0e6a7d8b2f10 -e rec\n" +
			"  huginn trace 3f2a91c4-1b7e-4d0a-9c55-0e6a7d8b2f10 -e prd --since 30m --yes\n" +
			"  huginn trace 3f2a91c4-1b7e-4d0a-9c55-0e6a7d8b2f10 --raw | jq .\n" +
			"  huginn trace 3f2a91c4-1b7e-4d0a-9c55-0e6a7d8b2f10 --id-field correlationId --id-field X-Correlation-ID",
		Args:          cobra.ExactArgs(1),
		SilenceUsage:  true,
		SilenceErrors: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			o.ID = args[0]
			if err := checkRangeFlags(cmd, o.Since != "", o.From, o.To); err != nil {
				return err
			}
			return h.Trace(cmd.Context(), o, cmd.OutOrStdout())
		},
	}
	f := c.Flags()
	f.StringVarP(&o.EnvFlag, "env", "e", "", "environment: a name of environments.yaml (default: default_env)")
	f.StringVar(&o.Since, "since", "", "history to read of every container, e.g. 15m, 1h, 2d (default: correlation.default_window)")
	f.StringVar(&o.From, "from", "", "start of an absolute range, e.g. \"2026-11-01 14:30\", 14:30 or now-90m (local time)")
	f.StringVar(&o.To, "to", "", "end of the range (exclusive); without it, up to now")
	f.StringSliceVar(&o.Namespaces, "namespace", nil, "only these namespaces of the environment (repeatable; default: all of them)")
	f.StringSliceVar(&o.IDFields, "id-field", nil, "also match the id in this field, besides trace_id and correlation.id_fields (repeatable)")
	f.StringVar(&o.IDPattern, "id-pattern", "", "regular expression of an id in these fields (default: correlation.id_pattern, else a UUID)")
	f.StringVar(&o.Containers, "containers", "", "containers read: app (application) or all (sidecars too); default from containers.yaml")
	f.BoolVar(&o.Yes, "yes", false, "confirm a search in a production environment or over many containers")
	f.BoolVar(&o.Raw, "raw", false, "print each line as received, one per line, without the origin")
	f.StringVar(&o.ConfigPath, "config", "", "config folder (default: $HUGINN_CONFIG, else <user config dir>/huginn)")
	f.BoolVar(&o.Demo, "demo", false, "use a synthetic in-memory cluster and, without --config, the embedded example folder")
	f.StringVar(&o.LogLevel, "log-level", "", "write Huginn's diagnostic log at this level (debug, info, warn, error)")
	return c
}
