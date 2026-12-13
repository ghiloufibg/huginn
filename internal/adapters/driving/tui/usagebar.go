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
	barNone  = ' ' // the rest of a bar without a limit: no track, so the end reads
	// barPctWidth is the width of the number after a bar: "100%", "no lim".
	barPctWidth = 6
	// barCacheMax bounds the drawn bars kept (a screen shows about a hundred).
	barCacheMax = 2048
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

// barKind is the colour of a bar's fill.
type barKind uint8

const (
	barOK barKind = iota
	barWarn
	barCrit
	barDim
)

// barDraw is a bar before its colours: the cells, how many hold fill, the
// colour of the fill and the number after the bar.
type barDraw struct {
	cells  []rune
	filled int
	kind   barKind
	text   string
}

// plain is the bar as text, without styles (what the selected row shows).
func (d barDraw) plain() string {
	return string(d.cells) + " " + fmt.Sprintf("%*s", barPctWidth, d.text)
}

// drawBar lays spec out in width cells. A bar always has the same visible
// width: width cells, a space and the number right-aligned on barPctWidth.
func drawBar(th domain.Thresholds, spec barSpec, width int) barDraw {
	width = max(width, 3)
	d := barDraw{cells: make([]rune, width), text: "—"}
	for i := range d.cells {
		d.cells[i] = barEmpty
	}
	switch {
	case !spec.Reporting:
		// An empty bar and a dash: nothing was measured.
	case spec.Limit > 0:
		d.filled = drawFill(d.cells, math.Min(float64(spec.Use)/float64(spec.Limit), 1))
		p, _ := domain.Pct(spec.Use, spec.Limit)
		d.text = fmt.Sprintf("%.0f%%", p)
		if !spec.Plain {
			switch th.Severity(p) {
			case domain.SeverityCrit:
				d.kind = barCrit
			case domain.SeverityWarn:
				d.kind = barWarn
			}
		}
		if spec.Request > 0 {
			tick := min(int(math.Round(float64(spec.Request)/float64(spec.Limit)*float64(width))), width) - 1
			d.cells[max(tick, 0)] = barTick
		}
	default:
		// No limit: there is no cap to scale to. The bar is dim, scaled to the
		// request when there is one, and ends open.
		for i := range d.cells {
			d.cells[i] = barNone
		}
		d.cells[width-1] = barOpen
		d.kind, d.text = barDim, "" // blank: an empty figure says there is no limit
		if spec.Request > 0 {
			d.filled = drawFill(d.cells[:width-1], math.Min(float64(spec.Use)/float64(spec.Request), 1))
		}
	}
	return d
}

// bar draws spec in width cells and returns the same bar without styles and
// styled.
func bar(t *Theme, th domain.Thresholds, spec barSpec, width int) (plain, styled string) {
	d := drawBar(th, spec, width)
	return d.plain(), d.styled(t)
}

// barCache keeps the styled bars drawn: a frame draws the same visible rows
// again and again (every key press, every tick), while a bar changes only
// with a snapshot. Styling is the costly part of drawing one.
type barCache map[barKey]string

type barKey struct {
	plain string
	kind  barKind
	theme string
}

// bar is the cached bar() of the usage screen.
func (c *barCache) bar(t *Theme, th domain.Thresholds, spec barSpec, width int) (plain, styled string) {
	d := drawBar(th, spec, width)
	plain = d.plain()
	k := barKey{plain, d.kind, t.Name}
	if s, ok := (*c)[k]; ok {
		return plain, s
	}
	if *c == nil || len(*c) >= barCacheMax {
		*c = barCache{}
	}
	styled = d.styled(t)
	(*c)[k] = styled
	return plain, styled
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

// fillStyle is the style of the fill of kind k.
func (t *Theme) fillStyle(k barKind) lipgloss.Style {
	switch k {
	case barWarn:
		return t.Warn
	case barCrit:
		return t.Bad
	case barDim:
		return t.Dim
	}
	return t.Ok
}

// styled draws the bar with its colours: the cells come in runs of one
// style (a fill, then the rest), one Render per run, not per cell.
func (d barDraw) styled(t *Theme) string {
	fill := t.fillStyle(d.kind)
	num := fmt.Sprintf("%*s", barPctWidth, d.text)
	var b strings.Builder
	runStart, runFill := 0, d.filled > 0
	flush := func(end int) {
		if end <= runStart {
			return
		}
		st := t.Dim
		if runFill {
			st = fill
		}
		b.WriteString(st.Render(string(d.cells[runStart:end])))
		runStart = end
	}
	for i, r := range d.cells {
		inFill := i < d.filled && r != barEmpty && r != barOpen
		if inFill != runFill {
			flush(i)
			runFill = inFill
		}
	}
	flush(len(d.cells))
	numStyle := t.Dim
	if d.filled > 0 && fill.GetBold() {
		numStyle = fill
	}
	b.WriteString(" " + numStyle.Render(num))
	return b.String()
}
