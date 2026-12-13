package config

import (
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/ghiloufibg/huginn/internal/core/domain"
)

// Defaults and bounds of the resource browser (browse.yaml).
const (
	DefaultBrowseRefresh  = 10 * time.Second
	MinBrowseRefresh      = 5 * time.Second
	DefaultBrowseMaxRows  = 2000
	MaxBrowseMaxRows      = 20000
	DefaultBrowseRestarts = 5
)

// Browse is browse.yaml: the resource browser (the : key), shared by a team
// because the report's rules and the redaction are.
type Browse struct {
	Version   int              `yaml:"version" doc:"Structure version of this file; must be 1." required:"true"`
	Enabled   *bool            `yaml:"enabled" doc:"false removes the : key, the resource screens and everything they read. Default true."`
	Refresh   string           `yaml:"refresh" doc:"How often a list, the events and the overview are read while their screen is open, a Go duration of at least 5s. Default 10s."`
	MaxRows   int              `yaml:"max_rows" doc:"Most rows a list shows; the status bar says when a list is cut (filter to narrow). 1 to 20000. Default 2000."`
	Relations []BrowseRelation `yaml:"relations" doc:"Links for kinds Huginn does not know, custom resources above all: on an object of kind, the value at field names an object of kind to, in the same namespace. The links Kubernetes itself defines (owners, a pod's node and volumes, a service's pods) need no entry."`
	Hide      []string         `yaml:"hide_kinds" doc:"Kinds that never appear in the : picker or the dependency tree: names, short names or group-qualified names, e.g. [events.events.k8s.io, leases.coordination.k8s.io]."`
	Redact    []string         `yaml:"redact" doc:"Go regular expressions whose matches become [redacted] on screen in the object detail and YAML (ui.redact covers copies and saves). A Secret's values are never shown whatever is set here."`
	Sanitize  BrowseSanitize   `yaml:"sanitize" doc:"The configuration report (Z): flags settings that are probably mistakes. It is advice: turn a rule off or exclude an object here."`
}

// BrowseRelation is one configured link.
type BrowseRelation struct {
	Kind  string `yaml:"kind" doc:"Kind of the objects that carry the field, as typed after the colon: widgets, widget.demo.example.dev." required:"true"`
	Field string `yaml:"field" doc:"Dotted path to the name of the target, e.g. spec.deploymentRef.name; a * segment walks a list, e.g. spec.targets.*.name." required:"true"`
	To    string `yaml:"to" doc:"Kind of the target, e.g. deployments.apps or services." required:"true"`
	Label string `yaml:"label" doc:"What the link is called on the object screen. Default: the target kind."`
}

// BrowseSanitize is the sanitize section of browse.yaml.
type BrowseSanitize struct {
	Disable          []string         `yaml:"disable" doc:"Rule ids that do not run, e.g. [HG-C-004]. The ids are listed in docs/CONFIG.md and by the help of the report screen."`
	Exclude          []BrowseExclude  `yaml:"exclude" doc:"Objects whose findings are left out of the report. Each entry matches by glob on namespace, kind and name; an omitted part matches anything."`
	Thresholds       BrowseThresholds `yaml:"thresholds" doc:"Numbers some rules use."`
	AllowedImageTags []string         `yaml:"allowed_image_tags" doc:"Image tags HG-C-005 accepts, e.g. [latest] for a team that wants it. Default: none (a missing tag or latest is flagged)."`
}

// BrowseExclude hides the findings about the objects it matches.
type BrowseExclude struct {
	Namespace string `yaml:"namespace" doc:"Glob on the namespace, e.g. kube-*."`
	Kind      string `yaml:"kind" doc:"Glob on the kind, e.g. Deployment."`
	Name      string `yaml:"name" doc:"Glob on the object's name."`
}

// BrowseThresholds are the numbers of the report's rules.
type BrowseThresholds struct {
	Restarts int `yaml:"restarts" doc:"Restart count above which a container is flagged (HG-P-001). At least 1. Default 5."`
}

func browseDefaults(b *Browse) {
	if b.Enabled == nil {
		on := true
		b.Enabled = &on
	}
	if b.Refresh == "" {
		b.Refresh = DefaultBrowseRefresh.String()
	}
	if b.MaxRows == 0 {
		b.MaxRows = DefaultBrowseMaxRows
	}
	if b.Sanitize.Thresholds.Restarts == 0 {
		b.Sanitize.Thresholds.Restarts = DefaultBrowseRestarts
	}
}

func (v *validator) browse() {
	b := v.c.Browse
	if _, read := v.c.pos[FileBrowse]; !read {
		return
	}
	if d, err := time.ParseDuration(b.Refresh); err != nil || d < MinBrowseRefresh {
		v.add(FileBrowse, "refresh", "%q is not a duration of at least %s (for example 10s)", b.Refresh, MinBrowseRefresh)
	}
	if b.MaxRows < 1 || b.MaxRows > MaxBrowseMaxRows {
		v.add(FileBrowse, "max_rows", "%d is not between 1 and %d", b.MaxRows, MaxBrowseMaxRows)
	}
	for i, p := range b.Redact {
		if _, err := regexp.Compile(p); err != nil {
			v.add(FileBrowse, "redact["+strconv.Itoa(i)+"]", "not a regular expression: %v", err)
		}
	}
	known := map[string]bool{}
	for _, r := range domain.LintRules {
		known[r.ID] = true
	}
	for i, id := range b.Sanitize.Disable {
		if !known[id] {
			v.add(FileBrowse, "sanitize.disable["+strconv.Itoa(i)+"]", "unknown rule %q (rules: %s)", id, ruleIDs())
		}
	}
	for i, e := range b.Sanitize.Exclude {
		if e.Namespace == "" && e.Kind == "" && e.Name == "" {
			v.add(FileBrowse, "sanitize.exclude["+strconv.Itoa(i)+"]", "an entry with no namespace, kind or name would exclude everything")
		}
		for _, g := range []string{e.Namespace, e.Kind, e.Name} {
			if _, err := path.Match(g, ""); err != nil {
				v.add(FileBrowse, "sanitize.exclude["+strconv.Itoa(i)+"]", "%q is not a glob: %v", g, err)
			}
		}
	}
	for i, r := range b.Relations {
		at := "relations[" + strconv.Itoa(i) + "]"
		if strings.TrimSpace(r.Kind) == "" || strings.TrimSpace(r.Field) == "" || strings.TrimSpace(r.To) == "" {
			v.add(FileBrowse, at, "kind, field and to are required")
		}
		if strings.HasPrefix(r.Field, ".") || strings.HasSuffix(r.Field, ".") || strings.Contains(r.Field, "..") {
			v.add(FileBrowse, at+".field", "%q is not a dotted path (spec.deploymentRef.name)", r.Field)
		}
	}
	if b.Sanitize.Thresholds.Restarts < 1 {
		v.add(FileBrowse, "sanitize.thresholds.restarts", "must be at least 1")
	}
}

func ruleIDs() string {
	ids := make([]string, 0, len(domain.LintRules))
	for _, r := range domain.LintRules {
		ids = append(ids, r.ID)
	}
	slices.Sort(ids)
	return strings.Join(ids, ", ")
}

// On tells whether the resource browser is enabled.
func (b Browse) On() bool { return b.Enabled == nil || *b.Enabled }

// RefreshEvery is the poll interval, DefaultBrowseRefresh when it does not
// parse (the folder is validated, so it does).
func (b Browse) RefreshEvery() time.Duration {
	if d, err := time.ParseDuration(b.Refresh); err == nil && d >= MinBrowseRefresh {
		return d
	}
	return DefaultBrowseRefresh
}

// Rows is the row cap of a list.
func (b Browse) Rows() int {
	if b.MaxRows < 1 {
		return DefaultBrowseMaxRows
	}
	return b.MaxRows
}

// ConfiguredRelations are the links of browse.yaml as the domain reads them.
func (b Browse) ConfiguredRelations() []domain.ConfiguredRelation {
	var out []domain.ConfiguredRelation
	for _, r := range b.Relations {
		out = append(out, domain.ConfiguredRelation{Kind: r.Kind, Field: r.Field, To: r.To, Label: r.Label})
	}
	return out
}

// LintConfig is the report's configuration as the domain reads it.
func (b Browse) LintConfig() domain.LintConfig {
	lc := domain.LintConfig{
		Disable: b.Sanitize.Disable, Restarts: b.Sanitize.Thresholds.Restarts, AllowedImageTags: b.Sanitize.AllowedImageTags,
	}
	for _, e := range b.Sanitize.Exclude {
		lc.Exclude = append(lc.Exclude, domain.LintExclude{Namespace: e.Namespace, Kind: e.Kind, Name: e.Name})
	}
	return lc
}
