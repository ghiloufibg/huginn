package tui

import (
	"strings"
	"unicode"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
)

// maxPaste caps the runes a paste puts in a prompt: an id or a filter is
// short, and a whole log pasted by mistake would only slow the filter.
const maxPaste = 4096

// paster is a screen or popup with a text prompt that takes pasted text.
// The terminal sends a paste (bracketed paste) as one tea.PasteMsg, not as
// key presses, so a prompt that only reads keys never sees it.
type paster interface {
	// paste puts text in the prompt and reports whether it took it.
	paste(m *Model, text string) (bool, tea.Cmd)
}

// handlePaste gives pasted text to the popup, else to the top screen. Text
// pasted where no prompt takes it opens the correlation prompt with it,
// when the search is wired: an id copied elsewhere is aggregated in one
// paste and enter.
func (m *Model) handlePaste(raw string) tea.Cmd {
	text := pasteText(raw)
	if text == "" {
		return nil
	}
	if m.popup != nil { // a popup is modal: it takes the paste or drops it
		if p, ok := m.popup.(paster); ok {
			_, cmd := p.paste(m, text)
			return m.withFlash(cmd)
		}
		return nil
	}
	if p, ok := m.top().(paster); ok {
		if done, cmd := p.paste(m, text); done {
			return m.withFlash(cmd)
		}
	}
	if m.opts.Correlation != nil {
		p := &correlationPrompt{}
		p.paste(m, text)
		m.popup = p
	}
	return nil
}

// pasteText makes pasted text fit a one-line prompt: line breaks and tabs
// become spaces, escape sequences and other control characters go (the
// clipboard may hold text copied from a terminal), and the spaces around
// it are trimmed, those a copy picks up with an id.
func pasteText(s string) string {
	var b strings.Builder
	n := 0
	for i := 0; i < len(s) && n < maxPaste; {
		if s[i] == 0x1b {
			i = skipEscape(s, i)
			continue
		}
		r, size := utf8.DecodeRuneInString(s[i:])
		i += size
		switch {
		case r == '\n' || r == '\r' || r == '\t':
			r = ' '
		case unicode.IsControl(r) || r == unicode.ReplacementChar:
			continue
		}
		b.WriteRune(r)
		n++
	}
	return strings.TrimSpace(b.String())
}

// skipEscape returns the index after the escape sequence at s[i].
func skipEscape(s string, i int) int {
	if i+1 >= len(s) {
		return len(s)
	}
	switch s[i+1] {
	case '[': // CSI: parameters, then a final byte in 0x40–0x7e
		j := i + 2
		for j < len(s) && (s[j] < 0x40 || s[j] > 0x7e) {
			j++
		}
		return min(j+1, len(s))
	case ']', 'P', '_', '^', 'X': // up to BEL or ST
		j := i + 2
		for j < len(s) && s[j] != 0x07 && (s[j] != 0x1b || j+1 >= len(s) || s[j+1] != '\\') {
			j++
		}
		switch {
		case j >= len(s):
			return len(s)
		case s[j] == 0x07:
			return j + 1
		}
		return j + 2
	}
	return i + 2
}

// unquoteToken drops the quotes of a pasted single token: "3f2a91c4-..." copied
// from a JSON line or a shell command is the id, and a filter or a search for
// the text with its quotes would match no line (M25). Only one token is
// unquoted: a quoted phrase with spaces may be what the person means to find.
func unquoteToken(s string) string {
	t := strings.TrimRight(strings.TrimSpace(s), ",;")
	if len(t) < 2 {
		return s
	}
	if q := t[0]; (q == '"' || q == '\'' || q == '`') && t[len(t)-1] == q {
		inner := strings.TrimSpace(t[1 : len(t)-1])
		if inner != "" && !strings.ContainsAny(inner, " \t\"'`") {
			return inner
		}
	}
	return s
}
