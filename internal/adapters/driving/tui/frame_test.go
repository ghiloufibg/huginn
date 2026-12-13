package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

func TestParseFrame(t *testing.T) {
	for in, want := range map[string]frameKind{"": frameClassic, "classic": frameClassic, "dense": frameDense, "k9s": frameK9s, "boxed": frameBoxed} {
		if got, err := ParseFrame(in); err != nil || got != want {
			t.Errorf("ParseFrame(%q) = %v, %v; want %v", in, got, err, want)
		}
		if want.String() == "" {
			t.Errorf("%v has no name", want)
		}
	}
	if _, err := ParseFrame("wide"); err == nil {
		t.Error("an unknown layout must be refused")
	}
}

func TestOptionsFrameSetsTheStartingLayout(t *testing.T) {
	m, _ := newTestModel(t, 1, "")
	if m.framing != frameClassic {
		t.Fatalf("default layout %v, want classic", m.framing)
	}
	m.opts.Frame = "dense"
	if got := NewModel(m.opts).framing; got != frameDense {
		t.Errorf("Options.Frame dense gave %v", got)
	}
}

// f3 and ctrl+o switch the layout for the session and say which one.
func TestCycleFrameCommand(t *testing.T) {
	m, _ := newTestModel(t, 1, "")
	snapshot(m, mockupSnapshot("rec"))
	for _, key := range []string{"f3", "ctrl+o"} {
		m.framing = frameClassic
		press(m, key)
		if m.framing != frameDense || m.flashText != "layout dense" {
			t.Fatalf("%s: layout %v, flash %q", key, m.framing, m.flashText)
		}
		press(m, key, key)
		if m.framing != frameBoxed {
			t.Fatalf("%s: layout %v after three presses (classic, dense, k9s, boxed)", key, m.framing)
		}
		press(m, key)
		if m.framing != frameClassic || m.flashText != "layout classic" {
			t.Fatalf("%s again: layout %v, flash %q", key, m.framing, m.flashText)
		}
	}
}

// The dense layout has no key bar: f2 says so instead of cycling a bar nobody sees.
func TestKeyBarKeyInTheDenseLayout(t *testing.T) {
	m, _ := newTestModel(t, 1, "")
	m.framing = frameDense
	before := m.keyBar
	press(m, "f2")
	if m.keyBar != before || !strings.Contains(m.flashText, "no key bar") {
		t.Errorf("key bar %v (was %v), flash %q", m.keyBar, before, m.flashText)
	}
}

// Every layout fills the terminal exactly, names the environment, and says
// PRODUCTION in production whatever the size.
func TestFrameGeometry(t *testing.T) {
	sizes := [][2]int{{80, 24}, {100, 30}, {120, 30}, {200, 50}, {40, 10}, {30, 8}, {20, 4}}
	for _, kind := range []frameKind{frameClassic, frameDense, frameK9s, frameBoxed} {
		for _, env := range []int{1, 3} { // rec, prd
			m, _ := newTestModel(t, env, "")
			snapshot(m, mockupSnapshot(envs[env].Name))
			m.framing = kind
			for _, s := range sizes {
				what := kind.String() + " " + envs[env].Name
				checkFrame(t, m, s[0], s[1], what)
				out := render(m, s[0], s[1])
				if s[0] < 30 {
					continue // too narrow for words: the size is all that is checked
				}
				if !strings.Contains(out, strings.ToUpper(envs[env].Name)) {
					t.Errorf("%s at %dx%d: no environment name:\n%s", what, s[0], s[1], out)
				}
				if envs[env].Production && !strings.Contains(out, "PRODUCTION") {
					t.Errorf("%s at %dx%d: no production marker:\n%s", what, s[0], s[1], out)
				}
			}
		}
	}
}

// Dense gives the body the rows that classic spends on the status bar and the key bar.
func TestDenseGivesMoreRows(t *testing.T) {
	m, _ := newTestModel(t, 1, "")
	snapshot(m, mockupSnapshot("rec"))
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
	classic := m.planFrame(false)
	m.framing = frameDense
	dense := m.planFrame(false)
	if classic.bodyH != 30-2-1 || dense.bodyH != 30-1 {
		t.Errorf("body rows: classic %d (want 27), dense %d (want 29)", classic.bodyH, dense.bodyH)
	}
	if classic.bodyY != 1 || dense.bodyY != 1 {
		t.Errorf("the body starts at row 1 in both (mouse clicks need no shift): %d, %d", classic.bodyY, dense.bodyY)
	}
	if withPrompt := m.planFrame(true); withPrompt.bodyH != dense.bodyH-1 {
		t.Errorf("a prompt takes one row: %d, want %d", withPrompt.bodyH, dense.bodyH-1)
	}
}

// The prompt line is the last row, under the body, and keys still work there.
func TestDensePromptIsTheLastRow(t *testing.T) {
	m, _ := newTestModel(t, 1, "")
	snapshot(m, mockupSnapshot("rec"))
	m.framing = frameDense
	press(m, "/", "p", "a", "y")
	lines := strings.Split(render(m, 100, 20), "\n")
	if len(lines) != 20 || !strings.Contains(lines[19], "pay") {
		t.Errorf("the filter prompt must be the last of 20 rows:\n%s", strings.Join(lines, "\n"))
	}
}

// The dense bar is the one bar: no second bar with the state, no key bar.
func TestDenseHasOneBar(t *testing.T) {
	m, _ := newTestModel(t, 1, "")
	snapshot(m, mockupSnapshot("rec"))
	m.framing = frameDense
	lines := strings.Split(render(m, 120, 30), "\n")
	top := lines[0]
	for _, want := range []string{"REC", "SERVICES", "watching", "? help"} {
		if !strings.Contains(top, want) {
			t.Errorf("the dense bar misses %q: %q", want, top)
		}
	}
	if strings.Contains(strings.Join(lines[1:], "\n"), "watching") || strings.Contains(lines[29], "help") {
		t.Errorf("the state or the help hint is drawn a second time:\n%s", strings.Join(lines, "\n"))
	}
}

// A click reads the same row in both layouts: the body starts at row 1 in both.
func TestMouseClickIsTheSameInEveryLayout(t *testing.T) {
	var got [2]string
	for i, kind := range []frameKind{frameClassic, frameDense} {
		m, l := openLogs(t)
		m.framing = kind
		y := rowOf(t, m, l, "Payment authorization failed")
		click(m, y, 0)
		e, _ := l.entryAt(l.displayCursor())
		got[i] = e.Message
		click(m, 0, 0) // the bar
		if e2, _ := l.entryAt(l.displayCursor()); e2.Message != e.Message {
			t.Errorf("%v: a click on the bar moved the cursor", kind)
		}
	}
	if got[0] == "" || got[0] != got[1] {
		t.Errorf("the clicked line differs: classic %q, dense %q", got[0], got[1])
	}
}

// Classic is the layout that existed before: it still draws the three bars.
func TestClassicKeepsItsBars(t *testing.T) {
	m, _ := newTestModel(t, 1, "")
	snapshot(m, mockupSnapshot("rec"))
	lines := strings.Split(render(m, 120, 30), "\n")
	if !strings.Contains(lines[0], "huginn") || !strings.Contains(lines[28], "SERVICES") || !strings.Contains(lines[29], "help") {
		t.Errorf("classic lost a bar:\n%s", strings.Join(lines, "\n"))
	}
}

func TestDenseGolden(t *testing.T) {
	for _, tc := range []struct {
		name string
		open func(t *testing.T) *Model
		w, h int
	}{
		{"frame_dense_services_120x20", services(1, "rec"), 120, 20},
		{"frame_dense_services_prod_80x14", services(3, "prd"), 80, 14},
		{"frame_dense_logs_120x20", func(t *testing.T) *Model { m, _ := openLogs(t); return m }, 120, 20},
	} {
		m := tc.open(t)
		m.framing = frameDense
		golden(t, tc.name, render(m, tc.w, tc.h))
	}
}

// k9s and boxed give way to classic when the terminal is too small, and keep
// the setting: a larger terminal brings the layout back.
func TestFramedLayoutsFallBackWhenTooSmall(t *testing.T) {
	m, _ := newTestModel(t, 1, "")
	snapshot(m, mockupSnapshot("rec"))
	for _, tc := range []struct {
		kind frameKind
		w, h int
		want frameKind
	}{
		{frameK9s, 100, 30, frameK9s},
		{frameK9s, 99, 30, frameClassic},
		{frameK9s, 120, 29, frameClassic},
		{frameK9s, 220, 60, frameK9s},
		{frameBoxed, 40, 12, frameBoxed},
		{frameBoxed, 39, 12, frameClassic},
		{frameBoxed, 80, 11, frameClassic},
		{frameDense, 20, 4, frameDense},
		{frameClassic, 20, 4, frameClassic},
	} {
		m.framing = tc.kind
		m.Update(tea.WindowSizeMsg{Width: tc.w, Height: tc.h})
		if g := m.planFrame(false); g.kind != tc.want {
			t.Errorf("%v at %dx%d draws %v, want %v", tc.kind, tc.w, tc.h, g.kind, tc.want)
		}
		if m.framing != tc.kind {
			t.Errorf("the setting changed: %v", m.framing)
		}
	}
	// the command says so
	m.framing = frameDense
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	press(m, "f3")
	if m.framing != frameK9s || !strings.Contains(m.flashText, "too small") {
		t.Errorf("flash %q", m.flashText)
	}
}

// The framed layouts spend the rows they say they spend: 9 for k9s, 2 more
// than classic for boxed; the body starts where a click is read from.
func TestFramedGeometry(t *testing.T) {
	m, _ := newTestModel(t, 1, "")
	snapshot(m, mockupSnapshot("rec"))
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	classic := m.planFrame(false)
	m.framing = frameK9s
	k := m.planFrame(false)
	if k.bodyH != 40-9 || k.bodyW != 118 || k.bodyX != 1 || k.bodyY != k9sTop+1 {
		t.Errorf("k9s geometry %+v", k)
	}
	if p := m.planFrame(true); p.bodyH != k.bodyH-1 {
		t.Errorf("a prompt takes a row: %d", p.bodyH)
	}
	m.framing = frameBoxed
	b := m.planFrame(false)
	if b.bodyH != classic.bodyH-2 || b.bodyW != 118 || b.bodyX != 1 || b.bodyY != 2 || len(b.keyBar) != len(classic.keyBar) {
		t.Errorf("boxed geometry %+v vs classic %+v", b, classic)
	}
}

// k9s: facts, the keys in columns, a bordered body with its title, one bar.
func TestK9sFrameContent(t *testing.T) {
	m, _ := newTestModel(t, 1, "")
	snapshot(m, mockupSnapshot("rec"))
	m.framing = frameK9s
	lines := strings.Split(render(m, 140, 36), "\n")
	top := strings.Join(lines[:k9sTop], "\n")
	for _, want := range []string{"Env:", "REC", "Context:", "Namespaces:", "app-rec", "Source:", "demo", "State:", "watching", "Version:", "keys", "enter", "logs", "huginn"} {
		if !strings.Contains(top, want) {
			t.Errorf("the block lacks %q:\n%s", want, top)
		}
	}
	title := lines[k9sTop]
	if !strings.HasPrefix(title, "┌") || !strings.HasSuffix(title, "┐") || !strings.Contains(title, "services(app-rec)[") {
		t.Errorf("the body's title: %q", title)
	}
	if !strings.HasPrefix(lines[len(lines)-2], "└") {
		t.Errorf("the body's bottom border: %q", lines[len(lines)-2])
	}
	for _, l := range lines[k9sTop+1 : len(lines)-2] {
		if !strings.HasPrefix(l, "│") || !strings.HasSuffix(l, "│") {
			t.Errorf("a body line without its borders: %q", l)
		}
	}
	if last := lines[len(lines)-1]; !strings.Contains(last, "services") || !strings.Contains(last, "3 failing") || !strings.Contains(last, "watching") {
		t.Errorf("the bar: %q", last)
	}
	// a filter shows in the title
	press(m, "/", "p", "a", "y", "enter")
	if title = strings.Split(render(m, 140, 36), "\n")[k9sTop]; !strings.Contains(title, "/pay") {
		t.Errorf("the filter is in the title: %q", title)
	}
}

// Production is named in every framed layout, and its chip stays on the bar.
func TestFramedLayoutsNameProduction(t *testing.T) {
	for _, kind := range []frameKind{frameK9s, frameBoxed} {
		m, _ := newTestModel(t, 3, "")
		snapshot(m, mockupSnapshot("prd"))
		m.framing = kind
		out := render(m, 140, 36)
		if strings.Count(out, "PRODUCTION") < 1 || !strings.Contains(out, "PRD") {
			t.Errorf("%v:\n%s", kind, out)
		}
	}
}

// f2 in k9s says where the keys are.
func TestKeyBarKeyInTheK9sLayout(t *testing.T) {
	m, _ := newTestModel(t, 1, "")
	m.framing = frameK9s
	m.Update(tea.WindowSizeMsg{Width: 140, Height: 40})
	before := m.keyBar
	press(m, "f2")
	if m.keyBar != before || !strings.Contains(m.flashText, "block on top") {
		t.Errorf("key bar %v, flash %q", m.keyBar, m.flashText)
	}
	// too small for k9s, classic is drawn: f2 cycles the bar as usual
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	press(m, "f2")
	if m.keyBar == before {
		t.Error("f2 does nothing in the classic fallback")
	}
}

// A click is read in the body's own cells in every layout: the same line, and
// a click on a border, a bar or the block does nothing.
func TestMouseClickInEveryLayout(t *testing.T) {
	for _, kind := range []frameKind{frameClassic, frameDense, frameK9s, frameBoxed} {
		m, l := openLogs(t)
		m.framing = kind
		rows := strings.Split(render(m, 140, 40), "\n")
		y := -1
		for i, r := range rows {
			if strings.Contains(r, "Payment authorization failed") {
				y = i
				break
			}
		}
		if y < 0 {
			t.Fatalf("%v: the line is not drawn:\n%s", kind, strings.Join(rows, "\n"))
		}
		click(m, y, 0)
		e, _ := l.entryAt(l.displayCursor())
		if !strings.HasPrefix(e.Message, "Payment authorization failed") {
			t.Errorf("%v: a click on row %d reached %q", kind, y, e.Message)
		}
		moved := l.displayCursor()
		l.moveCursorTo(0)
		for _, pos := range [][2]int{{0, 0}, {10, 0}, {10, len(rows) - 1}} { // the first row, the last row
			m.Update(tea.MouseClickMsg{X: pos[0], Y: pos[1], Button: tea.MouseLeft})
		}
		if kind == frameK9s || kind == frameBoxed {
			m.Update(tea.MouseClickMsg{X: 0, Y: y, Button: tea.MouseLeft})   // the left border
			m.Update(tea.MouseClickMsg{X: 139, Y: y, Button: tea.MouseLeft}) // the right border
		}
		if l.displayCursor() != 0 && l.displayCursor() == moved {
			t.Errorf("%v: a click outside the body moved the cursor", kind)
		}
	}
}

func TestFramedGoldens(t *testing.T) {
	for _, tc := range []struct {
		name string
		kind frameKind
		open func(t *testing.T) *Model
		w, h int
	}{
		{"frame_k9s_services_140x36", frameK9s, services(1, "rec"), 140, 36},
		{"frame_k9s_services_prod_120x30", frameK9s, services(3, "prd"), 120, 30},
		{"frame_k9s_logs_140x36", frameK9s, func(t *testing.T) *Model { m, _ := openLogs(t); return m }, 140, 36},
		{"frame_k9s_pods_140x36", frameK9s, browseAt(1, nil, ":", "p", "o", "enter"), 140, 36},
		{"frame_boxed_services_120x30", frameBoxed, services(1, "rec"), 120, 30},
		{"frame_boxed_services_prod_80x20", frameBoxed, services(3, "prd"), 80, 20},
		{"frame_boxed_logs_120x30", frameBoxed, func(t *testing.T) *Model { m, _ := openLogs(t); return m }, 120, 30},
	} {
		m := tc.open(t)
		m.framing = tc.kind
		golden(t, tc.name, render(m, tc.w, tc.h))
	}
}

// framedLayoutScreens are the screens the other layouts are swept on: the
// home screen, a logs screen with its zoom, the usage graphic, and the
// resource screens. Classic has the whole table (TestLayoutFitsEverySize).
func framedLayoutScreens() []struct {
	name string
	env  string
	open func(t *testing.T) *Model
} {
	var out []struct {
		name string
		env  string
		open func(t *testing.T) *Model
	}
	for _, s := range layoutScreens {
		switch s.name {
		case "services", "services prd", "preview", "help", "env picker", "logs", "zoom", "usage graphic", "kafka topics",
			"browse pods", "browse object", "browse tree", "browse pulse", "browse report", "browse kind prompt", "browse no access":
			out = append(out, s)
		}
	}
	return out
}

// Every layout fills the terminal exactly at every size, with every screen:
// no line wider than the terminal, the environment named.
func TestFramedLayoutsFitEverySize(t *testing.T) {
	for _, kind := range []frameKind{frameDense, frameK9s, frameBoxed} {
		for _, s := range framedLayoutScreens() {
			m := s.open(t)
			m.framing = kind
			for _, sz := range layoutSizes {
				what := kind.String() + " / " + s.name
				checkFrame(t, m, sz[0], sz[1], what)
				if sz[0] >= 40 && !strings.Contains(render(m, sz[0], sz[1]), s.env) {
					t.Errorf("%s at %dx%d does not name %s", what, sz[0], sz[1], s.env)
				}
			}
		}
	}
}

// Every key of the keymap on the main screens of the other layouts.
func TestEveryKeyInTheOtherLayouts(t *testing.T) {
	if testing.Short() {
		t.Skip("long: every key")
	}
	keys := allKeys()
	for _, kind := range []frameKind{frameDense, frameK9s, frameBoxed} {
		for _, s := range framedLayoutScreens() {
			t.Run(kind.String()+"/"+s.name, func(t *testing.T) {
				t.Parallel()
				for _, k := range keys {
					if k == "q" || k == "ctrl+c" {
						continue
					}
					m := s.open(t)
					m.framing = kind
					render(m, 140, 40)
					what := kind.String() + " / " + s.name + " + " + k
					pressSafely(t, m, k, what)
					checkFrame(t, m, 140, 40, what)
					checkFrame(t, m, 100, 30, what)
					checkFrame(t, m, 40, 12, what)
					pressSafely(t, m, "esc", what+" + esc")
					checkFrame(t, m, 80, 24, what+" + esc")
				}
			})
		}
	}
}
