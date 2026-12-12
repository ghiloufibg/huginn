package tui

import (
	"slices"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

func TestTableLayoutFillColumn(t *testing.T) {
	tb := &table{cols: []column{
		{title: "REPO", width: 8, flex: true},
		{title: "PODS", width: 5},
		{title: "AGE", width: 4, drop: 2},
		{title: "WHY", width: 10, fill: true, drop: 1},
	}}
	sum := func(w []int) int {
		n, shown := 1, 0
		for _, x := range w {
			if x > 0 {
				n += x
				shown++
			}
		}
		return n + colGap*(shown-1)
	}
	cases := []struct {
		total, content int
		want           []int
	}{
		{total: 80, content: 12, want: []int{12, 5, 4, 80 - 1 - 12 - 5 - 4 - 3*colGap}}, // REPO capped, WHY fills
		{total: 30, content: 12, want: []int{12, 5, 4, 0}},                              // WHY dropped first
		{total: 17, content: 12}, // then AGE
	}
	for _, c := range cases {
		got := tb.layout(c.total, c.content)
		if c.total >= 30 && sum(got) != c.total && got[3] > 0 {
			t.Errorf("total %d: layout %v uses %d cells", c.total, got, sum(got))
		}
		if c.total == 17 {
			if got[2] != 0 || got[3] != 0 {
				t.Errorf("total 17: AGE and WHY should be dropped, got %v", got)
			}
			continue
		}
		if !slices.Equal(got, c.want) {
			t.Errorf("total %d: layout %v, want %v", c.total, got, c.want)
		}
	}
}

func TestStatusGroupsOnlyWhenTheyFit(t *testing.T) {
	m, _ := newTestModel(t, 1, "")
	snapshot(m, mockupSnapshot("rec"))
	has := func(out string) bool {
		return strings.Contains(out, " FAILING 3") && strings.Contains(out, " HEALTHY 7")
	}
	if out := render(m, 80, 24); !has(out) || !strings.Contains(out, "legacy-cron") {
		t.Fatalf("groups expected when every row fits:\n%s", out)
	}
	if out := render(m, 80, 20); has(out) {
		t.Fatalf("groups must never cost a row:\n%s", out)
	}
	if out := render(m, 160, 30); has(out) || !strings.Contains(out, " catalog-indexer ──") {
		t.Fatalf("groups must not hide the preview:\n%s", out)
	}
	if out := render(m, 160, 50); !has(out) || !strings.Contains(out, " catalog-indexer ──") {
		t.Fatalf("groups and preview expected on a tall terminal:\n%s", out)
	}
	press(m, "s") // sort by name
	if out := render(m, 80, 24); has(out) {
		t.Fatalf("groups only when sorted by status:\n%s", out)
	}
}

func TestTextWidthMatchesANSI(t *testing.T) {
	for _, s := range []string{"", "plain", "\x1b[1;31mred\x1b[0m text", "\x1b]8;;http://x\x1b\\link\x1b]8;;\x1b\\", "héllo wörld", "日本語", "tab\tstop", "\x1b[38;2;10;20;30mrgb\x1b[m"} {
		if got, want := textWidth(s), ansi.StringWidth(s); got != want {
			t.Errorf("%q: %d, want %d", s, got, want)
		}
	}
}

// D-095: a table's head is a band across the whole width, whatever the sort, and every title and cell starts at
// its column's first cell.
func TestTableHeadIsABandAndCellsStartTheirColumn(t *testing.T) {
	th, err := NewTheme("dark", false)
	if err != nil {
		t.Fatal(err)
	}
	tbl := table{cols: []column{{title: "NAME", width: 6}, {title: "PODS", width: 6}, {title: "AGE", width: 4}}}
	rows := [][]cell{{{text: "api"}, {text: "3/3"}, {text: "2d"}}, {{text: "worker"}, {text: "10/10"}, {text: "31d"}}}
	get := func(i int) []cell { return rows[i] }
	for _, sorted := range []int{0, 1, 2} {
		tbl.sorted = sorted
		out := tbl.render(len(rows), get, 0, 30, 4, &th)
		lines := strings.Split(out, "\n")
		if w := textWidth(lines[0]); w != 30 {
			t.Fatalf("sorted %d: the head is %d cells, want the whole width 30", sorted, w)
		}
		if strings.Count(lines[0], "\x1b[") == 0 || !strings.Contains(lines[0], "48;5;238") {
			t.Fatalf("sorted %d: the head has no band: %q", sorted, lines[0])
		}
		plain := ansi.Strip(out)
		head, row := strings.Split(plain, "\n")[0], strings.Split(plain, "\n")[2]
		col := func(line, s string) int { return ansi.StringWidth(line[:strings.Index(line, s)]) }
		if col(head, "PODS") != col(row, "10/10") || col(head, "AGE") != col(row, "31d") {
			t.Fatalf("sorted %d: titles and cells do not start their columns:\n%s", sorted, plain)
		}
	}
}
