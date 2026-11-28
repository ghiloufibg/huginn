package tui

import (
	"fmt"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/ghiloufibg/huginn/internal/core/domain"
)

func TestBarShapes(t *testing.T) {
	th := domain.Thresholds{Warn: 80, Crit: 95}
	theme := &Theme{}
	for name, tt := range map[string]struct {
		spec       barSpec
		cells, num string
	}{
		"half of the limit, request at the middle": {barSpec{Use: 50, Request: 50, Limit: 100, Reporting: true}, "███│░░░░", "50%"},
		"empty":                       {barSpec{Use: 0, Limit: 100, Reporting: true}, "░░░░░░░░", "0%"},
		"over the request":            {barSpec{Use: 75, Request: 25, Limit: 100, Reporting: true}, "█│████░░", "75%"},
		"at the limit":                {barSpec{Use: 100, Request: 100, Limit: 100, Reporting: true}, "███████│", "100%"},
		"beyond the limit stays full": {barSpec{Use: 150, Limit: 100, Reporting: true}, "████████", "150%"},
		"partial block":               {barSpec{Use: 5, Limit: 100, Reporting: true}, "▍░░░░░░░", "5%"},
		"no limit, a request":         {barSpec{Use: 50, Request: 100, Reporting: true}, "███▌░░░▸", "no lim"},
		"no limit, no request":        {barSpec{Use: 50, Reporting: true}, "░░░░░░░▸", "no lim"},
		"no sample":                   {barSpec{Use: 0, Limit: 100, Reporting: false}, "░░░░░░░░", "—"},
	} {
		want := tt.cells + " " + fmt.Sprintf("%*s", barPctWidth, tt.num)
		plain, styled := bar(theme, th, tt.spec, 8)
		if plain != want {
			t.Errorf("%s:\n got %q\nwant %q", name, plain, want)
		}
		if textWidth(plain) != 8+1+barPctWidth || textWidth(styled) != textWidth(plain) {
			t.Errorf("%s: widths plain %d, styled %d", name, textWidth(plain), textWidth(styled))
		}
		if strings.Contains(plain, "\x1b") {
			t.Errorf("%s: the plain bar has escapes", name)
		}
	}
}

// A styled bar is its plain bar with colours: stripped of them it is the same
// text, in every state.
func TestBarStyledIsThePlainBarWithColours(t *testing.T) {
	th := domain.Thresholds{Warn: 80, Crit: 95}
	theme := darkTheme(t)
	for _, spec := range []barSpec{
		{Use: 50, Request: 50, Limit: 100, Reporting: true},
		{Use: 85, Request: 50, Limit: 100, Reporting: true},
		{Use: 99, Request: 100, Limit: 100, Reporting: true},
		{Use: 5, Limit: 100, Reporting: true},
		{Use: 50, Request: 100, Reporting: true},
		{Use: 50, Reporting: true},
		{Limit: 100},
		{Use: 150, Limit: 100, Reporting: true},
	} {
		plain, styled := bar(&theme, th, spec, usageBarWidth)
		if got := ansi.Strip(styled); got != plain {
			t.Errorf("%+v: stripped %q, plain %q", spec, got, plain)
		}
	}
}

// The cache answers the same bar twice, and never grows past its bound.
func TestBarCacheIsBounded(t *testing.T) {
	th := domain.Thresholds{Warn: 80, Crit: 95}
	theme := darkTheme(t)
	var c barCache
	spec := barSpec{Use: 70, Request: 50, Limit: 100, Reporting: true}
	p1, s1 := c.bar(&theme, th, spec, usageBarWidth)
	p2, s2 := c.bar(&theme, th, spec, usageBarWidth)
	if p1 != p2 || s1 != s2 || len(c) != 1 {
		t.Errorf("same bar twice: %d entries", len(c))
	}
	for i := range 3 * barCacheMax {
		c.bar(&theme, th, barSpec{Use: int64(i), Limit: int64(3 * barCacheMax), Reporting: true}, usageBarWidth)
		if len(c) > barCacheMax {
			t.Fatalf("after %d bars the cache holds %d, bound %d", i+1, len(c), barCacheMax)
		}
	}
}

func darkTheme(t testing.TB) Theme {
	t.Helper()
	th, err := NewTheme("dark", false)
	if err != nil {
		t.Fatal(err)
	}
	return th
}
