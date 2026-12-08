package domain

import (
	"slices"
	"sort"
	"strconv"
)

// A Call is one request a service received and what its lines say it did (M26, D-094): the inbound exchange, the
// lines of its trace, the calls the service made for it. The journal lists them; its detail shows the lines.
type Call struct {
	*Exchange
	// TraceID is the trace of the request; empty when its lines carry none, and then the call has no lines of its own.
	TraceID string
	Pod     string
	// Lines are the lines of the trace in this service, in time order, the exchange lines included. A trace the
	// service received more than once is shared by its calls (Shared), and each lists every line of the trace.
	Lines []*LogEntry
	// Outbound are the calls made for the trace, when they can be attributed to this request (the service received
	// the trace once, D-090's rule).
	Outbound []*Exchange
	// Errors and Warns count the lines of the call at those levels, the exchange lines not included: a 5xx reply
	// logged as an error is said by its status already.
	Errors, Warns int
	// Shared: the service received the trace more than once (a retry, a second hop): the lines and the outbound
	// calls of the trace cannot be given to one request with certainty.
	Shared bool
	// ByThread: the lines are those of the call's thread between its request and its reply, inferred because the call
	// has no trace and its rule has lines_by thread. Never silent: the screens say it, and show the lines dim.
	ByThread bool
	// ThreadRefused says why a call that asked for the thread's lines got none: "overlap" (another call ran on its
	// thread at the same time: async or reactive code), "no reply" (where it ended is unknown), "no thread".
	ThreadRefused string
}

// Extras are the audit values of the call (a user, a tenant): those of its request line, then those of its reply
// line for the labels the request did not carry.
func (c *Call) Extras() []ExtraValue {
	var out []ExtraValue
	for _, e := range []*LogEntry{c.Request, c.Response} {
		if e == nil || e.Exchange == nil {
			continue
		}
		for _, v := range e.Exchange.Extra {
			if !slices.ContainsFunc(out, func(o ExtraValue) bool { return o.Label == v.Label }) {
				out = append(out, v)
			}
		}
	}
	return out
}

// Key identifies the call across rebuilds: the sequence number of its first line.
func (c *Call) Key() uint64 { return ExchangeKey(c.Exchange) }

// ExchangeKey identifies an exchange by the sequence number of its first line.
func ExchangeKey(x *Exchange) uint64 {
	if x.Request != nil {
		return x.Request.Seq
	}
	return x.Response.Seq
}

// NoReply reports a request whose reply was not logged (yet); never for a one-line exchange.
func (c *Call) NoReply() bool { return c.Response == nil }

// Partial reports a reply whose request is not in the lines read.
func (c *Call) Partial() bool { return c.Request == nil }

// Measured reports a duration taken between the request and reply lines, not logged.
func (c *Call) Measured() bool { return c.Response != nil && !c.TookLogged && c.Took > 0 }

// StatusCode is the status as a number, 0 when there is none or it is not one.
func (c *Call) StatusCode() int {
	n, err := strconv.Atoi(c.Status)
	if err != nil {
		return 0
	}
	return n
}

// Journal is the calls a service received, in the order of their start, from the lines read.
type Journal struct {
	Calls []*Call
	// Skipped counts the inbound exchanges left out because a rule's skip matched their target.
	Skipped int
}

// BuildJournal builds the journal of the lines of one service: its inbound exchanges, paired as the request tree
// pairs them (one function does it), each with the lines of its trace. Nothing is guessed: a call without a trace
// has no lines of its own, a trace received twice is shared and says so.
func BuildJournal(entries []*LogEntry) Journal {
	sorted := sortedByTime(entries)
	xs, _ := pairExchanges(sorted, false)
	var j Journal
	var inbound, outboundAll []*Exchange
	received := map[string]int{} // inbound exchanges per trace, skipped ones included: a receipt is a receipt
	byTrace := map[string][]*Call{}
	outbound := map[string][]*Exchange{}
	for _, x := range xs {
		trace := traceOf(x)
		if x.Direction == Outbound {
			outboundAll = append(outboundAll, x)
			if trace != "" {
				outbound[trace] = append(outbound[trace], x)
			}
			continue
		}
		inbound = append(inbound, x)
		if trace != "" {
			received[trace]++
		}
		if skipped(x) {
			j.Skipped++
			continue
		}
		c := &Call{Exchange: x, TraceID: trace, Pod: podOf(x)}
		j.Calls = append(j.Calls, c)
		if trace != "" {
			byTrace[trace] = append(byTrace[trace], c)
		}
	}
	if len(byTrace) > 0 {
		for _, e := range sorted {
			if e.TraceID == "" {
				continue
			}
			for _, c := range byTrace[e.TraceID] {
				c.Lines = append(c.Lines, e)
			}
		}
	}
	byThread := attributeByThread(j.Calls, inbound, outboundAll, sorted)
	for _, c := range j.Calls {
		if c.TraceID != "" {
			c.Shared = received[c.TraceID] > 1
			if !c.Shared {
				c.Outbound = outbound[c.TraceID]
			}
		} else if t, ok := byThread[c]; ok && t.refused == "" {
			c.Lines, c.Outbound, c.ByThread = t.lines, t.outbound, true
		} else {
			c.Lines = lonelyLines(c.Exchange)
			c.ThreadRefused = t.refused
		}
		for _, e := range c.Lines {
			if e.Exchange != nil {
				continue
			}
			switch e.Level {
			case LevelError:
				c.Errors++
			case LevelWarn:
				c.Warns++
			}
		}
	}
	slices.SortStableFunc(j.Calls, func(a, b *Call) int { return a.Start().Compare(b.Start()) })
	return j
}

// traceOf is the trace of an exchange: its request line's, else its reply line's.
func traceOf(x *Exchange) string {
	if x.Request != nil && x.Request.TraceID != "" {
		return x.Request.TraceID
	}
	if x.Response != nil {
		return x.Response.TraceID
	}
	return ""
}

func podOf(x *Exchange) string {
	if x.Request != nil {
		return x.Request.Pod
	}
	return x.Response.Pod
}

// skipped reports an exchange one of whose lines a rule's skip matched.
func skipped(x *Exchange) bool {
	for _, e := range []*LogEntry{x.Request, x.Response} {
		if e != nil && e.Exchange != nil && e.Exchange.Skip {
			return true
		}
	}
	return false
}

// lonelyLines are the lines of a call that has no trace: its request and its reply, nothing else is attributed.
func lonelyLines(x *Exchange) []*LogEntry {
	var out []*LogEntry
	if x.Request != nil {
		out = append(out, x.Request)
	}
	if x.Response != nil && x.Response != x.Request {
		out = append(out, x.Response)
	}
	return out
}

// threadResult is what attributeByThread says of a call: its lines and the calls made on its thread, or why not.
type threadResult struct {
	lines    []*LogEntry
	outbound []*Exchange
	refused  string
}

// part is the exchange part of an exchange's request line, else its reply line.
func partOf(x *Exchange) (*ExchangePart, *LogEntry) {
	for _, e := range []*LogEntry{x.Request, x.Response} {
		if e != nil && e.Exchange != nil {
			return e.Exchange, e
		}
	}
	return nil, nil
}

func threadKey(pod, thread string) string { return pod + "\x00" + thread }

// attributeByThread gives the calls that have no trace and whose rule says lines_by thread (D-094, phase 2) the lines
// of their thread between their request and their reply. It is a heuristic and refuses when it cannot be sure: a call
// without a reply (it ends nowhere we know), without a thread, or whose thread ran another call at the same time
// (async or reactive code). The lines of another call's own request and reply are never given.
func attributeByThread(calls []*Call, inbound, outbound []*Exchange, sorted []*LogEntry) map[*Call]threadResult {
	var asked []*Call
	for _, c := range calls {
		if p, _ := partOf(c.Exchange); c.TraceID == "" && p != nil && p.ByThread {
			asked = append(asked, c)
		}
	}
	if len(asked) == 0 {
		return nil
	}
	spans := map[string][]*Exchange{} // the inbound calls of each thread, to see two run at once
	for _, x := range inbound {
		if _, e := partOf(x); e != nil && e.Thread != "" {
			k := threadKey(e.Pod, e.Thread)
			spans[k] = append(spans[k], x)
		}
	}
	lines := map[string][]*LogEntry{}
	for _, e := range sorted {
		if e.Thread != "" {
			k := threadKey(e.Pod, e.Thread)
			if _, ok := spans[k]; ok {
				lines[k] = append(lines[k], e)
			}
		}
	}
	made := map[*LogEntry]*Exchange{} // the outbound exchanges, by their first line
	for _, o := range outbound {
		if _, e := partOf(o); e != nil {
			if o.Request != nil {
				e = o.Request
			}
			made[e] = o
		}
	}
	out := make(map[*Call]threadResult, len(asked))
	for _, c := range asked {
		_, first := partOf(c.Exchange)
		if first.Thread == "" {
			out[c] = threadResult{refused: "no thread"}
			continue
		}
		if c.Response == nil {
			out[c] = threadResult{refused: "no reply"}
			continue
		}
		start, end := c.Start(), c.Response.Time
		k := threadKey(first.Pod, first.Thread)
		overlap := false
		for _, y := range spans[k] {
			if y == c.Exchange || y.Response == nil {
				continue
			}
			if ys, ye := y.Start(), y.Response.Time; ys.Before(end) && start.Before(ye) {
				overlap = true
				break
			}
		}
		if overlap {
			out[c] = threadResult{refused: "overlap"}
			continue
		}
		ls := lines[k]
		i := sort.Search(len(ls), func(i int) bool { return !ls[i].Time.Before(start) })
		var r threadResult
		for ; i < len(ls) && !ls[i].Time.After(end); i++ {
			e := ls[i]
			if e.Exchange != nil && e.Exchange.Direction == Inbound && e != c.Request && e != c.Response {
				continue // another call's request or reply, at the instant this one started or ended
			}
			r.lines = append(r.lines, e)
			if o := made[e]; o != nil && !slices.Contains(r.outbound, o) {
				r.outbound = append(r.outbound, o)
			}
		}
		out[c] = r
	}
	return out
}
