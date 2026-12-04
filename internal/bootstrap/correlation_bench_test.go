package bootstrap

import (
	"testing"
	"time"

	"github.com/ghiloufibg/huginn/internal/adapters/driven/demo"
	"github.com/ghiloufibg/huginn/internal/core/domain"
	"github.com/ghiloufibg/huginn/internal/core/ports"
	"github.com/ghiloufibg/huginn/internal/core/ports/portstest"
	"github.com/ghiloufibg/huginn/internal/diag"
)

// demoSearch wires the correlation search over the demo cluster and the
// example formats, as the application does.
func demoSearch(b *testing.B) (search ports.CorrelationSearch, decoders ports.LogDecoders, id domain.CorrelationID) {
	b.Helper()
	c := demoConfig(b)
	clock := portstest.NewFakeClock(t0)
	cluster := demo.New(demo.Options{Seed: c.Huginn.Demo.Seed, Rate: c.Huginn.Demo.Rate, Clock: clock})
	lp, probs := logParts(c)
	if probs != nil {
		b.Fatal(probs)
	}
	sc := scopes(c, nil)
	search = newCorrelation(c, sc, cluster, nil, containerFilter(c), lp.decoders, domain.CorrelationFields{}, diag.Discard())
	id, err := domain.ParseCorrelationID("00000000-0000-4000-8000-000000000000")
	if err != nil {
		b.Fatal(err)
	}
	return search, lp.decoders, id
}

// BenchmarkCorrelationScan reads every demo container over a window and
// keeps the lines of one id: the cost of a search where no line matches, so
// the raw pre-filter skips every decode. lines/s is what the scan read.
func BenchmarkCorrelationScan(b *testing.B) {
	search, _, id := demoSearch(b)
	q := ports.CorrelationQuery{Env: "rec", ID: id, Window: domain.TimeWindow{Since: time.Hour}}
	var lines uint64
	b.ResetTimer()
	for range b.N {
		plan, err := search.Plan(b.Context(), q)
		if err != nil {
			b.Fatal(err)
		}
		ch, err := search.Open(b.Context(), plan)
		if err != nil {
			b.Fatal(err)
		}
		var last ports.CorrelationBatch
		for batch := range ch {
			last = batch
		}
		lines = last.Progress.Lines
	}
	b.ReportMetric(float64(lines)*float64(b.N)/b.Elapsed().Seconds(), "lines/s")
}

// BenchmarkDecodeVersusRawFilter compares what the pre-filter saves: the
// decode of a line of the example JSON format against the substring test
// that lets a search skip it.
func BenchmarkDecodeVersusRawFilter(b *testing.B) {
	_, decoders, id := demoSearch(b)
	line := domain.RawLine{
		Time: t0, Pod: "payment-service-5d9c7b8f6d-x2k4p", Container: "payment-service",
		Text: `{"@timestamp":"2026-09-26T18:59:00.123Z","level":"INFO","logger_name":"c.e.payment.ChargeService","thread_name":"http-nio-8080-exec-3","message":"charge accepted for order 12345 amount 42.50 EUR","trace_id":"1a2b3c4d-1111-4222-8333-444455556666","app":"payment-service"}`,
	}
	b.Run("decode", func(b *testing.B) {
		d := decoders.For("payment-service", "payment-service").Decoder
		b.ReportAllocs()
		for range b.N {
			_ = d.Decode(line)
		}
	})
	b.Run("raw filter miss", func(b *testing.B) {
		b.ReportAllocs()
		for range b.N {
			_ = id.MatchesRaw(line.Text)
		}
	})
}
