// Package config loads and validates Huginn's config folder.
//
// The folder is the only way application knowledge enters Huginn:
// environments, repository mapping, sidecars, log formats and line layouts
// (docs/CONFIG.md, docs/DECISIONS.md D-030). Configuration is plain data:
// adapters receive only their own part from the composition root, and the
// core never reads it.
package config

import (
	"fmt"
	"regexp"
	"slices"

	"go.yaml.in/yaml/v3"

	"github.com/ghiloufibg/huginn/internal/core/domain"
)

// Version is the only folder structure version this build reads.
const Version = 1

// Config is a loaded config folder.
type Config struct {
	// Dir is the folder it was read from (for messages).
	Dir          string
	Huginn       Huginn
	Environments Environments
	Services     Services
	Containers   Containers
	UI           UI
	// Browse is browse.yaml (the resource browser); its defaults apply
	// when the file is absent.
	Browse Browse
	// Formats are in file name order: the first matching one wins.
	Formats []Format
	// Layouts by name (file name without extension).
	Layouts map[string]Layout
	// Kafka are the profiles of kafka/, in file name order: the first
	// matching one wins. Empty when the folder has no kafka/.
	Kafka []KafkaProfile
	// Releases is releases.yaml; nil when the folder has none (the COMMIT
	// line of the services preview is then absent).
	Releases *Releases

	pos map[string]positions // key positions by file
}

// Problem returns a problem located at path in file (or at its closest
// parent key), for checks done after loading, such as compiling layout
// templates or the keymap.
func (c *Config) Problem(file, path, format string, args ...any) Problem {
	line, col := c.pos[file].at(path)
	return Problem{File: file, Line: line, Col: col, Path: path, Msg: fmt.Sprintf(format, args...)}
}

// Huginn is huginn.yaml: general settings.
type Huginn struct {
	Version    int     `yaml:"version" doc:"Structure version of this file; must be 1." required:"true"`
	DefaultEnv string  `yaml:"default_env" doc:"Environment opened when none is given on the command line; a key of environments.yaml." required:"true"`
	ReposRoot  string  `yaml:"repos_root" doc:"Folder containing your repositories, used by the manifests rule of services.yaml and by {repo_dir} in kafka/. ~ is expanded."`
	Windows    Windows `yaml:"windows" doc:"Time-window presets of the logs screen."`
	Logs       Logs    `yaml:"logs" doc:"Log loading limits."`
	// Correlation bounds the search of one correlation id across the namespaces of an environment.
	Correlation Correlation `yaml:"correlation" doc:"Search of one correlation id across the namespaces of the environment."`
	Demo        Demo        `yaml:"demo" doc:"Synthetic cluster used by --demo."`
	Kafka       Kafka       `yaml:"kafka" doc:"Limits of the Kafka screen (used only when the folder has kafka/ profiles)."`
}

// Windows configures the time-window presets.
type Windows struct {
	Presets   []string `yaml:"presets" doc:"Windows bound to keys 1…7, e.g. [15m, 30m, 1h, 1d]; at most 7. Default: 15m 30m 40m 45m 1h 1d 2d."`
	TailLines int      `yaml:"tail_lines" doc:"Lines loaded by the tail window (key 0). Default 500."`
	HeadLines int      `yaml:"head_lines" doc:"Lines loaded per container by the head window (key 9): the first lines the node keeps. At most logs.buffer_lines. Default 500."`
	Default   string   `yaml:"default" doc:"Window used when a logs screen opens: a duration such as 15m, tail or head. Default 15m."`
}

// Logs configures log loading.
type Logs struct {
	BufferLines int `yaml:"buffer_lines" doc:"Maximum lines kept in memory per logs screen; older lines are dropped. At least 1000. Default 50000."`
}

// Correlation configures the search of one correlation id (docs/plan/M24).
// The search matches fields.trace_id of each format, and the fields named
// in IDFields of any line (D-086).
type Correlation struct {
	DefaultWindow          string `yaml:"default_window" doc:"History read of every container: a duration such as 30m or 1h. Default 1h."`
	MaxParallel            int    `yaml:"max_parallel" doc:"Most containers read at once, from 1 to 32. The search starts with 4 and adds more while they make it faster. Default 16."`
	MaxLinesPerContainer   int    `yaml:"max_lines_per_container" doc:"Most lines read of one container; the search says when a container was cut. At least 1000. Default 200000."`
	ConfirmAboveContainers int    `yaml:"confirm_above_containers" doc:"A search reading more containers than this asks for confirmation first; one in a production environment always does. Default 20."`
	// IDFields and IDPattern find the id outside trace_id.
	IDFields  []string `yaml:"id_fields" doc:"Names of the fields that also carry a correlation id, besides trace_id: JSON keys, key=value pairs or headers, in any line and any format, matched whole and ignoring case. A line is kept once when several carry the id. Empty: trace_id only."`
	IDPattern string   `yaml:"id_pattern" doc:"Regular expression of an id in id_fields. Default: a UUID (8-4-4-4-12 hexadecimal digits)."`
}

// Demo configures the synthetic cluster.
type Demo struct {
	Seed int64   `yaml:"seed" doc:"Random seed; the same seed gives the same cluster and logs. Default 42."`
	Rate float64 `yaml:"rate" doc:"Average live log lines per second per pod. Default 1."`
}

// EnvironmentsFile is environments.yaml.
type EnvironmentsFile struct {
	Version      int                    `yaml:"version" doc:"Structure version of this file; must be 1." required:"true"`
	Environments map[string]Environment `yaml:"environments" doc:"Environments by name (lower-case letters, digits, '-'), in the order the environment picker shows them." required:"true"`
}

// Environments are the configured environments in file order.
type Environments struct {
	Names  []string
	ByName map[string]Environment
}

// Environment describes where one environment lives.
type Environment struct {
	Context       string     `yaml:"context" doc:"kubeconfig context name; empty means the current context."`
	Namespaces    []string   `yaml:"namespaces" doc:"Namespaces holding the environment's workloads. Set this or namespace_from."`
	NamespaceFrom string     `yaml:"namespace_from" doc:"Read the namespace from a sops-encrypted dotenv file instead: sops:<file>#<key>."`
	Production    bool       `yaml:"production" doc:"Show the production banner."`
	GitLab        *EnvGitLab `yaml:"gitlab" doc:"The GitLab names of this environment, to find the release running in it (releases.yaml). Without it, the environment shows no commit and makes no GitLab request."`
}

// EnvGitLab names an environment in GitLab.
type EnvGitLab struct {
	Environment string `yaml:"environment" doc:"GitLab environment the pipelines deploy to, e.g. prd. {repo} and {workload} are replaced by the repository and workload names." required:"true"`
	Job         string `yaml:"job" doc:"Job whose log prints the digest of the image it deploys, e.g. promote-prd. {repo} and {workload} are replaced by the repository and workload names." required:"true"`
}

// Services is services.yaml: how workloads map to repositories.
type Services struct {
	Version   int           `yaml:"version" doc:"Structure version of this file; must be 1." required:"true"`
	Resolve   []string      `yaml:"resolve" doc:"Rules tried in order for each workload; the first that names a repository wins." enum:"explicit,labels,manifests" required:"true"`
	LabelKeys []string      `yaml:"label_keys" doc:"Workload labels or annotations whose value is the repository name (rule labels)."`
	Manifests Manifests     `yaml:"manifests" doc:"Where to find an environment's Kubernetes manifests in a repository (rule manifests)."`
	Explicit  []RepoMapping `yaml:"explicit" doc:"Repositories and their workloads, listed by hand (rule explicit)."`
	// StandalonePods is nil when not set: shown by default.
	HideWorkloads  []string `yaml:"hide_workloads" doc:"Workloads that are not your services (an ops proxy, a tunnel): their names, exact or shell globs (*, ?, [a-z]) matched against the whole name, case-sensitive, in any namespace. They and all their pods are left out of the TUI as if they were not in the cluster. foo matches only foo; write foo* for a prefix."`
	StandalonePods *bool    `yaml:"standalone_pods" doc:"List the pods no known workload owns (a bare pod, a Job made by hand, pods of an unknown controller) as their own rows, grouped by owner. Default true."`
}

// ShowStandalone reports whether standalone pods are listed (default yes).
func (s Services) ShowStandalone() bool { return s.StandalonePods == nil || *s.StandalonePods }

// Manifests configures manifest scanning.
type Manifests struct {
	OverlayGlob string   `yaml:"overlay_glob" doc:"Glob, relative to a repository, of an environment's overlay folder; {env} is replaced by the environment name."`
	Files       []string `yaml:"files" doc:"Entry files read in an overlay folder, e.g. [kustomization.yaml]."`
}

// RepoMapping maps a repository to its workloads explicitly.
type RepoMapping struct {
	Repo      string        `yaml:"repo" doc:"Repository name as shown on the services screen." required:"true"`
	Workloads []WorkloadRef `yaml:"workloads" doc:"Workloads owned by the repository." required:"true"`
}

// WorkloadRef identifies one workload.
type WorkloadRef struct {
	Env       string `yaml:"env" doc:"Environment name; a key of environments.yaml." required:"true"`
	Namespace string `yaml:"namespace" doc:"Namespace; default: the environment's first namespace."`
	Kind      string `yaml:"kind" doc:"Workload kind. Default Deployment." enum:"Deployment,StatefulSet,DaemonSet,CronJob"`
	Name      string `yaml:"name" doc:"Workload name." required:"true"`
}

// Containers is containers.yaml: which containers are sidecars.
type Containers struct {
	Version       int      `yaml:"version" doc:"Structure version of this file; must be 1." required:"true"`
	Hide          []string `yaml:"hide" doc:"Sidecars: containers not followed in app mode, nor counted in restarts, readiness and version. A name matches that container and name-*; an image name (last path element without tag, e.g. proxyv2) matches containers running it."`
	AlwaysShow    []string `yaml:"always_show" doc:"Container names always shown, even if matched by hide."`
	ShowInit      bool     `yaml:"show_init" doc:"Treat init containers as application containers."`
	VersionLabels []string `yaml:"version_labels" doc:"Pod label keys holding the application's version, tried in order when an image is pinned by digest only (image@sha256:…): the services screen shows that label's value instead of the digest, e.g. [app.kubernetes.io/version]. Empty: the short digest."`
	DefaultMode   string   `yaml:"default_mode" doc:"Containers the logs screen opens on: app (application containers, the ones not matched by hide) or all (sidecars and init containers too). Key A switches during a session. Default app." enum:"app,all"`
}

// UI is ui.yaml: personal display choices.
type UI struct {
	Version         int                 `yaml:"version" doc:"Structure version of this file; must be 1." required:"true"`
	Theme           string              `yaml:"theme" doc:"Color theme. auto picks light or dark from the terminal's background (asked to the terminal, else COLORFGBG, else dark). Default auto." enum:"auto,light,dark,accessible,classic,none"`
	PaintBackground bool                `yaml:"paint_background" doc:"Paint the theme background instead of using the terminal's."`
	KeyBar          string              `yaml:"key_bar" doc:"Key bar at the bottom. Default compact." enum:"compact,full,hidden"`
	Frame           string              `yaml:"frame" doc:"How the screen is laid out around its body: classic (header, status bar and key bar), dense (one bar on top, no key bar, the most rows for the body), k9s (a block of facts and keys on top, a bordered body with its title, one bar below; needs 100 columns by 30 rows, classic below) or boxed (the classic bars around a bordered body). Key f3 switches during a session. Default classic." enum:"classic,dense,k9s,boxed"`
	Keymap          map[string][]string `yaml:"keymap" doc:"Action name to keys, replacing the default keys of that action, e.g. {follow: [f, ctrl+l]}."`
	LogColumns      []string            `yaml:"log_columns" doc:"Columns shown when a logs screen opens: pod and names of layout columns. Empty: every visible column, narrowed automatically."`
	Clipboard       string              `yaml:"clipboard" doc:"Where y copies: auto (the terminal, via OSC 52, and the system clipboard command when there is one), osc52 (the terminal only), system (pbcopy, wl-copy, xclip, xsel or clip.exe only), off. Default auto." enum:"auto,osc52,system,off"`
	Copy            Copy                `yaml:"copy" doc:"Copying log lines (y, Y)."`
	Save            Save                `yaml:"save" doc:"Saving log lines to a file (ctrl+s)."`
	Redact          []string            `yaml:"redact" doc:"Go regular expressions whose matches become [redacted] in everything copied or saved (not on screen), e.g. ['(?i)bearer [a-z0-9._-]+']. None by default."`
	Mouse           *bool               `yaml:"mouse" doc:"Huginn reads the mouse: wheel scrolling, click to move the cursor, shift+click and drag to select lines. false leaves the mouse to the terminal, whose own selection then works directly. Default true."`
	Usage           Usage               `yaml:"usage" doc:"The resource usage screen (u): CPU and memory per namespace and service, read from the Metrics API (metrics-server)."`
}

// Usage is the usage section of ui.yaml.
type Usage struct {
	Enabled    *bool           `yaml:"enabled" doc:"false removes the usage screen and its key, and nothing is read from the Metrics API. Default true."`
	Refresh    string          `yaml:"refresh" doc:"How often the metrics are read while the usage screen is open, a Go duration of at least 5s, e.g. 30s. One read per namespace each time. Default 15s."`
	History    string          `yaml:"history" doc:"How far back the TREND column reaches, a Go duration kept in memory only while the screen is open, e.g. 30m; 0s keeps none (no TREND). Default 15m."`
	Thresholds UsageThresholds `yaml:"thresholds" doc:"Where a share of a limit is shown as a warning and as critical."`
	View       string          `yaml:"view" doc:"How the usage screen opens: graphic (a bar per resource scaled to the limit, a tick at the request, and the state of each service) or numbers (the table of percentages). Key v switches during a session. Default graphic." enum:"graphic,numbers"`
}

// UsageThresholds are percentages of a limit.
type UsageThresholds struct {
	Warn int `yaml:"warn" doc:"Percentage of a limit from which a value is shown as a warning, 1 to 100 and below crit. Default 80."`
	Crit int `yaml:"crit" doc:"Percentage of a limit from which a value is shown as critical, up to 100. Default 95."`
}

// Save says where ctrl+s writes files.
type Save struct {
	Dir string `yaml:"dir" doc:"Directory of saved files; it must exist. ~ is the home directory. Default: the current directory."`
}

// Copy bounds what y and Y copy.
type Copy struct {
	MaxBytes int `yaml:"max_bytes" doc:"Largest copy, in bytes: terminals cap what OSC 52 carries. Past it nothing is copied and the flash says so. At least 1. Default 1048576."`
}

// Format is one file of formats/: how to read a log line.
type Format struct {
	// Name is the file name without extension; File the path in the folder.
	Name, File string               `yaml:"-"`
	Version    int                  `yaml:"version" doc:"Structure version of this file; must be 1." required:"true"`
	Decoder    string               `yaml:"decoder" doc:"json: one JSON object per line; regex: text lines read with pattern; plain: no structure." enum:"json,regex,plain" required:"true"`
	Match      Match                `yaml:"match" doc:"Containers read with this format. Formats are tried in file name order; the first match wins. No match section: every container."`
	Fields     FieldMap             `yaml:"fields" doc:"json decoder: where each standard field is, as candidate JSON paths (first present wins; dots walk into objects)."`
	Levels     map[string]Paths     `yaml:"levels" doc:"Extra spellings of each level in these logs (case ignored), e.g. {error: [\"50\", FATAL]}. Common spellings are known already." keys:"error,warn,info,debug"`
	Hidden     []string             `yaml:"hidden" doc:"json decoder: fields (globs on dotted paths) never shown on the stream nor searched, only in the hidden fields of zoom, e.g. [\"kubernetes.*\"]."`
	Transform  map[string]Transform `yaml:"transform" doc:"json decoder: keep part of a standard field's value and extract fields from it, by field, e.g. {message: {pattern: '- (?P<message>.*?) -'}}." keys:"message,logger,thread,trace_id,app,pid"`
	Pattern    string               `yaml:"pattern" doc:"regex decoder: Go regular expression with named groups; time, level, logger, thread, message, trace_id, app and pid are standard fields, other groups become extra fields. message is required."`
	TimeFormat string               `yaml:"time_format" doc:"regex decoder: Go reference layout of the time group, e.g. 02/Jan/2006:15:04:05 -0700. Default RFC 3339."`
	LevelFrom  LevelFrom            `yaml:"level_from" doc:"json and regex decoders: raise the level from another field, e.g. the HTTP status. It never lowers the level."`
	Mute       Mute                 `yaml:"mute" doc:"Loggers whose lines are hidden (connection pool state, resource snapshots…): they never reach the logs screen, where M shows them again."`
	Exchanges  []Exchange           `yaml:"exchanges" doc:"json and regex decoders: the requests the service receives or sends and their replies, as its logs write them (an HTTP filter, a client logger). h on a line shows the request it belongs to as a tree. Rules are tried in order; the first that recognizes a line wins."`
	Layout     string               `yaml:"layout" doc:"Layout used to draw these lines: a file name of layouts/ without extension." required:"true"`
}

// Exchange recognizes the request and reply lines of one kind of
// exchange (D-090).
type Exchange struct {
	Name         string            `yaml:"name" doc:"Shown in the request tree, e.g. http in." required:"true"`
	Direction    string            `yaml:"direction" doc:"inbound: requests the service receives; outbound: calls it makes." enum:"inbound,outbound" required:"true"`
	Request      ExchangeLines     `yaml:"request" doc:"Which lines are the requests. With response and pair_by, for a library that logs the request and the reply apart; or describe one-line exchanges with line."`
	Response     ExchangeLines     `yaml:"response" doc:"Which lines are the replies."`
	Line         ExchangeLines     `yaml:"line" doc:"Which lines are a whole exchange: an access log that writes the method, the target, the status and the duration of a call on one line, after it ended. Its named groups method, target, status, duration, caller and body give the values. Use line, or request with response and pair_by, never both."`
	Fields       ExchangeFieldsMap `yaml:"fields" doc:"Where the values of an exchange are: fields of the line (JSON paths, regex groups, extracted fields). A group of the lines' pattern with the same name (method, target, status, duration, body) wins."`
	PairBy       []string          `yaml:"pair_by" doc:"Fields whose values are the same on a request and its reply and tell it from the other exchanges in flight: an id written on both, or thread for a client making one call at a time. A reply is paired with the latest unpaired request of the same pod with these values; lines missing one are never paired."`
	Skip         []string          `yaml:"skip" doc:"Globs on the target, without its query string, of the calls the service journal (J) leaves out: health probes, metrics. * does not cross a /; dir/** is dir and everything under it. The journal says how many it left out."`
	LinesBy      []string          `yaml:"lines_by" doc:"How the service journal (J) finds the lines of a call: [trace_id] (default), or [trace_id, thread], which also gives a call that has no trace the lines of its thread between its request and its reply. Inferred, marked as such on screen, and refused when two calls ran on the thread at once or the call has no reply."`
	Routes       []string          `yaml:"routes" doc:"Route templates for the journal's grouping by endpoint (E), e.g. /v1/users/{name}/orders: a segment {x} matches any one segment. A target no template matches has its numeric, UUID and hexadecimal segments replaced by {id}, {uuid} and {hex}."`
	Query        string            `yaml:"query" doc:"What the journal does with the query string of a target: dim (default: dim, cut first, still redacted), hide, or show." enum:"dim,hide,show"`
	DurationUnit string            `yaml:"duration_unit" doc:"Unit of a duration logged as a bare number. Default ms. A duration with a unit (148ms, 1.2s) is read as written." enum:"ns,us,ms,s"`
}

// ExchangeLines recognizes request or reply lines.
type ExchangeLines struct {
	When    map[string]string `yaml:"when" doc:"Field to glob: every field must be present with a matching value, e.g. {type: request, origin: remote}."`
	Pattern string            `yaml:"pattern" doc:"Go regular expression the message must match. Its named groups method, target, status, duration and body give those values, and a group named like a pair_by field gives its value."`
}

// ExchangeFieldsMap names the fields holding the values of an exchange.
type ExchangeFieldsMap struct {
	Method       string            `yaml:"method" doc:"HTTP method or operation, from the request line (else the reply)."`
	Target       string            `yaml:"target" doc:"URL, path or destination, from the request line (else the reply)."`
	Status       string            `yaml:"status" doc:"Status of the reply, e.g. an HTTP status: 5xx is drawn as failed, 4xx as rejected."`
	Duration     string            `yaml:"duration" doc:"Duration logged on the reply; without it, the time between the request and reply lines is shown."`
	Body         string            `yaml:"body" doc:"Body of each line: the request's on the request, the reply's on the reply. An object is kept as JSON."`
	RequestBody  string            `yaml:"request_body" doc:"The request's body, when the lines log it apart from the reply's (a one-line rule logging both). Not with body."`
	ResponseBody string            `yaml:"response_body" doc:"The reply's body, when the lines log it apart from the request's (a one-line rule logging both). Not with body."`
	Caller       string            `yaml:"caller" doc:"Who sent the request: a remote address, a client id. Shown in the service journal."`
	Extra        map[string]string `yaml:"extra" doc:"Audit fields, at most 4, as label: field (user: userId, tenant: tenantId). Read from the request and reply lines of a call, the request first; shown in the call's header, searchable in the journal, and part of its audit text. A group of the pattern named like the label wins."`
}

// Rule returns the exchange as a rule of the core.
func (e Exchange) Rule() (domain.ExchangeRule, error) {
	dir := map[string]domain.ExchangeDirection{"inbound": domain.Inbound, "outbound": domain.Outbound}[e.Direction]
	r := domain.ExchangeRule{
		Name: e.Name, Direction: dir, PairBy: e.PairBy, DurationUnit: e.DurationUnit,
		Skip: e.Skip, Query: e.Query, LinesBy: e.LinesBy, Routes: e.Routes,
		Fields: domain.ExchangeFields{
			Method: e.Fields.Method, Target: e.Fields.Target, Status: e.Fields.Status,
			Duration: e.Fields.Duration, Body: e.Fields.Body, RequestBody: e.Fields.RequestBody, ResponseBody: e.Fields.ResponseBody, Caller: e.Fields.Caller,
		},
	}
	labels := make([]string, 0, len(e.Fields.Extra))
	for l := range e.Fields.Extra {
		labels = append(labels, l)
	}
	slices.Sort(labels) // a map has no order: the header's has
	for _, l := range labels {
		r.Fields.Extra = append(r.Fields.Extra, domain.ExtraField{Label: l, Field: e.Fields.Extra[l]})
	}
	var err error
	if r.Request, err = e.Request.matcher("request"); err != nil {
		return r, err
	}
	if r.Response, err = e.Response.matcher("response"); err != nil {
		return r, err
	}
	if r.Line, err = e.Line.matcher("line"); err != nil {
		return r, err
	}
	return r, r.Validate()
}

func (l ExchangeLines) matcher(what string) (domain.ExchangeMatcher, error) {
	m := domain.ExchangeMatcher{When: l.When}
	if l.Pattern != "" {
		re, err := regexp.Compile(l.Pattern)
		if err != nil {
			return m, fmt.Errorf("%s.pattern: %w", what, err)
		}
		m.Pattern = re
	}
	return m, nil
}

// Mute hides the lines of chosen loggers.
type Mute struct {
	Loggers []string `yaml:"loggers" doc:"Logger names as the lines write them, case-sensitive: exact (com.example.pool.Pool) or a prefix ending in * (com.example.metrics.*)."`
	Keep    []string `yaml:"keep" doc:"Levels shown even from a muted logger, e.g. [error]. Default: none, every line of a muted logger is hidden." enum:"error,warn,info,debug"`
}

// Match selects the containers of a format.
type Match struct {
	Repos      []string `yaml:"repos" doc:"Globs on the repository name, e.g. [\"payment-*\"]. Empty: any repository."`
	Containers []string `yaml:"containers" doc:"Globs on the container name, e.g. [nginx]. Empty: any container."`
}

// FieldMap maps standard fields to candidate JSON paths.
type FieldMap struct {
	Time    Paths `yaml:"time" doc:"Entry time (RFC 3339 string or epoch seconds/milliseconds)."`
	Level   Paths `yaml:"level" doc:"Severity."`
	Logger  Paths `yaml:"logger" doc:"Logger or class name."`
	Thread  Paths `yaml:"thread" doc:"Thread name."`
	Message Paths `yaml:"message" doc:"Message text; required by the json decoder."`
	Stack   Paths `yaml:"stack" doc:"Stack trace."`
	TraceID Paths `yaml:"trace_id" doc:"Correlation or trace identifier."`
	App     Paths `yaml:"app" doc:"Application name."`
	PID     Paths `yaml:"pid" doc:"Process id."`
}

// Transform reads the value of a standard field of a json format with a
// regular expression: it keeps part of the value and extracts fields.
type Transform struct {
	Pattern string   `yaml:"pattern" doc:"Go regular expression with a group named after the field, e.g. (?P<message>…): when it matches, the group becomes the field's value; otherwise nothing changes. Other named groups become fields of the line (standard ones fill their field when the JSON left it empty); time and stack groups are not allowed." required:"true"`
	Pairs   []string `yaml:"pairs" doc:"Groups of pattern holding key=value text, e.g. [before, after]: each pair becomes a field; empty values are left out."`
	// PairPattern reads the pairs groups; empty means key=value separated by
	// white space.
	PairPattern string `yaml:"pair_pattern" doc:"Go regular expression reading one pair of a pairs group, with the groups key and value, e.g. '(?P<key>[\\w.-]+): (?P<value>[^;]*);?'. The matches must cover the group except white space, otherwise the group is kept whole. Default: key=value separated by white space."`
	// MaxBytes and MaxFields bound the cost of one line; zero means the
	// default.
	MaxBytes  int `yaml:"max_bytes" doc:"Values longer than this many bytes are left as they are (the regular expression costs about 50 µs per KiB). At least 1. Default 16384."`
	MaxFields int `yaml:"max_fields" doc:"At most this many fields extracted per line; the rest stays in the raw view. At least 1. Default 64."`
}

// byName returns the paths of a standard field by its YAML name, and
// whether the name is one of the fields.
func (m FieldMap) byName(name string) (Paths, bool) {
	switch name {
	case "time":
		return m.Time, true
	case "level":
		return m.Level, true
	case "logger":
		return m.Logger, true
	case "thread":
		return m.Thread, true
	case "message":
		return m.Message, true
	case "stack":
		return m.Stack, true
	case "trace_id":
		return m.TraceID, true
	case "app":
		return m.App, true
	case "pid":
		return m.PID, true
	}
	return nil, false
}

// LevelFrom raises the level of a line from the value of another field.
type LevelFrom struct {
	Field string            `yaml:"field" doc:"Field whose value decides the level, e.g. status: a group of pattern (regex), or a JSON path or a field extracted by a transform (json)."`
	Map   map[string]string `yaml:"map" doc:"Glob on the value to level (error, warn, info, debug), tried longest glob first, e.g. {\"5*\": error, \"4*\": warn}. The line takes the more severe of its level and the matched one; no match keeps its level."`
}

// Layout is one file of layouts/: how to draw a log line.
type Layout struct {
	Name, File string `yaml:"-"`
	Version    int    `yaml:"version" doc:"Structure version of this file; must be 1." required:"true"`
	Stream     Line   `yaml:"stream" doc:"The line on the logs screen. Its columns are the ones c hides one by one and C toggles." required:"true"`
	// ZoomIsStream is set when the file has no zoom line: Zoom is then a
	// copy of Stream.
	ZoomIsStream bool  `yaml:"-"`
	Zoom         Line  `yaml:"zoom" doc:"The first line of the zoom view (enter). Default: the stream line."`
	Stack        Stack `yaml:"stack" doc:"Stack traces."`
}

// Line is a sequence of columns followed by the message.
type Line struct {
	TimeFormat string    `yaml:"time_format" doc:"Go reference layout of {time}. Default 15:04:05.000."`
	Columns    []Column  `yaml:"columns" doc:"Columns drawn before the message, in this order, separated by one space." required:"true"`
	Separator  Separator `yaml:"separator" doc:"Text between the columns and the message."`
}

// Column is one column of a line.
type Column struct {
	Name      string `yaml:"name" doc:"Column name, unique in the line; shown in the columns picker and the status bar." required:"true"`
	Key       string `yaml:"key" doc:"stream only: one letter toggling the column in the columns picker (C). p, z, r and f are taken."`
	Show      string `yaml:"show" doc:"Template of the column, e.g. \"[{thread|last:15|right:15}]\". A column whose text is empty is left out." required:"true"`
	Role      string `yaml:"role" doc:"Color role from the theme. time columns follow ctrl+t; level columns hidden make WARN messages colored. Default plain." enum:"time,level,thread,logger,pid,dim,plain"`
	HideBelow int    `yaml:"hide_below" doc:"stream only: hidden automatically when the terminal is narrower than this many cells, until you choose columns."`
	Visible   *bool  `yaml:"visible" doc:"stream only: shown when a logs screen opens. Default true."`
	Width     int    `yaml:"width" doc:"Pads the whole column, literals included, to this many cells: \"[{thread|last:15}]\" with width 17 draws \"[main]\" then the padding, not \"[      main]\". Default 0: no padding."`
	Align     string `yaml:"align" doc:"Side of the text when width pads it: left (padding after) or right (padding before). Default left." enum:"left,right"`
}

// Separator is the text between the columns and the message.
type Separator struct {
	Text  string   `yaml:"text" doc:"Separator text, e.g. \": \"."`
	After []string `yaml:"after" doc:"Shown only when one of these columns is shown. Empty: whenever any column is shown."`
}

// Stack configures stack traces.
type Stack struct {
	FrameworkPrefixes []string `yaml:"framework_prefixes" doc:"Frames starting with one of these prefixes are framework frames; the others are highlighted as your code in zoom, e.g. [java., org.springframework.]."`
}

// Paths is a list of candidate JSON paths. In YAML it may be written as a
// single string or a list.
type Paths []string

// UnmarshalYAML accepts a scalar or a sequence.
func (p *Paths) UnmarshalYAML(n *yaml.Node) error {
	if n.Kind == yaml.ScalarNode {
		*p = Paths{n.Value}
		return nil
	}
	var xs []string
	if err := n.Decode(&xs); err != nil {
		return err
	}
	*p = xs
	return nil
}
