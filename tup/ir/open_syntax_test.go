package ir

import (
	"os"
	"strings"
	"testing"
)

func TestOpenSyntaxWithoutCheckedLoop(t *testing.T) {
	data, err := os.ReadFile("testdata/input/success/format_array_named.tup")
	if err != nil {
		t.Fatal(err)
	}
	for _, form := range []string{"shl(acc, b)", "acc.shl(b)", "acc << b"} {
		t.Run(form, func(t *testing.T) {
			p, d := buildSelectiveFunctions(t, "lib", "answer: 1\n", strings.Replace(string(data), "shl(acc, b)", form, 1))
			f, _ := functionByName(p, "reduce")
			if len(d.Diagnostics) != 0 || !p.Valid() || f.loop != nil || len(f.OpenCalls) == 0 || f.OpenCalls[0].Name != "shl" {
				t.Fatal(d.Formatted, f.OpenCalls)
			}
			edge := &f.OpenCalls[0]
			orig := *edge
			edge.shiftOperator = !edge.shiftOperator
			if p.Valid() {
				t.Error("accepted changed operator syntax")
			}
			*edge = orig
			if edge.UFCS {
				edge.arrayReceiver = "bad"
				if p.Valid() {
					t.Error("accepted changed receiver")
				}
				*edge = orig
			}
			edge.UFCS, edge.arrayReceiver, edge.shiftOperator = true, "acc", false
			if !orig.UFCS && p.Valid() {
				t.Error("accepted substituted UFCS")
			}
			*edge = orig
			if !p.Valid() {
				t.Fatal("failed to restore edge")
			}
		})
	}
}
