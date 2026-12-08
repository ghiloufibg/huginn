package domain

import (
	"strings"
	"testing"
	"time"
)

const testUUID = "3f2a91c4-1b7e-4d0a-9c55-0e6a7d8b2f10"

func TestParseCorrelationID(t *testing.T) {
	tests := []struct {
		name    string
		in      string
		want    string // String() of the id, "" when an error is expected
		wantErr string
	}{
		{name: "uuid", in: testUUID, want: testUUID},
		{name: "upper case", in: strings.ToUpper(testUUID), want: testUUID},
		{name: "spaces around", in: "  " + testUUID + " \n", want: testUUID},
		{name: "braces", in: "{" + testUUID + "}", want: testUUID},
		{name: "urn prefix", in: "urn:uuid:" + testUUID, want: testUUID},
		// M25: a pasted id keeps the quotes of the JSON or shell line it was copied from.
		{name: "double quotes", in: `"` + testUUID + `"`, want: testUUID},
		{name: "single quotes", in: "'" + testUUID + "'", want: testUUID},
		{name: "backticks", in: "`" + testUUID + "`", want: testUUID},
		{name: "json field tail", in: `"` + testUUID + `",`, want: testUUID},
		{name: "quotes and spaces", in: " \t\"" + testUUID + "\" \n", want: testUUID},
		{name: "quoted braces", in: `"{` + testUUID + `}"`, want: testUUID},
		{name: "unmatched quote kept", in: `"` + testUUID, want: `"` + testUUID},
		{name: "empty quotes", in: `""`, wantErr: "empty"},
		{name: "urn prefix upper case", in: "URN:UUID:" + testUUID, want: testUUID},
		{name: "opaque id", in: "d04b1995", want: "d04b1995"},
		{name: "opaque mixed case", in: "Req-AbC123", want: "req-abc123"},
		{name: "empty", in: "  ", wantErr: "empty"},
		{name: "empty braces", in: "{}", wantErr: "empty"},
		{name: "space inside", in: "3f2a91c4 1b7e", wantErr: "spaces"},
		{name: "too short", in: "abc123", wantErr: "too short"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			id, err := ParseCorrelationID(tt.in)
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("ParseCorrelationID(%q) error = %v, want one containing %q", tt.in, err, tt.wantErr)
				}
				if !id.IsZero() {
					t.Errorf("a rejected id must be the zero value, got %q", id)
				}
				return
			}
			if err != nil {
				t.Fatalf("ParseCorrelationID(%q): %v", tt.in, err)
			}
			if id.String() != tt.want {
				t.Errorf("String() = %q, want %q", id, tt.want)
			}
		})
	}
}

func TestCorrelationIDEqual(t *testing.T) {
	id, _ := ParseCorrelationID(testUUID)
	for value, want := range map[string]bool{
		testUUID:                    true,
		strings.ToUpper(testUUID):   true,
		" " + testUUID + " ":        true,
		"3f2a91c4-1b7e-4d0a-9c55-0": false,
		testUUID + "1":              false,
		"":                          false,
	} {
		if got := id.Equal(value); got != want {
			t.Errorf("Equal(%q) = %v, want %v", value, got, want)
		}
	}
	if (CorrelationID{}).Equal("") {
		t.Error("the zero id must equal nothing")
	}
}

func TestCorrelationIDMatchesRaw(t *testing.T) {
	id, _ := ParseCorrelationID(testUUID)
	mixed, _ := ParseCorrelationID("Req-AbC123")
	tests := []struct {
		name string
		id   CorrelationID
		line string
		want bool
	}{
		{"in json", id, `{"message":"hello","correlationId":"` + testUUID + `"}`, true},
		{"upper case in the line", id, `x-request-id: ` + strings.ToUpper(testUUID), true},
		{"in the middle of text", id, `handling ` + testUUID + ` for user`, true},
		{"another id", id, `{"correlationId":"00000000-0000-4000-8000-000000000000"}`, false},
		{"a prefix of the id", id, `id=3f2a91c4-1b7e-4d0a-9c55`, false},
		{"empty line", id, ``, false},
		{"opaque id as typed", mixed, `traceparent Req-AbC123 end`, true},
		{"opaque id in lower case", mixed, `req-abc123`, true},
		{"zero id matches nothing", CorrelationID{}, `anything`, false},
	}
	for _, tt := range tests {
		if got := tt.id.MatchesRaw(tt.line); got != tt.want {
			t.Errorf("%s: MatchesRaw(%q) = %v, want %v", tt.name, tt.line, got, tt.want)
		}
	}
}

func TestCompareCorrelated(t *testing.T) {
	base := time.Date(2026, 11, 29, 10, 0, 0, 0, time.UTC)
	at := func(d time.Duration) time.Time { return base.Add(d) }
	tests := []struct {
		name string
		a, b LogEntry
		want int
	}{
		{"earlier application time first", LogEntry{Time: at(0)}, LogEntry{Time: at(time.Second)}, -1},
		{"later application time last", LogEntry{Time: at(time.Second)}, LogEntry{Time: at(0)}, 1},
		{"application time wins over received", LogEntry{Time: at(0), Received: at(9 * time.Second)}, LogEntry{Time: at(time.Second), Received: at(2 * time.Second)}, -1},
		{"same time: received breaks the tie", LogEntry{Time: at(0), Received: at(time.Second)}, LogEntry{Time: at(0), Received: at(2 * time.Second)}, -1},
		{"no application time: received is used", LogEntry{Received: at(time.Second)}, LogEntry{Time: at(2 * time.Second)}, -1},
		{"equal", LogEntry{Time: at(0), Received: at(0)}, LogEntry{Time: at(0), Received: at(0)}, 0},
	}
	for _, tt := range tests {
		if got := CompareCorrelated(&tt.a, &tt.b); got != tt.want {
			t.Errorf("%s: got %d, want %d", tt.name, got, tt.want)
		}
	}
}

func TestSortCorrelatedIsStableAcrossPods(t *testing.T) {
	base := time.Date(2026, 11, 29, 10, 0, 0, 0, time.UTC)
	entries := []LogEntry{
		{Pod: "b-1", Message: "third", Time: base.Add(300 * time.Millisecond)},
		{Pod: "a-1", Message: "first", Time: base},
		{Pod: "c-0", Message: "tie 1", Time: base.Add(100 * time.Millisecond)},
		{Pod: "d-0", Message: "tie 2", Time: base.Add(100 * time.Millisecond)},
	}
	SortCorrelated(entries)
	var got []string
	for _, e := range entries {
		got = append(got, e.Message)
	}
	if want := "first,tie 1,tie 2,third"; strings.Join(got, ",") != want {
		t.Errorf("order = %v, want %s (ties keep the order they were found in)", got, want)
	}
}

func TestOriginString(t *testing.T) {
	if got := (Origin{Namespace: "app-rec", Service: "orders", Workload: "orders-api"}).String(); got != "app-rec/orders" {
		t.Errorf("String() = %q", got)
	}
}
