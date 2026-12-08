package tui

import (
	"strings"

	"charm.land/lipgloss/v2"
)

// Badges (M26, D-094): the HTTP verb and the status of a call drawn as filled rectangles in the service journal.
// Two meanings, never sharing a color: the verb says what the call can do to the data, the status how it ended.
//
// Under the none and accessible themes (D-088: every state readable without color) a badge is a shape and a word:
// the text in brackets, with the attribute of the theme's role.

const (
	verbInner   = 7 // OPTIONS, DELETE: the longest verb of the common set
	statusInner = 4 // "none" is the widest status
)

// wordyBadges reports a theme whose badges are brackets, not a fill: the one without color, and the one that
// leaves the colors to the user's palette.
func (t *Theme) wordyBadges() bool { return t.Name == "none" || t.Name == "accessible" }

// verbBadgeWidth and statusBadgeWidth are the cells a badge takes: the text, and its padding or brackets.
func verbBadgeWidth() int   { return verbInner + 2 }
func statusBadgeWidth() int { return statusInner + 2 }

// verbStyle chooses the role of a method: reads are quiet, writes take the accent, DELETE its own color.
func (t *Theme) verbStyle(method string) lipgloss.Style {
	switch strings.ToUpper(method) {
	case "GET", "HEAD", "OPTIONS", "TRACE":
		return t.VerbRead
	case "POST", "PUT", "PATCH":
		return t.VerbWrite
	case "DELETE":
		return t.VerbDelete
	}
	return t.VerbOther
}

// httpStatusStyle chooses the role of a status by its class. A reply without a status (a request that was not
// answered) is StatusNone.
func (t *Theme) httpStatusStyle(status string, replied bool) lipgloss.Style {
	if !replied {
		return t.StatusNone
	}
	if len(status) != 3 || status[0] < '1' || status[0] > '5' {
		return t.VerbOther
	}
	switch status[0] {
	case '2':
		return t.Status2xx
	case '3':
		return t.Status3xx
	case '4':
		return t.Status4xx
	case '5':
		return t.Status5xx
	}
	return t.VerbOther // 1xx: informational
}

// renderBadge draws text in style, centred in inner cells: a padded fill, or brackets for the wordy themes.
func (t *Theme) renderBadge(style lipgloss.Style, text string, inner int) string {
	text = padCenter(text, inner)
	if t.wordyBadges() {
		return style.Render("[" + text + "]")
	}
	return style.Render(text)
}

// verbBadge is the badge of a method; an empty method (a reply whose request is not in the lines) is a dim dash.
func (t *Theme) verbBadge(method string) string {
	if method == "" {
		return t.Dim.Render(padCenter("—", verbBadgeWidth()))
	}
	method = strings.ToUpper(method)
	if textWidth(method) > verbInner {
		method = method[:verbInner-1] + "…"
	}
	return t.renderBadge(t.verbStyle(method), method, verbInner)
}

// statusBadge is the badge of a call's status. A call with no reply says none; a reply without a readable status
// says "?".
func (t *Theme) statusBadge(status string, replied bool) string {
	text := status
	switch {
	case !replied:
		text = "none"
	case status == "":
		text = "?"
	case textWidth(status) > statusInner:
		text = status[:statusInner-1] + "…"
	}
	return t.renderBadge(t.httpStatusStyle(status, replied), text, statusInner)
}

// padCenter pads s with spaces to w cells, centred (the extra cell goes right).
func padCenter(s string, w int) string {
	n := w - textWidth(s)
	if n <= 0 {
		return s
	}
	left := n / 2
	return strings.Repeat(" ", left) + s + strings.Repeat(" ", n-left)
}

// padCells pads s with spaces on the right to n cells, counting what is drawn: colour codes take none, a wide
// character two. (padRight counts bytes, which is right for the plain ASCII it was written for.)
func padCells(s string, n int) string {
	if w := textWidth(s); w < n {
		return s + strings.Repeat(" ", n-w)
	}
	return s
}
