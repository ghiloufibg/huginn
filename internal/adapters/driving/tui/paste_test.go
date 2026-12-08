package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

// pasteMsg sends text as the terminal sends a paste: one message, not keys.
func pasteMsg(m *Model, text string) {
	_, cmd := m.Update(tea.PasteMsg{Content: text})
	run(m, cmd)
}

func TestPasteTextFitsOneLinePrompt(t *testing.T) {
	cases := map[string]string{
		"  " + corrTestID + "\n":            corrTestID,
		"a\tb\r\nc":                         "a b  c",
		"\x1b[31mred\x1b[0m":                "red",
		"x\x1b]8;;http://evil\x07link\x07y": "xlinky",
		"bell\x07 and nul\x00":              "bell and nul",
		"\n\n":                              "",
		"café":                              "café",
	}
	for in, want := range cases {
		if got := pasteText(in); got != want {
			t.Errorf("pasteText(%q) = %q, want %q", in, got, want)
		}
	}
	if got := pasteText(strings.Repeat("a", 2*maxPaste)); len(got) != maxPaste {
		t.Errorf("a paste is capped at %d runes, got %d", maxPaste, len(got))
	}
}

func TestPasteIDInCorrelationPromptAggregates(t *testing.T) {
	m, _ := openLogs(t)
	fc := &fakeCorrelation{plan: smallPlan}
	m.opts.Correlation = fc
	press(m, "ctrl+x")
	pasteMsg(m, " "+strings.ToUpper(corrTestID)+"\n")
	press(m, "enter")
	c, ok := m.top().(*logsScreen)
	if m.popup != nil || !ok || c.corr == nil || c.corr.id.String() != corrTestID {
		t.Fatalf("a pasted id opens its aggregated view, got %T", m.top())
	}
	if fc.opened() != 1 {
		t.Errorf("the pasted search starts: %d opened", fc.opened())
	}
}

func TestPasteOutsideAPromptOpensCorrelationPromptWithTheID(t *testing.T) {
	m, _ := newTestModel(t, 1, "")
	snapshot(m, mockupSnapshot("rec"))
	m.opts.Correlation = &fakeCorrelation{plan: smallPlan}
	pasteMsg(m, corrTestID)
	p, ok := m.popup.(*correlationPrompt)
	if !ok || p.id.String() != corrTestID {
		t.Fatalf("a paste on the services opens the correlation prompt with the id, got %#v", m.popup)
	}
}

func TestPasteWithoutCorrelationOrPromptDoesNothing(t *testing.T) {
	m, _ := newTestModel(t, 1, "")
	snapshot(m, mockupSnapshot("rec"))
	depth := len(m.stack)
	pasteMsg(m, "q") // a key binding: a paste is text, never a command
	if m.popup != nil || len(m.stack) != depth {
		t.Error("a paste where nothing takes it changes nothing")
	}
}

func TestPasteTraceIDOnLogsFiltersThem(t *testing.T) {
	m, l := openLogs(t)
	feed(m, l, traceBatch())
	press(m, "/")
	typeText(m, "old")
	press(m, "enter")
	pasteMsg(m, "t2\n")
	settle(m, l)
	if !l.editing || l.input.String() != "t2" {
		t.Fatalf("a paste on the logs opens the filter on the pasted text alone: editing=%v %q", l.editing, l.input.String())
	}
	if got := messages(l); len(got) != 1 || got[0] != "request completed" {
		t.Fatalf("the pasted trace id filters the lines: %v", got)
	}
	press(m, "esc")
	if l.input.String() != "old" {
		t.Errorf("esc gives back the filter there was, got %q", l.input.String())
	}
}

func TestPasteInFilterPromptAddsToTheTypedText(t *testing.T) {
	m, l := openLogs(t)
	press(m, "/")
	typeText(m, "id=")
	pasteMsg(m, "t1")
	if l.input.String() != "id=t1" {
		t.Errorf("a paste in the open prompt adds to what is typed, got %q", l.input.String())
	}
}

func TestPasteGoesToTheModalPopupOnly(t *testing.T) {
	m, l := openLogs(t)
	m.opts.Correlation = &fakeCorrelation{plan: smallPlan}
	press(m, "l") // the level picker takes no text
	if m.popup == nil {
		t.Fatal("l opens the level picker")
	}
	popup := m.popup
	pasteMsg(m, corrTestID)
	if m.popup != popup || l.editing {
		t.Error("a popup without a prompt drops the paste")
	}
}

func TestPasteInServicesFilter(t *testing.T) {
	m, _ := newTestModel(t, 1, "")
	snapshot(m, mockupSnapshot("rec"))
	s := m.top().(*servicesScreen)
	press(m, "/")
	pasteMsg(m, "payment\n")
	if s.filter.String() != "payment" {
		t.Errorf("a paste in the services filter, got %q", s.filter.String())
	}
}

// M25: an id copied out of a JSON line or a shell command keeps its quotes. The quotes are not part of the id, and a
// search or a filter for them finds no line.
func TestPastedQuotedIDLosesItsQuotes(t *testing.T) {
	for _, in := range []string{`"` + corrTestID + `"`, `'` + corrTestID + `'`, "`" + corrTestID + "`", `"` + corrTestID + `",`} {
		m, _ := openLogs(t)
		m.opts.Correlation = &fakeCorrelation{plan: smallPlan}
		press(m, "ctrl+x")
		pasteMsg(m, in)
		p, ok := m.popup.(*correlationPrompt)
		if !ok || p.id.String() != corrTestID {
			t.Fatalf("paste %q: the prompt must hold the bare id, got %#v", in, m.popup)
		}
	}
	m, l := openLogs(t)
	feed(m, l, traceBatch())
	press(m, "/")
	typeText(m, "old")
	press(m, "enter")
	pasteMsg(m, `"t2"`)
	settle(m, l)
	if l.input.String() != "t2" {
		t.Fatalf("a quoted id pasted on the logs filters on the bare id, got %q", l.input.String())
	}
}

func TestPastedQuotedPhraseKeepsItsQuotes(t *testing.T) {
	m, l := openLogs(t)
	feed(m, l, traceBatch())
	pasteMsg(m, `"request completed"`)
	settle(m, l)
	if l.input.String() != `"request completed"` {
		t.Fatalf("a quoted phrase is text the person may mean to find, got %q", l.input.String())
	}
}
