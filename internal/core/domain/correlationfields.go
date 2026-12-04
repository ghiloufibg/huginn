package domain

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
)

// UUIDPattern is the shape of a UUID (RFC 9562, 8-4-4-4-12 hexadecimal
// digits), written as the UUID pattern of grok (logstash-patterns-core),
// which log pipelines have long used to extract them.
const UUIDPattern = `[A-Fa-f0-9]{8}-(?:[A-Fa-f0-9]{4}-){3}[A-Fa-f0-9]{12}`

// CorrelationFields finds the ids of named fields in the text of a log line,
// whatever its format: a JSON key ("correlationId":"…"), a key=value pair
// (correlation-id=…) or a header (X-Correlation-ID: …). It lets the
// correlation search find lines by an id other than their trace_id (D-086).
// The names are the user's (the config folder): the zero value has none
// and finds nothing.
type CorrelationFields struct {
	re    *regexp.Regexp
	value int // index of the value's group
}

// NewCorrelationFields matches the fields named names (ignoring case, as
// HTTP headers are) whose value has the shape valuePattern, a regular
// expression; empty means UUIDPattern. A name matches only whole: the
// name correlation-id does not match x-correlation-id.
func NewCorrelationFields(names []string, valuePattern string) (CorrelationFields, error) {
	if valuePattern == "" {
		valuePattern = UUIDPattern
	}
	v, err := regexp.Compile(valuePattern)
	if err != nil {
		return CorrelationFields{}, fmt.Errorf("invalid id pattern: %w", err)
	}
	if v.MatchString("") {
		return CorrelationFields{}, errors.New("the id pattern matches an empty value")
	}
	if len(names) == 0 {
		return CorrelationFields{}, nil
	}
	quoted := make([]string, len(names))
	for i, n := range names {
		n = strings.TrimSpace(n)
		if n == "" {
			return CorrelationFields{}, ErrEmptyFieldName
		}
		quoted[i] = regexp.QuoteMeta(n)
	}
	// Before the name: the start or a character that cannot be part of
	// it. Around it: quotes, escaped in a JSON string held by a field.
	// Between name and value: ':' or '=' and spaces. After the value: the
	// end or a character that cannot continue it.
	expr := `(?i)(?:^|[^\w-])\\?["']?(?:` + strings.Join(quoted, "|") + `)\\?["']?\s*[:=]\s*\\?["']?` +
		`(?P<value>` + valuePattern + `)(?:[^\w-]|$)`
	re, err := regexp.Compile(expr)
	if err != nil {
		return CorrelationFields{}, fmt.Errorf("invalid id pattern: %w", err)
	}
	return CorrelationFields{re: re, value: re.SubexpIndex("value")}, nil
}

// ErrEmptyFieldName reports an empty name among the fields.
var ErrEmptyFieldName = errors.New("a field name is empty")

// Enabled reports whether some field names are configured.
func (f CorrelationFields) Enabled() bool { return f.re != nil }

// Matches reports whether one of the fields of text holds id.
func (f CorrelationFields) Matches(text string, id CorrelationID) bool {
	if f.re == nil {
		return false
	}
	for _, m := range f.re.FindAllStringSubmatch(text, -1) {
		if id.Equal(m[f.value]) {
			return true
		}
	}
	return false
}

// Find returns the value of the first field of text, or "".
func (f CorrelationFields) Find(text string) string {
	if f.re == nil {
		return ""
	}
	if m := f.re.FindStringSubmatch(text); m != nil {
		return m[f.value]
	}
	return ""
}
