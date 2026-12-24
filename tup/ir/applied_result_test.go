package ir

import "testing"

func TestAppliedResult(t *testing.T) {
	const lib = `Word: type(internal.I64)
Box[a]: type(value: a)
keep[t]: fn(x: Box[Box[t]]) Box[Box[t]] { x }
makebox[t]: fn(x: t) Box[Box[t]] { (value: (value: x)) }`
	const imports = `(Word, Box) = import("lib")
(keep,makebox) = import("lib")
`
	for _, tc := range []struct{ name, src, code string }{
		{"wrong", `run = fn(x: Box[Box[Word]]) Word { keep(x) }`, "BODY_RESULT_MISMATCH"},
		{"new", `run = fn(x: Word) Word { return makebox(x) }`, "BODY_RESULT_MISMATCH"},
		{"inline", `take = fn(x: Box[Box[Word]]) Word { 0 }
run = fn(x: Word) Word { take(keep(makebox(x))) }`, ""},
		{"aliases", `take = fn(x: Box[Box[Word]]) Word { 0 }
run = fn(x: Word) Word { a = makebox(x)
 b = a
 take(keep(b)) }`, ""},
		{"wrong consumer", `Other = type(internal.I64)
take = fn(x: Box[Box[Other]]) Word { 0 }
run = fn(x: Word) Word { take(makebox(x)) }`, "BODY_CALL_UNRESOLVED"},
		{"literal", `run = fn() Box[Box[Word]] { makebox(1) }`, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p, d := buildSelectiveFunctions(t, "lib", lib, imports+tc.src)
			if !p.Valid() || len(p.Calls) == 0 {
				t.Fatal(d.Formatted)
			}
			if tc.code == "" && len(d.Diagnostics) != 0 || tc.code != "" && (len(d.Diagnostics) != 1 || d.Diagnostics[0].Code != tc.code) {
				t.Errorf("%v", d.Formatted)
			}
			run, _ := functionByName(p, "run")
			var found int
			for _, c := range p.Calls {
				if c.Origin.Primary.File != run.Origin.Primary.File || c.Name == "take" {
					continue
				}
				found++
				for _, v := range []IndexedProgram{p, p.Query().program} {
					id, _ := v.resolvedCallResult(c, true)
					if tc.name == "literal" {
						if id.Valid() {
							t.Error("inferred from consumer")
						}
						continue
					}
					if c.Name == "keep" && id != c.Arguments[0].Type {
						t.Errorf("keep: %d want %d", id, c.Arguments[0].Type)
					}
					for range 2 {
						typ, ok := v.findType(id)
						if !ok || typ.Application == nil || len(typ.Application.Arguments) != 1 {
							t.Fatalf("%s: unresolved application %d", c.Name, id)
						}
						id = typ.Application.Arguments[0]
					}
					if c.Name == "makebox" && id != c.Arguments[0].Type {
						t.Errorf("lost argument: %d", id)
					}
				}
			}
			if found == 0 {
				t.Fatal("missing producer")
			}
		})
	}
}
func TestAppliedResultIsolation(t *testing.T) {
	const src = `Word = type(internal.I64)
Other = type(internal.I64)
Third = type(internal.I64)
Box[a] = type(value: a)
makebox[t] = fn(x: t) Box[Box[t]] { (value: (value: x)) }
run = fn(x: Word,y: Other,z: Third) Word { makebox(x) }`
	p, d := buildSelectiveFunctions(t, "lib", "", src)
	if !p.Valid() || len(p.Calls) != 1 || len(d.Diagnostics) != 1 {
		t.Fatal(d.Formatted)
	}
	run, _ := functionByName(p, "run")
	c := p.Calls[0]
	c.Arguments = append([]CallArgument(nil), c.Arguments...)
	c.Arguments[0].Type = run.Parameters[1].Type
	for _, v := range []IndexedProgram{p, p.Query().program} {
		if id, _ := v.resolvedCallResult(c, true); id.Valid() {
			t.Fatal("read created a new type")
		}
		rows := make(TypeTable, len(v.Types), len(v.Types)+8)
		copy(rows, v.Types)
		v.Types = rows
		trial := v.constructorProbe()
		trial.installCallResult(c)
		id, _ := trial.resolvedCallResult(c, true)
		if !id.Valid() || len(trial.Types) != len(v.Types)+2 {
			t.Fatal("missing trial result")
		}
		outer, _ := trial.findType(id)
		a := outer.Application
		if a == nil || len(a.Arguments) != 1 {
			t.Fatal("missing outer application")
		}
		deep := v.bodyTupleBuilder()
		if deep.apply(a.Base, a.Arguments, c.Origin, 64).Valid() || deep.err == nil || deep.err.Code != "TYPE_EXPANSION" || len(*deep.extra) != 0 {
			t.Fatal("missing expansion failure", deep.err)
		}
		if got := frozenResults(v.Types).application(a.Base, a.Arguments, c.Origin); got.Valid() {
			t.Fatal("trial leaked into frozen lookup", got)
		}
		if got := frozenResults(trial.Types).application(a.Base, a.Arguments, c.Origin); got != id {
			t.Fatal("missing trial application", got)
		}
		tx := trial.bodyTupleBuilder()
		if got := tx.apply(a.Base, a.Arguments, c.Origin, 64); got != id || tx.err != nil || len(*tx.extra) != 0 {
			t.Fatal("hit must precede depth check", got, tx.err)
		}
		if tx.apply(a.Base, nil, c.Origin, 64).Valid() || tx.err == nil || tx.err.Code != "TYPE_ARGUMENTS" || len(*tx.extra) != 0 {
			t.Fatal("arity must precede depth check", tx.err)
		}
		trial.installCallResult(c)
		if len(trial.Types) != len(v.Types)+2 {
			t.Fatal("duplicate application")
		}
		if _, ok := v.findType(id); ok {
			t.Fatal("leaked trial result")
		}
		sibling := v.constructorProbe()
		other := c
		other.Arguments = append([]CallArgument(nil), c.Arguments...)
		other.Arguments[0].Type = run.Parameters[2].Type
		sibling.installCallResult(other)
		if again, _ := trial.resolvedCallResult(c, true); again != id {
			t.Fatal("sibling overwrote trial result")
		}
		v.publishProbe(trial)
		if replay, _ := v.resolvedCallResult(c, true); replay != id || !v.Valid() {
			t.Fatal("invalid published result", replay)
		}
		if replay, _ := p.resolvedCallResult(c, true); replay.Valid() {
			t.Fatal("publication changed prior snapshot")
		}
		for _, corrupt := range []func(*Type){
			func(x *Type) { x.HomeModule = 0 },
			func(x *Type) { x.Elements = []TypeID{run.Parameters[0].Type} },
			func(x *Type) {
				copyApp := *x.Application
				copyApp.Arguments = []TypeID{run.Parameters[0].Type}
				x.Application = &copyApp
			},
		} {
			bad := v
			bad.Types = append(TypeTable(nil), v.Types...)
			for i := range bad.Types {
				if bad.Types[i].ID == id {
					corrupt(&bad.Types[i])
				}
			}
			if bad.Valid() {
				t.Fatal("accepted corrupted published application")
			}
		}
	}
}

func TestAppliedResultOrder(t *testing.T) {
	const src = `Word = type(internal.I64)
Other = type(internal.I64)
Pair[a,b] = type(first: a, second: b)
flip[a,b] = fn(x: a,y: b) Pair[b,a] { (y,x) }
run = fn(x: Word,y: Other) Word { flip(y: y,x: x) }`
	p, d := buildSelectiveFunctions(t, "lib", "", src)
	if !p.Valid() || len(p.Calls) != 1 || len(d.Diagnostics) != 1 || d.Diagnostics[0].Code != "BODY_RESULT_MISMATCH" {
		t.Fatal(d.Formatted)
	}
	c := p.Calls[0]
	id, _ := p.resolvedCallResult(c, true)
	v, _ := p.findType(id)
	if v.Application == nil || v.Application.FirstUse.Primary != c.Origin.Primary || v.Application.Arguments[0] != c.Arguments[0].Type || v.Application.Arguments[1] != c.Arguments[1].Type {
		t.Fatal(v)
	}
}
