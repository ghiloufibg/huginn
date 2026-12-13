package domain

import (
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
)

// RenderYAML writes a decoded JSON tree (maps, slices, strings, numbers,
// bools, nil) as YAML, keys sorted. It is not a general YAML library: it
// writes what the API returns, readably, and nothing else. Strings that
// would read as another type, or that need it, are quoted; strings with
// line breaks are written as block scalars.
func RenderYAML(v any) string {
	var b strings.Builder
	switch t := v.(type) {
	case map[string]any:
		if len(t) == 0 {
			return "{}\n"
		}
		writeMap(&b, t, 0)
	case []any:
		if len(t) == 0 {
			return "[]\n"
		}
		writeList(&b, t, 0)
	default:
		b.WriteString(scalar(v))
		b.WriteString("\n")
	}
	return b.String()
}

func indent(n int) string { return strings.Repeat("  ", n) }

func writeMap(b *strings.Builder, m map[string]any, depth int) {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		writeEntry(b, indent(depth)+key(k)+":", m[k], depth)
	}
}

// writeEntry writes "prefix value" or "prefix" + a nested block.
func writeEntry(b *strings.Builder, prefix string, v any, depth int) {
	switch t := v.(type) {
	case map[string]any:
		if len(t) == 0 {
			b.WriteString(prefix + " {}\n")
			return
		}
		b.WriteString(prefix + "\n")
		writeMap(b, t, depth+1)
	case []any:
		if len(t) == 0 {
			b.WriteString(prefix + " []\n")
			return
		}
		b.WriteString(prefix + "\n")
		writeList(b, t, depth) // lists sit at the key's indent, as kubectl writes them
	case string:
		if strings.Contains(t, "\n") && blockSafe(t) {
			writeBlock(b, prefix, t, depth)
			return
		}
		b.WriteString(prefix + " " + scalar(t) + "\n")
	default:
		b.WriteString(prefix + " " + scalar(v) + "\n")
	}
}

func writeList(b *strings.Builder, l []any, depth int) {
	for _, it := range l {
		switch t := it.(type) {
		case map[string]any:
			if len(t) == 0 {
				b.WriteString(indent(depth) + "- {}\n")
				continue
			}
			// "- first: x" then the other keys aligned under it.
			var sub strings.Builder
			writeMap(&sub, t, depth+1)
			text := sub.String()
			pad := indent(depth + 1)
			b.WriteString(indent(depth) + "- " + strings.TrimPrefix(text, pad))
		case []any:
			if len(t) == 0 {
				b.WriteString(indent(depth) + "- []\n")
				continue
			}
			b.WriteString(indent(depth) + "-\n")
			writeList(b, t, depth+1)
		case string:
			if strings.Contains(t, "\n") && blockSafe(t) {
				writeBlock(b, indent(depth)+"-", t, depth)
				continue
			}
			b.WriteString(indent(depth) + "- " + scalar(t) + "\n")
		default:
			b.WriteString(indent(depth) + "- " + scalar(it) + "\n")
		}
	}
}

func writeBlock(b *strings.Builder, prefix, s string, depth int) {
	chomp := "|"
	switch {
	case !strings.HasSuffix(s, "\n"):
		chomp = "|-"
	case strings.HasSuffix(s, "\n\n"):
		chomp = "|+"
	}
	b.WriteString(prefix + " " + chomp + "\n")
	body := strings.TrimSuffix(s, "\n")
	if chomp == "|+" {
		body = strings.TrimSuffix(s, "\n")
	}
	for _, line := range strings.Split(body, "\n") {
		if line == "" {
			b.WriteString("\n")
			continue
		}
		b.WriteString(indent(depth+1) + line + "\n")
	}
}

// key writes a map key, quoted when it would not read as one.
func key(k string) string {
	if plain(k) {
		return k
	}
	return strconv.Quote(k)
}

func scalar(v any) string {
	switch t := v.(type) {
	case nil:
		return "null"
	case bool:
		return strconv.FormatBool(t)
	case string:
		if plain(t) {
			return t
		}
		return strconv.Quote(t)
	case json.Number:
		return t.String()
	case float64:
		if t == math.Trunc(t) && math.Abs(t) < 1e15 {
			return strconv.FormatInt(int64(t), 10)
		}
		return strconv.FormatFloat(t, 'g', -1, 64)
	case int:
		return strconv.Itoa(t)
	case int64:
		return strconv.FormatInt(t, 10)
	}
	return strconv.Quote(fmt.Sprint(v))
}

// plain tells whether s can be written without quotes and still read back
// as the same string.
func plain(s string) bool {
	if s == "" {
		return false
	}
	switch strings.ToLower(s) {
	case "null", "~", "true", "false", "yes", "no", "on", "off", "y", "n":
		return false
	}
	if _, err := strconv.ParseFloat(s, 64); err == nil {
		return false
	}
	if strings.ContainsAny(s[:1], "?:,[]{}#&*!|>'\"%@` ") || s == "-" || strings.HasPrefix(s, "- ") {
		return false
	}
	if strings.HasSuffix(s, " ") || strings.HasSuffix(s, ":") {
		return false
	}
	if strings.Contains(s, ": ") || strings.Contains(s, " #") || strings.ContainsAny(s, "\t\r\x00") {
		return false
	}
	for _, r := range s {
		if r < 0x20 || r == 0x7f {
			return false
		}
	}
	return true
}

// blockSafe tells whether a multi-line text can be written as a block scalar:
// no control character other than line breaks and tabs, so that nothing an
// application wrote can move the cursor of the terminal (such a text is
// quoted, its controls escaped), and no text that would read as the block's
// own markup.
func blockSafe(s string) bool {
	for _, r := range s {
		if (r < 0x20 && r != '\n' && r != '\t') || r == 0x7f || (r >= 0x80 && r < 0xa0) {
			return false
		}
	}
	return !strings.HasPrefix(s, " ") && !strings.HasPrefix(s, "\n")
}
