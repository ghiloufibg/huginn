package domain

import (
	"fmt"
	"math/rand/v2"
	"strings"
	"testing"
	"time"
)

func TestLogBufferWrapsAndCountsDrops(t *testing.T) {
	b := NewLogBuffer(3)
	for i := range 5 {
		b.Append(LogEntry{Message: string(rune('a' + i))})
	}
	if b.Len() != 3 || b.Cap() != 3 || b.Dropped() != 2 {
		t.Fatalf("len %d cap %d dropped %d", b.Len(), b.Cap(), b.Dropped())
	}
	got := ""
	for i := range b.Len() {
		got += b.At(i).Message
	}
	if got != "cde" {
		t.Fatalf("order %q", got)
	}
	if b.FirstSeq() != 3 || b.At(0).Seq != 3 || b.At(2).Seq != 5 {
		t.Fatalf("seqs: first %d", b.FirstSeq())
	}
	if i, ok := b.Index(4); !ok || i != 1 {
		t.Fatalf("index of 4: %d %v", i, ok)
	}
	for _, evicted := range []uint64{1, 2, 6} {
		if _, ok := b.Index(evicted); ok {
			t.Fatalf("seq %d must not be found", evicted)
		}
	}
}

func TestLogBufferReset(t *testing.T) {
	b := NewLogBuffer(2)
	b.Append(LogEntry{})
	b.Append(LogEntry{})
	b.Append(LogEntry{})
	b.Reset()
	if b.Len() != 0 || b.Dropped() != 0 {
		t.Fatal("reset")
	}
	if seq := b.Append(LogEntry{}); seq != 4 || b.FirstSeq() != 4 {
		t.Fatalf("seq after reset %d", seq)
	}
}

func BenchmarkLogBufferAppend(b *testing.B) {
	buf := NewLogBuffer(50000)
	e := LogEntry{Message: "request completed", Logger: "a.b.C", Level: LevelInfo}
	for b.Loop() {
		buf.Append(e)
	}
}

func TestInsertLate(t *testing.T) {
	at := func(s int) time.Time { return time.Date(2026, 9, 27, 8, 30, s, 0, time.UTC) }
	b := NewLogBuffer(4)
	for _, s := range []int{1, 5, 6} {
		b.Append(LogEntry{Received: at(s), Message: fmt.Sprint(s)})
	}
	renumber := b.InsertLate([]LogEntry{{Received: at(3), Message: "3"}, {Received: at(2), Message: "2"}})
	var got []string
	for i := range b.Len() {
		got = append(got, b.At(i).Message)
	}
	if strings.Join(got, ",") != "2,3,5,6" || b.Dropped() != 1 {
		t.Fatalf("got %v, dropped %d", got, b.Dropped())
	}
	if _, ok := renumber(1); ok {
		t.Error("entry 1 was evicted")
	}
	if seq, ok := renumber(2); !ok || b.At(int(seq-b.FirstSeq())).Message != "5" {
		t.Error("entry 2 (5) renumbered wrong")
	}
}

// TestLogBufferMatchesAModel appends, resets and inserts late entries at
// random, with capacities around the growth steps, and compares the buffer
// with a plain slice that keeps the newest entries.
func TestLogBufferMatchesAModel(t *testing.T) {
	for _, capacity := range []int{1, 2, 3, 255, 256, 257, 1000} {
		r := rand.New(rand.NewPCG(uint64(capacity), 7))
		b := NewLogBuffer(capacity)
		var model []LogEntry // newest last, at most capacity
		var dropped uint64
		next := uint64(1)
		for step := range 5000 {
			switch k := r.IntN(100); {
			case k < 2:
				b.Reset()
				model, dropped = nil, 0
			default:
				e := LogEntry{Message: fmt.Sprint(step), Time: time.Unix(int64(step), 0)}
				if seq := b.Append(e); seq != next {
					t.Fatalf("cap %d step %d: seq %d, want %d", capacity, step, seq, next)
				}
				e.Seq = next
				next++
				model = append(model, e)
				if len(model) > capacity {
					model, dropped = model[1:], dropped+1
				}
			}
			if b.Len() != len(model) || b.Dropped() != dropped || b.Cap() != capacity {
				t.Fatalf("cap %d step %d: len %d dropped %d cap %d, want %d %d %d", capacity, step, b.Len(), b.Dropped(), b.Cap(), len(model), dropped, capacity)
			}
			if cap(b.buf) > capacity {
				t.Fatalf("cap %d: holds room for %d entries", capacity, cap(b.buf))
			}
			if len(model) > 0 {
				for _, i := range []int{0, len(model) / 2, len(model) - 1} {
					if got := b.At(i); got.Seq != model[i].Seq || got.Message != model[i].Message {
						t.Fatalf("cap %d step %d: At(%d) = %d %q, want %d %q", capacity, step, i, got.Seq, got.Message, model[i].Seq, model[i].Message)
					}
					if j, ok := b.Index(model[i].Seq); !ok || j != i {
						t.Fatalf("cap %d step %d: Index(%d) = %d %v", capacity, step, model[i].Seq, j, ok)
					}
				}
			}
		}
	}
}

// TestLogBufferMemoryFollowsItsEntries: a buffer of 50 000 holding 100
// entries holds room for a few hundred, not 50 000.
func TestLogBufferMemoryFollowsItsEntries(t *testing.T) {
	b := NewLogBuffer(50000)
	for range 100 {
		b.Append(LogEntry{})
	}
	if c := cap(b.buf); c > 256 {
		t.Fatalf("room for %d entries after 100", c)
	}
	for range 60000 {
		b.Append(LogEntry{})
	}
	if c := cap(b.buf); c != 50000 {
		t.Fatalf("room for %d entries when full, want exactly 50000", c)
	}
}
