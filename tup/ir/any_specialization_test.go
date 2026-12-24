package ir

import "testing"

const anyBoxes = `Box[a] = type(value: a)
Pair[a] = type(left: a, right: a)
makebox[t] = fn(v: t) Box[t] { (value: v) }
keep[t] = fn(v: Box[t]) Box[t] { v }
identity[t] = fn(v: t) t { v }
`

func TestAnySpecialization(t *testing.T) {
	for _, body := range []string{"Box(x)\nmakebox(x)", "makebox(x)\nBox(x)", "Pair(x,y)", "keep(makebox(x))", "makebox(identity(x))", "makebox(makebox(x))"} {
		t.Run(body, func(t *testing.T) {
			p, d := buildSelectiveFunctions(t, "lib", "", anyBoxes+"run = fx(x: any, y: any) _ {\n"+body+"\n}")
			count := 2
			if body == "Pair(x,y)" {
				count = 1
			}
			if !p.Valid() || len(d.Diagnostics) != 0 || len(p.Calls) != count {
				t.Fatal(d.Formatted, len(p.Calls))
			}
			run, _ := functionByName(p, "run")
			x, y := run.Parameters[0].Type, run.Parameters[1].Type
			for _, q := range []IndexedProgram{p, p.Query().program} {
				if x == y || !q.exactValueType(x, y) {
					t.Fatal("any identity", x, y)
				}
				var first TypeID
				for i, c := range p.Calls {
					r := q.FindCallCandidatesWithResolution(c)
					if len(r.Functions) != 1 {
						t.Fatal(c.Name, r)
					}
					plan, ok := q.ResolveCallPlan(c, r.Functions[0])
					if !ok || len(plan.Arguments) != len(c.Arguments) {
						t.Fatal(c.Name, plan)
					}
					for j, a := range plan.Arguments {
						if a.Adaptation != AdaptExact || a.Source.Type != c.Arguments[j].Type {
							t.Fatal(a)
						}
					}
					result, _ := q.resolvedCallResult(c, true)
					if i == 0 {
						first = result
					}
					if i == 1 && c.Arguments[0].FromCall.Valid() && (c.Arguments[0].FromCall != p.Calls[0].ID || c.Arguments[0].Type != first) {
						t.Fatal("wrong producer", c)
					}
					if c.Name == "identity" {
						if result != x {
							t.Fatal(result)
						}
						continue
					}
					v, ok := q.findType(result)
					want := x
					if i == 1 && body == "makebox(makebox(x))" {
						want = first
					}
					if !ok || v.Application == nil || len(v.Application.Arguments) != 1 || v.Application.Arguments[0] != want || !q.validGeneratedConstructor(v) {
						t.Fatal(c.Name, result, want)
					}
					if c.Name == "Pair" && (len(plan.Arguments) != 2 || plan.Arguments[1].Source.Type != y || len(v.Elements) != 2 || v.Elements[1] != x) {
						t.Fatal("lost operand or first binding", v, plan)
					}
					if !c.Constructed.Valid() {
						if len(r.GenericBindings) != 1 || r.GenericBindings[0].Deferred || r.GenericBindings[0].TypeArguments[0] != want {
							t.Fatal(r)
						}
					}
					if i == 1 && first != x && want == x && result != first {
						t.Fatal("lost application reuse")
					}
				}
			}
		})
	}
}
func TestAnySpecializationLimits(t *testing.T) {
	for _, tc := range []struct{ decl, expr, code string }{
		{"", "makebox[Word](x)", "OVERLOAD_CALL_UNRESOLVED"},
		{"take = fn(x:Word) Word {x}", "take(identity(x))", "BODY_CALL_UNRESOLVED"},
		{"get[t] = fn(x:t) t {x.id}", "get(x)", "GENERIC_FIELD_MISSING"},
		{"add = fn(x:Word,y:Word) Word {x}\ndouble[t] = fn(x:t) t {x+x}", "double(x)", "GENERIC_OPERATION_MISSING"},
	} {
		t.Run(tc.expr, func(t *testing.T) {
			p, d := buildSelectiveFunctions(t, "lib", "", anyBoxes+"Word = type(internal.I64)\n"+tc.decl+"\nrun = fx(x:any) _ {"+tc.expr+"}")
			if !p.Valid() || len(p.Calls) == 0 || len(d.Diagnostics) != 1 || d.Diagnostics[0].Code != tc.code {
				t.Fatal(d.Formatted)
			}
			for _, q := range []IndexedProgram{p, p.Query().program} {
				r := q.FindCallCandidatesWithResolution(p.Calls[len(p.Calls)-1])
				if len(r.Functions) != 0 || len(r.GenericBindings) != 0 {
					t.Fatal(r)
				}
			}
		})
	}
}

func TestAnySpecializationNestedConstructors(t *testing.T) {
	for _, typ := range []string{"any", "Word"} {
		for _, body := range []string{"Box(identity(x))", "Box(makebox(x))", "Box(Box(x))", "Pair(makebox(x),makebox(y))", "Pair(right: makebox(y), left: makebox(x))"} {
			t.Run(typ+"/"+body, func(t *testing.T) {
				p, d := buildSelectiveFunctions(t, "lib", "", anyBoxes+"Word = type(internal.I64)\nrun = fx(x: "+typ+", y: "+typ+") _ {\n"+body+"\n}")
				n := 1
				if body[:4] == "Pair" {
					n = 2
				}
				if !p.Valid() || len(d.Diagnostics) != 0 || len(p.Calls) != n+1 {
					t.Fatal(d.Formatted, len(p.Calls), p.Valid())
				}
				c := p.Calls[n]
				for _, q := range []IndexedProgram{p, p.Query().program} {
					r := q.FindCallCandidatesWithResolution(c)
					if len(r.Functions) != 1 {
						t.Fatal(r.Functions)
					}
					plan, ok := q.ResolveCallPlan(c, r.Functions[0])
					v, found := q.findType(c.Constructed)
					if !ok || !found || v.Application == nil || len(plan.Arguments) != n || !q.validGeneratedConstructor(v) {
						t.Fatal(c, plan)
					}
					for i, a := range plan.Arguments {
						child := p.Calls[i]
						result, _ := q.resolvedCallResult(child, true)
						if a.Source.FromCall != child.ID || a.Source.Type != result || a.Adaptation != AdaptExact || v.Application.Arguments[0] != c.Arguments[0].Type || !q.exactValueType(result, v.Elements[a.Parameter]) {
							t.Fatal(child, plan, v)
						}
					}
				}
			})
		}
	}
}

func TestAnyConstructorRejectedParent(t *testing.T) {
	p, d := buildSelectiveFunctions(t, "lib", "", anyBoxes+`Word = type(internal.I64)
run = fx(x:any, y:Word) _ { Pair(makebox(x),makebox(y)) }`)
	if !p.Valid() || len(d.Diagnostics) != 1 || d.Diagnostics[0].Code != "TUPLE_CONSTRUCTOR_ARGUMENTS" || len(p.Calls) != 2 {
		t.Fatal(d.Formatted, len(p.Calls))
	}
	for _, c := range p.Calls {
		if result, _ := p.resolvedCallResult(c, true); !result.Valid() || c.Name != "makebox" {
			t.Fatal(c)
		}
	}
	for _, v := range p.Types {
		if v.Application != nil {
			base, _ := p.findType(v.Application.Base)
			if base.Name == "Pair" {
				t.Fatal("rejected parent escaped")
			}
		}
	}
}

// Exercise the semantic array pattern without extending source type syntax.
func TestAnyArrayBinding(t *testing.T) {
	p := buildParsedSignatureTestProgram(t, "keep[t] = fn(a: []t) []t { a }\nsource = fn(x:any) _ {x}\n")
	elem := p.Functions[1].Parameters[0].Type
	p.Types = append(p.Types, Type{ID: 100, Kind: TypeArray, Element: elem, Origin: testOrigin()})
	c := CallExpr{ID: 1, Scope: 1, Name: "keep", Origin: testOrigin(), Arguments: []CallArgument{{Type: 100}}}
	for _, q := range []IndexedProgram{p, p.Query().program} {
		r := q.FindCallCandidatesWithResolution(c)
		if len(r.GenericBindings) != 1 || r.GenericBindings[0].Deferred || r.GenericBindings[0].TypeArguments[0] != elem {
			t.Fatal(r)
		}
		if _, ok := q.ResolveCallPlan(c, r.Functions[0]); !ok {
			t.Fatal("array plan")
		}
	}
}
