package bootstrap

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/ghiloufibg/huginn/internal/config"
	"github.com/ghiloufibg/huginn/internal/core/domain"
	"github.com/ghiloufibg/huginn/internal/core/ports"
)

// TestQAChainLines is the phase 0 check of the M25 QA
// (docs/plan/M25-gke-full-qa.md §3.1, §9): the lines the three chain services
// really write are decoded with the exchanges rules of a config folder, and the
// request trees built from them are compared with an independent count made
// straight from the JSON. It tests D-090's claim that the rules alone adapt the
// request tree to a logging library. It is skipped unless both variables are
// set, so it never runs in an ordinary `go test ./...`:
//
//	HUGINN_QA_CONFIG=deploy/gke-qa/config-m25  HUGINN_QA_LOGS=/tmp/m25/chain \
//	  go test ./internal/bootstrap -run TestQAChainLines -v
//
// HUGINN_QA_LOGS holds one <service>.log per service, as `docker logs` or
// `kubectl logs` write it.
func TestQAChainLines(t *testing.T) {
	cfgDir, logDir := os.Getenv("HUGINN_QA_CONFIG"), os.Getenv("HUGINN_QA_LOGS")
	if cfgDir == "" || logDir == "" {
		t.Skip("HUGINN_QA_CONFIG and HUGINN_QA_LOGS not set")
	}
	cfg, err := config.LoadDir(cfgDir)
	if err != nil {
		t.Fatal(err)
	}
	lp, probs := logParts(cfg)
	if len(probs) > 0 {
		t.Fatalf("the folder's formats do not build: %v", probs)
	}
	logs, err := filepath.Glob(filepath.Join(logDir, "*.log"))
	if err != nil || len(logs) == 0 {
		t.Fatalf("no *.log in %s", logDir)
	}
	for _, file := range logs {
		service := strings.TrimSuffix(filepath.Base(file), ".log")
		t.Run(service, func(t *testing.T) { checkService(t, lp.decoders.For(service, service).Decoder, service, file) })
	}
}

var (
	httpTypeRe = regexp.MustCompile(`"http":\{[^{]*?"type":"(request|response)"`)
	httpCorrRe = regexp.MustCompile(`"correlation":"([0-9a-f]+)"`)
)

func checkService(t *testing.T, dec ports.LogDecoder, service, file string) {
	f, err := os.Open(file)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()

	var (
		entries                       []*domain.LogEntry
		lines, invalidJSON, banner    int
		wantRecognized, gotRecognized int
		reqByCorr, respByCorr         = map[string]int{}, map[string]int{}
		noKey                         int
	)
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 8<<20)
	for sc.Scan() {
		text := sc.Text()
		lines++
		e := dec.Decode(domain.RawLine{Pod: service + "-0", Container: service, Text: text})
		entries = append(entries, &e)

		// The oracle reads the JSON itself, without the decoder.
		var raw struct {
			HTTP *struct {
				Type        string `json:"type"`
				Correlation string `json:"correlation"`
			} `json:"http"`
		}
		typ, corr := "", ""
		switch {
		case !strings.HasPrefix(text, "{"):
			banner++
		case json.Unmarshal([]byte(text), &raw) != nil:
			// Not valid JSON (a body with a raw ESC byte, J-4). The oracle still reads the
			// two keys it needs from the text, so a line the decoder is lenient about is
			// counted too: the point is to compare the trees with the lines, not with a parser.
			invalidJSON++
			if m := httpTypeRe.FindStringSubmatch(text); m != nil {
				typ = m[1]
				if c := httpCorrRe.FindStringSubmatch(text); c != nil {
					corr = c[1]
				}
			}
		case raw.HTTP != nil:
			typ, corr = raw.HTTP.Type, raw.HTTP.Correlation
		}
		if typ == "" {
			continue
		}
		wantRecognized++
		if e.Exchange != nil {
			gotRecognized++
		} else {
			t.Errorf("an exchange line is not recognized: %.160s", text)
		}
		switch {
		case corr == "":
			noKey++
		case typ == "request":
			reqByCorr[corr]++
		case typ == "response":
			respByCorr[corr]++
		}
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}

	wantPairs := 0
	for c := range reqByCorr {
		if respByCorr[c] > 0 {
			wantPairs++
		}
	}

	// The tree of every trace, as the logs screen builds it for one line.
	byTrace := map[string][]*domain.LogEntry{}
	for _, e := range entries {
		if e.TraceID != "" {
			byTrace[e.TraceID] = append(byTrace[e.TraceID], e)
		}
	}
	gotPairs, unpaired, outsideTree, receivedTwice := 0, 0, 0, 0
	for _, es := range byTrace {
		tr := domain.BuildRequestTree(es)
		if len(tr.Inbound) > 1 {
			receivedTwice++
		}
		for _, x := range slices.Concat(tr.Inbound, tr.Outbound) {
			if x.Request != nil && x.Response != nil {
				gotPairs++
			} else {
				unpaired++
			}
		}
		for _, l := range tr.Lines {
			if l.Exchange != nil {
				outsideTree++
			}
		}
	}

	t.Logf("%s: %d lines (%d banner, %d not valid JSON); %d exchange lines recognized of %d; %d without a correlation key",
		service, lines, banner, invalidJSON, gotRecognized, wantRecognized, noKey)
	t.Logf("%s: %d traces; %d pairs built, %d by the oracle; %d exchanges without their other line; %d traces received twice",
		service, len(byTrace), gotPairs, wantPairs, unpaired, receivedTwice)

	if gotRecognized != wantRecognized {
		t.Errorf("recognized %d exchange lines, the JSON holds %d", gotRecognized, wantRecognized)
	}
	if gotPairs != wantPairs {
		t.Errorf("built %d request/reply pairs, the correlation keys give %d", gotPairs, wantPairs)
	}
	if outsideTree > 0 {
		t.Errorf("%d exchange lines were left out of the trees as plain lines", outsideTree)
	}
}
