package domain

import (
	"sort"
	"strings"
)

// HealthCount counts objects by health.
type HealthCount struct {
	OK, Warn, Bad, Unknown int
	// Err is why the kind could not be counted ("no access"); the counts are
	// then zero.
	Err error
}

// Total is every counted object.
func (c HealthCount) Total() int { return c.OK + c.Warn + c.Bad + c.Unknown }

// Add counts one object.
func (c *HealthCount) Add(h Health) {
	switch h {
	case HealthOK:
		c.OK++
	case HealthWarn:
		c.Warn++
	case HealthBad:
		c.Bad++
	default:
		c.Unknown++
	}
}

// CountTable counts the rows of a table by their health.
func CountTable(t ResourceTable) HealthCount {
	var c HealthCount
	for _, r := range t.Rows {
		c.Add(t.RowHealth(r))
	}
	return c
}

// ReasonCount is how many events carry a reason.
type ReasonCount struct {
	Reason string
	Count  int
}

// Pulse is the overview of an environment beyond what the services already
// hold: its events, volume claims and nodes. Pods and workloads are counted
// by the screen from the services snapshot, which is already in memory.
type Pulse struct {
	// Warnings is how many warning events the environment's namespaces hold,
	// Top the reasons that come most.
	Warnings  int
	Top       []ReasonCount
	EventsErr error
	PVCs      HealthCount
	Nodes     HealthCount
}

// TopReasons counts the warning rows of an events table by reason, most
// frequent first (then by name), at most n.
func TopReasons(t ResourceTable, n int) (warnings int, top []ReasonCount) {
	typ, reason := t.Column("Type"), t.Column("Reason")
	if typ < 0 || reason < 0 {
		return 0, nil
	}
	counts := map[string]int{}
	for _, r := range t.Rows {
		if typ >= len(r.Cells) || reason >= len(r.Cells) || strings.EqualFold(r.Cells[typ], "Normal") {
			continue
		}
		warnings++
		counts[r.Cells[reason]]++
	}
	for k, v := range counts {
		top = append(top, ReasonCount{k, v})
	}
	sort.Slice(top, func(i, j int) bool {
		if top[i].Count != top[j].Count {
			return top[i].Count > top[j].Count
		}
		return top[i].Reason < top[j].Reason
	})
	if n > 0 && len(top) > n {
		top = top[:n]
	}
	return warnings, top
}
