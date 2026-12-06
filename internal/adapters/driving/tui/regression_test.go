package tui

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/ghiloufibg/huginn/internal/core/domain"
	"github.com/ghiloufibg/huginn/internal/core/ports"
)

// Non-regression nets over the whole TUI: every key on every screen, and
// long random walks. They check what must hold whatever the keys do: no
// panic, and a frame that fills the terminal exactly.

// TestKeyMsgMatchesTheKeymap guards the test helper the other tests press
// keys with: a key name it did not know used to arrive as its first letter
// ("pgup" as "p"), so a test could press the wrong key and still pass.
func TestKeyMsgMatchesTheKeymap(t *testing.T) {
	for _, k := range allKeys() {
		if got := keyMsg(k).String(); got != k {
			t.Errorf("keyMsg(%q).String() = %q", k, got)
		}
	}
}

// allKeys are every key of the default keymap, sorted.
func allKeys() []string {
	var out []string
	for _, ks := range defaultKeys {
		for _, k := range ks {
			if !slices.Contains(out, k) {
				out = append(out, k)
			}
		}
	}
	slices.Sort(out)
	return out
}

// checkFrame fails t when the frame at w×h does not fill the terminal
// exactly.
func checkFrame(t *testing.T, m *Model, w, h int, what string) {
	t.Helper()
	out := render(m, w, h)
	lines := strings.Split(out, "\n")
	if len(lines) != h {
		t.Fatalf("%s at %dx%d: %d lines\n%s", what, w, h, len(lines), out)
	}
	for i, l := range lines {
		if lw := ansi.StringWidth(l); lw > w {
			t.Fatalf("%s at %dx%d: line %d is %d cells wide: %q", what, w, h, i, lw, l)
		}
	}
}

// pressSafely presses a key and turns a panic into a test failure naming
// the key and what led to it.
func pressSafely(t *testing.T, m *Model, key, what string) {
	t.Helper()
	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("%s: key %q panicked: %v", what, key, r)
		}
	}()
	press(m, key)
}

// TestEveryKeyOnEveryScreen presses each key of the keymap, then esc, on
// a fresh copy of every screen of the layout table, and draws the frame
// after each, wide and narrow.
func TestEveryKeyOnEveryScreen(t *testing.T) {
	if testing.Short() {
		t.Skip("long: every key on every screen")
	}
	keys := allKeys()
	// Commands are abandoned sooner: the sweep checks frames, not results.
	// The screens run in parallel; the wait is restored once all are done.
	wait := runWait
	runWait = 2 * time.Millisecond
	t.Cleanup(func() { runWait = wait })
	for _, s := range layoutScreens {
		t.Run(s.name, func(t *testing.T) {
			t.Parallel()
			for _, k := range keys {
				if k == "q" || k == "ctrl+c" {
					continue // quits: nothing to draw after
				}
				m := s.open(t)
				render(m, 120, 30)
				what := s.name + " + " + k
				pressSafely(t, m, k, what)
				checkFrame(t, m, 120, 30, what)
				checkFrame(t, m, 40, 10, what)
				pressSafely(t, m, "esc", what+" + esc")
				checkFrame(t, m, 80, 24, what+" + esc")
			}
		})
	}
}

// walkKeys are the keys of the random walks: the keymap, letters typed in
// prompts, and esc and enter more often, to come back and go deeper.
func walkKeys() []string {
	keys := slices.DeleteFunc(allKeys(), func(k string) bool { return k == "q" || k == "ctrl+c" })
	return append(keys, "esc", "esc", "esc", "enter", "enter", "j", "k", "a", "x", "1", "backspace")
}

// walk presses n random keys from start, with the batches the screens wait
// for and a terminal resized now and then, and checks the frame after each
// key. A failure names the seed and the keys that led to it.
func walk(t *testing.T, seed uint64, n int, start func(t *testing.T) *Model) {
	t.Helper()
	r := rand.New(rand.NewPCG(seed, 0x6875_6769_6e6e))
	keys := walkKeys()
	sizes := [][2]int{{120, 30}, {80, 24}, {200, 50}, {40, 10}, {30, 8}}
	m := start(t)
	size := sizes[0]
	var path []string
	for i := range n {
		k := keys[r.IntN(len(keys))]
		path = append(path, k)
		what := fmt.Sprintf("seed %d after %s", seed, strings.Join(path[max(len(path)-25, 0):], " "))
		pressSafely(t, m, k, what)
		switch r.IntN(20) {
		case 0:
			size = sizes[r.IntN(len(sizes))]
		case 1: // a live batch for the logs screen under the others, if any
			for _, sc := range m.stack {
				if l, ok := sc.(*logsScreen); ok && l.corr == nil {
					feed(m, l, liveBatch(i))
				}
			}
		}
		checkFrame(t, m, size[0], size[1], what)
	}
}

// liveBatch is a few new lines: an exchange, an error, a payload.
func liveBatch(i int) ports.LogBatch {
	b := requestBatch()
	for j := range b.Entries {
		b.Entries[j].Time = b.Entries[j].Time.Add(time.Duration(i) * time.Second)
		if b.Entries[j].Exchange != nil {
			p := *b.Entries[j].Exchange
			p.Key += fmt.Sprint(i)
			b.Entries[j].Exchange = &p
		}
		b.Entries[j].TraceID += fmt.Sprint(i % 3)
	}
	b.Entries = append(b.Entries, payloadEntry())
	return b
}

// TestRandomWalks are long random key sequences from the screens that hold
// the most state. Seeds are fixed: a failure is reproduced by its seed.
func TestRandomWalks(t *testing.T) {
	n := 600
	if testing.Short() {
		n = 100
	}
	wait := runWait
	runWait = 2 * time.Millisecond // frames are checked, not command results
	t.Cleanup(func() { runWait = wait })
	starts := map[string]func(t *testing.T) *Model{
		"services":     services(1, "rec"),
		"logs":         onLogs(liveBatch(0)),
		"request tree": onTrace("4bf92f35", requestBatch(), "h"),
		"kafka":        kafka(true),
		"usage": func(t *testing.T) *Model {
			m, s, _ := openUsage(t, "")
			feedUsage(m, s, bigUsageSnapshot(12, 3, 0))
			return m
		},
	}
	for _, name := range []string{"services", "logs", "request tree", "kafka", "usage"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			for seed := range uint64(3) {
				walk(t, seed, n, starts[name])
			}
		})
	}
}

// TestRequestTreeKeysFasterThanFrames: keys handled before the next frame
// act on the tree as it is, not on the rows of the last frame (h, G, k,
// enter typed at once used to do nothing after h).
func TestRequestTreeKeysFasterThanFrames(t *testing.T) {
	m, l := openLogs(t)
	feed(m, l, requestBatch())
	render(m, 140, 24)
	cursorOnTrace(t, l, "4bf92f35")
	press(m, "h", "G", "k", "enter") // no frame in between
	z, ok := m.top().(*zoomScreen)
	if !ok {
		t.Fatalf("top %T, want the zoom of the error line", m.top())
	}
	if e, _ := z.entry(); e == nil || e.Level != domain.LevelError {
		t.Fatalf("zoomed on %+v", e)
	}
	press(m, "esc", "j", "j", "enter") // open the vault call, then draw
	if out := ansi.Strip(render(m, 140, 24)); !strings.Contains(out, "→ request") {
		t.Fatalf("the call opened by keys before a frame:\n%s", out)
	}
}
