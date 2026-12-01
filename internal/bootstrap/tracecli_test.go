package bootstrap

import (
	"bytes"
	"strings"
	"testing"

	"github.com/ghiloufibg/huginn/internal/adapters/driving/cli"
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
