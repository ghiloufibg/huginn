package domain

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestStripSecretValues(t *testing.T) {
	var f map[string]any
	// "c3VwZXItc2VjcmV0" is 12 bytes; "YQ==" is 1 byte.
	if err := json.Unmarshal([]byte(`{"apiVersion":"v1","kind":"Secret","metadata":{"name":"s","managedFields":[{"manager":"x"}],
	"annotations":{"kubectl.kubernetes.io/last-applied-configuration":"{\"data\":{\"p\":\"c3VwZXI=\"}}","keep":"me"}},
	"data":{"password":"c3VwZXItc2VjcmV0","k":"YQ=="},"stringData":{"plain":"hunter2"}}`), &f); err != nil {
		t.Fatal(err)
	}
	StripSensitive(ResourceKind{Version: "v1", Kind: "Secret", Name: "secrets"}, f)
	out := RenderYAML(f)
	for _, leak := range []string{"c3VwZXI", "YQ==", "hunter2", "managedFields", "last-applied"} {
		if strings.Contains(out, leak) {
			t.Errorf("%q is still there:\n%s", leak, out)
		}
	}
	for _, want := range []string{"password: <12 bytes>", "k: <1 bytes>", "plain: <7 bytes>", "keep: me"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q:\n%s", want, out)
		}
	}
}

func TestStripKeepsOtherObjects(t *testing.T) {
	f := map[string]any{
		"apiVersion": "v1", "kind": "ConfigMap",
		"metadata": map[string]any{"name": "c", "annotations": map[string]any{lastApplied: "x"}},
		"data":     map[string]any{"k": "visible"},
	}
	StripSensitive(ResourceKind{Version: "v1", Kind: "ConfigMap"}, f)
	if FieldString(f, "data", "k") != "visible" {
		t.Error("a config map's data is shown")
	}
	if FieldMap(f, "metadata", "annotations") != nil {
		t.Error("the empty annotations are dropped with the last-applied one")
	}
	StripSensitive(ResourceKind{}, nil) // must not panic
}

// A kind served as a Secret by the object itself is stripped even when the
// caller did not pass the kind (a list item, a custom call).
func TestStripBySelfDescription(t *testing.T) {
	f := map[string]any{"apiVersion": "v1", "kind": "Secret", "data": map[string]any{"a": "Zm9v"}}
	StripSensitive(ResourceKind{}, f)
	if FieldString(f, "data", "a") != "<3 bytes>" {
		t.Errorf("%v", f)
	}
}
