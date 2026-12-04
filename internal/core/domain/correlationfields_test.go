package domain

import (
	"strings"
	"testing"
)

const fieldTestID = "3f2a91c4-1b7e-4d0a-9c55-0e6a7d8b2f10"

func testFields(t *testing.T, names ...string) CorrelationFields {
	t.Helper()
	f, err := NewCorrelationFields(names, "")
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func TestCorrelationFieldsFindTheIdInEveryLineShape(t *testing.T) {
	f := testFields(t, "correlationId", "correlation-id", "X-Correlation-ID", "x-request-id")
	id, _ := ParseCorrelationID(fieldTestID)
	up := strings.ToUpper(fieldTestID)
	match := []string{
		`{"level":"INFO","correlationId":"` + fieldTestID + `","msg":"ok"}`,         // JSON key
		`{"correlationid": "` + up + `"}`,                                           // name and value in another case
		`route=/v1 correlation-id=` + fieldTestID + ` - Order created`,              // key=value (MDC text)
		`headers: X-Correlation-ID: ` + fieldTestID,                                 // header
		`{"message":"{\"x-request-id\":\"` + fieldTestID + `\"}"}`,                  // JSON escaped in a string
		`{"headers":{"x-request-id":"other","X-Request-ID":"` + fieldTestID + `"}}`, // the second of two
		`correlation-id='` + fieldTestID + `'`,                                      // single quotes
	}
	for _, line := range match {
		if !f.Matches(line, id) {
			t.Errorf("no match in %s", line)
		}
	}
	noMatch := []string{
		`{"traceId":"` + fieldTestID + `"}`,                                 // not a configured name
		`my-correlation-id=` + fieldTestID,                                  // a longer name is another field
		`correlationIdx=` + fieldTestID,                                     // idem
		`correlation-id=` + fieldTestID + `0`,                               // a longer value is another id
		`correlation-id=` + strings.Replace(fieldTestID, "3f2a", "4f2a", 1), // another id
		`request ` + fieldTestID + ` failed`,                                // the id in the text only
	}
	for _, line := range noMatch {
		if f.Matches(line, id) {
			t.Errorf("unexpected match in %s", line)
		}
	}
	if got := f.Find(`a correlationId=` + fieldTestID + ` b`); got != fieldTestID {
		t.Errorf("Find = %q", got)
	}
}

func TestCorrelationFieldsWithoutNamesFindNothing(t *testing.T) {
	f := testFields(t)
	id, _ := ParseCorrelationID(fieldTestID)
	if f.Enabled() || f.Matches("correlationId="+fieldTestID, id) || f.Find("correlationId="+fieldTestID) != "" {
		t.Error("no names configured: nothing matches")
	}
}

func TestCorrelationFieldsCustomPattern(t *testing.T) {
	f, err := NewCorrelationFields([]string{"req"}, `[0-9a-f]{32}`)
	if err != nil {
		t.Fatal(err)
	}
	id, _ := ParseCorrelationID("0123456789abcdef0123456789abcdef")
	if !f.Matches("req=0123456789abcdef0123456789abcdef", id) {
		t.Error("a configured pattern replaces the UUID shape")
	}
}

func TestCorrelationFieldsRejectBadConfig(t *testing.T) {
	for _, tc := range []struct {
		names   []string
		pattern string
		want    string
	}{
		{[]string{"a"}, `[`, "invalid id pattern"},
		{[]string{"a"}, `x*`, "empty value"},
		{[]string{"a", " "}, ``, "empty"},
	} {
		if _, err := NewCorrelationFields(tc.names, tc.pattern); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%v %q: err %v, want %q", tc.names, tc.pattern, err, tc.want)
		}
	}
}
