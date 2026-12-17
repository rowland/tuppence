package compiler

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rowland/tuppence/tup/ir"
)

const scalarTypes = `Flag: type(internal.BOOL)
Half: type(internal.F16)
Word: type(internal.I64)
Int: Word
`

func checkSource(t *testing.T, body string) (ir.IndexedProgram, ir.DiagnosticReport) {
	t.Helper()
	g, err := Load(fixture(t, map[string]string{"app.tup": scalarTypes + body}))
	if err != nil {
		t.Fatal(err)
	}
	p, d, err := g.Check()
	if err != nil {
		t.Fatal(err)
	}
	return p, d
}
func TestScalarTypes(t *testing.T) {
	p, d := checkSource(t, `same = fn(a: Half, b: Half) Flag { internal.eq?(a.0,b.0) }`)
	if len(d.Diagnostics) != 0 || !p.Valid() || len(p.Functions) != 1 || !strings.Contains(p.Dump(), "storage=F16") {
		t.Fatal(d.Formatted, p.Dump())
	}
}
func TestIntrinsicCalls(t *testing.T) {
	for _, head := range []string{"internal.eq?", "internal.eq?[internal.BOOL, internal.F16, internal.F16]"} {
		p, d := checkSource(t, `same = fn(a: Half, b: Half) Flag { `+head+`(b.0,a.0) }`)
		if len(d.Diagnostics) != 0 || !p.Valid() || len(p.Intrinsics) != 1 || len(p.Calls) != 0 {
			t.Fatal(d.Formatted, p.Dump())
		}
		v := p.Intrinsics[0]
		if v.Signature.Name != "eq?" || v.Signature.Result != ir.StorageBOOL || v.Signature.Inputs[0] != ir.StorageF16 || v.Operands != [3]int{1, 0} {
			t.Fatal(v)
		}
		p.Intrinsics[0].Operands[0] = 3
		if p.Valid() {
			t.Fatal("invalid input index")
		}
	}
	for _, expr := range []string{"internal.eq?(a.1,b.0)", "internal.eq?(a.0)", "internal.unknown(a.0,b.0)", "internal.eq?[internal.BOOL, internal.I16, internal.I16](a.0,b.0)", "internal.add(a.0,b.0)", "internal.eq?(a.0,w.0)"} {
		p, d := checkSource(t, `bad = fn(a: Half, b: Half, w: Word) Flag { `+expr+` }`)
		if len(p.Intrinsics) != 0 || len(d.Diagnostics) == 0 {
			t.Fatal(expr, d.Formatted)
		}
	}
}
func TestCoreIntrinsics(t *testing.T) {
	files := map[string]string{}
	for _, prefix := range []string{"bool", "int", "uint", "float", "byte", "string"} {
		paths, err := filepath.Glob("../../lib/core-" + prefix + "*.tup")
		if err != nil {
			t.Fatal(err)
		}
		for _, path := range paths {
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			files["app-"+filepath.Base(path)] = string(data)
		}
	}
	g, err := Load(fixture(t, files))
	if err != nil {
		t.Fatal(err)
	}
	p, report, err := g.Check()
	if err != nil {
		t.Fatal(err)
	}
	counts := map[string]int{}
	for _, d := range report.Diagnostics {
		counts[d.Code]++
	}
	t.Logf("%d functions %d intrinsics valid=%v diagnostics=%v", len(p.Functions), len(p.Intrinsics), p.Valid(), counts)
	seen := map[ir.IntrinsicSignature]int{}
	for _, c := range p.Intrinsics {
		seen[c.Signature]++
	}
	// Check real call resolution independently of registry coverage. Int64
	// is the Int alias target and must not acquire duplicate candidates.
	scope := ir.ScopeID(p.PrimaryModule)
	lookup := func(name string) ir.TypeID {
		id, ok := p.ResolveTypeName(scope, name)
		if !ok {
			t.Fatal(name)
		}
		return id
	}
	// A conversion must preserve the entire source range, not just a sample.
	sources := map[string]string{
		"Int8": "", "UInt8": "", "Int16": "Int8 UInt8", "UInt16": "UInt8",
		"Int32": "Int8 Int16 UInt8 UInt16", "UInt32": "UInt8 UInt16",
		"Int64": "Int8 Int16 Int32 UInt8 UInt16 UInt32", "UInt64": "UInt8 UInt16 UInt32",
		"Float16": "Int8 UInt8", "Float32": "Int8 UInt8 Int16 UInt16 Float16",
		"Float64": "Int8 UInt8 Int16 UInt16 Int32 UInt32 Float16 Float32",
	}
	for dst, list := range sources {
		for src := range sources {

			call := ir.CallExpr{ID: 1, Scope: scope, Name: dst, Origin: p.Functions[0].Origin, Arguments: []ir.CallArgument{{Type: lookup(src)}}}
			ids := p.FindCallCandidates(call)
			want := 0
			if src == dst {
				want = 1
			}
			for _, name := range strings.Fields(list) {
				if name == src {
					want = 1
				}
			}
			if len(ids) != want {
				t.Errorf("%s(%s): got %v want %d", dst, src, ids, want)
			}
		}
	}
	word := lookup("Int")
	for name := range sources {
		ids := p.FindCallCandidates(ir.CallExpr{ID: 1, Scope: scope, Name: "int", Origin: p.Functions[0].Origin, Arguments: []ir.CallArgument{{Type: lookup(name)}}})
		if len(ids) != 1 {
			t.Errorf("int(%s): %v", name, ids)
		} else if f, _ := p.Functions.Find(ids[0]); f.Result != word || f.Effect != ir.EffectPure {
			t.Fatal(f)
		}
		if strings.HasPrefix(name, "Float") {
			continue
		}
		call := ir.CallExpr{ID: 1, Scope: scope, Name: "string", Origin: p.Functions[0].Origin, Arguments: []ir.CallArgument{{Type: lookup(name)}}}
		for _, arity := range []int{1, 2} {
			ids := p.FindCallCandidates(call)
			if len(ids) != 1 {
				t.Errorf("string(%s) arity %d: %v", name, arity, ids)
			} else {
				fn, _ := p.Functions.Find(ids[0])
				if len(fn.Parameters) != 2 || fn.Parameters[1].Type != word || fn.Result != lookup("String") {
					t.Fatal(name, fn)
				}
				d, ok := p.Defaults.Find(fn.Parameters[1].Default)
				v, found := p.Expressions.Find(d.Expression)
				if !ok || !found || v.LiteralText != "10" || v.ResolvedType != word || !v.Constructor.Valid() {
					t.Fatal(name, d, v)
				}
			}
			call.Arguments = append(call.Arguments, ir.CallArgument{Type: word})
		}
	}
	for _, bits := range []string{"16", "32"} {
		if !strings.Contains(files["app-core-float"+bits+".tup"], "string(Float64(x))") {
			t.Errorf("Float%s must forward to Float64", bits)
		}
	}
	for _, name := range []string{"Int8", "Int16", "Int32", "Int64", "UInt8", "UInt16", "UInt32", "UInt64"} {
		typ := lookup(name)
		for _, pair := range [][2]ir.TypeID{{typ, word}, {word, typ}} {
			for _, op := range strings.Fields("eq? lt? gt? lte? gte? compare_to add sub mul div mod pow and or xor shl shr checked_add checked_sub checked_mul checked_div checked_mod checked_pow") {
				call := ir.CallExpr{ID: 1, Name: op, Scope: scope, Origin: p.Functions[0].Origin, Arguments: []ir.CallArgument{{Type: pair[0]}, {Type: pair[1]}}}
				ids := p.FindCallCandidates(call)
				if len(ids) != 1 {
					t.Fatalf("%s %s %v: %v", name, op, pair, ids)
				}
				fn, _ := p.Functions.Find(ids[0])
				result, _ := p.Types.Find(fn.Result)
				want := pair[0]
				switch strings.TrimPrefix(op, "checked_") {
				case "eq?", "lt?", "lte?", "gt?", "gte?":
					want = lookup("Bool")
				case "compare_to":
					want = word
				}
				if strings.HasPrefix(op, "checked_") {
					if !result.ErrorPlaceholder || len(result.Elements) != 1 {
						t.Fatal(op, result)
					}
					result, _ = p.Types.Find(result.Elements[0])
				}
				if result.ID != want {
					t.Fatal(op, pair, result.ID, want)
				}
			}
		}
	}
	for _, key := range []string{"Int8", "Int16", "Int32", "Int64", "UInt8", "UInt16", "UInt32", "UInt64"} {
		for _, head := range []string{"String", "Int8", "Int16", "Int32", "Int64", "UInt8", "UInt16", "UInt32", "UInt64"} {
			call := ir.CallExpr{ID: 1, Name: "index", Scope: scope, Origin: p.Functions[0].Origin, Arguments: []ir.CallArgument{{Type: lookup(head)}, {Type: lookup(key)}}}
			ids := p.FindCallCandidates(call)
			if len(ids) != 1 {
				t.Fatalf("%s indexed by %s: %v", head, key, ids)
			}
		}
	}
	for _, name := range []string{"Float16", "Float32", "Float64"} {
		call := ir.CallExpr{ID: 1, Name: "string", Scope: scope, Origin: p.Functions[0].Origin, Arguments: []ir.CallArgument{{Type: lookup(name)}}}
		ids := p.FindCallCandidates(call)
		if len(ids) != 1 {
			t.Fatalf("string(%s): %v", name, ids)
		}
		fn, _ := p.Functions.Find(ids[0])
		if fn.Generic || fn.Result != lookup("String") {
			t.Fatal(fn)
		}
		call.Arguments = append(call.Arguments, ir.CallArgument{Type: word})
		// The generic formatter is in another file. Verify that the real
		// providers also lack its two required mixed-type operations.
		for _, op := range []string{"div", "mod"} {
			probe := call
			probe.Name = op
			if len(p.FindCallCandidates(probe)) != 0 {
				t.Fatalf("%s unexpectedly provides %s(%s, Int)", name, op, name)
			}
		}
		if ids := p.FindCallCandidates(call); len(ids) > 0 {
			t.Fatal("float accepted radix", name, ids)
		}
	}
	missing := []string{}
	for _, sig := range ir.IntrinsicSignatures() {
		if seen[sig] != 1 {
			missing = append(missing, fmt.Sprint(sig))
		}
	}
	if len(report.Diagnostics) != 0 || len(missing) != 0 || !p.Valid() {
		t.Fatalf("%d mismatches %v; %v", len(missing), missing[:min(4, len(missing))], report.Formatted[:min(3, len(report.Formatted))])
	}
}

func TestInternalAliasIsNotStorage(t *testing.T) {
	g, err := Load(fixture(t, map[string]string{"app.tup": `internal = import("other")
Half = type(internal.F16)`, "other.tup": `F16: type()`}))
	if err != nil {
		t.Fatal(err)
	}
	p, _, err := g.Check()
	if err != nil {
		t.Fatal(err)
	}
	for _, typ := range p.Types {
		if typ.Representation != 0 {
			t.Fatalf("library module mistaken for storage: %v", typ)
		}
	}
}
func TestNestedNumericConstructor(t *testing.T) {
	const declarations = `Wide = type(internal.F64)
 Narrow = type(internal.F32)
 Wide.new[Wide, Narrow] = fn(x: Narrow) Wide { internal.widen(x.0) }
 consume = fn(x: Wide) Wide { x }
 `
	p, d := checkSource(t, declarations+`forward = fn(x: Narrow) Wide { consume(Wide(x)) }`)
	if len(d.Diagnostics) != 0 || !p.Valid() {
		t.Fatal(d.Formatted)
	}
	wide, _ := p.ResolveTypeName(ir.ScopeID(p.PrimaryModule), "Wide")
	if len(p.Calls) != 2 || p.Calls[0].Qualifier != "Wide" || p.Calls[0].Name != "new" || len(p.FindCallCandidates(p.Calls[0])) != 1 || p.Calls[1].Name != "consume" || len(p.Calls[1].Arguments) != 1 || p.Calls[1].Arguments[0].Type != wide {
		t.Fatal(p.Calls)
	}
	_, d = checkSource(t, declarations+`reject = fn(x: Wide) Wide { consume(Narrow(x)) }`)
	if len(d.Diagnostics) != 1 || d.Diagnostics[0].Code != "STORAGE_CONSTRUCTOR_ARGUMENTS" {
		t.Fatal(d.Formatted)
	}
}

func TestIntrinsicShapeErrors(t *testing.T) {
	for _, src := range []string{
		`wrong = fn(a: Half,b: Half) Half { internal.checked_add(a.0,b.0) }`,
		`wrong = fn(a: Half,b: Half) !Half { internal.add(a.0,b.0) }`,
		`wrong = fn(a: Half,b: Half) Flag { internal.eq?[internal.I8,internal.F16,internal.F16](a.0,b.0) }`,
		`wrong = fn(a: Half,b: Half) Flag { internal.eq?[internal.BOOL](a.0,b.0) }`,
	} {
		p, d := checkSource(t, src)
		if len(p.Intrinsics) != 0 || len(d.Diagnostics) != 1 || d.Diagnostics[0].Code != "INVALID_INTRINSIC" {
			t.Fatal(src, d.Formatted)
		}
	}
}

func TestPrintI64Intrinsic(t *testing.T) {
	const unit = "Done: type()\n"
	p, d := checkSource(t, unit+`say: fx(n: Word) Done { internal.print_i64_line(n.0) }`)
	if len(d.Diagnostics) != 0 || len(p.Intrinsics) != 1 || !p.Valid() {
		t.Fatalf("%v\n%s", d.Formatted, p.Dump())
	}
	call := p.Intrinsics[0]
	if call.Signature.Name != "print_i64_line" || call.Signature.Inputs[0] != ir.StorageI64 || call.Signature.Result != 0 {
		t.Fatal(call)
	}
	p.Intrinsics[0].Operands[0] = 1
	if p.Valid() {
		t.Fatal("accepted invalid operand")
	}
	p.Intrinsics[0] = call
	for j := range p.Functions {
		if p.Functions[j].ID == call.Owner {
			p.Functions[j].Effect = ir.EffectPure
		}
	}
	if p.Valid() {
		t.Fatal("accepted pure output")
	}
	for _, src := range []string{
		`say = fn(n: Word) Done { internal.print_i64_line(n.0) }`,
		`say = fx(n: Half) Done { internal.print_i64_line(n.0) }`,
		`say = fx(n: Word) Word { internal.print_i64_line(n.0) }`,
		`say = fx(n: Word) _ { internal.print_i64_line(n.0) }`,
		`say = fx(n: Word) Done { internal.print_i64_line(n) }`,
		`say = fx(n: Word, x: Word) Done { internal.print_i64_line(n.0) }`,
		`say = fx(n: Word) Done { internal.print_i64_line[Done, Word](n.0) }`,
	} {
		p, d := checkSource(t, unit+src)
		if len(p.Intrinsics) != 0 || len(d.Diagnostics) != 1 || d.Diagnostics[0].Code != "INVALID_INTRINSIC" {
			t.Errorf("%s: %v", src, d.Formatted)
		}
	}
}
