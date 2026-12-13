package domain

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func TestParseAge(t *testing.T) {
	for in, want := range map[string]time.Duration{
		"45s": 45 * time.Second, "12m": 12 * time.Minute, "3h": 3 * time.Hour, "2d4h": 52 * time.Hour,
		"5m12s": 5*time.Minute + 12*time.Second, "1y36d": (365 + 36) * 24 * time.Hour, "0s": 0,
	} {
		if got, ok := ParseAge(in); !ok || got != want {
			t.Errorf("%q: %v %v, want %v", in, got, ok, want)
		}
	}
	for _, bad := range []string{"", "<unknown>", "12", "m", "3x", "1h-2m", "--", " "} {
		if _, ok := ParseAge(bad); ok {
			t.Errorf("%q must not parse", bad)
		}
	}
	if d, ok := ParseAge(" 7m "); !ok || d != 7*time.Minute {
		t.Errorf("spaces around: %v %v", d, ok)
	}
}

func eventTable(rows ...[]string) ResourceTable {
	t := ResourceTable{Columns: []string{"Last Seen", "Type", "Reason", "Object", "Message"}}
	for _, c := range rows {
		t.Rows = append(t.Rows, ResourceRow{Cells: c})
	}
	return t
}

func TestSortEventRowsNewestFirstUnknownLastStable(t *testing.T) {
	tbl := eventTable(
		[]string{"3h", "Normal", "A", "", ""}, []string{"<unknown>", "Normal", "B", "", ""}, []string{"45s", "Warning", "C", "", ""},
		[]string{"12m", "Warning", "D", "", ""}, []string{"45s", "Normal", "E", "", ""}, []string{"", "Normal", "F", "", ""},
	)
	SortEventRows(tbl)
	var got []string
	for _, r := range tbl.Rows {
		got = append(got, r.Cells[2])
	}
	// 45s C, 45s E (stable), 12m D, 3h A, then the unreadable ones in their order
	if strings.Join(got, "") != "CEDABF" {
		t.Errorf("order %v", got)
	}
	short := ResourceTable{Columns: []string{"Last Seen"}, Rows: []ResourceRow{{Cells: nil}, {Cells: []string{"1m"}}}}
	SortEventRows(short) // a row with fewer cells than columns must not panic
	if short.Rows[0].Cells == nil {
		t.Error("a row with a cell sorts before one with none")
	}
	SortEventRows(ResourceTable{Columns: []string{"Name"}}) // no Last Seen column: nothing
}

func TestWarningRows(t *testing.T) {
	tbl := eventTable([]string{"1m", "Normal", "A"}, []string{"1m", "Warning", "B"}, []string{"1m", "normal", "C"}, []string{"1m", "Error", "D"}, []string{"1m"})
	w := WarningRows(tbl)
	if len(w.Rows) != 2 || w.Rows[0].Cells[2] != "B" || w.Rows[1].Cells[2] != "D" {
		t.Errorf("%v", w.Rows)
	}
	if len(tbl.Rows) != 5 {
		t.Error("the table is not changed")
	}
	if got := WarningRows(ResourceTable{Columns: []string{"Name"}, Rows: make([]ResourceRow, 3)}); len(got.Rows) != 3 {
		t.Error("a table with no Type column is returned whole")
	}
}

func TestCountTableAndTopReasons(t *testing.T) {
	pods := ResourceTable{Columns: []string{"Name", "Ready", "Status"}, Rows: []ResourceRow{
		{Cells: []string{"a", "1/1", "Running"}}, {Cells: []string{"b", "0/1", "CrashLoopBackOff"}}, {Cells: []string{"c", "0/1", "Pending"}}, {Cells: []string{"d", "x", "weird"}},
	}}
	c := CountTable(pods)
	if c.OK != 1 || c.Bad != 1 || c.Warn != 1 || c.Unknown != 1 || c.Total() != 4 {
		t.Errorf("%+v", c)
	}
	warns, top := TopReasons(eventTable(
		[]string{"1m", "Warning", "BackOff"}, []string{"1m", "Warning", "BackOff"}, []string{"1m", "Warning", "Failed"}, []string{"1m", "Normal", "Pulled"},
		[]string{"1m", "Warning", "Zed"}, []string{"1m", "Warning"}, []string{"1m"},
	), 2)
	if warns != 4 || len(top) != 2 || top[0] != (ReasonCount{"BackOff", 2}) || top[1] != (ReasonCount{"Failed", 1}) {
		t.Errorf("%d %v (ties by name, cut at 2)", warns, top)
	}
	if w, tp := TopReasons(ResourceTable{Columns: []string{"Name"}}, 3); w != 0 || tp != nil {
		t.Error("no Type/Reason columns")
	}
}

func TestKindNames(t *testing.T) {
	k := ResourceKind{Group: "apps", Version: "v1", Name: "deployments"}
	if k.APIVersion() != "apps/v1" || (ResourceKind{Version: "v1"}).APIVersion() != "v1" {
		t.Error("APIVersion")
	}
	if got := (ObjectRef{Kind: k, Namespace: "n", Name: "d"}).String(); got != "deployments.apps/n/d" {
		t.Error(got)
	}
	if got := (ObjectRef{Kind: ResourceKind{Name: "nodes"}, Name: "x"}).String(); got != "nodes/x" {
		t.Error(got)
	}
}

func TestTreeNodeWalkAndCount(t *testing.T) {
	tree := TreeNode{Children: []TreeNode{{Children: []TreeNode{{}, {}}}, {}}}
	if tree.Count() != 5 {
		t.Errorf("count %d", tree.Count())
	}
	var depths []int
	tree.Walk(func(_ TreeNode, d int) { depths = append(depths, d) })
	if len(depths) != 5 || depths[0] != 0 || depths[1] != 1 || depths[2] != 2 || depths[4] != 1 {
		t.Errorf("parents first: %v", depths)
	}
}

func TestSeverityAndRuleStrings(t *testing.T) {
	if LintInfo.String() != "info" || LintWarn.String() != "warning" || LintError.String() != "error" {
		t.Error("severity names")
	}
	if HealthUnknown.String() != "unknown" || HealthBad.String() != "bad" {
		t.Error("health names")
	}
	r := Report{Findings: []Finding{{Severity: LintWarn}, {Severity: LintWarn}, {Severity: LintError}}}
	if r.Count(LintWarn) != 2 || r.Count(LintInfo) != 0 {
		t.Error("Count")
	}
}

func TestDescribeVolumeStorageClassAndErrors(t *testing.T) {
	pv := Describe(objectOf(t, pvKind, `{"kind":"PersistentVolume","metadata":{"name":"pv"},"spec":{"capacity":{"storage":"10Gi"},"persistentVolumeReclaimPolicy":"Delete","storageClassName":"fast","accessModes":["ReadWriteOnce","ReadOnlyMany"],"claimRef":{"namespace":"n","name":"c"}},"status":{"phase":"Bound"}}`))
	got := sectionText(pv, "VOLUME")
	for _, w := range []string{"phase: Bound", "capacity: 10Gi", "reclaim policy: Delete", "claim: n/c", "access modes: ReadWriteOnce, ReadOnlyMany"} {
		if !strings.Contains(got, w) {
			t.Errorf("VOLUME lacks %q:\n%s", w, got)
		}
	}
	sc := Describe(objectOf(t, ResourceKind{Group: "storage.k8s.io", Name: "storageclasses", Kind: "StorageClass"}, `{"kind":"StorageClass","metadata":{"name":"fast"},"provisioner":"pd.csi","reclaimPolicy":"Retain","volumeBindingMode":"Immediate"}`))
	if got := sectionText(sc, "STORAGE CLASS"); !strings.Contains(got, "provisioner: pd.csi") || !strings.Contains(got, "binding mode: Immediate") {
		t.Errorf("STORAGE CLASS:\n%s", got)
	}
	// a terminated container, and one that is only running
	pod := Describe(objectOf(t, podKind, `{"kind":"Pod","metadata":{"name":"p"},"spec":{"containers":[{"name":"a","image":"x"},{"name":"b","image":"y"}]},
	"status":{"containerStatuses":[{"name":"a","state":{"terminated":{"reason":"OOMKilled"}}},{"name":"b","ready":false,"state":{"running":{}}}]}}`))
	if got := sectionText(pod, "CONTAINERS"); !strings.Contains(got, "terminated: OOMKilled") || !strings.Contains(got, "running, not ready") {
		t.Errorf("CONTAINERS:\n%s", got)
	}
	// a role with a service port given by name
	svc := Describe(objectOf(t, svcKind, `{"kind":"Service","metadata":{"name":"s"},"spec":{"ports":[{"port":80,"targetPort":"http"}]}}`))
	if got := sectionText(svc, "SERVICE"); !strings.Contains(got, "port: 80 → http") {
		t.Errorf("a named target port:\n%s", got)
	}
}

func TestErrorKindsSurviveWrapping(t *testing.T) {
	err := KindError(ErrForbidden, `nodes is forbidden: User "u" cannot list resource "nodes"`)
	if !errors.Is(err, ErrForbidden) || !strings.Contains(err.Error(), "cannot list") {
		t.Error(err)
	}
}
