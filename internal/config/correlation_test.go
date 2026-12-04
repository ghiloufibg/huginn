package config

import (
	"reflect"
	"testing"
)

func TestCorrelationDefaults(t *testing.T) {
	c, msg := load(t, valid())
	if msg != "" {
		t.Fatal(msg)
	}
	got := c.Huginn.Correlation
	want := Correlation{DefaultWindow: "1h", MaxParallel: 16, MaxLinesPerContainer: 200000, ConfirmAboveContainers: 20}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("defaults = %+v, want %+v", got, want)
	}
}

func TestCorrelationValues(t *testing.T) {
	fsys := valid()
	fsys["huginn.yaml"].Data = []byte("version: 1\ndefault_env: rec\ncorrelation:\n  default_window: 30m\n  max_parallel: 4\n  max_lines_per_container: 5000\n  confirm_above_containers: 3\n  id_fields: [correlationId, X-Correlation-ID]\n  id_pattern: '[0-9a-f]{32}'\n")
	c, msg := load(t, fsys)
	if msg != "" {
		t.Fatal(msg)
	}
	want := Correlation{
		DefaultWindow: "30m", MaxParallel: 4, MaxLinesPerContainer: 5000, ConfirmAboveContainers: 3,
		IDFields: []string{"correlationId", "X-Correlation-ID"}, IDPattern: "[0-9a-f]{32}",
	}
	if !reflect.DeepEqual(c.Huginn.Correlation, want) {
		t.Fatalf("correlation = %+v, want %+v", c.Huginn.Correlation, want)
	}
}

func TestCorrelationValidation(t *testing.T) {
	fsys := valid()
	fsys["huginn.yaml"].Data = []byte("version: 1\ndefault_env: rec\ncorrelation:\n  default_window: tail\n  max_parallel: 64\n  max_lines_per_container: 10\n  confirm_above_containers: -1\n")
	_, msg := load(t, fsys)
	wantErrors(t, msg,
		`correlation.default_window: "tail" is not a duration such as 30m or 1h`,
		"correlation.max_parallel: must be between 1 and 32, got 64",
		"correlation.max_lines_per_container: must be at least 1000",
		"correlation.confirm_above_containers: must be at least 1",
	)
	fsys["huginn.yaml"].Data = []byte("version: 1\ndefault_env: rec\ncorrelation:\n  default_window: soon\n")
	_, msg = load(t, fsys)
	wantErrors(t, msg, `correlation.default_window: "soon" is not a duration`)
}

func TestCorrelationIDFieldsValidation(t *testing.T) {
	fsys := valid()
	fsys["huginn.yaml"].Data = []byte("version: 1\ndefault_env: rec\ncorrelation:\n  id_fields: [correlationId, '  ']\n")
	_, msg := load(t, fsys)
	wantErrors(t, msg, "correlation.id_fields: a field name is empty")
	fsys["huginn.yaml"].Data = []byte("version: 1\ndefault_env: rec\ncorrelation:\n  id_pattern: '['\n")
	_, msg = load(t, fsys)
	wantErrors(t, msg, "correlation.id_pattern: invalid id pattern")
	fsys["huginn.yaml"].Data = []byte("version: 1\ndefault_env: rec\ncorrelation:\n  id_fields: [x]\n  id_pattern: 'a*'\n")
	_, msg = load(t, fsys)
	wantErrors(t, msg, "correlation.id_pattern: the id pattern matches an empty value")
}
