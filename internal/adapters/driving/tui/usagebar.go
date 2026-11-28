package tui

import (
	"fmt"
	"math"
	"strings"

	"charm.land/lipgloss/v2"

	"github.com/ghiloufibg/huginn/internal/core/domain"
)

// The bars of the usage screen's graphic view. A bar is scaled to the limit,
// the cap that kills or throttles a pod; a tick marks the request, what was
// reserved. The fill is the use. Every bar is followed by its number, so
// colour only reinforces what is printed.
const (
	barFull  = '█'
	barEmpty = '░'
	barTick  = '│'
	barOpen  = '▸' // the end of a bar without a limit
	// barPctWidth is the width of the number after a bar: "100%", "no lim".
	barPctWidth = 6
)

var barEighths = [...]rune{' ', '▏', '▎', '▍', '▌', '▋', '▊', '▉'}

// barSpec is what one bar draws. Request and Limit are in the unit of Use
// (millicores or bytes); a field that is not set is zero.
type barSpec struct {
	Use, Request, Limit int64
	// Reporting is false when no sample backs the numbers.
	Reporting bool
	// Plain draws the fill without a severity colour (a bar against a
	// request: 95% of a request is not a warning).
	Plain bool
}

// bar draws spec in width cells and returns the same bar without styles
// (what the selected row shows) and styled, and the number that follows it.
// A bar always has the same visible width: width cells, a space and the
// number right-aligned on barPctWidth cells.
func bar(t *Theme, th domain.Thresholds, spec barSpec, width int) (plain, styled string) {
	width = max(width, 3)
	cells := make([]rune, width)
	for i := range cells {
		cells[i] = barEmpty
	}
	fillStyle := t.Ok
	fillCells, text := 0, "—"
	switch {
	case !spec.Reporting:
		// An empty bar and a dash: nothing was measured.
	case spec.Limit > 0:
		frac := math.Min(float64(spec.Use)/float64(spec.Limit), 1)
		fillCells = drawFill(cells, frac)
		p, _ := domain.Pct(spec.Use, spec.Limit)
		text = fmt.Sprintf("%.0f%%", p)
		if !spec.Plain {
			fillStyle = sevStyle(t, th, p)
			if th.Severity(p) == domain.SeverityOK {
				fillStyle = t.Ok
			}
		}
		if spec.Request > 0 {
			tick := min(int(math.Round(float64(spec.Request)/float64(spec.Limit)*float64(width))), width) - 1
			cells[max(tick, 0)] = barTick
		}
	default:
		// No limit: there is no cap to scale to. The bar is dim, scaled to the
		// request when there is one, and ends open.
		cells[width-1] = barOpen
		fillStyle, text = t.Dim, "no lim"
		if spec.Request > 0 {
			drawFill(cells[:width-1], math.Min(float64(spec.Use)/float64(spec.Request), 1))
		}
	}
	return composeBar(t, cells, fillCells, fillStyle, text, width)
}

// drawFill paints frac of cells with blocks, in eighths of a cell, and
// returns how many cells hold some fill.
func drawFill(cells []rune, frac float64) int {
	eighths := int(math.Round(frac * float64(len(cells)*8)))
	n := 0
	for i := range cells {
		switch left := eighths - i*8; {
		case left >= 8:
			cells[i], n = barFull, i+1
		case left > 0:
			cells[i], n = barEighths[left], i+1
		}
	}
	return n
}

func composeBar(t *Theme, cells []rune, filled int, fill lipgloss.Style, text string, width int) (plain, styled string) {
	plain = string(cells) + " " + fmt.Sprintf("%*s", barPctWidth, text)
	var b strings.Builder
	for i, r := range cells {
		switch {
		case r == barTick && i < filled:
			b.WriteString(fill.Render(string(r)))
		case r == barTick, r == barEmpty, r == barOpen:
			b.WriteString(t.Dim.Render(string(r)))
		case i < filled:
			b.WriteString(fill.Render(string(r)))
		default:
			b.WriteString(t.Dim.Render(string(r)))
		}
	}
	numStyle := t.Dim
	if filled > 0 && fill.GetBold() {
		numStyle = fill
	}
	b.WriteString(" " + numStyle.Render(fmt.Sprintf("%*s", barPctWidth, text)))
	return plain, b.String()
}
