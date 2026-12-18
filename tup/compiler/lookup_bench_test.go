package compiler

import (
	"fmt"
	"runtime"
	"testing"

	"github.com/rowland/tuppence/tup/ir"
)

// Pair with BenchmarkUnrelatedFunctions, the unchanged raw lookup control.
func BenchmarkUnrelatedFunctionsIndexed(b *testing.B) {
	for _, n := range []int{0, 64, 256, 1024, 2048} {
		b.Run(fmt.Sprintf("extra=%d", n), func(b *testing.B) {
			g := unrelatedGraph(b, n)
			p := scaleCheck(b, g)
			want := verifyUnrelated(b, p, n)
			call := p.Calls[0]
			b.Run("Hit", func(b *testing.B) {
				q := p.Query()
				var got []ir.FunctionID
				for b.Loop() {
					got = q.FindCallCandidates(call)
				}
				verifyTake(b, got, want)
			})
			b.Run("Miss", func(b *testing.B) {
				q := p.Query()
				miss := call
				miss.Name = "missing"
				var got []ir.FunctionID
				for b.Loop() {
					got = q.FindCallCandidates(miss)
				}
				if len(got) != 0 {
					b.Fatalf("unexpected candidates for miss: %v", got)
				}
			})
			b.Run("Build", func(b *testing.B) {
				var q ir.Query
				for b.Loop() {
					q = p.Query()
				}
				verifyTake(b, q.FindCallCandidates(call), want)
				b.ReportMetric(retainedIndexBytes(p), "retained-B/index")
			})
			b.Run("Check", func(b *testing.B) {
				var checked ir.IndexedProgram
				var report ir.DiagnosticReport
				var err error
				for b.Loop() {
					checked, report, err = g.Check()
				}
				if err != nil || len(report.Diagnostics) != 0 {
					b.Fatalf("check: %v %v", err, report.Formatted)
				}
				verifyUnrelated(b, checked, n)
			})
			b.Run("Valid", func(b *testing.B) {
				var valid bool
				for b.Loop() {
					valid = p.Valid()
				}
				if !valid {
					b.Fatal("invalid checked snapshot")
				}
			})
		})
	}
}

func verifyUnrelated(b *testing.B, p ir.IndexedProgram, n int) ir.FunctionID {
	b.Helper()
	if !p.Valid() || len(p.Functions) != n+2 || len(p.Calls) != 1 || p.Calls[0].Name != "take" {
		b.Fatalf("invalid fixture: %d functions, %d calls", len(p.Functions), len(p.Calls))
	}
	var take, run ir.Function
	for _, d := range p.Declarations {
		if d.Name != "take" && d.Name != "run" {
			continue
		}
		for _, f := range p.Functions {
			if f.Declaration == d.ID {
				if d.Name == "take" {
					take = f
				} else {
					run = f
				}
			}
		}
	}
	call := p.Calls[0]
	if !take.ID.Valid() || len(call.Arguments) != 1 || call.Arguments[0].Type != take.Result || !take.Result.Valid() {
		b.Fatal("expected one typed take(x) call")
	}
	body := run.StraightLine
	if body == nil || body.Owner != run.ID || len(body.Operations) != 1 || body.Operations[0].Call != call.ID || body.Operations[0].Plan.Function != take.ID || body.Operations[0].Result != take.Result {
		b.Fatalf("expected run to select take %v, got %+v", take.ID, body)
	}
	verifyTake(b, p.Query().FindCallCandidates(call), take.ID)
	return take.ID
}

func verifyTake(b *testing.B, got []ir.FunctionID, want ir.FunctionID) {
	b.Helper()
	if len(got) != 1 || got[0] != want {
		b.Fatalf("got %v, want [%v]", got, want)
	}
}

// Estimate incremental live heap, not allocation traffic. Both samples include
// the shared snapshot and handle storage. Batch to dilute runtime heap noise.
func retainedIndexBytes(p ir.IndexedProgram) float64 {
	handles := make([]ir.Query, 64)
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	for i := range handles {
		handles[i] = p.Query()
	}
	runtime.GC()
	runtime.ReadMemStats(&after)
	runtime.KeepAlive(handles)
	return (float64(after.HeapAlloc) - float64(before.HeapAlloc)) / float64(len(handles))
}
