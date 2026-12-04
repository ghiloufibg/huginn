package tui

import (
	"fmt"
	"strings"
	"time"

	"github.com/ghiloufibg/huginn/internal/core/domain"
)

// count adds (delta 1) or removes (delta -1) a view row from the level
// counts. Context rows are only shown around matches and are not counted.
func (l *logsScreen) count(r viewRow, delta int) {
	if !r.context && int(r.level) < len(l.levels) {
		l.levels[r.level] += delta
	}
}

// levelCounts summarizes the view's errors and warnings for the status
// bar, colored so problems stand out without scrolling (> and < jump to
// them). Empty when there are none.
func (l *logsScreen) levelCounts(m *Model) string {
	t := &m.opts.Theme
	var parts []string
	if n := l.levels[domain.LevelError]; n > 0 {
		parts = append(parts, t.Bad.Inherit(l.bar(m)).Render(plural(n, "error")))
	}
	if n := l.levels[domain.LevelWarn]; n > 0 {
		parts = append(parts, t.Warn.Inherit(l.bar(m)).Render(plural(n, "warning")))
	}
	out := ""
	for i, p := range parts {
		if i > 0 {
			out += l.bar(m).Render(" · ")
		}
		out += p
	}
	return out
}

// rateMeter measures live lines per second over the last few seconds.
type rateMeter struct {
	samples []rateSample
}

type rateSample struct {
	at time.Time
	n  int
}

// rateWindow is the span the rate is averaged over.
const rateWindow = 5 * time.Second

func (r *rateMeter) add(now time.Time, n int) {
	r.samples = append(r.samples, rateSample{now, n})
	r.prune(now)
}

func (r *rateMeter) prune(now time.Time) {
	i := 0
	for i < len(r.samples) && now.Sub(r.samples[i].at) > rateWindow {
		i++
	}
	r.samples = r.samples[i:]
}

// perSecond is the average rate over the window ending at now.
func (r *rateMeter) perSecond(now time.Time) float64 {
	r.prune(now)
	total := 0
	for _, s := range r.samples {
		total += s.n
	}
	return float64(total) / rateWindow.Seconds()
}

// label formats the rate for the LIVE chip: "42/s", "0.4/s", or "" when
// nothing arrived during the window.
func (r *rateMeter) label(now time.Time) string {
	switch v := r.perSecond(now); {
	case v <= 0:
		return ""
	case v < 10:
		return fmt.Sprintf("%.1f/s", v)
	default:
		return fmt.Sprintf("%.0f/s", v)
	}
}

// pulse keeps the live lines and errors of the last seconds, one bucket a
// second, for the activity sparkline of the status bar: a burst of errors
// shows as a red spike the moment it arrives. Skipped lines are not
// counted: their time is unknown.
type pulse struct {
	sec         [pulseSeconds]int64 // the second each bucket counts
	lines, errs [pulseSeconds]int
}

// pulseSeconds is the span of the sparkline, one cell a second.
const pulseSeconds = 20

// add counts a line written at at; now is when it arrived. A line is
// counted in the second it was written, so the history read when the
// view opens draws the last seconds as they were instead of one spike;
// lines older than the sparkline, or dated later than now, are left out.
func (p *pulse) add(now, at time.Time, isErr bool) {
	s := at.Unix()
	if s > now.Unix() || now.Unix()-s >= pulseSeconds {
		return
	}
	i := int(s % pulseSeconds)
	if p.sec[i] != s {
		p.sec[i], p.lines[i], p.errs[i] = s, 0, 0
	}
	p.lines[i]++
	if isErr {
		p.errs[i]++
	}
}

// sparkLevels are the bar heights, lowest first.
var sparkLevels = []rune("▁▂▃▄▅▆▇█")

// render draws the last pulseSeconds seconds ending at now, oldest first:
// each cell's height is its lines against the busiest second, errors in
// errInk. Empty when nothing arrived.
func (p *pulse) render(now time.Time, lineInk, errInk, idleInk ink) string {
	var lines, errs [pulseSeconds]int
	peak := 0
	for k := range pulseSeconds {
		s := now.Unix() - int64(pulseSeconds-1-k)
		if i := int(s % pulseSeconds); p.sec[i] == s {
			lines[k], errs[k] = p.lines[i], p.errs[i]
			peak = max(peak, lines[k])
		}
	}
	if peak == 0 {
		return ""
	}
	var b strings.Builder
	for k := range pulseSeconds {
		if lines[k] == 0 {
			b.WriteString(idleInk.paint("▁"))
			continue
		}
		h := string(sparkLevels[min((lines[k]*len(sparkLevels)-1)/peak, len(sparkLevels)-1)])
		if errs[k] > 0 {
			b.WriteString(errInk.paint(h))
		} else {
			b.WriteString(lineInk.paint(h))
		}
	}
	return b.String()
}
