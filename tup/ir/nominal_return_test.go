package ir

import (
	"strings"
	"testing"
)

func TestNominalReturn(t *testing.T) {
	for _, storage := range []string{"I64", "U8"} {
		for _, producer := range []string{"makeword = fn(x: Word) Word { x }", "makeword[t] = fn(x: t) t { x }"} {
			for _, target := range []string{"Word", "Other"} {
				for _, prefix := range []string{"", "return "} {
					checkNominalReturns(t, storage, producer, target, prefix)
				}
			}
		}
	}
}

func checkNominalReturns(t *testing.T, storage, producer, target, prefix string) {
	for _, form := range []struct{ setup, expr string }{
		{"", "makeword(x)"},
		{"a = makeword(x)\n ", "a"},
		{"a = makeword(x)\n b = a\n ", "b"},
		{"", "x"},
		{"a = x\n ", "a"},
	} {
		t.Run(storage+"/"+producer+"/"+target+"/"+prefix+form.expr, func(t *testing.T) {
			src := "Word = type(internal." + storage + ")\nOther = type(internal." + storage + ")\nrun = fn(x: Word) " + target + " {\n " + form.setup + prefix + form.expr + "\n}\n" + producer
			p, d := buildSelectiveFunctions(t, "lib", "", src)
			f, ok := functionByName(p, "run")
			if !ok || !p.Valid() {
				t.Fatal(d.Formatted)
			}
			if target == "Word" {
				if len(d.Diagnostics) != 0 {
					t.Fatal(d.Formatted)
				}
				return
			}
			if len(d.Diagnostics) != 1 || d.Diagnostics[0].Code != "BODY_RESULT_MISMATCH" || f.StraightLine != nil {
				t.Fatalf("expected rejected return, got %v", d.Formatted)
			}
			at := d.Diagnostics[0].Origin.Primary
			if int(at.Start) != strings.Index(src, form.expr+"\n}") || src[at.Start:at.End] != form.expr {
				t.Fatal(at)
			}
		})
	}
}

func TestNominalReturnRecovery(t *testing.T) {
	for _, tc := range []struct {
		body string
		want []string
	}{
		{"return emit(x)", []string{"BODY_EFFECT:emit(x)", "BODY_RESULT_MISMATCH:emit(x)"}},
		{"a = emit(x)\n b = a\n return b", []string{"BODY_EFFECT:emit(x)", "BODY_RESULT_MISMATCH:b"}},
		{"a = missing\n b = a\n return b", []string{"BODY_UNDEFINED_IDENTIFIER:missing"}},
		{"return emit(emit(x))", []string{"BODY_EFFECT:emit(x)", "BODY_EFFECT:emit(emit(x))", "BODY_RESULT_MISMATCH:emit(emit(x))"}},
	} {
		src := `Word = type(internal.U8)
Other = type(internal.U8)
emit = fx(x: Word) Word { x }
run = fn(x: Word, rest: ...Word) Other {
 ` + tc.body + `
}`
		p, d := buildSelectiveFunctions(t, "lib", "", src)
		f, ok := functionByName(p, "run")
		if !ok || !p.Valid() || f.StraightLine != nil || len(d.Diagnostics) != len(tc.want) {
			t.Errorf("%s: %v", tc.body, d.Formatted)
			continue
		}
		for i, diag := range d.Diagnostics {
			at := diag.Origin.Primary
			if got := diag.Code + ":" + src[at.Start:at.End]; got != tc.want[i] {
				t.Errorf("%s: got %s want %s", tc.body, got, tc.want[i])
			}
		}
	}
}
