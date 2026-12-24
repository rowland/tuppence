package ir

import (
	"reflect"
	"strings"
	"testing"
)

const transactionTypes = `Octet = type(internal.U8)
Box[a] = type(value: a)
Outer[a] = type(inner: Box[a])
`

func TestTupleTransaction(t *testing.T) {
	const good = "Box[Octet](255)"
	const bad = "Box[Octet](256)"
	for _, tc := range []struct{ name, param, body, failed string }{
		{"cold", "Octet", bad, bad},
		{"signature", "Box[Octet]", bad, bad},
		{"nested", "Octet", "Outer[Octet](x)", "Outer[Octet](x)"},
		{"nestedLiteral", "Octet", "Outer[Octet](256)", "Outer[Octet](256)"},
		{"before", "Octet", bad + "\n" + good, bad},
		{"after", "Octet", good + "\n" + bad, bad},
		{"repeat", "Octet", good + "\n" + bad + "\n" + good, bad},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := transactionTypes + "run = fx(x: " + tc.param + ") _ {\n" + tc.body + "\n}"
			control := strings.Replace(src, tc.failed, "x"+strings.Repeat(" ", len(tc.failed)-1), 1)
			want, clean := buildSelectiveFunctions(t, "lib", "", control)
			got, d := buildSelectiveFunctions(t, "lib", "", src)
			if len(clean.Diagnostics) != 0 || len(d.Diagnostics) != 1 || d.Diagnostics[0].Code != "TUPLE_CONSTRUCTOR_ARGUMENTS" || int(d.Diagnostics[0].Origin.Primary.Start) != strings.Index(src, tc.failed) {
				t.Fatal(clean.Formatted, d.Formatted)
			}
			if !got.Valid() || len(got.Calls) != strings.Count(src, good) || !reflect.DeepEqual(got.Calls, want.Calls) {
				t.Fatal("wrong surviving calls", got.Calls)
			}
			if !reflect.DeepEqual(got.Types, want.Types) || !reflect.DeepEqual(got.Declarations, want.Declarations) || !reflect.DeepEqual(got.Scopes, want.Scopes) || !reflect.DeepEqual(got.Functions, want.Functions) {
				t.Fatalf("rejection changed tables or provenance: types %d/%d, functions %d/%d", len(got.Types), len(want.Types), len(got.Functions), len(want.Functions))
			}
			for _, q := range []IndexedProgram{got, got.Query().program} {
				for _, c := range got.Calls {
					r := q.FindCallCandidates(c)
					if len(r) != 1 {
						t.Fatal(r)
					}
					if _, ok := q.ResolveCallPlan(c, r[0]); !ok {
						t.Fatal("lost constructor")
					}
				}
			}
		})
	}
}

// Borrow literal evidence from the parser, but start without its constructors.
func transactionInput(t testing.TB) (IndexedProgram, CallExpr) {
	t.Helper()
	const prefix = transactionTypes + "run = fx(x: Octet) _ {\n"
	src := prefix + "Box[Octet](255)\n}"
	seed, d := buildSelectiveFunctions(t, "lib", "", src)
	if len(d.Diagnostics) != 0 || len(seed.Calls) != 1 {
		t.Fatal(d.Formatted)
	}
	base, d := buildSelectiveFunctions(t, "lib", "", prefix+"x              \n}")
	if len(d.Diagnostics) != 0 || len(base.Calls) != 0 {
		t.Fatal(d.Formatted)
	}
	c := seed.Calls[0]
	c.Constructed = 0
	return base, c
}

func stageBox(t testing.TB, p IndexedProgram, c CallExpr) (CallExpr, TypeTable) {
	t.Helper()
	base, ok := p.ResolveTypeName(c.Scope, "Box")
	if !ok {
		t.Fatal("Box")
	}
	octet, ok := p.ResolveTypeName(c.Scope, "Octet")
	if !ok {
		t.Fatal("Octet")
	}
	b := p.bodyTupleBuilder()
	c.Constructed = b.apply(base, []TypeID{octet}, c.Origin, 0)
	if b.err != nil || !c.Constructed.Valid() {
		t.Fatal(b.err)
	}
	return c, *b.extra
}

func TestTupleTransactionPreflight(t *testing.T) {
	base, seed := transactionInput(t)
	frozen := base.Query()
	for _, indexed := range []bool{false, true} {
		// Fork once at the freeze boundary, never once per call.
		p := base.constructorProbe()
		if indexed {
			p = p.Query().program
		}
		before := p.nextCallExprID()
		decl, fn := nextDeclarationID(p.Declarations), nextFunctionID(p.Functions)
		c, extra := stageBox(t, p, seed)
		c.ID = 0
		p.commitTupleCall(c, extra, c.Origin)
		if len(p.Diagnostics) != 0 || len(p.Calls) != 0 || p.nextCallExprID() != before || len(p.Types) != len(base.Types) || len(p.Functions) != len(base.Functions) || len(p.Declarations) != len(base.Declarations) || !reflect.DeepEqual(p.Scopes, base.Scopes) {
			t.Fatal("silent rejection published state")
		}
		if _, ok := p.findType(c.Constructed); ok {
			t.Fatal("rejected type indexed")
		}
		p.Calls = make(CallTable, 0, 4)
		p.Types = append(p.Types, make(TypeTable, 4)...)
		p.Types = p.Types[:len(base.Types)]
		left, right := p.constructorProbe(), p.constructorProbe()
		a, extra := stageBox(t, left, seed)
		left.commitTupleCall(a, extra, a.Origin)
		if len(left.Calls) != 1 {
			t.Fatal("lost inner commit")
		}
		other := seed
		other.Origin.Primary.Start++
		b, extra := stageBox(t, right, other)
		b.Arguments = append([]CallArgument(nil), seed.Arguments...)
		right.commitTupleCall(b, extra, b.Origin)
		if len(right.Calls) != 1 || left.Types[len(base.Types)].Application.FirstUse.Primary != a.Origin.Primary || right.Types[len(base.Types)].Application.FirstUse.Primary != b.Origin.Primary || !reflect.DeepEqual(left.Calls[0], a) || len(p.Calls) != 0 || len(p.Types) != len(base.Types) || len(p.Functions) != len(base.Functions) {
			t.Fatal("sibling or parent was overwritten")
		}
		if _, ok := p.findType(a.Constructed); ok {
			t.Fatal("abandoned child escaped")
		}
		p.publishProbe(left)
		v, ok := p.findType(a.Constructed)
		f, found := p.functionByDeclaration(decl)
		if !ok || !found || v.DefaultConstructor != decl || f.ID != fn || len(p.Functions) != len(base.Functions)+2 || p.nextCallExprID() != before+1 || p.delta != nil || !reflect.DeepEqual(p.Calls[0].Arguments, seed.Arguments) {
			t.Fatal("incorrect commit")
		}
		if _, ok := p.ResolveCallPlan(a, f.ID); !ok {
			t.Fatal("missing plan")
		}
		if _, ok := frozen.program.findType(a.Constructed); ok || len(frozen.FindCallCandidates(a)) != 0 || len(frozen.program.Functions) != len(base.Functions) {
			t.Fatal("frozen predecessor changed")
		}
	}
}
func TestTupleTransactionSiblings(t *testing.T) {
	const src = transactionTypes + `Other = type(internal.I64)
take = fn(x: Other) Other { x }
run = fx(x: Octet) _ {
Box[Octet](256)
Outer[Octet](x)
Box[Octet](255)
take(x)
}`
	p, d := buildSelectiveFunctions(t, "lib", "", src)
	if len(d.Diagnostics) != 3 || !p.Valid() {
		t.Fatal(d.Formatted)
	}
	for i, want := range []struct{ code, site, span string }{
		{"TUPLE_CONSTRUCTOR_ARGUMENTS", "Box[Octet](256)", "Box"},
		{"TUPLE_CONSTRUCTOR_ARGUMENTS", "Outer[Octet](x)", "Outer"},
		{"BODY_CALL_UNRESOLVED", "take(x)", "take(x)"},
	} {
		v := d.Diagnostics[i]
		span := v.Origin.Primary
		if v.Code != want.code || int(span.Start) != strings.Index(src, want.site) || src[span.Start:span.End] != want.span {
			t.Fatal(d.Formatted, span)
		}
	}
	if len(p.Calls) != 2 || p.Calls[0].Name != "Box" || p.Calls[1].Name != "take" {
		t.Fatal(p.Calls)
	}
}
