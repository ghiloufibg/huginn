package tui

import (
	"fmt"
	"strings"
	"testing"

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
