package cgen

import (
	"math"
	"strings"
	"testing"

	"github.com/rowland/tuppence/tup/ir"
)

func TestMainEmitterConsumesOnlyLoweredIR(t *testing.T) {
	for value, want := range map[int64]string{math.MinInt64: "INT64_MIN", -1: "-INT64_C(1)", 0: "INT64_C(0)", math.MaxInt64: "INT64_C(9223372036854775807)"} {
		source, err := EmitPrimaryMain(ir.PrimaryMain{Steps: []ir.MainStep{{Operation: ir.PrintI64Line, Value: value}}})
		if err != nil || !strings.Contains(source, "tu_print_i64_line("+want+");") {
			t.Fatalf("%d: %v\n%s", value, err, source)
		}
	}
	if source, err := EmitPrimaryMain(ir.PrimaryMain{}); err == nil || source != "" {
		t.Fatal("accepted empty entry")
	}
	for _, op := range []ir.MainOperation{0, 255} {
		if source, err := EmitPrimaryMain(ir.PrimaryMain{Steps: []ir.MainStep{{Operation: ir.PrintI64Line}, {Operation: op}}}); err == nil || source != "" {
			t.Fatalf("accepted unsupported operation %d", op)
		}
	}
}
