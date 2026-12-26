package ir

import (
	"strings"
	"testing"
)

func TestPendingResultDependency(t *testing.T) {
	for _, tc := range []struct {
		result, exit string
		bad          bool
	}{{"error", "w", true}, {"!Word", "fetch(w,e)", false}, {"!Word", "try fetch(w,e)", false}} {
		for _, outer := range []string{"Box", "makebox", "Box(makebox", "makebox(Box"} {
			for _, alias := range []bool{false, true} {
				for _, rev := range []bool{false, true} {
					body := outer + "(fetch(w,e))" + strings.Repeat(")", strings.Count(outer, "("))
					if alias {
						body = "a = fetch(w,e)\n b = a\n " + strings.Replace(body, "fetch(w,e)", "b", 1)
					}
					producer := "fetch = fn(w: Word,e: Problem) " + tc.result + " { " + tc.exit + " }\n"
					caller := "run = fx(w: Word,e: Problem) { " + body + "\n Box(w) }\n"
					if rev {
						caller, producer = producer, caller
					}
					src := exitBase + producer + caller
					t.Run(tc.result+"/"+tc.exit+"/"+body, func(t *testing.T) {
						checkPendingConsumer(t, src, tc.bad)
					})
				}
			}
		}
	}
}

func checkPendingConsumer(t *testing.T, src string, bad bool) {
	t.Helper()
	p, d := buildSelectiveFunctions(t, "lib", "", src)
	if !bad {
		d = expectResultCycle(t, d, "fetch")
	}
	fetch, _ := functionByName(p, "fetch")
	if !p.Valid() || bad && (len(d.Diagnostics) != 1 || d.Diagnostics[0].Code != "BODY_RESULT_MISMATCH") || !bad && len(d.Diagnostics) != 0 {
		t.Fatal(d.Formatted)
	}
	for _, q := range []IndexedProgram{p, p.Query().program} {
		if bad {
			at := d.Diagnostics[0].Origin.Primary
			if src[at.Start:at.End] != "w" {
				t.Fatal("wrong mismatch span", at)
			}
		}
		products, good, child := 0, 0, 0
		for _, u := range q.Types {
			if a := u.Application; a != nil && a.Arguments[0] == fetch.Result {
				t.Fatal("provisional application", a)
			}
			if a := u.Application; a != nil && u.DefaultConstructor.Valid() {
				products++
				if a.Arguments[0] != fetch.Parameters[0].Type || !q.validGeneratedConstructor(u) {
					t.Fatal("dependent product", a.Arguments)
				}
			}
		}
		for _, c := range q.Calls {
			switch c.Name {
			case "fetch":
				child++
			case "Box":
				if result, waiting := q.resolvedCallResult(c, true); waiting.Valid() || result != c.Constructed {
					t.Fatal("pending sibling")
				}
				r := q.FindCallCandidatesWithResolution(c)
				if len(r.Functions) != 1 {
					t.Fatal("sibling selection")
				}
				if _, ok := q.ResolveCallPlan(c, r.Functions[0]); !ok {
					t.Fatal("sibling plan")
				}
				if c.Arguments[0].Type != fetch.Parameters[0].Type {
					t.Fatal("bad constructor")
				}
				good++
			default:
				t.Fatal("dependent call", c.Name)
			}
		}
		if products != 1 || good != 1 || child < 1 {
			t.Fatal(products, good, child)
		}
	}
}

func TestPendingResultQueries(t *testing.T) {
	p, d := buildSelectiveFunctions(t, "lib", "", exitBase+`fetch = fn(w: Word) !Word { fetch(w) }
run = fx(w: Word) { makebox(w) }`)
	d = expectResultCycle(t, d, "fetch")
	if !p.Valid() || len(d.Diagnostics) != 0 || len(p.Calls) != 2 {
		t.Fatal(d.Formatted)
	}
	f, _ := functionByName(p, "fetch")
	maker, _ := functionByName(p, "makebox")
	call := p.Calls[1]
	call.Arguments = []CallArgument{{Type: f.Result}}
	for _, q := range []IndexedProgram{p, p.Query().program} {
		other := call
		other.Name = "other"
		if _, ok := q.BindGenericCallArguments(other, maker.ID); ok {
			t.Error("binding is independent of visible name")
		}
		if !call.Valid() {
			t.Fatal("invalid probe")
		}
		wrapped := call
		wrapped.Arguments = []CallArgument{{Type: 123456}}
		q.Types = append(q.Types[:len(q.Types):len(q.Types)], Type{ID: 123456, Kind: TypeArray, Element: f.Result, Origin: testOrigin()})
		if _, ok := q.BindGenericCallArguments(wrapped, maker.ID); ok {
			t.Error("nested provisional binding")
		}
		if _, ok := q.BindGenericCallArguments(call, maker.ID); ok {
			t.Error("provisional binding")
		}
		if _, ok := q.ResolveCallPlan(call, maker.ID); ok {
			t.Error("provisional plan")
		}
		if len(q.FindCallCandidates(call)) != 0 || len(q.FindCallCandidatesWithResolution(call).Functions) != 0 {
			t.Error("premature selection")
		}
	}
}

func TestPendingResultSiblings(t *testing.T) {
	for _, body := range []string{"Box[Missing](fetch(w))", "makebox[Missing](fetch(w))", "Box(fetch(w))\n makebox[Missing](w)"} {
		src := exitBase + `run = fx(w: Word) { ` + body + ` }
fetch = fn(w: Word) error { w }`
		p, d := buildSelectiveFunctions(t, "lib", "", src)
		if !p.Valid() || len(d.Diagnostics) != 2 || d.Diagnostics[0].Code != "TYPE_NOT_FOUND" || d.Diagnostics[1].Code != "BODY_RESULT_MISMATCH" {
			t.Error(body, d.Formatted)
		}
	}
}

func TestPendingResultFallback(t *testing.T) {
	p, d := buildSelectiveFunctions(t, "lib", "", exitBase+`makebox = fn(v: any) Word { 0 }
fetch = fn(w: Word) !Word { fetch(w) }
run = fx(w: Word) { makebox(fetch(w))
 makebox(w) }`)
	d = expectResultCycle(t, d, "fetch")
	if !p.Valid() || len(d.Diagnostics) != 0 || len(p.Calls) != 3 {
		t.Fatal(d.Formatted, len(p.Calls))
	}
	f, _ := functionByName(p, "fetch")
	call := p.Calls[2]
	for _, q := range []IndexedProgram{p, p.Query().program} {
		good := q.FindCallCandidatesWithResolution(call)
		if len(good.GenericBindings) != 1 {
			t.Fatal("lost valid sibling")
		}
		probe := call
		probe.Arguments = []CallArgument{{Type: f.Result}}
		if len(q.FindCallCandidates(probe)) != 0 {
			t.Error("selected fallback before completion")
		}
		for pos := range q.visibleFunctions(probe) {
			fn := q.functionAt(pos)
			if _, ok := q.ResolveCallPlan(probe, fn.ID); ok {
				t.Error("accepted pending input", fn.ID)
			}
		}
	}
}
