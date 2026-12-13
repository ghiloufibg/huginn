package domain

import "testing"

func TestRenderYAML(t *testing.T) {
	obj := map[string]any{
		"apiVersion": "v1",
		"kind":       "Pod",
		"metadata": map[string]any{
			"name":   "p",
			"labels": map[string]any{"app": "x", "version": "1.0", "enabled": "true"},
			"empty":  map[string]any{},
		},
		"spec": map[string]any{
			"replicas": float64(3),
			"ratio":    1.5,
			"containers": []any{
				map[string]any{"name": "app", "image": "r/x:v1", "args": []any{"--a", "b c", "key: v"}, "env": []any{}},
				map[string]any{"name": "side"},
			},
			"note":   "line one\nline two\n",
			"quoted": "yes",
			"colon":  "a: b",
			"nul":    nil,
			"flag":   true,
			"num":    "123",
		},
	}
	want := `apiVersion: v1
kind: Pod
metadata:
  empty: {}
  labels:
    app: x
    enabled: "true"
    version: "1.0"
  name: p
spec:
  colon: "a: b"
  containers:
  - args:
    - --a
    - b c
    - "key: v"
    env: []
    image: r/x:v1
    name: app
  - name: side
  flag: true
  note: |
    line one
    line two
  nul: null
  num: "123"
  quoted: "yes"
  ratio: 1.5
  replicas: 3
`
	if got := RenderYAML(obj); got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
	if RenderYAML(map[string]any{}) != "{}\n" || RenderYAML([]any{}) != "[]\n" || RenderYAML("x") != "x\n" {
		t.Error("empty and scalar roots")
	}
}
