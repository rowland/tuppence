package ir

import (
	"strings"
	"testing"
)

func TestGenericValueBoundary(t *testing.T) {
	for _, tc := range []struct{ name, decl, expr string }{
		{"second", `pick[a,b] = fn(left: a, right: b) b { right }`, `pick(y,x)`},
		{"fixed", `pick[a] = fn(left: a, right: Word) Word { right }`, `pick(y,x)`},
		{"named", `pick[a,b] = fn(left: a, right: b) b { right }`, `pick(right: x,left: y)`},
		{"bounded", `Addable[a] = contract(
 add[a] = fn(a,a) a
)
add = fn(l: Word,r: Word) Word { l }
pick[a: Addable] = fn(x: a) a { x + x }`, `pick(x)`},
		{"missing", `Addable[a] = contract(
 add[a] = fn(a,a) a
)
pick[a: Addable] = fn(x: a) a { x + x }`, `pick(x)`},
		{"literal", `pick[a] = fn(x: a) a { x }`, `pick(1)`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, body := range []string{"take(PRODUCE)", "v = PRODUCE\n take(v)", "v = PRODUCE\n w = v\n take(w)"} {
				src := `Word = type(internal.U8)
Other = type(internal.U8)
` + tc.decl + `
take = fn(x: Word) Word { x }
run = fn(x: Word,y: Other) Word { ` + strings.Replace(body, "PRODUCE", tc.expr, 1) + ` }`
				p, d := buildSelectiveFunctions(t, "lib", "", src)
				if !p.Valid() || len(p.Calls) == 0 {
					t.Fatal(d.Formatted)
				}
				child := p.Calls[0]
				result, _ := p.resolvedCallResult(child, true)
				take, _ := functionByName(p, "take")
				if tc.name == "missing" || tc.name == "literal" {
					code := "GENERIC_OPERATION_MISSING"
					if tc.name == "literal" {
						code = "PARSED_CALL_ARGS_UNSUPPORTED"
					}
					if result.Valid() || len(p.Calls) != 1 || len(d.Diagnostics) != 1 || d.Diagnostics[0].Code != code || tc.name == "missing" && d.Diagnostics[0].Origin.Primary != child.Origin.Primary {
						t.Errorf("%s: result=%d calls=%d %v", body, result, len(p.Calls), d.Formatted)
					}
					continue
				}
				if len(d.Diagnostics) != 0 || len(p.Calls) != 2 || result != take.Result || p.Calls[1].Arguments[0].Type != take.Result {
					t.Errorf("%s: result=%d calls=%d %v", body, result, len(p.Calls), d.Formatted)
				}
			}
		})
	}
}
func TestGenericValueDefinitionScope(t *testing.T) {
	const library = `Word: type(internal.U8)
add = fn(x: Word,y: Word) Word { x }
double[a]: fn(x: a) a { x + x }`
	const consumer = `(Word) = import("lib")
(double) = import("lib")
Other = type(internal.U8)
add = fn(x: Word,y: Word) Other { Other(1) }
take = fn(x: Word) Word { x }
run = fn(x: Word) Word {
 a = double(x)
 b = a
 take(b)
}`
	p, d := buildSelectiveFunctions(t, "lib", library, consumer)
	if len(d.Diagnostics) != 0 {
		t.Fatal(d.Formatted)
	}
	if len(p.Calls) != 3 || p.Calls[1].Name != "double" || p.Calls[2].Name != "take" {
		t.Fatal(p.Calls)
	}
	selected := p.FindCallCandidatesWithResolution(p.Calls[1])
	if len(selected.OperationEvidence) != 1 {
		t.Fatal(selected.OperationEvidence)
	}
	provider, ok := p.Functions.Find(selected.OperationEvidence[0].Operation)
	take, _ := functionByName(p, "take")
	if !ok || provider.Origin.Primary.File != 1 || provider.Result != take.Result || p.Calls[2].Arguments[0].Type != take.Result {
		t.Fatal("lost definition-site provider or result")
	}

}
