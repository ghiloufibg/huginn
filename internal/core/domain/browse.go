package domain

import (
	"math"
	"sort"
	"strings"
	"time"
)

// ObjectView is what the object screen shows: the object whole, the links
// it has, and the events about it.
type ObjectView struct {
	Object    Object
	Relations []Relation
	// Children are the objects that name this one as their owner, found in
	// the namespaces of the environment (a deployment's replica sets).
	Children []ObjectRef
	// Events are the events about the object as the server prints them
	// (Last Seen, Type, Reason, Object, Message), newest first. EventsErr is
	// why they could not be read (the object is shown anyway).
	Events    ResourceTable
	EventsErr error
	// RoleRules says, for a binding, what the role it grants allows, in
	// words (RuleLines). RoleErr is why they could not be read.
	RoleRules []string
	RoleErr   error
}

// ParseAge reads an age as the API server prints it ("45s", "12m", "3h",
// "2d4h", "1y36d", "5m12s"): the sum of its parts. ok is false for anything
// else ("<unknown>", ""), so a caller can leave such a row last.
func ParseAge(s string) (time.Duration, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, false
	}
	var total time.Duration
	n, have := 0, false
	for _, r := range s {
		switch {
		case r >= '0' && r <= '9':
			n, have = n*10+int(r-'0'), true
			if n > math.MaxInt32 { // far beyond any age: and the product below must not overflow
				return 0, false
			}
		case have:
			var unit time.Duration
			switch r {
			case 's':
				unit = time.Second
			case 'm':
				unit = time.Minute
			case 'h':
				unit = time.Hour
			case 'd':
				unit = 24 * time.Hour
			case 'y':
				unit = 365 * 24 * time.Hour
			default:
				return 0, false
			}
			if time.Duration(n) > (math.MaxInt64-total)/unit {
				return 0, false
			}
			total += time.Duration(n) * unit
			n, have = 0, false
		default:
			return 0, false
		}
	}
	if have { // digits with no unit
		return 0, false
	}
	return total, true
}

// SortEventRows orders the rows of an events table newest first, by the
// "Last Seen" column; rows whose age cannot be read go last. The sort is
// stable.
func SortEventRows(t ResourceTable) {
	col := t.Column("Last Seen")
	if col < 0 {
		return
	}
	sort.SliceStable(t.Rows, func(i, j int) bool {
		a, aok := cellAge(t.Rows[i], col)
		b, bok := cellAge(t.Rows[j], col)
		if aok != bok {
			return aok
		}
		return a < b
	})
}

func cellAge(r ResourceRow, col int) (time.Duration, bool) {
	if col >= len(r.Cells) {
		return 0, false
	}
	return ParseAge(r.Cells[col])
}

// WarningRows keeps the rows of an events table whose Type is not Normal.
func WarningRows(t ResourceTable) ResourceTable {
	col := t.Column("Type")
	if col < 0 {
		return t
	}
	out := t
	out.Rows = nil
	for _, r := range t.Rows {
		if col < len(r.Cells) && !strings.EqualFold(r.Cells[col], "Normal") {
			out.Rows = append(out.Rows, r)
		}
	}
	return out
}
