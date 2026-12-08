package bootstrap

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/ghiloufibg/huginn/internal/adapters/driving/cli"
	"github.com/ghiloufibg/huginn/internal/adapters/driving/tui"
	"github.com/ghiloufibg/huginn/internal/core/domain"
	"github.com/ghiloufibg/huginn/internal/core/ports"
	"github.com/ghiloufibg/huginn/internal/diag"
)

func traceQuery(id domain.CorrelationID) ports.CorrelationQuery {
	return ports.CorrelationQuery{Env: "rec", ID: id, Window: domain.TimeWindow{Since: 15 * 60e9}}
}

func TestTracePrintsTheRequestInTimeOrderWithItsOrigins(t *testing.T) {
	search, id, found, _ := demoRequest(t)
	var out, errs bytes.Buffer
	if err := traceCorrelation(t.Context(), search, traceQuery(id), traceGuard{above: 1000}, false, false, domain.Redactor{}, false, &out, &errs); err != nil {
		t.Fatal(err, errs.String())
	}
	lines := strings.Split(strings.TrimRight(out.String(), "\n"), "\n")
	if len(lines) < len(found) {
		t.Fatalf("%d lines printed for %d found:\n%s", len(lines), len(found), out.String())
	}
	var prev string
	for _, l := range lines {
		if l[0] != '2' { // a stack line of the entry before
			continue
		}
		fields := strings.Fields(l)
		if len(fields) < 4 || !strings.Contains(fields[1], "/") {
			t.Fatalf("a line is: time namespace/service pod level message, got %q", l)
		}
		if fields[0] < prev {
			t.Fatalf("line out of time order: %q after %q", fields[0], prev)
		}
		prev = fields[0]
	}
}

func TestTraceRawPrintsTheLinesAsReceived(t *testing.T) {
	search, id, found, _ := demoRequest(t)
	var out bytes.Buffer
	if err := traceCorrelation(t.Context(), search, traceQuery(id), traceGuard{above: 1000}, false, true, domain.Redactor{}, false, &out, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(out.String(), "\n"); n != len(found) {
		t.Errorf("%d raw lines for %d found", n, len(found))
	}
	if !strings.Contains(out.String(), id.String()) {
		t.Errorf("a raw line carries the id:\n%s", out.String())
	}
}

func TestTraceAsksForYesInProductionAndOverManyContainers(t *testing.T) {
	search, id, _, _ := demoRequest(t)
	for _, tc := range []struct {
		name string
		g    traceGuard
		yes  bool
		want string
	}{
		{"production", traceGuard{production: true, above: 1000}, false, "a production environment"},
		{"many containers", traceGuard{above: 1}, false, "give --yes"},
		{"production confirmed", traceGuard{production: true, above: 1000}, true, ""},
		{"many containers confirmed", traceGuard{above: 1}, true, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var out bytes.Buffer
			err := traceCorrelation(t.Context(), search, traceQuery(id), tc.g, tc.yes, false, domain.Redactor{}, false, &out, &bytes.Buffer{})
			switch {
			case tc.want == "" && err != nil:
				t.Fatal(err)
			case tc.want != "" && (err == nil || !strings.Contains(err.Error(), tc.want)):
				t.Fatalf("err = %v, want %q", err, tc.want)
			case tc.want != "" && out.Len() > 0:
				t.Errorf("a refused search printed %q", out.String())
			}
		})
	}
}

func TestTraceWithoutAnyLineIsAnError(t *testing.T) {
	search, _, _, _ := demoRequest(t)
	id, _ := domain.ParseCorrelationID("00000000-0000-4000-8000-0000000000ff")
	err := traceCorrelation(t.Context(), search, traceQuery(id), traceGuard{above: 1000}, false, false, domain.Redactor{}, false, &bytes.Buffer{}, &bytes.Buffer{})
	if err == nil || !strings.Contains(err.Error(), "no line carries the id") {
		t.Fatalf("err = %v", err)
	}
}

func TestTraceRunBuildsTheSearchFromTheFolder(t *testing.T) {
	run := func(o cli.TraceOptions) error {
		o.Demo = true
		return traceRun(t.Context(), o, noFiles(), diag.Discard(), &bytes.Buffer{}, &bytes.Buffer{}, false)
	}
	const unknown = "00000000-0000-4000-8000-0000000000ff"
	if err := run(cli.TraceOptions{ID: unknown, Since: "10m"}); err == nil || !strings.Contains(err.Error(), "give --yes") {
		t.Errorf("the demo has more containers than correlation.confirm_above_containers: %v", err)
	}
	if err := run(cli.TraceOptions{ID: unknown, Since: "10m", Yes: true}); err == nil || !strings.Contains(err.Error(), "no line carries the id") {
		t.Errorf("an unknown id on the demo cluster: %v", err)
	}
	for name, o := range map[string]cli.TraceOptions{
		"short id":          {ID: "abc"},
		"bad window":        {ID: unknown, Since: "soon", Yes: true},
		"bad containers":    {ID: unknown, Yes: true, Options: cli.Options{Containers: "some"}},
		"foreign env":       {ID: unknown, Options: cli.Options{EnvFlag: "nowhere"}},
		"foreign namespace": {ID: unknown, Yes: true, Namespaces: []string{"kube-system"}},
	} {
		if err := run(o); err == nil {
			t.Errorf("%s: want an error", name)
		}
	}
}

// partialSearch is a search over the demo cluster that says, in its first batch, that one container could not be read.
type partialSearch struct{ ports.CorrelationSearch }

func (p partialSearch) Open(ctx context.Context, plan ports.CorrelationPlan) (<-chan ports.CorrelationBatch, error) {
	in, err := p.CorrelationSearch.Open(ctx, plan)
	if err != nil {
		return nil, err
	}
	out := make(chan ports.CorrelationBatch)
	go func() {
		defer close(out)
		first := true
		for b := range in {
			if first {
				first = false
				b.Notices = append(b.Notices, ports.LogNotice{Text: "ns-x/pod-1/app not read: forbidden", Unread: true, Name: "ns-x/pod-1/app"})
			}
			out <- b
		}
	}()
	return out, nil
}

// M25 F-10: the lines that were found are printed, and a container that could not be read makes the exit code say so.
func TestTraceWithAnUnreadableContainerPrintsWhatItFoundAndIsPartial(t *testing.T) {
	search, id, found, _ := demoRequest(t)
	var out, errs bytes.Buffer
	err := traceCorrelation(t.Context(), partialSearch{search}, traceQuery(id), traceGuard{above: 1000}, false, true, domain.Redactor{}, false, &out, &errs)
	var pe *PartialError
	if !errors.As(err, &pe) {
		t.Fatalf("err = %v, want a PartialError", err)
	}
	if pe.Unread != 1 || pe.Lines != len(found) || n(out.String()) != len(found) {
		t.Errorf("the found lines are all printed: %+v, %d printed for %d found", pe, n(out.String()), len(found))
	}
	if !strings.Contains(errs.String(), "ns-x/pod-1/app not read") {
		t.Errorf("the container is named on stderr: %q", errs.String())
	}
	if got := exitCode(err); got != ExitPartial {
		t.Errorf("exit code %d, want %d", got, ExitPartial)
	}
	if !strings.Contains(err.Error(), "1 of") || !strings.Contains(err.Error(), "see the notices above") {
		t.Errorf("the message counts the containers and points to the notices: %v", err)
	}
}

func n(s string) int { return strings.Count(s, "\n") }

func TestExitCodes(t *testing.T) {
	for _, tc := range []struct {
		err  error
		want int
	}{
		{errors.New("a bad argument"), ExitError},
		{&PartialError{Unread: 2, Total: 5, Lines: 3}, ExitPartial},
		{&PartialError{Unread: 2, Total: 5}, ExitPartial},
		{fmt.Errorf("wrapped: %w", &PartialError{Unread: 1, Total: 2}), ExitPartial},
		{tui.ErrNoTerminal, ExitConfig},
	} {
		if got := exitCode(tc.err); got != tc.want {
			t.Errorf("exitCode(%v) = %d, want %d", tc.err, got, tc.want)
		}
	}
}
