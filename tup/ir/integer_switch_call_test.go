package ir_test

import (
	"os"
	"testing"

	"github.com/rowland/tuppence/tup/compiler"
	"github.com/rowland/tuppence/tup/ir"
)

func switchConsumer(t *testing.T, src string) ir.IndexedProgram {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(dir+"/app.tup", []byte(src), 0600); err != nil {
		t.Fatal(err)
	}
	g, err := compiler.Load(ir.CompilationTarget{
		OS: "linux", Architecture: "amd64", PrimaryPath: dir + "/app",
		ModuleRoots:      ir.ModuleResolutionConfig{ProgramRoot: dir},
		PrologPaths:      []string{compiler.DefaultProlog},
		PrologExclusions: []string{compiler.DefaultProlog},
	})
	if err != nil {
		t.Fatal(err)
	}
	p, report, err := g.Check()
	if err != nil || len(report.Diagnostics) != 0 || !p.Valid() {
		t.Fatalf("check: %v %v", err, report.Formatted)
	}
	return p
}

func TestCheckedIntegerSwitchCall(t *testing.T) {
	p := switchConsumer(t, `width = fn(x: Int, base: Int) Int {
 zero = x - x
 neg = x < zero
 max_digits(x, base) + if neg { 1 } else { 0 }
}
terminal = fn(x: Int, base: Int) Int { max_digits(x, base) }
omitted = fn(x: Int) Int { max_digits(x) }
local = fn(x: Int, base: Int) Int {
 digits = max_digits(base: base, x: x)
 digits
}`)
	functions := map[string]ir.Function{}
	for _, f := range p.Functions {
		decl, _ := p.Declarations.Find(f.Declaration)
		functions[decl.Name] = f
	}
	target := functions["max_digits"]
	if !target.Generic || len(target.Parameters) != 2 || target.Parameters[1].Default == 0 {
		t.Fatalf("expected generic core declaration with default: %+v", target)
	}
	omitted := functions["omitted"].StraightLine
	if omitted == nil || omitted.Result != 1 || len(omitted.Operations) != 1 {
		t.Fatal("missing checked default call", omitted)
	}
	op := omitted.Operations[0]
	defaults, ok := p.IntegerDefaults(op)
	if !ok || op.Plan.Function != target.ID || len(op.Uses) != 1 || len(op.Plan.Arguments) != 1 ||
		op.Plan.Arguments[0].Parameter != 0 || len(op.Plan.Defaults) != 1 || op.Plan.Defaults[0].Default != target.Parameters[1].Default ||
		len(defaults) != 1 || defaults[0].Parameter != 1 || defaults[0].Source.IntegerLiteral.Text != "10" {
		t.Fatal("expected one supplied argument and the declared decimal base", op, defaults)
	}
	for _, tc := range []struct {
		name          string
		result, index int
	}{{"width", 5, 2}, {"terminal", 1, 0}, {"local", 2, 0}} {
		b := functions[tc.name].StraightLine
		if b == nil || b.Result != tc.result || len(b.Operations) != tc.result {
			t.Errorf("%s: %+v", tc.name, b)
			continue
		}
		op := b.Operations[tc.index]
		if op.Plan.Function != target.ID || op.Result != target.Result || len(op.Plan.Arguments) != 2 || len(op.Uses) != 2 {
			t.Fatalf("%s: %+v", tc.name, op)
		}
		for j, arg := range op.Plan.Arguments {
			slot := j
			if tc.name == "local" {
				slot = 1 - j
			}
			if arg.Source.Type != target.Result || arg.Adaptation != ir.AdaptExact || arg.Parameter != slot || op.Uses[j].Parameter != slot+1 {
				t.Fatalf("%s: %+v", tc.name, op)
			}
		}
		switch tc.name {
		case "local":
			if op.Name != "digits" || b.Operations[1].Uses[0].Definition != 1 {
				t.Fatalf("local: %+v", b)
			}
		case "width":
			add := b.Operations[4]
			if b.Operations[3].Choice == nil || add.Uses[0].Definition != 3 || add.Uses[1].Definition != 4 || add.Plan.Arguments[0].Source.FromCall != op.Call {
				t.Fatalf("width: %+v", b)
			}
		}
	}
	if t.Failed() {
		return
	}
	// The validator must re-resolve the selected declaration and slot mapping.
	b := functions["terminal"].StraightLine
	b.Operations[0].Plan.Arguments[0].Parameter = 1
	if p.Valid() {
		t.Fatal("accepted stale specialized argument slot")
	}
}

func TestCheckedIntegerSwitchCallLimits(t *testing.T) {
	p := switchConsumer(t, `omitted = fn(x: UInt8) Int { max_digits(x) }
other = fn(x: UInt8, base: Int) Int { max_digits(x, base) }
shadow = fn(max_digits: Int, base: Int) Int { max_digits(max_digits, base) }
`)
	checkNoSwitchCall(t, p, "omitted", "other", "shadow")
	// A nearer generic with the same name and matching signature is not a switch.
	p = switchConsumer(t, `max_digits[a] = fn(x: a, base: Int) Int { base }
caller = fn(x: Int, base: Int) Int { max_digits(x, base) }`)
	checkNoSwitchCall(t, p, "caller")
}

func checkNoSwitchCall(t *testing.T, p ir.IndexedProgram, names ...string) {
	t.Helper()
	for _, name := range names {
		found := false
		for _, f := range p.Functions {
			d, _ := p.Declarations.Find(f.Declaration)
			if d.Scope == ir.ScopeID(p.PrimaryModule) && d.Name == name {
				found = true
				if f.StraightLine != nil && f.StraightLine.Result != 0 {
					t.Errorf("unexpected checked call in %s", name)
				}
			}
		}
		if !found {
			t.Errorf("missing %s", name)
		}
	}
}

func TestEmbeddedOrdinarySwitch(t *testing.T) {
	p := switchConsumer(t, `choose = fn(x: Int, base: Int) Int {
    switch base {
        2, 8 { x + 1 }
        10 { switch x { 0 { 4 } else { x } } }
        else { x - 1 }
    }
}
called = fn(x: Int, base: Int) Int { switch (bump(base)) { 2 { bump(x) } else { x } } }
bump = fn(n: Int) Int { n + 1 }
caller = fn(x: Int, base: Int) Int { choose(x, base) + called(x, base) }
`)
	functions := map[string]ir.Function{}
	for _, fn := range p.Functions {
		d, _ := p.Declarations.Find(fn.Declaration)
		if d.Scope == ir.ScopeID(p.PrimaryModule) {
			functions[d.Name] = fn
		}
	}
	caller := functions["caller"].StraightLine
	if caller == nil || caller.Result != 3 {
		t.Fatal("missing caller", caller)
	}
	for i, name := range []string{"choose", "called"} {
		fn := functions[name]
		sw, ok := p.SwitchBody(fn.ID, fn.Result)
		if !ok || sw.Truth.Mode != ir.TruthPredicate || caller.Operations[i].Plan.Function != fn.ID {
			t.Fatal(name, sw)
		}
		if name == "called" && sw.Subject.Operations[0].Plan.Function != functions["bump"].ID {
			t.Fatal("wrong subject callee")
		}
	}
}
