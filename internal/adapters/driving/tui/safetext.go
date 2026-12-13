package tui

import (
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/ghiloufibg/huginn/internal/core/domain"
)

// safeText keeps the colours an application writes in its logs (SGR
// sequences) and removes every other escape sequence: hyperlinks (OSC 8,
// whose text can hide another address), titles, clipboard writes, cursor
// moves. Log lines are untrusted input drawn on the user's terminal.
func safeText(s string) string {
	if strings.IndexByte(s, 0x1b) < 0 {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); {
		if s[i] != 0x1b {
			b.WriteByte(s[i])
			i++
			continue
		}
		if i+1 >= len(s) {
			break
		}
		switch s[i+1] {
		case '[': // CSI: parameters, then a final byte in 0x40–0x7e
			j := i + 2
			for j < len(s) && (s[j] < 0x40 || s[j] > 0x7e) {
				j++
			}
			if j < len(s) && s[j] == 'm' {
				b.WriteString(s[i : j+1])
			}
			i = j + 1
		case ']', 'P', '_', '^', 'X': // OSC, DCS, APC, PM, SOS: up to BEL or ST
			j := i + 2
			for j < len(s) && s[j] != 0x07 && (s[j] != 0x1b || j+1 >= len(s) || s[j+1] != '\\') {
				j++
			}
			switch {
			case j >= len(s):
				i = j
			case s[j] == 0x07:
				i = j + 1
			default:
				i = j + 2
			}
		default: // two-byte sequence
			i += 2
		}
	}
	return b.String()
}

// cleanText makes text read from a cluster safe to draw: every escape
// sequence is removed (the colors too: a name must not paint itself green) and
// every other control character becomes a space. Names, annotations, config
// map values, environment values and event messages are written by whoever
// can create an object, not by Huginn's user.
func cleanText(s string) string {
	dirty := false
	for i := 0; i < len(s); i++ {
		if c := s[i]; c < 0x20 || c == 0x7f || c == 0xc2 {
			dirty = true
			break
		}
	}
	if !dirty {
		return s
	}
	s = ansi.Strip(s)
	return strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f || (r >= 0x80 && r < 0xa0) {
			return ' '
		}
		return r
	}, s)
}

// cleanKind and cleanRef make the names of a kind and an object safe to draw
// (they are in the breadcrumbs and the status bar). A real name never holds a
// control character, so cleaning loses nothing.
func cleanKind(k domain.ResourceKind) domain.ResourceKind {
	k.Name, k.Singular, k.Kind, k.Group = cleanText(k.Name), cleanText(k.Singular), cleanText(k.Kind), cleanText(k.Group)
	return k
}

func cleanRef(r domain.ObjectRef) domain.ObjectRef {
	r.Kind, r.Namespace, r.Name = cleanKind(r.Kind), cleanText(r.Namespace), cleanText(r.Name)
	return r
}

// cleanTable cleans the column titles and the cells of a list read from a
// cluster; a table with nothing to clean is returned as it is.
func cleanTable(t domain.ResourceTable) domain.ResourceTable {
	dirty := false
	for _, c := range t.Columns {
		dirty = dirty || cleanText(c) != c
	}
	for _, r := range t.Rows {
		for _, c := range r.Cells {
			if dirty || cleanText(c) != c {
				dirty = true
				break
			}
		}
		if dirty {
			break
		}
	}
	if !dirty {
		return t
	}
	out := t
	out.Columns = make([]string, len(t.Columns))
	for i, c := range t.Columns {
		out.Columns[i] = cleanText(c)
	}
	out.Rows = make([]domain.ResourceRow, len(t.Rows))
	for i, r := range t.Rows {
		r.Cells = make([]string, len(t.Rows[i].Cells))
		for j, c := range t.Rows[i].Cells {
			r.Cells[j] = cleanText(c)
		}
		r.Ref = cleanRef(r.Ref)
		out.Rows[i] = r
	}
	return out
}
