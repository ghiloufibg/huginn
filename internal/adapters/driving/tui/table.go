package tui

import (
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// column describes one table column.
type column struct {
	title string
	width int  // fixed width; for the flex column, the minimum width
	flex  bool // takes the remaining width, up to its content width
	fill  bool // takes whatever width is left after the flex columns
	// drop orders the columns removed when the terminal is too narrow:
	// 1 goes first; 0 never.
	drop int
}

// cell is one styled table cell.
type cell struct {
	text  string
	style lipgloss.Style
	// styled is text drawn with several styles (a bar): it has the same
	// visible width as text, and is used only on rows that are not selected
	// (the selected row ignores cell colors, so it draws text).
	styled string
	// width is the visible width of text when the producer knows it (a bar
	// is all non-ASCII, which textWidth measures slowly); 0 means measure.
	width int
}

// table renders rows of cells in a fixed-height viewport. Only visible
// rows are rendered, so large tables stay cheap.
type table struct {
	cols   []column
	cursor int
	offset int
	// titles are group titles drawn above the rows they index, only when
	// all rows and titles fit (a title never costs a row).
	titles map[int]string
	// titleStyles colors the titles that have one (a status group in its
	// status color); the others use the table header's style.
	titleStyles map[int]lipgloss.Style
	// sorted is 1 + the index of the column the rows are sorted by, drawn
	// in the key color with ▾ when it fits; 0 for none.
	sorted int
}

const colGap = 2

// layout returns the width of each column for the given total width; a
// width of 0 means the column is hidden. content is the widest cell of the
// flex column, so a wide terminal does not push columns far apart.
func (t *table) layout(total, content int) []int {
	widths := make([]int, len(t.cols))
	for i, c := range t.cols {
		widths[i] = c.width
	}
	need := func() int {
		n, shown := 1, 0
		for _, w := range widths {
			if w > 0 {
				n += w
				shown++
			}
		}
		return n + colGap*max(shown-1, 0)
	}
	for order := 1; need() > total; order++ {
		dropped := false
		for i, c := range t.cols {
			if c.drop == order {
				widths[i], dropped = 0, true
			}
		}
		if !dropped && order > len(t.cols) {
			break
		}
	}
	for i, c := range t.cols {
		if c.flex {
			widths[i] += min(max(total-need(), 0), max(content-widths[i], 0))
		}
	}
	for i, c := range t.cols {
		if c.fill && widths[i] > 0 {
			widths[i] += max(total-need(), 0)
		}
	}
	return widths
}

// scroll keeps the cursor inside a viewport of h rows.
func (t *table) scroll(n, h int) {
	t.cursor = max(min(t.cursor, n-1), 0)
	if t.cursor < t.offset {
		t.offset = t.cursor
	}
	if t.cursor >= t.offset+h {
		t.offset = t.cursor - h + 1
	}
	t.offset = max(min(t.offset, n-h), 0)
}

// render draws the header and the visible rows in exactly h lines of w
// cells. The selected row is drawn with sel, ignoring cell colors, so it
// stays readable in every theme.
// render draws n rows in a w×h viewport. Only the visible rows are asked
// for (get), so large tables stay cheap; flex is the widest text of the
// flex column over all rows.
func (t *table) render(n int, get func(i int) []cell, flex, w, h int, th *Theme) string {
	widths := t.layout(w, flex)
	lines := make([]string, 0, h)
	lines = append(lines, t.headLine(widths, w, th))
	t.scroll(n, h-1)
	titles := t.titles
	if n+len(titles) > h-1 {
		titles = nil
	}
	for i := t.offset; i < n && len(lines) < h; i++ {
		if title, ok := titles[i]; ok {
			lines = append(lines, t.titleLine(i, title, w, th))
		}
		var sel *lipgloss.Style
		if i == t.cursor {
			sel = &th.Selected
		}
		lines = append(lines, t.line(get(i), widths, w, sel))
	}
	for len(lines) < h {
		lines = append(lines, strings.Repeat(" ", w))
	}
	return strings.Join(lines, "\n")
}

// titleLine draws a group title alone on its line, no rule after it (the
// owner did not want a line between the groups): "FAILING 3".
func (t *table) titleLine(i int, title string, w int, th *Theme) string {
	style, ok := t.titleStyles[i]
	if !ok {
		style = th.TableHeader
	}
	title = ansi.Truncate(title, max(w-1, 0), "…")
	line := " " + style.Render(title)
	return line + strings.Repeat(" ", max(w-1-textWidth(title), 0))
}

// sectionRule is the one section header of every screen: a title, then a
// rule to the end of the line, " FAILING 3 ─────", exactly w cells. The
// title is plain text drawn in style; without a title, the rule alone.
func sectionRule(th *Theme, style lipgloss.Style, title string, w int) string {
	if title == "" {
		if w < 2 {
			return strings.Repeat(" ", max(w, 0))
		}
		return " " + th.Rule.Render(strings.Repeat("─", w-2)) + " "
	}
	title = ansi.Truncate(title, max(w-1, 0), "…")
	line := " " + style.Render(title)
	if rest := w - 2 - textWidth(title); rest > 0 {
		return line + " " + th.Rule.Render(strings.Repeat("─", rest))
	}
	return line + strings.Repeat(" ", max(w-1-textWidth(title), 0))
}

// textWidth is the display width of s, which may hold ANSI escape
// sequences. ASCII text (the common case for tables and log lines) is
// measured by skipping escape sequences and counting bytes; anything else
// uses the full grapheme-aware measure.
func textWidth(s string) int {
	n := 0
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c >= 0x80:
			return ansi.StringWidth(s)
		case c == 0x1b && i+1 < len(s) && s[i+1] == '[': // CSI: ESC [ params final
			i += 2
			for i < len(s) && (s[i] < 0x40 || s[i] > 0x7e) {
				i++
			}
		case c == 0x1b:
			return ansi.StringWidth(s) // OSC and others: let ansi parse them
		case c >= 0x20 && c != 0x7f:
			n++
		}
	}
	return n
}

// headLine draws the column titles as a band across the whole width (the
// table head reads apart from the rows whatever the sort, D-095). Every title
// starts at its column's first cell, as the rows do; the sorted column is
// drawn in the band's key style with ▾ when it fits.
func (t *table) headLine(widths []int, w int, th *Theme) string {
	var segs []headSeg
	for i, c := range t.cols {
		if widths[i] == 0 {
			continue
		}
		title := c.title
		sorted := i == t.sorted-1
		if sorted && len(title)+1 <= widths[i] {
			title += "▾"
		}
		segs = append(segs, headSeg{title, widths[i], sorted})
	}
	return headBand(th, segs, w)
}

// headSeg is one title of a table head: its text, the width of its column
// and whether it is the sorted (key) column.
type headSeg struct {
	text  string
	width int
	key   bool
}

// headBand draws a table head of w cells: " " then each title left-aligned
// in its column, colGap apart, on the TableHead band. Every table of every
// screen draws its head with it, so heads look the same everywhere.
func headBand(th *Theme, segs []headSeg, w int) string {
	var b strings.Builder
	plain := " "
	lw := 1
	flush := func() {
		if plain != "" {
			b.WriteString(th.TableHead.Render(plain))
			plain = ""
		}
	}
	for i, s := range segs {
		if lw >= w {
			break
		}
		if i > 0 {
			plain += strings.Repeat(" ", colGap)
			lw += colGap
		}
		text := s.text
		if textWidth(text) > s.width {
			text = ansi.Truncate(text, s.width, "…")
		}
		cellText := text + strings.Repeat(" ", max(s.width-textWidth(text), 0))
		lw += s.width
		if s.key {
			flush()
			b.WriteString(th.TableHeadKey.Render(cellText))
		} else {
			plain += cellText
		}
	}
	if lw > w {
		flush()
		return headCut(th, b.String(), w)
	}
	plain += strings.Repeat(" ", w-lw)
	flush()
	return b.String()
}

// headCut cuts a drawn head to w cells, keeping the band.
func headCut(th *Theme, s string, w int) string {
	s = ansi.Truncate(s, w, "")
	if pad := w - textWidth(s); pad > 0 {
		s += th.TableHead.Render(strings.Repeat(" ", pad))
	}
	return s
}

// headText draws a head that a screen lays out itself (plain text with its
// own column positions) on the TableHead band, exactly w cells.
func headText(th *Theme, s string, w int) string {
	s = ansi.Truncate(s, w, "…")
	return th.TableHead.Render(s + strings.Repeat(" ", max(w-textWidth(s), 0)))
}

func (t *table) line(cells []cell, widths []int, w int, sel *lipgloss.Style) string {
	var b strings.Builder
	b.WriteString(" ")
	first := true
	// lw is the width of the line, known without measuring it: every cell is
	// cut or padded to exactly its column.
	lw := 1
	for i, c := range cells {
		if widths[i] == 0 {
			continue
		}
		if !first {
			b.WriteString(strings.Repeat(" ", colGap))
			lw += colGap
		}
		first = false
		lw += widths[i]
		text, tw := c.text, c.width
		if tw == 0 {
			tw = textWidth(text)
		}
		if tw > widths[i] {
			text = ansi.Truncate(text, widths[i], "…")
			tw = textWidth(text)
		}
		pad := strings.Repeat(" ", max(widths[i]-tw, 0))
		// A cell drawn with several styles keeps them, unless it was cut or
		// the row is selected (then text is drawn, in the row's style).
		body := text
		if c.styled != "" && sel == nil && text == c.text {
			body = c.styled
		}
		text, body = text+pad, body+pad
		switch {
		case sel != nil:
		case body != text:
			text = body
		default:
			text = c.style.Render(text)
		}
		b.WriteString(text)
	}
	out := b.String()
	if lw > w {
		out = ansi.Truncate(out, w, "")
		lw = w
	}
	out += strings.Repeat(" ", max(w-lw, 0))
	if sel != nil {
		return sel.Render(out)
	}
	return out
}
