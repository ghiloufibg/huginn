package domain

import (
	"fmt"
	"path"
	"sort"
	"strings"
)

// LintSeverity ranks a finding of the configuration report.
type LintSeverity int

// Severities, least to most serious.
const (
	LintInfo LintSeverity = iota
	LintWarn
	LintError
)

func (s LintSeverity) String() string { return [...]string{"info", "warning", "error"}[s] }

// Finding is one thing the configuration report notices. It is advice, not a
// verdict: a team turns a rule off or excludes an object in browse.yaml.
type Finding struct {
	Rule     string
	Severity LintSeverity
	Ref      ObjectRef
	Message  string
}

// Report is the result of the rules over an environment.
type Report struct {
	Findings []Finding
	// Rules is how many rules ran; Excluded how many findings the
	// configuration hid.
	Rules, Excluded int
	// Unread lists the kinds the role could not read and why: the rules that
	// need them did not run.
	Unread map[string]error
}

// Count is the findings of a severity.
func (r Report) Count(s LintSeverity) int {
	n := 0
	for _, f := range r.Findings {
		if f.Severity == s {
			n++
		}
	}
	return n
}

// LintRule describes a rule for the docs and the help; the checks are in
// Lint.
type LintRule struct {
	ID       string
	Severity LintSeverity
	Summary  string
}

// LintRules are every rule, in the order they are listed.
var LintRules = []LintRule{
	{"HG-C-001", LintWarn, "a container has no memory limit"},
	{"HG-C-002", LintWarn, "a container has no resource requests"},
	{"HG-C-003", LintWarn, "a container has no readiness probe"},
	{"HG-C-004", LintInfo, "a container has no liveness probe"},
	{"HG-C-005", LintWarn, "an image has no tag, or the tag is latest"},
	{"HG-C-006", LintError, "a container is privileged"},
	{"HG-C-007", LintWarn, "a container runs as root (runAsUser 0)"},
	{"HG-P-001", LintWarn, "a container restarted more than the threshold"},
	{"HG-P-002", LintError, "a container cannot start (crash loop, image pull, bad config)"},
	{"HG-P-003", LintError, "a pod cannot be scheduled"},
	{"HG-W-001", LintInfo, "a workload is scaled to zero"},
	{"HG-W-002", LintWarn, "a workload has fewer ready replicas than wanted"},
	{"HG-S-001", LintError, "a service has no ready endpoint"},
	{"HG-S-002", LintWarn, "a service selects no pod"},
	{"HG-I-001", LintError, "an ingress points to a service that does not exist"},
	{"HG-V-001", LintWarn, "a volume claim is pending or lost"},
	{"HG-K-001", LintInfo, "a config map is used by no pod"},
	{"HG-K-002", LintInfo, "a secret is used by no pod"},
}

// LintExclude hides the findings about the objects it matches: each part is
// a glob (path.Match); an empty part matches anything.
type LintExclude struct{ Namespace, Kind, Name string }

func (e LintExclude) matches(r ObjectRef) bool {
	m := func(pattern, s string) bool {
		if pattern == "" {
			return true
		}
		ok, _ := path.Match(strings.ToLower(pattern), strings.ToLower(s))
		return ok
	}
	return m(e.Namespace, r.Namespace) && m(e.Kind, r.Kind.Kind) && m(e.Name, r.Name)
}

// LintConfig is what a team changes about the report.
type LintConfig struct {
	Disable []string
	Exclude []LintExclude
	// Restarts is the restart count above which HG-P-001 speaks (default 5).
	Restarts int
	// AllowedImageTags are tags HG-C-005 accepts ("latest" included).
	AllowedImageTags []string
	// Sidecar tells an auxiliary container (a mesh proxy, a secret agent) by
	// its name and image: the container rules leave it out, as the services
	// screen does (containers.yaml). Nil: every container is judged.
	Sidecar func(name, image string) bool
}

// LintInput is the objects of an environment, by kind. A nil list means the
// kind was not read (the rules that need it are skipped, not failed).
type LintInput struct {
	Pods, Workloads, Services, Endpoints, Ingresses, PVCs, ConfigMaps, Secrets []Object
	// Unread lists kinds that could not be read, for the report.
	Unread map[string]error
}

// Lint runs the rules.
func Lint(in LintInput, cfg LintConfig) Report {
	if cfg.Restarts <= 0 {
		cfg.Restarts = 5
	}
	l := &linter{cfg: cfg, off: map[string]bool{}}
	for _, id := range cfg.Disable {
		l.off[id] = true
	}
	l.pods(in)
	l.workloads(in)
	l.services(in)
	l.ingresses(in)
	l.claims(in)
	l.configs(in)
	rep := Report{Rules: len(LintRules) - len(l.off), Unread: in.Unread}
	for _, f := range l.found {
		if l.excluded(f.Ref) {
			rep.Excluded++
			continue
		}
		rep.Findings = append(rep.Findings, f)
	}
	sort.SliceStable(rep.Findings, func(i, j int) bool {
		a, b := rep.Findings[i], rep.Findings[j]
		if a.Severity != b.Severity {
			return a.Severity > b.Severity
		}
		if a.Ref.Namespace != b.Ref.Namespace {
			return a.Ref.Namespace < b.Ref.Namespace
		}
		if a.Ref.Kind.Kind != b.Ref.Kind.Kind {
			return a.Ref.Kind.Kind < b.Ref.Kind.Kind
		}
		if a.Ref.Name != b.Ref.Name {
			return a.Ref.Name < b.Ref.Name
		}
		return a.Rule < b.Rule
	})
	if rep.Rules < 0 {
		rep.Rules = 0
	}
	return rep
}

type linter struct {
	cfg   LintConfig
	off   map[string]bool
	found []Finding
}

func (l *linter) excluded(r ObjectRef) bool {
	for _, e := range l.cfg.Exclude {
		if e.matches(r) {
			return true
		}
	}
	return false
}

func (l *linter) add(rule string, o Object, format string, args ...any) {
	if l.off[rule] {
		return
	}
	sev := LintWarn
	for _, r := range LintRules {
		if r.ID == rule {
			sev = r.Severity
		}
	}
	ref := o.Ref
	if ref.Kind.Kind == "" {
		ref.Kind.Kind = o.Kind
	}
	l.found = append(l.found, Finding{Rule: rule, Severity: sev, Ref: ref, Message: fmt.Sprintf(format, args...)})
}

// podSpec is the spec that holds an object's containers: a pod's own, a
// workload's template, a cron job's job template; nil for other kinds.
func podSpec(o Object) map[string]any {
	switch o.Kind {
	case "Pod":
		return FieldMap(o.Fields, "spec")
	case "Deployment", "StatefulSet", "DaemonSet", "ReplicaSet", "Job", "ReplicationController":
		return FieldMap(o.Fields, "spec", "template", "spec")
	case "CronJob":
		return FieldMap(o.Fields, "spec", "jobTemplate", "spec", "template", "spec")
	}
	return nil
}

func containersOf(spec map[string]any) []map[string]any {
	var out []map[string]any
	for _, c := range FieldList(spec, "containers") {
		if cm, ok := c.(map[string]any); ok {
			out = append(out, cm)
		}
	}
	return out
}

func controlled(o Object) bool {
	for _, ow := range o.Owners {
		if ow.Controller {
			return true
		}
	}
	return false
}

// pods runs the rules about what a pod does now.
func (l *linter) pods(in LintInput) {
	for _, o := range in.Pods {
		if !controlled(o) { // a pod of a workload is judged through the workload
			l.containerRules(o, podSpec(o), false)
		}
		for _, cs := range FieldList(o.Fields, "status", "containerStatuses") {
			c, _ := cs.(map[string]any)
			name := FieldString(c, "name")
			if n := FieldInt(c, "restartCount"); n > int64(l.cfg.Restarts) {
				l.add("HG-P-001", o, "container %q restarted %d times", name, n)
			}
			switch reason := FieldString(c, "state", "waiting", "reason"); reason {
			case "CrashLoopBackOff", "ImagePullBackOff", "ErrImagePull", "CreateContainerConfigError", "CreateContainerError", "InvalidImageName":
				l.add("HG-P-002", o, "container %q cannot start: %s", name, reason)
			}
		}
		for _, c := range o.Conditions {
			if c.Type == "PodScheduled" && c.Status == "False" && c.Reason == "Unschedulable" {
				msg := c.Message
				if msg == "" {
					msg = "Unschedulable"
				}
				l.add("HG-P-003", o, "cannot be scheduled: %s", msg)
			}
		}
	}
}

func (l *linter) workloads(in LintInput) {
	for _, o := range in.Workloads {
		job := o.Kind == "Job" || o.Kind == "CronJob"
		l.containerRules(o, podSpec(o), job)
		switch o.Kind {
		case "Deployment", "StatefulSet":
			want := int64(1)
			if v := Field(o.Fields, "spec", "replicas"); v != nil {
				want = FieldInt(o.Fields, "spec", "replicas")
			}
			ready := FieldInt(o.Fields, "status", "readyReplicas")
			switch {
			case want == 0:
				l.add("HG-W-001", o, "scaled to zero")
			case ready < want:
				l.add("HG-W-002", o, "%d of %d replicas ready", ready, want)
			}
		}
	}
}

// containerRules checks the containers of one pod spec. job: probes mean
// little for a run-to-completion workload.
func (l *linter) containerRules(o Object, spec map[string]any, job bool) {
	allowed := map[string]bool{}
	for _, t := range l.cfg.AllowedImageTags {
		allowed[t] = true
	}
	for _, c := range containersOf(spec) {
		name := FieldString(c, "name")
		if l.cfg.Sidecar != nil && l.cfg.Sidecar(name, FieldString(c, "image")) {
			continue
		}
		if FieldString(c, "resources", "limits", "memory") == "" {
			l.add("HG-C-001", o, "container %q has no memory limit", name)
		}
		if len(FieldMap(c, "resources", "requests")) == 0 {
			l.add("HG-C-002", o, "container %q has no resource requests", name)
		}
		if !job {
			if FieldMap(c, "readinessProbe") == nil {
				l.add("HG-C-003", o, "container %q has no readiness probe", name)
			}
			if FieldMap(c, "livenessProbe") == nil {
				l.add("HG-C-004", o, "container %q has no liveness probe", name)
			}
		}
		if tag, pinned := imageTagOf(FieldString(c, "image")); !pinned && (tag == "" || tag == "latest") && !allowed[tag] {
			shown := "no tag"
			if tag != "" {
				shown = "tag " + tag
			}
			l.add("HG-C-005", o, "container %q image %s has %s", name, FieldString(c, "image"), shown)
		}
		if p, _ := Field(c, "securityContext", "privileged").(bool); p {
			l.add("HG-C-006", o, "container %q is privileged", name)
		}
		if root := Field(c, "securityContext", "runAsUser"); root != nil && FieldInt(c, "securityContext", "runAsUser") == 0 {
			l.add("HG-C-007", o, "container %q runs as root (runAsUser 0)", name)
		}
	}
}

// ImageTag splits an image reference: its tag ("" when there is none) and
// whether it is pinned by a digest.
func imageTagOf(image string) (tag string, pinned bool) {
	if strings.Contains(image, "@sha256:") || strings.Contains(image, "@sha512:") {
		return "", true
	}
	last := image[strings.LastIndex(image, "/")+1:]
	if i := strings.LastIndex(last, ":"); i >= 0 {
		return last[i+1:], false
	}
	return "", false
}

func labelsMatch(sel, labels map[string]string) bool {
	if len(sel) == 0 {
		return false
	}
	for k, v := range sel {
		if labels[k] != v {
			return false
		}
	}
	return true
}

func (l *linter) services(in LintInput) {
	ready := map[string]bool{} // namespace/name → has a ready address
	for _, e := range in.Endpoints {
		for _, s := range FieldList(e.Fields, "subsets") {
			sm, _ := s.(map[string]any)
			if len(FieldList(sm, "addresses")) > 0 {
				ready[e.Ref.Namespace+"/"+e.Ref.Name] = true
			}
		}
	}
	for _, o := range in.Services {
		spec := FieldMap(o.Fields, "spec")
		sel := FieldStrings(spec, "selector")
		if len(sel) == 0 || FieldString(spec, "type") == "ExternalName" {
			continue
		}
		switch {
		case in.Endpoints != nil:
			if !ready[o.Ref.Namespace+"/"+o.Ref.Name] {
				l.add("HG-S-001", o, "no ready endpoint")
			}
		case in.Pods != nil:
			found := false
			for _, p := range in.Pods {
				if p.Ref.Namespace == o.Ref.Namespace && labelsMatch(sel, p.Labels) {
					found = true
					break
				}
			}
			if !found {
				l.add("HG-S-002", o, "selects no pod")
			}
		}
	}
}

func (l *linter) ingresses(in LintInput) {
	if in.Services == nil {
		return
	}
	have := map[string]bool{}
	for _, s := range in.Services {
		have[s.Ref.Namespace+"/"+s.Ref.Name] = true
	}
	for _, o := range in.Ingresses {
		for _, r := range Relations(o) {
			if r.Kind == "services" && !have[o.Ref.Namespace+"/"+r.Name] {
				l.add("HG-I-001", o, "points to service %q, which does not exist", r.Name)
			}
		}
	}
}

func (l *linter) claims(in LintInput) {
	for _, o := range in.PVCs {
		switch FieldString(o.Fields, "status", "phase") {
		case "Pending":
			l.add("HG-V-001", o, "volume claim is pending")
		case "Lost":
			l.add("HG-V-001", o, "volume claim is lost")
		}
	}
}

// builtinConfigMaps are made by Kubernetes in every namespace.
var builtinConfigMaps = map[string]bool{"kube-root-ca.crt": true}

// secretTypesChecked are the secret types a pod references by name; the
// others (registry credentials, service account tokens, release records) are
// read by the system, not mounted.
var secretTypesChecked = map[string]bool{"": true, "Opaque": true, "kubernetes.io/tls": true, "kubernetes.io/basic-auth": true, "kubernetes.io/ssh-auth": true}

func (l *linter) configs(in LintInput) {
	if in.Pods == nil && in.Workloads == nil {
		return
	}
	used := map[string]bool{} // "kind/namespace/name"
	mark := func(o Object) {
		for _, r := range Relations(o) {
			if r.Kind == "configmaps" || r.Kind == "secrets" {
				used[r.Kind+"/"+o.Ref.Namespace+"/"+r.Name] = true
			}
		}
	}
	for _, o := range in.Pods {
		mark(o)
	}
	for _, o := range in.Ingresses {
		mark(o)
	}
	for _, o := range in.Workloads { // a workload's template: Relations reads a pod's spec
		spec := podSpec(o)
		if spec == nil {
			continue
		}
		mark(Object{Ref: ObjectRef{Kind: ResourceKind{Kind: "Pod"}, Namespace: o.Ref.Namespace}, Kind: "Pod", Fields: map[string]any{"spec": spec}})
	}
	for _, o := range in.ConfigMaps {
		if !builtinConfigMaps[o.Ref.Name] && !used["configmaps/"+o.Ref.Namespace+"/"+o.Ref.Name] {
			l.add("HG-K-001", o, "used by no pod")
		}
	}
	for _, o := range in.Secrets {
		if secretTypesChecked[FieldString(o.Fields, "type")] && !used["secrets/"+o.Ref.Namespace+"/"+o.Ref.Name] {
			l.add("HG-K-002", o, "used by no pod")
		}
	}
}
