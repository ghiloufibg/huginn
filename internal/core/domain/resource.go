package domain

import (
	"sort"
	"strings"
	"time"
)

// ResourceKind is one kind of object the API serves, as discovery reports
// it (docs/plan/M28-resource-browser.md). Nothing here lists kinds: the
// server does, custom resources included.
type ResourceKind struct {
	Group      string // "" for the core group
	Version    string
	Name       string // plural, lower case: "pods"
	Singular   string // "pod"
	Kind       string // "Pod"
	ShortNames []string
	Namespaced bool
	Verbs      []string
}

// Qualified is the kind written to tell two kinds of one name apart:
// "deployments.apps", "pods" for the core group.
func (k ResourceKind) Qualified() string {
	if k.Group == "" {
		return k.Name
	}
	return k.Name + "." + k.Group
}

// APIVersion is "v1" or "apps/v1".
func (k ResourceKind) APIVersion() string {
	if k.Group == "" {
		return k.Version
	}
	return k.Group + "/" + k.Version
}

// Readable tells whether the server lists this kind (a kind with no list
// verb, such as a review, is not browsable).
func (k ResourceKind) Readable() bool {
	for _, v := range k.Verbs {
		if v == "list" {
			return true
		}
	}
	return false
}

// Is reports whether word names this kind: the plural, the singular, the
// kind, a short name, or the qualified form ("deployments.apps"). Case is
// ignored.
func (k ResourceKind) Is(word string) bool {
	w := strings.ToLower(word)
	if w == "" {
		return false
	}
	group := ""
	if k.Group != "" {
		group = "." + strings.ToLower(k.Group)
	}
	if w == k.Name || w == k.Singular || w == strings.ToLower(k.Kind) || w == strings.ToLower(k.Qualified()) ||
		(group != "" && (w == strings.ToLower(k.Kind)+group || w == k.Singular+group)) {
		return true
	}
	for _, s := range k.ShortNames {
		if w == strings.ToLower(s) {
			return true
		}
	}
	return false
}

// ObjectRef identifies one object.
type ObjectRef struct {
	Kind      ResourceKind
	Namespace string
	Name      string
}

// String is "pods/app-rec/payment-7d9f" (without the namespace for a
// cluster-scoped object).
func (r ObjectRef) String() string {
	if r.Namespace == "" {
		return r.Kind.Qualified() + "/" + r.Name
	}
	return r.Kind.Qualified() + "/" + r.Namespace + "/" + r.Name
}

// ResolveKind finds the kind a typed word means among the kinds the server
// serves. Exact matches win; among them the core group, then the kind that
// sorts first, so that "events" is stable where two groups serve it.
// ok is false when nothing matches; Suggest then helps.
func ResolveKind(kinds []ResourceKind, word string) (ResourceKind, bool) {
	var found []ResourceKind
	for _, k := range kinds {
		if k.Readable() && k.Is(word) {
			found = append(found, k)
		}
	}
	if len(found) == 0 {
		return ResourceKind{}, false
	}
	sort.SliceStable(found, func(i, j int) bool {
		a, b := found[i], found[j]
		// The word written exactly as the plural wins over a short name of
		// another kind; then the core group; then the name.
		if (a.Name == strings.ToLower(word)) != (b.Name == strings.ToLower(word)) {
			return a.Name == strings.ToLower(word)
		}
		if (a.Group == "") != (b.Group == "") {
			return a.Group == ""
		}
		return a.Qualified() < b.Qualified()
	})
	return found[0], true
}

// Suggest returns the kinds whose name (or short name) starts with word,
// then those that contain it, in the order a picker shows them: the core
// group first, then by name. At most limit (all when limit <= 0).
func Suggest(kinds []ResourceKind, word string, limit int) []ResourceKind {
	w := strings.ToLower(word)
	var prefix, inside []ResourceKind
	for _, k := range kinds {
		if !k.Readable() {
			continue
		}
		names := append([]string{k.Name, k.Singular, strings.ToLower(k.Kind)}, k.ShortNames...)
		switch {
		case w == "":
			prefix = append(prefix, k)
		case anyPrefix(names, w):
			prefix = append(prefix, k)
		case strings.Contains(k.Name, w):
			inside = append(inside, k)
		}
	}
	order := func(s []ResourceKind) {
		sort.SliceStable(s, func(i, j int) bool {
			a, b := s[i], s[j]
			if (a.Group == "") != (b.Group == "") {
				return a.Group == ""
			}
			return a.Qualified() < b.Qualified()
		})
	}
	order(prefix)
	order(inside)
	out := append(prefix, inside...)
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out
}

func anyPrefix(names []string, w string) bool {
	for _, n := range names {
		if strings.HasPrefix(strings.ToLower(n), w) {
			return true
		}
	}
	return false
}

// ResourceRow is one object of a list: the server's cells and who it is.
type ResourceRow struct {
	Ref   ObjectRef
	Cells []string
	// Created is when the object was created, zero when the server did not say.
	Created time.Time
	// Labels come with the row's metadata; owners too (used by relations).
	Labels map[string]string
	Owners []OwnerRef
}

// ResourceTable is a list of one kind as the server prints it: columns and
// rows of cells. When the environment has several namespaces, Namespace is
// the first column's cell of every row (added by the reader, not the server).
type ResourceTable struct {
	Kind    ResourceKind
	Columns []string
	Rows    []ResourceRow
	// Total is how many objects the server holds; Rows may hold fewer when
	// the list was cut at the row cap.
	Total int
	// Errs holds the namespaces that could not be read and why: the rows of
	// the others are shown.
	Errs map[string]error
}

// Truncated tells that the list was cut.
func (t ResourceTable) Truncated() bool { return t.Total > len(t.Rows) }

// Column returns the index of the column with this title (case ignored), -1
// when there is none.
func (t ResourceTable) Column(title string) int {
	for i, c := range t.Columns {
		if strings.EqualFold(c, title) {
			return i
		}
	}
	return -1
}

// OwnerRef is a metadata.ownerReferences entry.
type OwnerRef struct {
	APIVersion string
	Kind       string
	Name       string
	Controller bool
}

// Condition is a status condition (type, status, reason, message).
type Condition struct {
	Type    string
	Status  string
	Reason  string
	Message string
}

// Object is one object, read whole: its metadata in typed form and the
// rest as the generic tree the API returned (secrets removed by the
// adapter). Nothing in it is specific to a kind.
type Object struct {
	Ref         ObjectRef
	APIVersion  string
	Kind        string
	Created     time.Time
	Deleting    bool
	Labels      map[string]string
	Annotations map[string]string
	Owners      []OwnerRef
	Conditions  []Condition
	// Fields is the object as decoded from JSON (maps, slices, strings,
	// numbers, bools), without managedFields.
	Fields map[string]any
}

// YAML is the object as text.
func (o Object) YAML() string { return RenderYAML(o.Fields) }

// ObjectMeta is the part of an object that relations need: who it is, its
// labels and its owners.
type ObjectMeta struct {
	Ref    ObjectRef
	Labels map[string]string
	Owners []OwnerRef
	// Created is the creation time.
	Created time.Time
}

// Health is a coarse state any object can be put in; it decides the mark
// and the color of a row.
type Health int

// Healths, from the least to the most worrying; HealthUnknown is a kind
// with no status to read.
const (
	HealthUnknown Health = iota // no status column to read
	HealthOK
	HealthWarn // starting, pending, terminating, degraded
	HealthBad  // failing
)

func (h Health) String() string {
	return [...]string{"unknown", "ok", "warn", "bad"}[h]
}

var (
	okWords = []string{
		"running", "active", "bound", "ready", "available", "complete", "completed", "succeeded", "true",
		"healthy", "established", "normal", "approved", "issued", "online", "deployed", "synced", "valid", "current",
	}
	warnWords = []string{
		"pending", "containercreating", "podinitializing", "terminating", "init", "progressing", "unknown",
		"released", "waiting", "creating", "scaling", "suspended", "notready,schedulingdisabled", "warning",
		"degraded", "updating", "paused",
	}
	badWords = []string{
		"crashloopbackoff", "error", "failed", "failure", "imagepullbackoff", "errimagepull", "oomkilled", "evicted",
		"false", "lost", "invalidimagename", "createcontainerconfigerror", "createcontainererror", "notready",
		"unhealthy", "backoff", "deadlineexceeded", "containercannotrun", "imageinspecterror", "unschedulable",
		"outofcpu", "outofmemory", "nodeaffinity", "terminated", "cannotstart", "unavailable",
	}
)

// StatusHealth reads a status cell ("Running", "CrashLoopBackOff", "3/3",
// "Init:1/2", "Init:CrashLoopBackOff", "True") as a health. It looks only at
// the words, not at any kind, so it serves every kind.
func StatusHealth(cell string) Health {
	s := strings.ToLower(strings.TrimSpace(cell))
	if s == "" || s == "<none>" || s == "<unknown>" {
		return HealthUnknown
	}
	// "a/b": ready when a == b, warning when a < b (0/0 is nothing to say).
	if a, b, ok := fraction(s); ok {
		switch {
		case b == 0:
			return HealthUnknown
		case a == b:
			return HealthOK
		case a == 0:
			return HealthBad
		}
		return HealthWarn
	}
	// "Init:CrashLoopBackOff", "Init:0/2", "Signal:9": judge the last part.
	if i := strings.LastIndex(s, ":"); i >= 0 {
		head, tail := s[:i], s[i+1:]
		if head == "init" || head == "podinitializing" {
			if _, _, frac := fraction(tail); !frac && StatusHealth(tail) == HealthBad {
				return HealthBad
			}
			return HealthWarn
		}
		if head == "signal" || head == "exitcode" {
			return HealthBad
		}
	}
	for _, w := range badWords {
		if s == w {
			return HealthBad
		}
	}
	for _, w := range warnWords {
		if s == w {
			return HealthWarn
		}
	}
	for _, w := range okWords {
		if s == w {
			return HealthOK
		}
	}
	for _, w := range badWords {
		if strings.Contains(s, w) {
			return HealthBad
		}
	}
	return HealthUnknown
}

// fraction parses "2/3".
func fraction(s string) (a, b int, ok bool) {
	i := strings.IndexByte(s, '/')
	if i <= 0 || i == len(s)-1 {
		return 0, 0, false
	}
	a, ok1 := atoiStrict(s[:i])
	b, ok2 := atoiStrict(s[i+1:])
	return a, b, ok1 && ok2
}

func atoiStrict(s string) (int, bool) {
	if s == "" || len(s) > 9 {
		return 0, false
	}
	n := 0
	for _, r := range s {
		if r < '0' || r > '9' {
			return 0, false
		}
		n = n*10 + int(r-'0')
	}
	return n, true
}

// statusColumns are the titles of the columns that say how an object is,
// in the order they are tried.
var statusColumns = []string{"status", "phase", "state", "ready", "available", "health", "condition"}

// RowHealth reads a row's health from the table's columns: the first status
// column that gives an answer. A STATUS cell wins over a READY cell, so
// "Running" with "0/1" is judged by Ready only when there is no Status.
func (t ResourceTable) RowHealth(r ResourceRow) Health {
	for _, title := range statusColumns {
		i := t.Column(title)
		if i < 0 || i >= len(r.Cells) {
			continue
		}
		if h := StatusHealth(r.Cells[i]); h != HealthUnknown {
			// A pod that is "Running" but not ready is still starting.
			if h == HealthOK && title == "status" {
				if j := t.Column("ready"); j >= 0 && j < len(r.Cells) {
					if rh := StatusHealth(r.Cells[j]); rh == HealthWarn || rh == HealthBad {
						return HealthWarn
					}
				}
			}
			return h
		}
	}
	return HealthUnknown
}
