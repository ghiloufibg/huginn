package config

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/ghiloufibg/huginn/internal/core/domain"
)

// valid is a minimal valid folder; tests change one file at a time.
func valid() fstest.MapFS {
	return fstest.MapFS{
		"huginn.yaml":        {Data: []byte("version: 1\ndefault_env: rec\n")},
		"environments.yaml":  {Data: []byte("version: 1\nenvironments:\n  rec: {namespaces: [app-rec]}\n  prd: {namespaces: [app-prd], production: true}\n")},
		"services.yaml":      {Data: []byte("version: 1\nresolve: [labels]\nlabel_keys: [app]\n")},
		"formats/app.yaml":   {Data: []byte("version: 1\ndecoder: json\nfields: {message: msg}\nlayout: basic\n")},
		"layouts/basic.yaml": {Data: []byte("version: 1\nstream:\n  columns:\n    - {name: time, key: t, show: \"{time}\", role: time}\n")},
	}
}

func load(t *testing.T, fsys fstest.MapFS) (*Config, string) {
	t.Helper()
	c, err := LoadFS(fsys, "cfg")
	if err == nil {
		return c, ""
	}
	var ce *Error
	if !errors.As(err, &ce) {
		t.Fatalf("want *Error, got %v", err)
	}
	return nil, err.Error()
}

func wantErrors(t *testing.T, msg string, wants ...string) {
	t.Helper()
	if msg == "" {
		t.Fatal("expected errors, the folder loaded")
	}
	msg = strings.Join(strings.Fields(msg), " ") // alignment is not part of the contract
	for _, w := range wants {
		if !strings.Contains(msg, strings.Join(strings.Fields(w), " ")) {
			t.Errorf("missing %q in:\n%s", w, msg)
		}
	}
}

func TestMinimalFolderLoadsWithNeutralDefaults(t *testing.T) {
	c, msg := load(t, valid())
	if msg != "" {
		t.Fatal(msg)
	}
	if strings.Join(c.Environments.Names, ",") != "rec,prd" {
		t.Fatalf("environments keep file order: %v", c.Environments.Names)
	}
	if c.Huginn.Windows.Default != "15m" || c.Huginn.Windows.HeadLines != 500 || c.Huginn.Logs.BufferLines != 50000 || c.UI.Theme != "auto" {
		t.Fatalf("defaults: %+v %+v", c.Huginn, c.UI)
	}
	l := c.Layouts["basic"]
	if l.File != "layouts/basic.yaml" || len(l.Zoom.Columns) != 1 || l.Stream.TimeFormat != "15:04:05.000" {
		t.Fatalf("layout defaults: %+v", l)
	}
	if c.Formats[0].Name != "app" || c.Formats[0].File != "formats/app.yaml" {
		t.Fatalf("format name from file: %+v", c.Formats[0])
	}
}

func TestExamplesLoad(t *testing.T) {
	dirs, _ := filepath.Glob("../../examples/config*")
	dirs = append(dirs, "../../deploy/lab/config")
	if len(dirs) == 0 {
		t.Fatal("no example folder")
	}
	for _, dir := range dirs {
		if info, err := os.Stat(dir); err != nil || !info.IsDir() {
			continue
		}
		if _, err := LoadDir(dir); err != nil {
			t.Errorf("%s: %v", dir, err)
		}
	}
}

func TestMissingAndUnexpectedFiles(t *testing.T) {
	fsys := valid()
	delete(fsys, "services.yaml")
	delete(fsys, "layouts/basic.yaml")
	fsys["enviroment.yaml"] = &fstest.MapFile{Data: []byte("x: 1")}
	fsys["README.md"] = &fstest.MapFile{Data: []byte("notes")}
	fsys[".git/HEAD"] = &fstest.MapFile{Data: []byte("ref")}
	fsys["formats/notes.txt"] = &fstest.MapFile{Data: []byte("x")}
	_, msg := load(t, fsys)
	wantErrors(t, msg,
		"services.yaml  missing file (required)",
		"enviroment.yaml  unexpected file (did you mean environments.yaml?)",
		"layouts/  missing folder",
		"formats/notes.txt  unexpected entry",
	)
	if strings.Contains(msg, "README") || strings.Contains(msg, ".git") {
		t.Fatalf("documentation and hidden files are ignored:\n%s", msg)
	}
}

func TestUnknownKeysAndTypesArePositioned(t *testing.T) {
	fsys := valid()
	fsys["services.yaml"].Data = []byte("version: 1\nresolver: [labels]\nlabel_keys: [app]\n")
	fsys["huginn.yaml"].Data = []byte("version: 1\ndefault_env: rec\nlogs:\n  buffer_lines: many\n")
	_, msg := load(t, fsys)
	wantErrors(t, msg,
		`services.yaml:2:1  unknown key "resolver" (did you mean "resolve"?)`,
		"huginn.yaml:4",
		"cannot unmarshal",
	)
}

func TestAllProblemsReportedAtOnce(t *testing.T) {
	fsys := valid()
	fsys["huginn.yaml"].Data = []byte("version: 2\ndefault_env: staging\nwindows:\n  presets: [15m, tail, soon]\n")
	fsys["environments.yaml"].Data = []byte("version: 1\nenvironments:\n  rec: {namespaces: [a], namespace_from: \"sops:x#K\"}\n  Prd: {}\n")
	fsys["services.yaml"].Data = []byte("version: 1\nresolve: [labels, magic]\n")
	fsys["formats/app.yaml"].Data = []byte("version: 1\ndecoder: regex\npattern: '(?P<time>\\S+) (?P<status>\\d+'\nlayout: fancy\n")
	fsys["formats/web.yaml"] = &fstest.MapFile{Data: []byte("version: 1\ndecoder: regex\npattern: '(?P<time>\\S+) (?P<status>\\d+)'\nlevel_from: {field: code, map: {\"5*\": fatal}}\nlayout: basic\n")}
	fsys["layouts/basic.yaml"].Data = []byte(`version: 1
stream:
  columns:
    - {name: time, key: t, show: "{time}"}
    - {name: time, key: p, show: "{level}", role: colour}
  separator: {text: ": ", after: [class]}
`)
	fsys["ui.yaml"] = &fstest.MapFile{Data: []byte("version: 1\nlog_columns: [time, trace]\n")}
	_, msg := load(t, fsys)
	wantErrors(t, msg,
		"huginn.yaml:1:1  version: must be 1",
		`huginn.yaml:2:1  default_env: "staging" is not in environments.yaml`,
		`huginn.yaml:4:18  windows.presets[1]: "tail" is not a duration`,
		`windows.presets[2]: "soon"`,
		"environments.rec: set namespaces or namespace_from, not both",
		"environments.Prd: invalid environment name",
		"environments.Prd: set namespaces or namespace_from",
		`services.yaml:2:19  resolve[1]: "magic" is not one of: explicit, labels, manifests`,
		"the labels rule needs label_keys",
		"formats/app.yaml:3:1  pattern: invalid regular expression",
		`formats/app.yaml:4:1  layout: "fancy" is not a file of layouts/`,
		`level_from.field: "code" is not a group of pattern`,
		"missing group (?P<message>…)",
		`"fatal" is not one of: error, warn, info, debug`,
		`stream.columns[1].name: "time" is already the name of stream.columns[0]`,
		`stream.columns[1].key: "p" is used by the columns picker`,
		`stream.columns[1].role: "colour" is not one of`,
		`stream.separator.after[0]: "class" is not a column of stream`,
		`ui.yaml:2:21  log_columns[1]: "trace" is neither pod nor a stream column`,
	)
	if !strings.HasPrefix(msg, "the config folder cfg has ") {
		t.Fatalf("header: %s", msg)
	}
}

func TestHeadWindow(t *testing.T) {
	fsys := valid()
	fsys["huginn.yaml"].Data = []byte("version: 1\ndefault_env: rec\nwindows:\n  head_lines: 200\n  default: head\n")
	c, msg := load(t, fsys)
	if msg != "" {
		t.Fatal(msg)
	}
	if c.Huginn.Windows.HeadLines != 200 || c.Huginn.Windows.Default != "head" {
		t.Fatalf("windows: %+v", c.Huginn.Windows)
	}
	fsys["huginn.yaml"].Data = []byte("version: 1\ndefault_env: rec\nwindows:\n  presets: [15m, head]\n  head_lines: 60000\n  default: head:70000\n")
	_, msg = load(t, fsys)
	wantErrors(t, msg,
		`windows.presets[1]: "head" is not a duration`,
		"windows.head_lines: must not exceed logs.buffer_lines (50000)",
		"windows.default: head size 70000 exceeds logs.buffer_lines (50000)",
	)
}

func TestMute(t *testing.T) {
	fsys := valid()
	fsys["formats/app.yaml"].Data = []byte("version: 1\ndecoder: json\nfields: {message: msg, logger: logger}\nmute:\n  loggers: [com.example.pool.Pool, com.example.metrics.*]\n  keep: [error]\nlayout: basic\n")
	c, msg := load(t, fsys)
	if msg != "" {
		t.Fatal(msg)
	}
	if m := c.Formats[0].Mute; len(m.Loggers) != 2 || m.Keep[0] != "error" {
		t.Fatalf("mute: %+v", m)
	}
	fsys["formats/app.yaml"].Data = []byte("version: 1\ndecoder: json\nfields: {message: msg}\nmute:\n  loggers: [a.*, \"*\", com.*.Pool, a.*]\n  keep: [fatal]\nlayout: basic\n")
	fsys["formats/web.yaml"] = &fstest.MapFile{Data: []byte("version: 1\ndecoder: regex\npattern: '(?P<message>.*)'\nmute: {loggers: [x]}\nlayout: basic\n")}
	fsys["formats/zz.yaml"] = &fstest.MapFile{Data: []byte("version: 1\ndecoder: plain\nmute: {loggers: [x]}\nlayout: basic\n")}
	fsys["formats/zzz.yaml"] = &fstest.MapFile{Data: []byte("version: 1\ndecoder: plain\nmute: {keep: [error]}\nlayout: basic\n")}
	_, msg = load(t, fsys)
	wantErrors(t, msg,
		`mute.loggers[1]: logger pattern "*" matches every logger`,
		`mute.loggers[2]: logger pattern "com.*.Pool": * is only allowed at the end`,
		`mute.loggers[3]: "a.*" is already mute.loggers[0]`,
		`mute.keep[0]: "fatal" is not one of: error, warn, info, debug`,
		"formats/app.yaml:4:1  mute: muting loggers needs fields.logger",
		"formats/web.yaml:4:1  mute: muting loggers needs a group (?P<logger>…) in pattern",
		"formats/zz.yaml:3:1  mute: the plain decoder reads no logger to mute",
		"mute.keep: keep needs mute.loggers",
	)
}

func TestRequiredKeys(t *testing.T) {
	fsys := valid()
	fsys["huginn.yaml"].Data = []byte("version: 1\n")
	fsys["formats/app.yaml"].Data = []byte("version: 1\ndecoder: json\n")
	_, msg := load(t, fsys)
	wantErrors(t, msg,
		`huginn.yaml  missing required key "default_env"`,
		`formats/app.yaml  missing required key "layout"`,
		"the json decoder needs fields.message",
	)
}

func TestLocate(t *testing.T) {
	getenv := func(v string) func(string) string { return func(string) string { return v } }
	home := func() (string, error) { return "/home/u/.config", nil }
	cases := []struct {
		explicit, env, want string
	}{
		{"/a", "/b", "/a"},
		{"", "/b", "/b"},
		{"", "", filepath.Join("/home/u/.config", "huginn")},
	}
	for _, c := range cases {
		got, err := Locate(c.explicit, getenv(c.env), home)
		if err != nil || got != c.want {
			t.Errorf("Locate(%q, %q) = %q, %v; want %q", c.explicit, c.env, got, err, c.want)
		}
	}
}

func TestLoadDirWithoutFolderShowsTheStructure(t *testing.T) {
	_, err := LoadDir(filepath.Join(t.TempDir(), "missing"))
	if err == nil || !strings.Contains(err.Error(), "environments.yaml   required") {
		t.Fatalf("got %v", err)
	}
}

func TestSchemas(t *testing.T) {
	s, err := Schemas()
	if err != nil || len(s) != 10 || !strings.Contains(string(s["format.schema.json"]), `"required"`) || !strings.Contains(string(s["kafka.schema.json"]), `"anyOf"`) {
		t.Fatalf("schemas: %d %v", len(s), err)
	}
}

func TestContainersModeAndStandalonePods(t *testing.T) {
	c, msg := load(t, valid())
	if msg != "" || c.Containers.DefaultMode != "" || !c.Services.ShowStandalone() {
		t.Fatalf("defaults: %q %+v", msg, c.Services)
	}
	fs := valid()
	fs["containers.yaml"] = &fstest.MapFile{Data: []byte("version: 1\ndefault_mode: all\n")}
	fs["services.yaml"] = &fstest.MapFile{Data: []byte("version: 1\nresolve: [labels]\nlabel_keys: [app]\nstandalone_pods: false\n")}
	c, msg = load(t, fs)
	if msg != "" || c.Containers.DefaultMode != "all" || c.Services.ShowStandalone() {
		t.Fatalf("set: %q %+v %+v", msg, c.Containers, c.Services)
	}
	fs["containers.yaml"] = &fstest.MapFile{Data: []byte("version: 1\ndefault_mode: sidecars\n")}
	_, msg = load(t, fs)
	wantErrors(t, msg, "containers.yaml", "default_mode")
}

func TestHideWorkloads(t *testing.T) {
	fs := valid()
	fs["services.yaml"] = &fstest.MapFile{Data: []byte("version: 1\nresolve: [labels]\nlabel_keys: [app]\nhide_workloads: [cloud-sql-proxy*, redis-tunnel]\n")}
	c, msg := load(t, fs)
	if msg != "" || len(c.Services.HideWorkloads) != 2 {
		t.Fatalf("valid: %q %+v", msg, c.Services)
	}
	fs["services.yaml"] = &fstest.MapFile{Data: []byte("version: 1\nresolve: [labels]\nlabel_keys: [app]\nhide_workloads: [\"[bad\", \"\"]\n")}
	_, msg = load(t, fs)
	wantErrors(t, msg, `hide_workloads[0]: "[bad"`, `hide_workloads[1]: ""`)
}

func TestTransform(t *testing.T) {
	fsys := valid()
	fsys["formats/app.yaml"].Data = []byte("version: 1\ndecoder: json\nfields: {message: msg}\ntransform:\n  message:\n    pattern: '^(?:\\S+=\\S*\\s+)*-\\s+(?P<message>.*?)\\s+-'\nlayout: basic\n")
	c, msg := load(t, fsys)
	if msg != "" {
		t.Fatal(msg)
	}
	if got := c.Formats[0].Transform["message"].Pattern; !strings.Contains(got, "(?P<message>") {
		t.Fatalf("transform: %q", got)
	}

	fsys["formats/app.yaml"].Data = []byte("version: 1\ndecoder: json\nfields: {message: msg}\ntransform:\n  message:\n    pattern: '^route=(?P<route>\\S*) (?P<ctx>.*?) - (?P<message>.*)'\n    pairs: [ctx]\nlayout: basic\n")
	c, msg = load(t, fsys)
	if msg != "" {
		t.Fatal(msg)
	}
	if got := c.Formats[0].Transform["message"].Pairs; len(got) != 1 || got[0] != "ctx" {
		t.Fatalf("pairs: %v", got)
	}
	if tr := c.Formats[0].Transform["message"]; tr.MaxBytes != DefaultTransformMaxBytes || tr.MaxFields != DefaultTransformMaxFields {
		t.Fatalf("default limits: %+v", tr)
	}

	fsys["formats/app.yaml"].Data = []byte(`version: 1
decoder: json
fields: {message: msg, logger: logger, thread: thread}
transform:
  message: {pattern: '(?P<ctx>.*) - (?P<message>.*)', pairs: [ctx], pair_pattern: '(?P<key>\w+): (?P<value>\S*)'}
  logger: {pattern: '(?P<logger>.*)', pair_pattern: '(?P<key>\w+)=(?P<v>\S*'}
  thread: {pattern: '(?P<ctx>.*) (?P<thread>.*)', pairs: [ctx], pair_pattern: '(?P<key>\w+)=(?P<v>\S*)'}
layout: basic
`)
	_, msg = load(t, fsys)
	wantErrors(t, msg,
		"formats/app.yaml:6:39  transform.logger.pair_pattern: pair_pattern needs pairs",
		"transform.logger.pair_pattern: invalid regular expression",
		"transform.thread.pair_pattern: name exactly the groups (?P<key>…) and (?P<value>…), once each",
	)

	fsys["formats/app.yaml"].Data = []byte("version: 1\ndecoder: json\nfields: {message: msg}\ntransform:\n  message: {pattern: '(?P<message>.*)', max_bytes: -1, max_fields: -5}\nlayout: basic\n")
	_, msg = load(t, fsys)
	wantErrors(t, msg, "transform.message.max_bytes: must be at least 1", "transform.message.max_fields: must be at least 1")
	fsys["formats/app.yaml"].Data = []byte("version: 1\ndecoder: json\nfields: {message: msg}\ntransform:\n  message: {pattern: '(?P<message>.*)', max_bytes: 100, max_fields: 3}\nlayout: basic\n")
	c, msg = load(t, fsys)
	if msg != "" {
		t.Fatal(msg)
	}
	if tr := c.Formats[0].Transform["message"]; tr.MaxBytes != 100 || tr.MaxFields != 3 {
		t.Fatalf("limits set in the file win: %+v", tr)
	}
	if strings.Contains(msg, "transform.message") {
		t.Errorf("a valid pair_pattern is accepted:\n%s", msg)
	}

	fsys["formats/app.yaml"].Data = []byte(`version: 1
decoder: json
fields: {message: msg}
transform:
  message: {pattern: '(?P<a>\S+) (?P<a>\S+) (?P<time>\S+) - (?P<message>.*)', pairs: [a, b, message]}
  logger: {pattern: '(?P<logger>\S+'}
  thread: {pattern: '(?P<name>.*)'}
  time: {pattern: '(?P<time>.*)'}
  app: {}
layout: basic
`)
	fsys["formats/web.yaml"] = &fstest.MapFile{Data: []byte("version: 1\ndecoder: regex\npattern: '(?P<message>.*)'\ntransform: {message: {pattern: '(?P<message>.*)'}}\nlayout: basic\n")}
	_, msg = load(t, fsys)
	wantErrors(t, msg,
		`formats/app.yaml:5:13  transform.message.pattern: group "a" is named twice`,
		`transform.message.pattern: group "time": time and stack cannot be set by a transform`,
		`transform.message.pairs[1]: "b" is not a group of pattern`,
		`transform.message.pairs[2]: "message" is a standard field, not a group of key=value text`,
		"formats/app.yaml:6:12  transform.logger.pattern: invalid regular expression",
		"transform.logger: fields.logger is not mapped",
		"transform.thread.pattern: missing group (?P<thread>…)",
		`transform.time: "time" is not one of: message, logger, thread, trace_id, app, pid`,
		`transform.app: missing required key "pattern"`,
		"formats/web.yaml:4:1  transform: transform is for the json decoder",
	)
}

func TestLevelFromJSON(t *testing.T) {
	fsys := valid()
	fsys["formats/app.yaml"].Data = []byte("version: 1\ndecoder: json\nfields: {message: msg}\nlevel_from:\n  field: http.status\n  map: {\"5*\": error, \"4*\": warn}\nlayout: basic\n")
	c, msg := load(t, fsys)
	if msg != "" {
		t.Fatal(msg)
	}
	if lf := c.Formats[0].LevelFrom; lf.Field != "http.status" || lf.Map["5*"] != "error" {
		t.Fatalf("level_from: %+v", lf)
	}

	fsys["formats/app.yaml"].Data = []byte("version: 1\ndecoder: json\nfields: {message: msg}\nlevel_from:\n  map: {\"[\": fatal}\nlayout: basic\n")
	fsys["formats/b.yaml"] = &fstest.MapFile{Data: []byte("version: 1\ndecoder: json\nfields: {message: msg}\nlevel_from: {field: status}\nlayout: basic\n")}
	fsys["formats/c.yaml"] = &fstest.MapFile{Data: []byte("version: 1\ndecoder: plain\nlevel_from: {field: status, map: {\"5*\": error}}\nlayout: basic\n")}
	_, msg = load(t, fsys)
	wantErrors(t, msg,
		"formats/app.yaml:4:1  level_from: level_from.map needs level_from.field",
		`formats/app.yaml:5:9  level_from.map.[: invalid glob "["`,
		`level_from.map.[: "fatal" is not one of: error, warn, info, debug`,
		"formats/b.yaml:4:1  level_from: level_from.field needs a map with at least one rule",
		"formats/c.yaml:2:1  decoder: the plain decoder reads no fields, pattern or level_from",
	)
}

func TestUICopy(t *testing.T) {
	c, msg := load(t, valid())
	if msg != "" {
		t.Fatal(msg)
	}
	if c.UI.Clipboard != "auto" || c.UI.Copy.MaxBytes != DefaultCopyMaxBytes {
		t.Fatalf("defaults: %q %d", c.UI.Clipboard, c.UI.Copy.MaxBytes)
	}
	fsys := valid()
	fsys["ui.yaml"] = &fstest.MapFile{Data: []byte("version: 1\nclipboard: system\ncopy: {max_bytes: 4096}\n")}
	if c, msg = load(t, fsys); msg != "" || c.UI.Clipboard != "system" || c.UI.Copy.MaxBytes != 4096 {
		t.Fatalf("set: %q %+v %s", c.UI.Clipboard, c.UI.Copy, msg)
	}
	if c, msg = load(t, valid()); msg != "" || c.UI.Mouse == nil || !*c.UI.Mouse || c.UI.Save.Dir != "" || len(c.UI.Redact) != 0 {
		t.Fatalf("defaults: mouse %v, save %+v, redact %v %s", c.UI.Mouse, c.UI.Save, c.UI.Redact, msg)
	}
	fsys["ui.yaml"].Data = []byte("version: 1\nmouse: false\nsave: {dir: ~/logs}\nredact: ['(?i)bearer \\S+']\n")
	c, msg = load(t, fsys)
	wantSuffix := string(filepath.Separator) + "logs"
	if msg != "" || *c.UI.Mouse || !strings.HasSuffix(c.UI.Save.Dir, wantSuffix) || strings.HasPrefix(c.UI.Save.Dir, "~") || len(c.UI.Redact) != 1 {
		t.Fatalf("set: mouse %v save %q redact %v %s", *c.UI.Mouse, c.UI.Save.Dir, c.UI.Redact, msg)
	}
	fsys["ui.yaml"].Data = []byte("version: 1\nclipboard: xclip\ncopy: {max_bytes: -1}\nredact: [ok, '(']\n")
	_, msg = load(t, fsys)
	wantErrors(t, msg, `ui.yaml:2:1  clipboard: "xclip" is not one of: auto, osc52, system, off`, "ui.yaml:3:8  copy.max_bytes: must be at least 1",
		"ui.yaml:4:14  redact[1]: invalid regular expression")
}

func TestUIUsage(t *testing.T) {
	c, msg := load(t, valid())
	if msg != "" {
		t.Fatal(msg)
	}
	u := c.UI.Usage
	if !u.On() || u.RefreshEvery() != DefaultUsageRefresh || u.KeepHistory() != DefaultUsageHistory ||
		u.ShareThresholds() != (domain.Thresholds{Warn: 80, Crit: 95}) {
		t.Fatalf("defaults: %+v", u)
	}
	fsys := valid()
	fsys["ui.yaml"] = &fstest.MapFile{Data: []byte("version: 1\nusage: {enabled: false, refresh: 30s, history: 0s, thresholds: {warn: 70, crit: 90}}\n")}
	c, msg = load(t, fsys)
	if msg != "" {
		t.Fatal(msg)
	}
	u = c.UI.Usage
	if u.On() || u.RefreshEvery() != 30*time.Second || u.KeepHistory() != 0 || u.ShareThresholds() != (domain.Thresholds{Warn: 70, Crit: 90}) {
		t.Fatalf("set: %+v", u)
	}
	fsys["ui.yaml"].Data = []byte("version: 1\nusage: {refresh: 1s, history: soon, thresholds: {warn: 95, crit: 95}}\n")
	_, msg = load(t, fsys)
	wantErrors(t, msg, "usage.refresh:", "usage.history:", "usage.thresholds.warn: must be below crit (95)")
	fsys["ui.yaml"].Data = []byte("version: 1\nusage: {thresholds: {warn: 120, crit: 130}}\n")
	_, msg = load(t, fsys)
	wantErrors(t, msg, "usage.thresholds.warn: must be between 1 and 100", "usage.thresholds.crit: must be between 1 and 100")
}

func TestExchanges(t *testing.T) {
	fsys := valid()
	fsys["formats/app.yaml"].Data = []byte(`version: 1
decoder: json
fields: {message: msg}
exchanges:
  - name: http out
    direction: outbound
    request:  {when: {type: request, origin: local}}
    response: {when: {type: response, origin: remote}}
    fields: {method: method, target: uri, status: status, duration: duration, body: body}
    pair_by: [correlation]
layout: basic
`)
	c, msg := load(t, fsys)
	if msg != "" {
		t.Fatal(msg)
	}
	r, err := c.Formats[0].Exchanges[0].Rule()
	if err != nil || r.Direction != domain.Outbound || r.Fields.Target != "uri" || r.Request.When["origin"] != "local" {
		t.Fatalf("rule %+v, %v", r, err)
	}

	fsys["formats/app.yaml"].Data = []byte(`version: 1
decoder: json
fields: {message: msg}
exchanges:
  - name: a
    direction: sideways
    request:  {pattern: '(?P<x'}
    response: {when: {type: response}}
    pair_by: [id]
  - name: a
    direction: inbound
    request:  {when: {type: request}}
    response: {}
    pair_by: [id]
  - name: c
    direction: inbound
    request:  {when: {type: request}}
    response: {when: {type: response}}
layout: basic
`)
	fsys["formats/p.yaml"] = &fstest.MapFile{Data: []byte("version: 1\ndecoder: plain\nexchanges: [{name: x, direction: inbound, request: {when: {a: b}}, response: {when: {a: c}}, pair_by: [id]}]\nlayout: basic\n")}
	_, msg = load(t, fsys)
	for _, want := range []string{
		`direction: "sideways" is not one of: inbound, outbound`,
		"request.pattern: error parsing regexp",
		`exchanges[1].name: "a" is already exchanges[0]`,
		`invalid exchange rule "a": response needs when or pattern`,
		`pair_by needs at least one field`,
		"exchanges: exchanges are for the json and regex decoders",
	} {
		if !strings.Contains(msg, want) {
			t.Errorf("missing %q in:\n%s", want, msg)
		}
	}
}

// M26: a rule may describe one-line exchanges (an access log), with skip, query and caller.
func TestExchangeLineRule(t *testing.T) {
	fsys := valid()
	fsys["formats/app.yaml"].Data = []byte(`version: 1
decoder: regex
pattern: '^(?P<time>\S+) (?P<level>\w+) (?P<message>.*)$'
exchanges:
  - name: http access
    direction: inbound
    line: {pattern: '^completed (?P<method>[A-Z]+) (?P<target>\S+) for (?P<caller>\S+), (?P<status>\d{3})'}
    fields: {caller: caller, request_body: rq, response_body: rp}
    skip: ["/actuator/**", "/health"]
    query: hide
layout: basic
`)
	c, msg := load(t, fsys)
	if msg != "" {
		t.Fatal(msg)
	}
	r, err := c.Formats[0].Exchanges[0].Rule()
	if err != nil || r.Line.Pattern == nil || r.Fields.Caller != "caller" || r.Fields.RequestBody != "rq" || r.Fields.ResponseBody != "rp" || r.Query != "hide" || len(r.Skip) != 2 || r.PairBy != nil {
		t.Fatalf("rule %+v, %v", r, err)
	}

	fsys["formats/app.yaml"].Data = []byte(`version: 1
decoder: regex
pattern: '^(?P<message>.*)$'
exchanges:
  - name: both
    direction: inbound
    line: {pattern: 'x'}
    request: {when: {a: b}}
    response: {when: {a: c}}
    pair_by: [id]
  - name: bad query
    direction: inbound
    line: {pattern: 'x'}
    query: loud
  - name: bad skip
    direction: inbound
    line: {pattern: 'x'}
    skip: ["["]
  - name: bodies
    direction: inbound
    line: {pattern: 'x'}
    fields: {body: b, request_body: rq}
layout: basic
`)
	_, msg = load(t, fsys)
	for _, want := range []string{
		"line is a whole exchange on one line: it cannot be combined with request, response or pair_by",
		`query: "loud" is not one of: dim, hide, show`,
		`invalid skip glob "["`,
		"exchanges[3].fields.body: body is both bodies: use it alone, or request_body and response_body without it",
	} {
		if !strings.Contains(msg, want) {
			t.Errorf("missing %q in:\n%s", want, msg)
		}
	}
}

// M26 phase 2: audit fields, the routes of the endpoint grouping, and the opt-in thread attribution.
func TestExchangeAuditRoutesAndLinesBy(t *testing.T) {
	fsys := valid()
	fsys["formats/app.yaml"].Data = []byte(`version: 1
decoder: regex
pattern: '^(?P<time>\S+) (?P<level>\w+) (?P<message>.*)$'
exchanges:
  - name: http access
    direction: inbound
    line: {pattern: '^completed (?P<method>[A-Z]+) (?P<target>\S+) (?P<status>\d{3})'}
    fields: {extra: {user: userId, tenant: tenantId}}
    lines_by: [trace_id, thread]
    routes: ["/v1/users/{name}/orders"]
layout: basic
`)
	c, msg := load(t, fsys)
	if msg != "" {
		t.Fatal(msg)
	}
	r, err := c.Formats[0].Exchanges[0].Rule()
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Fields.Extra) != 2 || r.Fields.Extra[0].Label != "tenant" || r.Fields.Extra[1] != (domain.ExtraField{Label: "user", Field: "userId"}) {
		t.Errorf("extra is read in label order, so the header's order does not depend on a map: %+v", r.Fields.Extra)
	}
	if len(r.LinesBy) != 2 || len(r.Routes) != 1 {
		t.Errorf("lines_by %v routes %v", r.LinesBy, r.Routes)
	}
	for name, body := range map[string]string{
		"five extras":    `fields: {extra: {a: a, b: b, c: c, d: d, e: e}}`,
		"thread alone":   `lines_by: [thread]`,
		"unknown by":     `lines_by: [trace_id, time]`,
		"relative route": `routes: ["users/{x}"]`,
	} {
		fsys["formats/app.yaml"].Data = []byte("version: 1\ndecoder: regex\npattern: '^(?P<message>.*)$'\nexchanges:\n  - name: x\n    direction: inbound\n    line: {pattern: 'x'}\n    " + body + "\nlayout: basic\n")
		c, msg := load(t, fsys)
		if msg != "" {
			continue // refused while loading: also fine
		}
		if _, err := c.Formats[0].Exchanges[0].Rule(); err == nil {
			t.Errorf("%s must be refused", name)
		}
	}
}

// ui.yaml frame is the starting screen layout: classic unless set, and only
// the layouts the TUI knows are accepted.
func TestUIFrame(t *testing.T) {
	c, msg := load(t, valid())
	if msg != "" || c.UI.Frame != "classic" {
		t.Fatalf("default: %q, %q", c.UI.Frame, msg)
	}
	fsys := valid()
	fsys["ui.yaml"] = &fstest.MapFile{Data: []byte("version: 1\nframe: dense\n")}
	if c, msg = load(t, fsys); msg != "" || c.UI.Frame != "dense" {
		t.Fatalf("dense: %q, %q", c.UI.Frame, msg)
	}
	for _, ok := range []string{"k9s", "boxed"} {
		fsys["ui.yaml"].Data = []byte("version: 1\nframe: " + ok + "\n")
		if c, msg = load(t, fsys); msg != "" || c.UI.Frame != ok {
			t.Fatalf("%s: %q, %q", ok, c.UI.Frame, msg)
		}
	}
	fsys["ui.yaml"].Data = []byte("version: 1\nframe: wide\n")
	_, msg = load(t, fsys)
	wantErrors(t, msg, `ui.yaml:2:1 frame: "wide" is not one of: classic, dense, k9s, boxed`)
}

// browse.yaml is optional: without it the browser is on with its defaults;
// with it, every value is checked.
func TestBrowse(t *testing.T) {
	c, msg := load(t, valid())
	if msg != "" || !c.Browse.On() || c.Browse.Rows() != 2000 || c.Browse.RefreshEvery().Seconds() != 10 || c.Browse.Sanitize.Thresholds.Restarts != 5 {
		t.Fatalf("defaults: %+v, %q", c.Browse, msg)
	}
	fsys := valid()
	fsys["browse.yaml"] = &fstest.MapFile{Data: []byte(`version: 1
enabled: false
refresh: 30s
max_rows: 500
hide_kinds: [leases.coordination.k8s.io]
redact: ['(?i)token=\S+']
sanitize:
  disable: [HG-C-004]
  exclude:
    - {namespace: "kube-*"}
    - {kind: Deployment, name: "legacy-*"}
  thresholds: {restarts: 10}
  allowed_image_tags: [latest]
relations:
  - {kind: widgets, field: spec.deploymentRef.name, to: deployments.apps, label: deployment}
`)}
	c, msg = load(t, fsys)
	if msg != "" || c.Browse.On() || c.Browse.Rows() != 500 || c.Browse.RefreshEvery().Seconds() != 30 {
		t.Fatalf("set: %+v, %q", c.Browse, msg)
	}
	if rel := c.Browse.ConfiguredRelations(); len(rel) != 1 || rel[0].Field != "spec.deploymentRef.name" || rel[0].To != "deployments.apps" || rel[0].Label != "deployment" {
		t.Errorf("relations: %+v", rel)
	}
	lc := c.Browse.LintConfig()
	if lc.Restarts != 10 || len(lc.Disable) != 1 || len(lc.Exclude) != 2 || lc.Exclude[1].Name != "legacy-*" || lc.AllowedImageTags[0] != "latest" {
		t.Errorf("lint config: %+v", lc)
	}
	fsys["browse.yaml"].Data = []byte(`version: 1
refresh: 1s
max_rows: 99999
redact: ['(']
relations: [{kind: widgets, field: "spec..x", to: ""}]
sanitize:
  disable: [HG-X-999]
  exclude: [{}, {name: "[a"}]
  thresholds: {restarts: -1}
`)
	_, msg = load(t, fsys)
	for _, want := range []string{`refresh: "1s" is not a duration`, "max_rows: 99999 is not between 1 and 20000", "redact[0]: not a regular expression", `unknown rule "HG-X-999"`, "would exclude everything", "is not a glob", "restarts: must be at least 1", "kind, field and to are required", `"spec..x" is not a dotted path`} {
		if !strings.Contains(msg, want) {
			t.Errorf("missing %q in:\n%s", want, msg)
		}
	}
}
