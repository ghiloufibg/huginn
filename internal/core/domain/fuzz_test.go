package domain

import (
	"encoding/json"
	"strings"
	"testing"
)

// Everything below reads what an API server (or a custom resource's author)
// sends: it must never panic and must keep its promises on any input.

func FuzzRenderYAML(f *testing.F) {
	for _, s := range []string{
		`{"a":"b"}`, `{"a":["x",{"b":null,"c":1.5}],"d":"line\nbreak\n"}`, `[]`, `"x"`, `{"k: v":"- y","#":"# z","":""}`,
		`{"a":{"b":{"c":[[],[[]],{}]}}}`, `{"s":"  lead","t":"trail ","u":"\ttab","v":"é\u0000"}`, `{"n":123456789012345678901234567890}`,
	} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, in string) {
		var v any
		if json.Unmarshal([]byte(in), &v) != nil {
			return
		}
		out := RenderYAML(v)
		if out == "" || !strings.HasSuffix(out, "\n") {
			t.Fatalf("no terminated text for %q: %q", in, out)
		}
		// no line may carry a raw control character: the screen must stay in place
		for _, r := range out {
			if r < 0x20 && r != '\n' {
				t.Fatalf("control character %U in the YAML of %q:\n%q", r, in, out)
			}
		}
	})
}

func FuzzStatusHealth(f *testing.F) {
	for _, s := range []string{"Running", "1/2", "Init:0/2", "Init:CrashLoopBackOff", "Signal:9", "", "<none>", "9999999999/1", "/", "1/", "a:b:c", "Init:"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		if h := StatusHealth(s); h < HealthUnknown || h > HealthBad {
			t.Fatalf("%q: %v", s, h)
		}
	})
}

func FuzzParseAge(f *testing.F) {
	for _, s := range []string{"45s", "2d4h", "1y36d", "", "99999999999999999999h", "1h1h1h", "h", "0"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		d, ok := ParseAge(s)
		if ok && d < 0 {
			t.Fatalf("%q: negative %v", s, d)
		}
	})
}

func FuzzResolveAndSuggest(f *testing.F) {
	for _, s := range []string{"po", "deploy", "events.events.k8s.io", "", ".", "..", "a.b.c.d", "WIDGETS", "ü"} {
		f.Add(s)
	}
	kinds := []ResourceKind{
		{Version: "v1", Name: "pods", Singular: "pod", Kind: "Pod", ShortNames: []string{"po"}, Verbs: []string{"list"}},
		{Group: "apps", Version: "v1", Name: "deployments", Singular: "deployment", Kind: "Deployment", ShortNames: []string{"deploy"}, Verbs: []string{"list"}},
		{Group: "demo.example.dev", Version: "v1", Name: "widgets", Kind: "Widget", Verbs: []string{"list"}},
	}
	f.Fuzz(func(t *testing.T, w string) {
		if k, ok := ResolveKind(kinds, w); ok && !k.Is(w) {
			t.Fatalf("%q resolved to %s which does not answer to it", w, k.Qualified())
		}
		for _, k := range Suggest(kinds, w, 2) {
			if !k.Readable() {
				t.Fatal("an unreadable kind is suggested")
			}
		}
	})
}

func FuzzFieldValues(f *testing.F) {
	for _, p := range []string{"spec.a", "spec.targets.*.name", "", ".", "*", "a..b", "spec.*.*"} {
		f.Add(p)
	}
	obj := map[string]any{"spec": map[string]any{"a": "x", "targets": []any{map[string]any{"name": "t"}, "s", nil, []any{"q"}}}}
	f.Fuzz(func(t *testing.T, p string) { _ = FieldValues(obj, p) })
}

// A whole object from arbitrary JSON: reading it, describing it, finding its
// relations and linting it must never panic, whatever shape the fields have.
func FuzzObjectFromAnyJSON(f *testing.F) {
	for _, s := range []string{
		`{"kind":"Pod","metadata":{"name":"p","ownerReferences":[1,"x",{"kind":5}],"labels":"no"},"spec":{"containers":"no","volumes":[1,{"configMap":"x"}]},"status":{"conditions":[null,3]}}`,
		`{"kind":"Service","spec":{"selector":[1],"ports":{"a":1}}}`,
		`{"kind":"Ingress","spec":{"rules":[null,{"http":3}],"tls":"x"}}`,
		`{"kind":"Deployment","spec":{"replicas":"3","template":{"spec":{"containers":[null,{"resources":[]}]}}},"status":{"readyReplicas":[]}}`,
		`{"kind":"Node","status":{"capacity":[],"allocatable":"x"},"spec":{"taints":[1]}}`,
		`{"kind":"RoleBinding","roleRef":3,"subjects":[1,{"kind":[]}]}`,
		`{"kind":"Role","rules":[1,{"verbs":"x","resources":[1,2]}]}`,
		`{"kind":"Secret","data":"x","stringData":[1]}`,
		`{"kind":"Event","involvedObject":"x"}`,
		`{"kind":"HorizontalPodAutoscaler","spec":{"scaleTargetRef":[]}}`,
		`{"kind":"CronJob","spec":{"jobTemplate":3}}`,
	} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, in string) {
		var fields map[string]any
		if json.Unmarshal([]byte(in), &fields) != nil || fields == nil {
			return
		}
		kind := ResourceKind{Name: "things", Kind: FieldString(fields, "kind"), Namespaced: true}
		StripSensitive(kind, fields)
		o := ObjectFromFields(kind, fields)
		_ = o.YAML()
		_ = Describe(o)
		_ = Relations(o)
		_ = RelationsWith(o, []ConfiguredRelation{{Kind: "things", Field: "spec.a.*.b", To: "x"}})
		r := Lint(LintInput{Pods: []Object{o}, Workloads: []Object{o}, Services: []Object{o}, Ingresses: []Object{o}, PVCs: []Object{o}, ConfigMaps: []Object{o}, Secrets: []Object{o}, Endpoints: []Object{o}}, LintConfig{})
		_ = r.Count(LintError)
		// a Secret never keeps a value that is not a size
		if kind.Kind == "Secret" && kind.Group == "" {
			for _, k := range []string{"data", "stringData"} {
				for _, v := range FieldMap(fields, k) {
					if s, ok := v.(string); ok && !strings.HasPrefix(s, "<") {
						t.Fatalf("a secret value survived in %s: %q", k, s)
					}
				}
			}
		}
	})
}
