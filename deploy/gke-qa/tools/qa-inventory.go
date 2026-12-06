//go:build ignore

// qa-inventory: the denominator and the gate of the M25 QA
// (docs/plan/M25-gke-full-qa.md §1). It is a QA tool, not part of Huginn:
//
//	go run ./deploy/gke-qa/tools/qa-inventory.go inventory [-bin ./bin/huginn] [-ledger deploy/gke-qa/m25/coverage.tsv]
//	go run ./deploy/gke-qa/tools/qa-inventory.go check     [-ledger deploy/gke-qa/m25/coverage.tsv]
//
// inventory reads the code and writes one row per item, never typed by hand:
// actions and their default keys (keys.go), help groups (help.go), screens
// and popups (layoutScreens in layout_test.go), CLI commands and flags
// (--help of -bin, when given), themes x sizes, and the sections of
// docs/CONFIG.md. Rows already in the ledger keep their test id, evidence,
// result and reason; rows whose item no longer exists are dropped and
// reported. It also cross-checks keys.go, the help groups and the README key
// tables: a key present in one and missing from another is written as a
// "crosscheck" row, which the gate then asks to be explained.
//
// check fails (exit 1) when a row has neither a test id nor a written reason.
//
// Ledger columns: item, kind, test_id, evidence, result, reason.
package main

import (
	"bufio"
	"flag"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
)

const tuiDir = "internal/adapters/driving/tui"

type row struct {
	item, kind, testID, evidence, result, reason string
}

func (r row) fields() []string {
	return []string{r.item, r.kind, r.testID, r.evidence, r.result, r.reason}
}

func main() {
	if len(os.Args) < 2 || (os.Args[1] != "inventory" && os.Args[1] != "check" && os.Args[1] != "record") {
		fmt.Fprintln(os.Stderr, "usage: qa-inventory inventory|check|record [flags]")
		os.Exit(2)
	}
	cmd := os.Args[1]
	fs := flag.NewFlagSet(cmd, flag.ExitOnError)
	root := fs.String("root", ".", "repository root")
	ledger := fs.String("ledger", "deploy/gke-qa/m25/coverage.tsv", "ledger file, relative to -root")
	bin := fs.String("bin", "", "huginn binary whose --help lists the CLI (optional)")
	from := fs.String("from", "", "record: a TSV of item, kind, test_id, evidence, result, reason to merge into the ledger")
	_ = fs.Parse(os.Args[2:])
	path := filepath.Join(*root, *ledger)

	switch cmd {
	case "inventory":
		if err := inventory(*root, path, *bin); err != nil {
			fmt.Fprintln(os.Stderr, "qa-inventory:", err)
			os.Exit(1)
		}
	case "record":
		if *from == "" {
			fmt.Fprintln(os.Stderr, "qa-inventory: record needs -from FILE")
			os.Exit(2)
		}
		if err := record(path, *from); err != nil {
			fmt.Fprintln(os.Stderr, "qa-inventory:", err)
			os.Exit(1)
		}
	case "check":
		rows, err := readLedger(path)
		if err != nil {
			fmt.Fprintln(os.Stderr, "qa-inventory:", err)
			os.Exit(1)
		}
		if gate(rows) > 0 {
			os.Exit(1)
		}
	}
}

// gate prints every row with neither a test id nor a reason and returns their number.
func gate(rows []row) int {
	open, bad := 0, 0
	for _, r := range rows {
		switch {
		case r.testID == "" && r.reason == "":
			bad++
			fmt.Printf("OPEN  %-10s %s\n", r.kind, r.item)
		case r.result == "":
			open++
		}
	}
	fmt.Printf("%d rows, %d without test id or reason, %d with a test id but no result yet\n", len(rows), bad, open)
	return bad
}

func inventory(root, path, bin string) error {
	var rows []row
	add := func(kind, item string) { rows = append(rows, row{item: item, kind: kind}) }

	consts, defaults, err := parseKeys(filepath.Join(root, tuiDir, "keys.go"))
	if err != nil {
		return err
	}
	groups, global, err := parseHelp(filepath.Join(root, tuiDir, "help.go"))
	if err != nil {
		return err
	}
	for _, name := range sortedKeys(consts) {
		add("action", consts[name])
	}
	for _, g := range sortedKeys(groups) {
		add("help", g)
	}
	screens, err := parseLayoutScreens(filepath.Join(root, tuiDir, "layout_test.go"))
	if err != nil {
		return err
	}
	for _, s := range screens {
		add("screen", s)
	}
	for _, theme := range []string{"auto", "light", "dark", "accessible", "classic", "none"} {
		for _, size := range []string{"40x10", "80x24", "120x30", "220x50"} {
			add("matrix", "theme="+theme+" size="+size)
		}
	}
	if bin != "" {
		cli, err := parseCLI(bin)
		if err != nil {
			return err
		}
		for _, c := range cli {
			add("cli", c)
		}
		for _, c := range []string{"exit 0", "exit 1", "exit 2"} {
			add("cli", c)
		}
	}
	heads, err := configSections(filepath.Join(root, "docs/CONFIG.md"))
	if err != nil {
		return err
	}
	for _, h := range heads {
		add("config", h)
	}

	readmeKeyCol, readmeAny, err := readmeKeys(filepath.Join(root, "README.md"))
	if err != nil {
		return err
	}
	for _, f := range crossCheck(consts, defaults, groups, global, readmeKeyCol, readmeAny) {
		add("crosscheck", f)
	}

	old, _ := readLedger(path) // a missing ledger is a first run
	byItem := map[string]row{}
	for _, r := range old {
		byItem[r.kind+"\x00"+r.item] = r
	}
	seen := map[string]bool{}
	var added int
	for i, r := range rows {
		k := r.kind + "\x00" + r.item
		seen[k] = true
		if o, ok := byItem[k]; ok {
			rows[i] = o
		} else {
			added++
		}
	}
	var dropped []string
	for _, o := range old {
		if !seen[o.kind+"\x00"+o.item] {
			dropped = append(dropped, o.kind+" "+o.item)
		}
	}
	sort.SliceStable(rows, func(i, j int) bool {
		if rows[i].kind != rows[j].kind {
			return rows[i].kind < rows[j].kind
		}
		return rows[i].item < rows[j].item
	})
	if err := writeLedger(path, rows); err != nil {
		return err
	}
	counts := map[string]int{}
	for _, r := range rows {
		counts[r.kind]++
	}
	fmt.Printf("%s: %d rows (%d new)", path, len(rows), added)
	for _, k := range sortedKeys(counts) {
		fmt.Printf("  %s=%d", k, counts[k])
	}
	fmt.Println()
	for _, d := range dropped {
		fmt.Println("dropped (no longer in the code):", d)
	}
	return nil
}

// parseKeys returns the Act constants (identifier -> action name) and the
// default keys of each identifier.
func parseKeys(file string) (map[string]string, map[string][]string, error) {
	f, err := parser.ParseFile(token.NewFileSet(), file, nil, 0)
	if err != nil {
		return nil, nil, err
	}
	consts := map[string]string{}
	defaults := map[string][]string{}
	ast.Inspect(f, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.ValueSpec:
			for i, id := range x.Names {
				if strings.HasPrefix(id.Name, "Act") && i < len(x.Values) {
					if lit, ok := x.Values[i].(*ast.BasicLit); ok && lit.Kind == token.STRING {
						consts[id.Name], _ = strconv.Unquote(lit.Value)
					}
				}
			}
			if len(x.Names) == 1 && x.Names[0].Name == "defaultKeys" && len(x.Values) == 1 {
				if cl, ok := x.Values[0].(*ast.CompositeLit); ok {
					for _, e := range cl.Elts {
						kv, ok := e.(*ast.KeyValueExpr)
						if !ok {
							continue
						}
						id, ok := kv.Key.(*ast.Ident)
						val, ok2 := kv.Value.(*ast.CompositeLit)
						if !ok || !ok2 {
							continue
						}
						for _, k := range val.Elts {
							if lit, ok := k.(*ast.BasicLit); ok {
								s, _ := strconv.Unquote(lit.Value)
								defaults[id.Name] = append(defaults[id.Name], s)
							}
						}
					}
				}
			}
		}
		return true
	})
	if len(consts) == 0 || len(defaults) == 0 {
		return nil, nil, fmt.Errorf("%s: no actions or no defaultKeys found: has keys.go changed shape?", file)
	}
	return consts, defaults, nil
}

// parseHelp returns the actions of each help group (helpActions) and the
// global ones (globalActions), as identifiers.
func parseHelp(file string) (map[string][]string, []string, error) {
	f, err := parser.ParseFile(token.NewFileSet(), file, nil, 0)
	if err != nil {
		return nil, nil, err
	}
	groups := map[string][]string{}
	var global []string
	idents := func(n ast.Node) (out []string) {
		ast.Inspect(n, func(n ast.Node) bool {
			if id, ok := n.(*ast.Ident); ok && strings.HasPrefix(id.Name, "Act") {
				out = append(out, id.Name)
			}
			return true
		})
		return out
	}
	ast.Inspect(f, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.FuncDecl:
			if x.Name.Name != "helpActions" {
				return true
			}
			ast.Inspect(x.Body, func(n ast.Node) bool {
				ret, ok := n.(*ast.ReturnStmt)
				if !ok || len(ret.Results) != 2 {
					return true
				}
				title, ok := ret.Results[0].(*ast.BasicLit)
				if !ok {
					return true
				}
				t, _ := strconv.Unquote(title.Value)
				if t != "" {
					groups[t] = idents(ret.Results[1])
				}
				return true
			})
		case *ast.ValueSpec:
			if len(x.Names) == 1 && x.Names[0].Name == "globalActions" && len(x.Values) == 1 {
				global = idents(x.Values[0])
			}
		}
		return true
	})
	if len(groups) == 0 || len(global) == 0 {
		return nil, nil, fmt.Errorf("%s: no help groups found: has helpActions changed shape?", file)
	}
	return groups, global, nil
}

// parseLayoutScreens returns the names of layoutScreens, which open every
// screen, popup and error state of the TUI.
func parseLayoutScreens(file string) ([]string, error) {
	f, err := parser.ParseFile(token.NewFileSet(), file, nil, 0)
	if err != nil {
		return nil, err
	}
	var names []string
	ast.Inspect(f, func(n ast.Node) bool {
		vs, ok := n.(*ast.ValueSpec)
		if !ok || len(vs.Names) != 1 || vs.Names[0].Name != "layoutScreens" || len(vs.Values) != 1 {
			return true
		}
		cl, ok := vs.Values[0].(*ast.CompositeLit)
		if !ok {
			return true
		}
		for _, e := range cl.Elts {
			if el, ok := e.(*ast.CompositeLit); ok && len(el.Elts) > 0 {
				if lit, ok := el.Elts[0].(*ast.BasicLit); ok {
					s, _ := strconv.Unquote(lit.Value)
					names = append(names, s)
				}
			}
		}
		return false
	})
	if len(names) == 0 {
		return nil, fmt.Errorf("%s: no layoutScreens found", file)
	}
	return names, nil
}

var flagRe = regexp.MustCompile(`(?m)^\s+(?:-\w, )?(--[a-z][a-z0-9-]*)`)

// parseCLI lists the commands and flags that `huginn ... --help` prints.
func parseCLI(bin string) ([]string, error) {
	var out []string
	for _, c := range [][]string{nil, {"kafka"}, {"kafka", "check"}, {"kafka", "read"}, {"trace"}, {"completion"}} {
		name := "huginn " + strings.Join(c, " ")
		name = strings.TrimSpace(name)
		b, err := exec.Command(bin, append(slices.Clone(c), "--help")...).CombinedOutput()
		if err != nil {
			return nil, fmt.Errorf("%s --help: %w", name, err)
		}
		out = append(out, name)
		seen := map[string]bool{}
		for _, m := range flagRe.FindAllStringSubmatch(string(b), -1) {
			if !seen[m[1]] {
				seen[m[1]] = true
				out = append(out, name+" "+m[1])
			}
		}
	}
	return out, nil
}

func configSections(file string) ([]string, error) {
	f, err := os.Open(file)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var out []string
	inFence := false
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	for sc.Scan() {
		line := sc.Text()
		if strings.HasPrefix(line, "```") {
			inFence = !inFence
		}
		if !inFence && strings.HasPrefix(line, "## ") {
			out = append(out, strings.TrimSpace(strings.TrimPrefix(line, "## ")))
		}
	}
	return out, sc.Err()
}

var tickRe = regexp.MustCompile("`([^`]+)`")
var rangeRe = regexp.MustCompile("`([^`])`…`([^`])`")
var longWord = regexp.MustCompile(`[A-Za-z]{2,}`)

var alias = map[string]string{"pgdn": "pgdown", "↑": "up", "↓": "down", "←": "left", "→": "right", "F1": "f1", "F2": "f2", "ctrl+pgdn": "ctrl+pgdown"}

// readmeKeys returns the key-like tokens of the README sections that hold
// key tables ("Keys (…)" and the Kafka screens): those of the key column,
// and those mentioned anywhere in a table row (the description column names
// the AZERTY row, for example).
func readmeKeys(file string) (keyCol, anywhere map[string]bool, err error) {
	b, err := os.ReadFile(file)
	if err != nil {
		return nil, nil, err
	}
	keyCol, anywhere = map[string]bool{}, map[string]bool{}
	in := false
	for line := range strings.SplitSeq(string(b), "\n") {
		if strings.HasPrefix(line, "## ") {
			in = strings.HasPrefix(line, "## Keys") || strings.HasPrefix(line, "## Kafka screens")
			continue
		}
		if !in || !strings.HasPrefix(line, "|") {
			continue
		}
		cell, _, _ := strings.Cut(strings.TrimPrefix(line, "|"), "|")
		tokens(cell, keyCol)
		tokens(line, anywhere)
	}
	if len(keyCol) == 0 {
		return nil, nil, fmt.Errorf("%s: no key tables found", file)
	}
	return keyCol, anywhere, nil
}

// tokens adds the keys written in backticks in text to into.
func tokens(text string, into map[string]bool) {
	for _, m := range rangeRe.FindAllStringSubmatch(text, -1) {
		for r := []rune(m[1])[0]; r <= []rune(m[2])[0]; r++ {
			into[string(r)] = true
		}
	}
	for _, m := range tickRe.FindAllStringSubmatch(text, -1) {
		t := m[1]
		into[norm(t)] = true
		if !longWord.MatchString(t) { // a run of symbols, e.g. the AZERTY row
			for _, r := range t {
				into[norm(string(r))] = true
			}
		}
		for p := range strings.SplitSeq(t, " / ") {
			into[norm(strings.TrimSpace(p))] = true
		}
	}
}

func norm(s string) string {
	if a, ok := alias[s]; ok {
		return a
	}
	return s
}

// crossCheck returns one line per disagreement between keys.go, the help
// groups and the README key tables.
func crossCheck(consts map[string]string, defaults map[string][]string, groups map[string][]string, global []string, readmeKeyCol, readmeAny map[string]bool) []string {
	var out []string
	inHelp := map[string]bool{}
	for _, g := range groups {
		for _, a := range g {
			inHelp[a] = true
		}
	}
	for _, a := range global {
		inHelp[a] = true
	}
	known := map[string]bool{}
	for id, keys := range defaults {
		if _, ok := consts[id]; !ok {
			out = append(out, fmt.Sprintf("keys.go: defaultKeys has %s, which is no action constant", id))
		}
		for _, k := range keys {
			known[k] = true
			if !readmeAny[norm(k)] {
				out = append(out, fmt.Sprintf("key %q of %s is in keys.go but in no README key table", k, consts[id]))
			}
		}
	}
	for id, name := range consts {
		if _, ok := defaults[id]; !ok {
			out = append(out, fmt.Sprintf("action %s has no default key", name))
		}
		if !inHelp[id] {
			out = append(out, fmt.Sprintf("action %s is in no help group", name))
		}
	}
	keyLike := regexp.MustCompile(`^(ctrl\+\S+|shift\+\S+|f\d+|esc|enter|tab|space|pgup|pgdown|home|end|up|down|left|right|\S)$`)
	for t := range readmeKeyCol {
		if keyLike.MatchString(t) && !known[t] {
			out = append(out, fmt.Sprintf("README lists key %q that is in no default binding", t))
		}
	}
	sort.Strings(out)
	return out
}

func readLedger(path string) ([]row, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var rows []row
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	first := true
	for sc.Scan() {
		if first {
			first = false
			continue // header
		}
		p := strings.Split(sc.Text(), "\t")
		for len(p) < 6 {
			p = append(p, "")
		}
		rows = append(rows, row{p[0], p[1], p[2], p[3], p[4], p[5]})
	}
	return rows, sc.Err()
}

func writeLedger(path string, rows []row) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	var sb strings.Builder
	sb.WriteString("item\tkind\ttest_id\tevidence\tresult\treason\n")
	for _, r := range rows {
		f := r.fields()
		for i := range f {
			f[i] = strings.NewReplacer("\t", " ", "\n", " ").Replace(f[i])
		}
		sb.WriteString(strings.Join(f, "\t"))
		sb.WriteByte('\n')
	}
	return os.WriteFile(path, []byte(sb.String()), 0o644)
}

func sortedKeys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// record merges the rows of a results file into the ledger, by kind and item:
// a non-empty test id, evidence, result or reason replaces the ledger's. An item
// the ledger does not hold is an error: the ledger is the denominator, and it
// is written by inventory only.
func record(path, from string) error {
	rows, err := readLedger(path)
	if err != nil {
		return err
	}
	updates, err := readLedger(from)
	if err != nil {
		return err
	}
	idx := map[string]int{}
	for i, r := range rows {
		idx[r.kind+"\x00"+r.item] = i
	}
	var missing []string
	for _, u := range updates {
		i, ok := idx[u.kind+"\x00"+u.item] // same columns as the ledger
		if !ok {
			missing = append(missing, u.kind+" "+u.item)
			continue
		}
		r := &rows[i]
		for _, p := range []struct {
			dst *string
			src string
		}{{&r.testID, u.testID}, {&r.evidence, u.evidence}, {&r.result, u.result}, {&r.reason, u.reason}} {
			if p.src != "" {
				*p.dst = p.src
			}
		}
	}
	if err := writeLedger(path, rows); err != nil {
		return err
	}
	fmt.Printf("%s: %d rows updated\n", path, len(updates)-len(missing))
	for _, m := range missing {
		fmt.Println("not in the ledger:", m)
	}
	return nil
}
