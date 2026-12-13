package tui

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
)

// helpScreen lists the keys of the screen it was opened from, then the
// global keys, from the live keymap (remapped keys show as remapped).
type helpScreen struct {
	from    screen
	lines   []helpLine
	search  lineEdit
	editing bool
	offset  int
	height  int
}

type helpLine struct {
	section string // non-empty for a section title
	keys    string
	desc    string
}

// helpActions lists what each screen offers.
func helpActions(s screen) (string, []Action) {
	switch s.(type) {
	case *servicesScreen:
		return "Services", []Action{ActUp, ActDown, ActPageUp, ActPageDown, ActTop, ActBottom, ActOpen, ActKafka, ActUsage, ActJournal, ActPulse, ActSanitize, ActFilter, ActSort, ActPreview, ActRefresh}
	case *browseScreen:
		return "Resource list", []Action{ActUp, ActDown, ActPageUp, ActPageDown, ActTop, ActBottom, ActOpen, ActXray, ActFilter, ActSort, ActWarnAndError, ActAllLevels, ActCopy, ActRefresh}
	case *objectScreen:
		return "Object", []Action{ActUp, ActDown, ActPageUp, ActPageDown, ActTop, ActBottom, ActOpen, ActObjectYAML, ActXray, ActCopy, ActRefresh}
	case *xrayScreen:
		return "Dependency tree", []Action{ActUp, ActDown, ActPageUp, ActPageDown, ActTop, ActBottom, ActOpen, ActCopy, ActRefresh}
	case *pulseScreen:
		return "Overview", []Action{ActUp, ActDown, ActTop, ActBottom, ActOpen, ActRefresh}
	case *sanitizeScreen:
		return "Report", []Action{ActUp, ActDown, ActPageUp, ActPageDown, ActTop, ActBottom, ActOpen, ActFilter, ActCopy, ActRefresh}
	case *usageScreen:
		return "Usage", []Action{ActUp, ActDown, ActPageUp, ActPageDown, ActTop, ActBottom, ActOpen, ActUsageLogs, ActUsageView, ActPause, ActPanLeft, ActPanRight, ActPreview, ActFilter, ActSort, ActAllContainers, ActRefresh}
	case *kafkaTopicsScreen:
		return "Kafka topics", []Action{ActUp, ActDown, ActPageUp, ActPageDown, ActTop, ActBottom, ActOpen, ActRefresh}
	case *kafkaRecordsScreen:
		return "Kafka records", []Action{
			ActUp, ActDown, ActPageUp, ActPageDown, ActTop, ActBottom, ActOpen, ActFilter,
			ActWindow1, ActWindow2, ActWindow3, ActWindow4, ActWindow5, ActWindow6, ActWindow7, ActWindowTail, ActWindowRange, ActPageNext, ActPagePrev,
			ActFollow, ActPause, ActIsolation, ActRawRecords, ActRefresh, ActOrder, ActCopy,
		}
	case *kafkaZoomScreen:
		return "Kafka record", []Action{ActUp, ActDown, ActPageUp, ActPageDown, ActTop, ActNextEntry, ActPrevEntry, ActCopy}
	case *logsScreen:
		return "Logs", []Action{
			ActUp, ActDown, ActPageUp, ActPageDown, ActTop, ActBottom, ActNextError, ActPrevError,
			ActFollow, ActPause, ActPreviousLogs, ActWindowNext, ActWindowPick, ActWindow1, ActWindow2, ActWindow3, ActWindow4, ActWindow5, ActWindow6, ActWindow7, ActWindowTail, ActWindowHead, ActWindowRange, ActPageNext, ActPagePrev,
			ActFilter, ActFilterMode, ActRegex, ActAddFilter, ActContext, ActNextMatch, ActPrevMatch, ActLevels, ActErrorsOnly, ActWarnAndError, ActAllLevels,
			ActOpen, ActRefresh, ActPayload, ActRequestTree, ActJournal, ActViewTrace, ActCorrelationFromLine, ActCorrelationSearch, ActSelect, ActMark, ActCopy, ActCopyRaw, ActSave, ActPodScope, ActPodSelector, ActAllContainers, ActShowMuted,
			ActOrder, ActCycleColumns, ActTimestamps, ActPodID, ActColumns, ActFocus, ActResetDisplay, ActWrap, ActPanLeft, ActPanRight, ActPanLeftHalf, ActPanRightHalf, ActFullscreen,
		}
	case *journalScreen:
		return "Journal", []Action{
			ActUp, ActDown, ActPageUp, ActPageDown, ActTop, ActBottom, ActOpen, ActFilter, ActGroup, ActCallsOnly, ActErrorsOnly, ActWarnAndError, ActAllLevels, ActSort, ActOrder, ActCopy, ActCopyRaw, ActSave, ActCorrelationFromLine,
			ActWindowNext, ActWindowPick, ActWindow1, ActWindow2, ActWindow3, ActWindow4, ActWindow5, ActWindow6, ActWindow7, ActWindowTail, ActWindowHead, ActWindowRange, ActPageNext, ActPagePrev,
			ActPodScope, ActPodSelector, ActAllContainers, ActFollow, ActPause, ActTimestamps,
		}
	case *callScreen:
		return "Call", []Action{ActUp, ActDown, ActPageUp, ActPageDown, ActTop, ActBottom, ActOpen, ActPayload, ActErrorsOnly, ActAllLevels, ActCorrelationFromLine, ActCopy, ActCopyRaw, ActSave}
	case *zoomScreen:
		return "Zoom", []Action{ActUp, ActDown, ActPageUp, ActPageDown, ActTop, ActNextEntry, ActPrevEntry, ActJSONView, ActOpen, ActViewTrace, ActRequestTree, ActCorrelationFromLine, ActCopy, ActCopyRaw, ActFieldNext, ActFieldPrev, ActFieldKeep, ActFieldExclude}
	case *requestScreen:
		return "Request tree", []Action{ActUp, ActDown, ActPageUp, ActPageDown, ActTop, ActBottom, ActOpen}
	case *podSelector:
		return "Pod selector", []Action{ActUp, ActDown, ActAllLevels, ActFilter, ActOpen}
	}
	return "", nil
}

var globalActions = []Action{ActHelp, ActKeyBar, ActCycleFrame, ActCommand, ActBack, ActSwitchEnv, ActQuit}

func newHelpScreen(m *Model, from screen) *helpScreen {
	title, own := helpActions(from)
	if m.opts.Kafka == nil { // the feature is absent: so is its key
		own = slices.DeleteFunc(slices.Clone(own), func(a Action) bool { return a == ActKafka })
	}
	if m.opts.Correlation == nil { // likewise for the correlation search
		own = slices.DeleteFunc(slices.Clone(own), func(a Action) bool { return a == ActCorrelationFromLine || a == ActCorrelationSearch })
	}
	if m.opts.Browse == nil { // the resource screens are absent: so are their keys
		own = slices.DeleteFunc(slices.Clone(own), func(a Action) bool { return a == ActPulse || a == ActSanitize })
	}
	h := &helpScreen{from: from}
	h.lines = append(h.lines, helpLine{section: strings.ToUpper(title)})
	h.lines = append(h.lines, h.grouped(m, own)...)
	h.lines = append(h.lines, helpLine{}, helpLine{section: "GLOBAL"})
	for _, a := range globalActions {
		if a == ActCommand && m.opts.Browse == nil {
			continue
		}
		h.lines = append(h.lines, h.line(m, a))
	}
	if _, ok := from.(*kafkaRecordsScreen); ok {
		h.lines = append(h.lines, helpLine{}, helpLine{section: "IN THE FILTER PROMPT"},
			helpLine{keys: "key=<text>", desc: "the key contains text"},
			helpLine{keys: "partition=<n>", desc: "records of partition n"},
			helpLine{keys: "header.<name>=<text>", desc: "a header contains text"},
			helpLine{keys: "<text>", desc: "key, value or a header contains text (upper case: exact case)"})
	}
	if u, ok := from.(*usageScreen); ok {
		h.lines = append(h.lines, usageGlossary(m, u.thresholds(m))...)
	}
	if l, ok := from.(*logsScreen); ok {
		h.lines = append(h.lines, l.mutedHelp(m)...)
		h.lines = append(h.lines, helpLine{}, helpLine{section: "IN THE FILTER PROMPT"},
			helpLine{keys: "ctrl+r", desc: "regex on/off"}, helpLine{keys: "ctrl+x", desc: "filter or highlight"},
			helpLine{keys: "!", desc: "invert (as first character; \\! for a literal !)"},
			helpLine{keys: "ctrl+a", desc: "stack another filter (AND)"},
			helpLine{keys: "enter / esc", desc: "keep / cancel the edit"})
		h.lines = append(h.lines, logsPopupHelp(m, l)...)
	}
	if _, ok := from.(*requestScreen); ok {
		h.lines = append(h.lines, helpLine{}, helpLine{section: "ENTER IN THE TREE"},
			helpLine{keys: m.label(ActOpen), desc: "on a call: show or hide its request and reply, with their bodies"},
			helpLine{keys: m.label(ActOpen), desc: "on a line, a body row or the reply to the caller: zoom on the log line"})
	}
	if _, ok := from.(*journalScreen); ok {
		h.lines = append(h.lines, helpLine{}, helpLine{section: "IN THE JOURNAL"},
			helpLine{keys: m.label(ActErrorsOnly), desc: "failures only (5xx, no reply, error lines)"},
			helpLine{keys: m.label(ActWarnAndError), desc: "4xx and up"},
			helpLine{keys: m.label(ActAllLevels), desc: "every call"},
			helpLine{keys: m.label(ActOpen), desc: "open the call (in the endpoints view: its calls)"},
			helpLine{keys: "!<text>", desc: "in the filter: the calls that do not contain text"})
	}
	return h
}

// logsPopupHelp lists the keys of the pop-ups the logs screen opens: they draw their own hints, the help lists them
// all in one place.
func logsPopupHelp(m *Model, l *logsScreen) []helpLine {
	out := []helpLine{
		{},
		{section: "IN THE LEVEL PICKER (" + m.label(ActLevels) + ")"},
		{keys: "space", desc: "toggle the level under the cursor"},
		{keys: m.label(ActErrorsOnly) + " / " + m.label(ActWarnAndError) + " / " + m.label(ActAllLevels), desc: "errors only / warn+ / all"},
		{keys: m.label(ActOpen) + " / " + m.label(ActBack), desc: "apply / cancel"},
		{},
		{section: "IN THE COLUMNS PICKER (" + m.label(ActColumns) + ")"},
		{keys: "p", desc: "pod"},
	}
	for _, c := range l.viewColumns(m) {
		if c.Key != "" {
			out = append(out, helpLine{keys: c.Key, desc: c.Name})
		}
	}
	return append(out,
		helpLine{keys: "f", desc: "time format"}, helpLine{keys: "z", desc: "message only"}, helpLine{keys: "r", desc: "reset"},
		helpLine{}, helpLine{section: "IN THE WINDOW PICKER (" + m.label(ActWindowPick) + ")"},
		helpLine{keys: m.label(ActWindow1) + "…" + m.label(ActWindowTail) + " " + m.label(ActWindowHead), desc: "pick a window"},
		helpLine{keys: m.label(ActWindowRange), desc: "a from/to range"},
		helpLine{keys: m.label(ActOpen) + " / " + m.label(ActBack), desc: "load / cancel"},
		helpLine{}, helpLine{section: "IN THE RANGE POP-UP (" + m.label(ActWindowRange) + ")"},
		helpLine{keys: "tab", desc: "switch between from and to"},
		helpLine{keys: "enter / esc", desc: "load / cancel"})
}

// mutedHelp lists the lines hidden per pattern of mute.loggers since the
// logs opened, most first; patterns that muted nothing yet show 0.
func (l *logsScreen) mutedHelp(m *Model) []helpLine {
	out := []helpLine{{}, {section: "MUTED LOGGERS (lines hidden since the logs opened)"}}
	switch {
	case l.showMuted:
		return append(out, helpLine{keys: m.label(ActShowMuted), desc: "muted loggers are shown; press again to hide them"})
	case len(l.mutedBy) == 0:
		return append(out, helpLine{keys: "-", desc: "no logger muted for these containers (mute.loggers in formats/)"})
	}
	patterns := slices.SortedFunc(maps.Keys(l.mutedBy), func(a, b string) int {
		if c := cmp.Compare(l.mutedBy[b], l.mutedBy[a]); c != 0 {
			return c
		}
		return strings.Compare(a, b)
	})
	for _, p := range patterns {
		out = append(out, helpLine{keys: strconv.FormatUint(l.mutedBy[p], 10), desc: p})
	}
	return out
}

// grouped orders actions by help group, one section per group.
func (h *helpScreen) grouped(m *Model, as []Action) []helpLine {
	var out []helpLine
	for _, g := range helpGroups {
		var group []helpLine
		for _, a := range as {
			if actions[a].group == g {
				group = append(group, h.line(m, a))
			}
		}
		if len(group) > 0 {
			out = append(out, helpLine{section: "  " + g})
			out = append(out, group...)
		}
	}
	return out
}

func (h *helpScreen) line(m *Model, a Action) helpLine {
	return helpLine{keys: strings.Join(m.opts.Keys.Keys(a), "  "), desc: actions[a].desc}
}

func (h *helpScreen) crumbs() []string {
	c := slices.Clone(h.from.crumbs())
	return append(c, "help")
}

// paste puts pasted text in the search being typed.
func (h *helpScreen) paste(_ *Model, text string) (bool, tea.Cmd) {
	if !h.editing {
		return false, nil
	}
	h.search.insert(text)
	h.offset = 0
	return true, nil
}

func (h *helpScreen) update(m *Model, msg tea.Msg) (bool, tea.Cmd) {
	k, ok := msg.(tea.KeyPressMsg)
	if !ok {
		return false, nil
	}
	if h.editing {
		switch k.String() {
		case "enter":
			h.editing = false
		case "esc":
			h.editing = false
			h.search.Clear()
		default:
			h.search.handle(k)
		}
		h.offset = 0
		return true, nil
	}
	keys, key := m.opts.Keys, k.String()
	switch {
	case keys.Is(key, ActDown):
		h.offset++
	case keys.Is(key, ActUp):
		h.offset = max(h.offset-1, 0)
	case keys.Is(key, ActPageDown):
		h.offset += max(h.height-2, 1)
	case keys.Is(key, ActPageUp):
		h.offset = max(h.offset-max(h.height-2, 1), 0)
	case keys.Is(key, ActFilter):
		h.editing = true
	case keys.Is(key, ActHelp), keys.Is(key, ActBack):
		m.pop()
	case keys.Is(key, ActQuit):
		return false, nil
	}
	return true, nil
}

func (h *helpScreen) visible() []helpLine {
	q := strings.ToLower(h.search.String())
	if q == "" {
		return h.lines
	}
	var out []helpLine
	for _, l := range h.lines {
		if l.section == "" && (strings.Contains(strings.ToLower(l.desc), q) || strings.Contains(strings.ToLower(l.keys), q)) {
			out = append(out, l)
		}
	}
	return out
}

// helpGap separates the two columns of the help screen.
const helpGap = 4

func (h *helpScreen) view(m *Model, w, height int) string {
	h.height = height
	t := &m.opts.Theme
	lines := h.visible()
	if len(lines) == 0 {
		return t.Dim.Render(fmt.Sprintf(" no key matches %q", h.search.String()))
	}
	keysW := 0
	for _, l := range lines {
		keysW = max(keysW, len([]rune(l.keys)))
	}
	// A terminal wide enough for two columns gets them: one long column
	// left the right half of the screen empty and made the reader scroll.
	var out []string
	if left, right := splitHelp(lines, height); len(right) > 0 {
		lw, rw := helpWidth(left, keysW), helpWidth(right, keysW)
		if lw+helpGap+rw <= w {
			l, r := h.render(t, left, keysW, lw), h.render(t, right, keysW, rw)
			for i := range max(len(l), len(r)) {
				a, b := strings.Repeat(" ", lw), ""
				if i < len(l) {
					a = l[i]
				}
				if i < len(r) {
					b = r[i]
				}
				out = append(out, a+strings.Repeat(" ", helpGap)+b)
			}
		}
	}
	if out == nil {
		out = h.render(t, lines, keysW, w)
	}
	h.offset = min(h.offset, max(len(out)-height, 0))
	return strings.Join(out[h.offset:], "\n")
}

// render draws help lines in a column of w cells: a top-level section is
// a section rule, a group its bold name, a key its keys then its text.
func (h *helpScreen) render(t *Theme, lines []helpLine, keysW, w int) []string {
	out := make([]string, 0, len(lines))
	for _, l := range lines {
		var s string
		switch {
		case l.section != "" && !strings.HasPrefix(l.section, " "):
			s = sectionRule(t, t.Bold, l.section, w)
		case l.section != "":
			s = " " + t.Bold.Render(l.section)
		case l.keys == "" && l.desc == "":
		default:
			pad := strings.Repeat(" ", keysW-len([]rune(l.keys)))
			s = "     " + t.Key.Render(l.keys) + pad + "   " + l.desc
		}
		out = append(out, s+strings.Repeat(" ", max(w-textWidth(s), 0)))
	}
	return out
}

// helpWidth is the width a column of help lines needs.
func helpWidth(lines []helpLine, keysW int) int {
	w := 0
	for _, l := range lines {
		switch {
		case l.section != "":
			w = max(w, len([]rune(l.section))+3)
		case l.keys != "" || l.desc != "":
			w = max(w, 5+keysW+3+len([]rune(l.desc)))
		}
	}
	return w
}

// splitHelp cuts the lines in two columns at a section, so no group is
// split: at a top-level section (SERVICES, GLOBAL) when both columns then
// fit in height rows, else where the columns are the most even. The blank
// line before the section that starts the right column is dropped.
func splitHelp(lines []helpLine, height int) (left, right []helpLine) {
	best, bestTop := -1, -1
	bestRows, bestTopRows := len(lines)+1, len(lines)+1
	for i, l := range lines {
		if i == 0 || l.section == "" {
			continue
		}
		cut := i
		if lines[i-1] == (helpLine{}) {
			cut = i - 1
		}
		rows := max(cut, len(lines)-i)
		if rows < bestRows {
			best, bestRows = i, rows
		}
		if !strings.HasPrefix(l.section, " ") && rows < bestTopRows {
			bestTop, bestTopRows = i, rows
		}
	}
	if bestTop >= 0 && bestTopRows <= height {
		best = bestTop
	}
	if best < 0 {
		return lines, nil
	}
	left = lines[:best]
	if n := len(left); n > 0 && left[n-1] == (helpLine{}) {
		left = left[:n-1]
	}
	return left, lines[best:]
}

func (h *helpScreen) statusLeft(m *Model) string {
	return m.opts.Theme.Chip.Render("HELP") + m.opts.Theme.Status.Render("  keys follow keymap in ui.yaml")
}

func (h *helpScreen) hints(m *Model) []hint {
	if h.editing {
		return []hint{{"enter", "keep"}, {"esc", "clear"}}
	}
	return []hint{m.pair(ActDown, ActUp, "scroll"), m.h(ActFilter, "search"), m.h(ActBack, "close")}
}

func (h *helpScreen) prompt(m *Model) string {
	if !h.editing && h.search.String() == "" {
		return ""
	}
	t := &m.opts.Theme
	return t.Prompt.Render("search help") + t.Bold.Inherit(t.Status).Render(" "+h.search.String()+"_")
}
