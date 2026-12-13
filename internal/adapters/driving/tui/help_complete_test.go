package tui

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"slices"
	"strings"
	"testing"
)

// actionsIn returns the actions the given source files name (Act… identifiers), as the files' key handlers and
// hints use them.
func actionsIn(t *testing.T, files ...string) map[Action]bool {
	t.Helper()
	known := map[string]Action{}
	for a := range defaultKeys {
		known[actionIdent(a)] = a
	}
	out := map[Action]bool{}
	fset := token.NewFileSet()
	for _, f := range files {
		file, err := parser.ParseFile(fset, f, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(file, func(n ast.Node) bool {
			if id, ok := n.(*ast.Ident); ok {
				if a, ok := known[id.Name]; ok {
					out[a] = true
				}
			}
			return true
		})
	}
	return out
}

// actionIdent finds the Go name of an action's constant by its value, from keys.go.
func actionIdent(a Action) string { return actionIdents[a] }

var actionIdents = func() map[Action]string {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "keys.go", nil, 0)
	if err != nil {
		panic(err)
	}
	out := map[Action]string{}
	for _, d := range file.Decls {
		g, ok := d.(*ast.GenDecl)
		if !ok || g.Tok != token.CONST {
			continue
		}
		for _, sp := range g.Specs {
			v := sp.(*ast.ValueSpec)
			for i, name := range v.Names {
				if i < len(v.Values) {
					if lit, ok := v.Values[i].(*ast.BasicLit); ok {
						out[Action(strings.Trim(lit.Value, `"`))] = name.Name
					}
				}
			}
		}
	}
	return out
}()

// TestHelpListsEveryKeyOfItsScreen: every action a screen's code reacts to or hints at is in its help (?), so
// the help documents all the shortcuts of the screen. Global actions are in the GLOBAL section of every help.
func TestHelpListsEveryKeyOfItsScreen(t *testing.T) {
	for _, tc := range []struct {
		s     screen
		files []string
	}{
		{&servicesScreen{}, []string{"services.go"}},
		{&usageScreen{}, []string{"usage.go", "usagegraphic_text.go"}},
		{&browseScreen{}, []string{"browse.go"}},
		{&objectScreen{}, []string{"object.go"}},
		{&xrayScreen{}, []string{"xray.go"}},
		{&pulseScreen{}, []string{"pulse.go"}},
		{&sanitizeScreen{}, []string{"sanitize.go"}},
		{&kafkaTopicsScreen{}, []string{"kafka.go"}},
		{&kafkaRecordsScreen{}, []string{"kafkarecords.go"}},
		{&kafkaZoomScreen{}, []string{"kafkazoom.go"}},
		{&logsScreen{}, []string{"logs.go"}},
		{&journalScreen{}, []string{"journal.go", "journalgroup.go"}},
		{&callScreen{}, []string{"journalcall.go"}},
		{&zoomScreen{}, []string{"zoom.go"}},
		{&requestScreen{}, []string{"requesttree.go"}},
		{&podSelector{}, []string{"podselect.go"}},
	} {
		title, listed := helpActions(tc.s)
		if title == "" {
			t.Errorf("%T has no help", tc.s)
			continue
		}
		for a := range actionsIn(t, tc.files...) {
			if !slices.Contains(listed, a) && !slices.Contains(globalActions, a) {
				t.Errorf("%s: %s (%s) is handled but not in the help", title, a, strings.Join(defaultKeys[a], " "))
			}
		}
	}
}

// TestEveryActionIsDescribed: every action has a help text and a group, and the config reference lists it with
// its default keys, so ui.yaml's keymap can name it.
func TestEveryActionIsDescribed(t *testing.T) {
	doc := readConfigDoc(t)
	for a, keys := range defaultKeys {
		info, ok := actions[a]
		if !ok || info.desc == "" || !slices.Contains(helpGroups, info.group) {
			t.Errorf("%s has no help text or group", a)
		}
		row := "| `" + string(a) + "` |"
		i := strings.Index(doc, row)
		if i < 0 {
			t.Errorf("docs/CONFIG.md does not list the action %s", a)
			continue
		}
		line := doc[i : i+strings.IndexByte(doc[i:], '\n')]
		for _, k := range keys {
			if !strings.Contains(line, "`"+k+"`") {
				t.Errorf("docs/CONFIG.md: %s does not show its default key %q: %s", a, k, line)
			}
		}
	}
}

func readConfigDoc(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile("../../../../docs/CONFIG.md")
	if err != nil {
		t.Fatal(err)
	}
	doc := string(b)
	i := strings.Index(doc, "### Keymap actions")
	if i < 0 {
		t.Fatal("docs/CONFIG.md has no Keymap actions section")
	}
	end := strings.Index(doc[i+1:], "\n### ")
	if end < 0 {
		return doc[i:]
	}
	return doc[i : i+1+end]
}
