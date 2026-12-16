package compiler

import (
	"os"
	"strings"
	"testing"

	"github.com/rowland/tuppence/tup/ir"
)

func TestForwardArrayConsumers(t *testing.T) {
	for name, want := range map[string]string{
		"chain": "relay keep make_list keep keep", "reverse": "keep make_list keep relay keep",
		"nested": "make_list keep keep", "local": "make_list inspect keep", "fixed": "make_pair pair",
		"mutable": "make_list replace keep keep", "siblings": "make_list make_list choose keep",
		"mixed": "make_list keep keep", "scoped": "keep make_list keep keep", "capture": "make_list keep",
	} {
		t.Run(name, func(t *testing.T) {
			data, err := os.ReadFile("../ir/testdata/input/success/array_forward_" + name + ".tup")
			if err != nil {
				t.Fatal(err)
			}
			graph, err := Load(fixture(t, map[string]string{"app.tup": string(data)}))
			if err != nil {
				t.Fatal(err)
			}
			p, d, err := graph.Check()
			if err != nil || len(d.Diagnostics) != 0 || !p.Valid() {
				t.Fatal(err, d.Formatted)
			}
			var calls []string
			for _, call := range p.Calls {
				calls = append(calls, call.Name)
				if len(p.FindCallCandidates(call)) != 1 {
					t.Fatal("unresolved call", call)
				}
			}
			if strings.Join(calls, " ") != want {
				t.Fatalf("calls %v, want %s", calls, want)
			}
			var sample ir.Function
			for _, fn := range p.Functions {
				if fn.ResultPending {
					t.Fatal("pending signature", fn.ID)
				}
				decl, _ := p.Declarations.Find(fn.Declaration)
				if decl.Name == "sample" {
					sample = fn
				}
			}
			shape, ok := p.Types.Find(sample.Result)
			if !ok || shape.Kind != ir.TypeArray || shape.FixedLength != (name == "fixed") {
				t.Fatal(shape)
			}
			elem, ok := p.Types.Find(shape.Element)
			if !ok || name == "mixed" && elem.Kind != ir.TypeUnion || name != "mixed" && elem.Name != "Small" {
				t.Fatal(elem)
			}
			switch name {
			case "siblings":
				args := p.Calls[2].Arguments
				if args[0].FromCall != p.Calls[0].ID || args[1].FromCall != p.Calls[1].ID {
					t.Fatal(args)
				}
			case "capture":
				if len(sample.ArrayTransfers) != 1 || len(sample.ArrayLocals) != 2 {
					t.Fatal(sample)
				}
			case "mutable", "local":
				ref := p.Calls[1].Arguments[0].Array
				if ref == nil || ref.Local != sample.ReturnedArray || ref.Local != p.Calls[0].Origin.Primary.Start {
					t.Fatal(ref, sample)
				}
			}
			again, report, err := graph.Check()
			if err != nil || len(report.Diagnostics) != 0 || again.Dump() != p.Dump() {
				t.Fatal("unstable call or type publication", err, report.Formatted)
			}
		})
	}
}
