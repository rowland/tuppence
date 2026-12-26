package ir

import (
	"slices"
	"testing"
)

const ordinaryExitTypes = `Int = type(internal.I64)
Nil = type()
Oops = error()
debug = fx(value: Int) Nil { Nil() }
`

func TestOrdinaryErrorExitUnknown(t *testing.T) {
	for _, src := range []string{
		`main = fn() !Int { missing() }`,
		`main = fx() !Int { missing(); 7 }`,
		`main = fx() !Int { x = missing; 7 }`,
		`main = fx() !Int { x = missing(); 7 }`,
		`main = fx() !Int { x = missing(); x }`,
		`main = fx() !Int { x = work(); 7 }
work = fx() !Int { Oops() }`,
		`main = fx() !Int { debug(5); try missing() }`,
		`main = fx() !Int { try missing(); 7 }`,
		`main = fx() !Int { try work(); 7 }
work = fx() !Nil { missing() }`,
		`main = fx() !Int { try work(); 7 }
work = fx() !Nil { work() }`,
		`main = fn() !Int { 9223372036854775808 }`,
	} {
		t.Run(src, func(t *testing.T) {
			p, _ := buildSelectiveFunctions(t, "lib", "", ordinaryExitTypes+src+"\n")
			fn, _ := functionByName(p, "main")
			u, _ := p.findType(fn.Result)
			if !p.Types.HasOpenError(u) {
				t.Fatalf("closed from unknown: %v", u.Elements)
			}
		})
	}
}

func TestOrdinaryErrorExitDefinition(t *testing.T) {
	p, r := buildSelectiveFunctions(t, "lib", "", ordinaryExitTypes+`f = fx() !Int { Oops() }
main = fx() !Int { a = f(); a }
`)
	f, _ := functionByName(p, "f")
	main, _ := functionByName(p, "main")
	b := main.StraightLine
	if len(r.Diagnostics) != 0 || !p.Valid() || b == nil || b.Result != 2 || len(b.Operations) != 2 {
		t.Fatal(p.Dump())
	}
	def, read := b.Operations[0], b.Operations[1]
	if def.Plan.Function != f.ID || def.Result != f.Result || read.Result != def.Result || read.Call.Valid() || len(read.Uses) != 1 || read.Uses[0].Definition != 1 {
		t.Fatalf("definition %+v read %+v", def, read)
	}
	b.Operations[1].Uses[0].Definition = 0
	if p.Valid() {
		t.Fatal("accepted a forwarded result without its producer")
	}
}

func TestOrdinaryErrorExit(t *testing.T) {
	for _, tc := range []struct {
		src   string
		want  []string
		calls []string
	}{
		{`main = fx() !Int { debug(5); try f() }
f = fx() !Int { Oops() }`, []string{"Int", "Oops"}, []string{"debug", "f", "new"}},
		{`main = fx() !Int { try work(); try f() }
work = fx() !Nil { Oops() }
f = fx() !Int { 7 }`, []string{"Int", "Oops"}, []string{"work", "f", "new"}},
		{`main = fx() !Int { a = f(); a }
f = fx() !Int { debug(5); Oops() }`, []string{"Int", "Oops"}, []string{"f", "debug", "new"}},
		{`f = fx() !Int { 7 }
main = fx() !Int { a = f(); a }`, []string{"Int"}, []string{"f"}},
		{`main = fx() !Int { try work(); return 7 }
work = fx() !Nil { debug(3); return Oops() }`, []string{"Int", "Oops"}, []string{"work", "debug", "new"}},
		{`main = fn() !Int { try f() }
f = fn() !Int { return Oops() }`, []string{"Int", "Oops"}, []string{"f", "new"}},
		{`main = fx() !Nil { work() }
work = fx() !Nil { debug(3); Nil() }`, []string{"Nil"}, []string{"work", "debug", "new"}},
		{`main = fn() !Int { 7 }`, []string{"Int"}, nil},
		{`main = fx() !Int { debug(3); 0 }`, []string{"Int"}, []string{"debug"}},
		{`main = fn() !Nil { Nil() }`, []string{"Nil"}, []string{"new"}},
		{`main = fx() !Nil { debug(42) }`, []string{"Nil"}, []string{"debug"}},
		{`main = fn() !Int { Oops() }`, []string{"Int", "Oops"}, []string{"new"}},
		{`work = fx() !Nil { debug(3); Oops() }
main = fx() !Int { try work(); 7 }`, []string{"Int", "Oops"}, []string{"debug", "new", "work"}},
		{`main = fn() !Int { try f() }
f = fn() !Int { 7 }`, []string{"Int"}, []string{"f"}},
		{`main = fn() !Int { f() }
f = fn() !Int { Oops() }`, []string{"Int", "Oops"}, []string{"f", "new"}},
	} {
		t.Run(tc.src, func(t *testing.T) {
			p, r := buildSelectiveFunctions(t, "lib", "", ordinaryExitTypes+tc.src+"\n")
			if len(r.Diagnostics) != 0 || !p.Valid() {
				t.Fatal(r.Formatted)
			}
			for _, helper := range []string{"work", "f"} {
				if fn, ok := functionByName(p, helper); ok {
					if u, _ := p.findType(fn.Result); u.Kind != TypeUnion || p.Types.HasOpenError(u) {
						t.Fatalf("%s unresolved: %v", helper, u.Elements)
					}
				}
			}
			var calls []string
			for _, c := range p.Calls {
				calls = append(calls, c.Name)
			}
			if !slices.Equal(calls, append([]string{"new"}, tc.calls...)) {
				t.Errorf("calls %v", calls)
			}
			fn, _ := functionByName(p, "main")
			u, _ := p.findType(fn.Result)
			var names []string
			for _, id := range u.Elements {
				v, _ := p.findType(id)
				decl, _ := p.typeDeclaration(v)
				names = append(names, decl.Name)
			}
			if u.Kind != TypeUnion || !slices.Equal(names, tc.want) {
				t.Errorf("got %q want %q", names, tc.want)
			}
		})
	}
}
