package logformat

import "github.com/ghiloufibg/huginn/internal/core/domain"

// matchExchange returns what e says of an exchange, by the first rule that
// recognizes it (D-090). field reads a field of the line; the standard
// fields are also read by their names (thread, logger…), after it.
func matchExchange(rules []domain.ExchangeRule, e *domain.LogEntry, field func(string) (string, bool)) *domain.ExchangePart {
	get := func(k string) (string, bool) {
		if v, ok := field(k); ok {
			return v, true
		}
		var v string
		switch k {
		case "thread":
			v = e.Thread
		case "logger":
			v = e.Logger
		case "message":
			v = e.Message
		case "trace_id":
			v = e.TraceID
		case "app":
			v = e.App
		case "pid":
			v = e.PID
		}
		return v, v != ""
	}
	for i := range rules {
		if p := rules[i].Match(get, e.Message); p != nil {
			return p
		}
	}
	return nil
}
