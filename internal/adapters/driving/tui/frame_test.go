package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

func TestParseFrame(t *testing.T) {
	for in, want := range map[string]frameKind{"": frameClassic, "classic": frameClassic, "dense": frameDense} {
		if got, err := ParseFrame(in); err != nil || got != want {
			t.Errorf("ParseFrame(%q) = %v, %v; want %v", in, got, err, want)
		}
		if want.String() == "" {
			t.Errorf("%v has no name", want)
		}
	}
	if _, err := ParseFrame("k9s"); err == nil {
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
	for _, kind := range []frameKind{frameClassic, frameDense} {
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
