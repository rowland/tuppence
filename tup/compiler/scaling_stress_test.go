package compiler

import (
	"os"
	"runtime"
	"testing"
	"time"
)

// Run one case per process under external memory and time limits. Check
// allocation deltas are process-wide traffic, not live heap or peak RSS.
// TUP_SCALING_STRESS=512 go test ./compiler -run '^TestScalingStress$' -count=1 -v
func TestScalingStress(t *testing.T) {
	mode := os.Getenv("TUP_SCALING_STRESS")
	var providers, pairs int
	switch mode {
	case "":
		t.Skip("set TUP_SCALING_STRESS to smoke, 512, 1024, 2048 or declarations")
	case "smoke":
		providers, pairs = 4, 8
	case "512":
		providers, pairs = 512, 512
	case "1024":
		providers, pairs = 1024, 1024
	case "2048":
		providers, pairs = 2048, 2048
	case "declarations":
		providers, pairs = 100, 5000
	default:
		t.Fatalf("unknown TUP_SCALING_STRESS=%q", mode)
	}

	g := scaleLoad(t, inventoryTarget(t, providers, pairs, pairs, 1, false))
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	start := time.Now()
	p, report, err := g.Check()
	elapsed := time.Since(start)
	runtime.ReadMemStats(&after)

	if err != nil || len(report.Diagnostics) != 0 {
		t.Fatalf("check: %v %v", err, report.Formatted)
	}
	inventoryVerify(t, p, providers, pairs, pairs, 1)
	if mode == "declarations" && len(p.Declarations) < 10_000 {
		t.Fatalf("got %d final declarations, want at least 10000", len(p.Declarations))
	}
	t.Logf("case=%s providers=%d declarations=%d types=%d functions=%d calls=%d Check=%s Check_bytes=%d Check_allocs=%d",
		mode, len(p.Modules)-1, len(p.Declarations), len(p.Types), len(p.Functions), len(p.Calls),
		elapsed, after.TotalAlloc-before.TotalAlloc, after.Mallocs-before.Mallocs)
}
