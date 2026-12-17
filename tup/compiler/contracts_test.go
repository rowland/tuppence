package compiler

import (
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/rowland/tuppence/tup/ast"
	"github.com/rowland/tuppence/tup/ir"
)

func TestContractComposition(t *testing.T) {
	g, err := Load(fixture(t, map[string]string{
		"app.tup": `twice[t: Signed] = fn(x: t) t { x + x }
repeat[t: Unsigned] = fn(x: t) t { x + x }
Signed[b] = Unsigned[b] | Numeric[b] | contract(
 neg[b] = fn(b) b
)
Unsigned[c] = Numeric[c]`,
		"app-types.tup": `Numeric[a] = contract(
 add[a] = fn(a,a) a
)
Word = type(internal.I64)
add = fn(x: Word,y: Word) Word { x }`,
	}))
	if err != nil {
		t.Fatal(err)
	}
	p, d, err := g.Check()
	if err != nil || len(d.Diagnostics) != 0 || !p.Valid() {
		t.Fatal(err, d.Formatted)
	}
	scope := ir.ScopeID(p.PrimaryModule)
	word, ok := p.ResolveTypeName(scope, "Word")
	if !ok {
		t.Fatal(p.Dump())
	}
	for _, name := range []string{"Numeric", "Signed", "Unsigned"} {
		if _, ok := p.ResolveTypeName(scope, name); ok {
			t.Fatal("contract leaked into types", name)
		}
	}
	for _, name := range []string{"twice", "repeat"} {
		found := false
		for _, fn := range p.Functions {
			decl, _ := p.Declarations.Find(fn.Declaration)
			if decl.Name != name {
				continue
			}
			found = true
			var actual []string
			for _, r := range fn.Requirements {
				actual = append(actual, r.Name)
				if r.Result != fn.Result || r.Parameters[0] != fn.Result {
					t.Fatal(r)
				}
			}
			want := []string{"add"}
			if name == "twice" {
				want = append(want, "neg")
				if len(fn.Requirements[1].Parameters) != 1 || fn.Requirements[0].Origin.Primary.File == fn.Requirements[1].Origin.Primary.File {
					t.Fatal(fn.Requirements)
				}
			}
			if !slices.Equal(actual, want) {
				t.Fatal(name, actual)
			}
			got := p.FindCallCandidates(ir.CallExpr{Scope: scope, Name: name, Origin: fn.Origin, Arguments: []ir.CallArgument{{Type: word}}})
			if (len(got) == 1) != (name == "repeat") {
				t.Fatal(name, got)
			}
		}
		if !found {
			t.Fatal(name, p.Dump())
		}
	}
}

func TestContractCompositionErrors(t *testing.T) {
	const base = `Base[a] = contract(
 add[a] = fn(a,a) a
)
`
	for _, tc := range []struct{ src, code string }{
		{"A[t] = B[t] | Base[t]\nB[t] = A[t]", "CONTRACT_CYCLE"},
		{"A[t] = Base[t] | Missing[t]", "CONTRACT_TARGET"},
		{"A[t] = Base[u]", "CONTRACT_ARGUMENT"},
		{"Alias[t] = Base[t]\nAlias[t] = Base[t]", "CONTRACT_DUPLICATE"},
		{"A[t] = Base[t]\nuse[x: A] = fn(a: x) x { a * a }", "GENERIC_CONTRACT_UNCOVERED"},
		{"A[t] = Base[t,t]", "CONTRACT_ARGUMENT"},
		{"A[t] = Base[t] | Word", "CONTRACT_TARGET"},
		{"A[t] = Base[t]\nuse[x: A] = fn(a: x) x { a.id }", "GENERIC_CONTRACT_UNCOVERED"},
	} {
		p, d := checkSource(t, base+tc.src)
		if len(d.Diagnostics) != 1 || d.Diagnostics[0].Code != tc.code || !p.Valid() {
			t.Errorf("%s: %v", tc.src, d.Formatted)
		}
	}
}

func TestCoreEffectiveContracts(t *testing.T) {
	data, err := os.ReadFile("../../lib/core-numeric.tup")
	if err != nil {
		t.Fatal(err)
	}
	contracts, _, ok := strings.Cut(string(data), "sqr[")
	if !ok {
		t.Fatal("missing sqr")
	}
	p, d := checkSource(t, "Bool = Flag\n"+contracts+`
square[t: Numeric] = fn(x: t) t { x * x }
unsigned[t: UnsignedInt] = fn(x: t) t { x * x }
signed[t: SignedInt] = fn(x: t) t { x * x }`)
	if len(d.Diagnostics) != 0 || !p.Valid() || len(p.Functions) != 3 {
		t.Fatal(d.Formatted, p.Dump())
	}
	want := strings.Fields("eq? lt? gt? lte? gte? compare_to int add sub mul div mod pow checked_add checked_sub checked_mul checked_div checked_mod checked_pow")
	for _, fn := range p.Functions {
		decl, _ := p.Declarations.Find(fn.Declaration)
		expected := slices.Clone(want)
		if decl.Name == "signed" {
			expected = append(expected, "neg")
		}
		var names []string
		for _, req := range fn.Requirements {
			names = append(names, req.Name)
			if req.Parameters[0] != fn.Result {
				t.Fatal(req)
			}
			if req.Name == "pow" && req.Parameters[1] == fn.Result || req.Name == "eq?" && req.Result == fn.Result {
				t.Fatal(req)
			}
		}
		if !slices.Equal(names, expected) {
			t.Fatal(decl.Name, names)
		}
	}
}

func TestContractDuplicateSignature(t *testing.T) {
	p, d := checkSource(t, `A[a] = contract(
 add[a] = fn(a,a) a
)
B[b] = contract(
 add[b] = fn(b,b) b
)
Both[t] = A[t] | B[t]
twice[t: Both] = fn(v: t) t { v + v }`)
	if len(d.Diagnostics) != 0 || len(p.Functions) != 1 || len(p.Functions[0].Requirements) != 1 || !p.Valid() {
		t.Fatal(d.Formatted, p.Dump())
	}
}

func TestCoreAbsBound(t *testing.T) {
	// abs must sit on Numeric so unsigned values are admitted without neg.
	data, err := os.ReadFile("../../lib/core-numeric.tup")
	if err != nil {
		t.Fatal(err)
	}
	src, _, ok := strings.Cut(string(data), "max_digits[")
	if !ok {
		t.Fatal("missing max_digits boundary")
	}
	p, d := checkSource(t, "Bool = Flag\n"+src)
	if len(d.Diagnostics) != 0 || !p.Valid() {
		t.Fatal(d.Formatted, p.Dump())
	}
	var f *ir.Function
	for i := range p.Functions {
		decl, _ := p.Declarations.Find(p.Functions[i].Declaration)
		if decl.Name == "abs" {
			f = &p.Functions[i]
			break
		}
	}
	if f == nil || !f.Generic || len(f.GenericParameters) != 1 || f.GenericParameters[0] != "a" || len(f.Requirements) == 0 {
		t.Fatal(p.Dump())
	}
	for _, r := range f.Requirements {
		if r.Name == "neg" {
			t.Fatal("abs on Numeric must not require neg")
		}
	}
	have := map[string]bool{}
	for _, r := range f.Requirements {
		have[r.Name] = true
	}
	for _, name := range []string{"lt?", "sub"} {
		if !have[name] {
			t.Fatalf("missing %s in %v", name, have)
		}
	}
	if !strings.Contains(string(data), "abs[a: Numeric]: fn(x: a) a { if x < 0 { 0 - x } else { x } }") {
		t.Fatal("core abs must use Numeric with subtraction, not SignedInt/neg")
	}
}

func TestMixedBoundProviders(t *testing.T) {
	const src = `Bool = Flag
Ordered[a] = contract(
 lt?[a] = fn(a,a) Bool
)
less[t: Ordered] = fn(x: t, y: t) Bool { x < y }
choose[t: Ordered] = fn(n: Int, x: t) Int { n }
lt? = fn(x: Half, y: Half) Bool { internal.lt?(x.0,y.0) }`
	p, d := checkSource(t, src)
	if len(d.Diagnostics) != 0 || !p.Valid() {
		t.Fatal(d.Formatted)
	}
	scope := ir.ScopeID(p.PrimaryModule)
	word, _ := p.ResolveTypeName(scope, "Word")
	for _, name := range []string{"Half", "Word"} {
		typ, _ := p.ResolveTypeName(scope, name)
		for _, callee := range []string{"less", "choose"} {
			first := typ
			if callee == "choose" {
				first = word
			}
			r := p.FindCallCandidatesWithResolution(ir.CallExpr{Scope: scope, Name: callee, Origin: p.Functions[0].Origin, Arguments: []ir.CallArgument{{Type: first}, {Type: typ}}})
			if name == "Half" && len(r.Functions) != 1 || name == "Word" && (len(r.Functions) != 0 || len(r.RequirementFailures) == 0) {
				t.Fatal(callee, name, r)
			}
		}
	}
}

func TestMixedBoundSignatures(t *testing.T) {
	const bound = `Bool = Flag
Measured[a] = contract(
 div[a] = fn(a,Int) a
 lt?[a] = fn(a,a) Bool
)
`
	for _, tc := range []struct{ signature, body, code string }{
		{"fn(x: a, n: Int) Int", "n", ""},
		{"fn(n: Int, x: a) a", "x", ""},
		{"fn(x: a, n: Int) a", "x / n", ""},
		{"fn(x: a, y: a) Bool", "x < y", ""},
		{"fn(x: a, n: Int) Int", "x / n", "GENERIC_CONTRACT_UNCOVERED"},
		{"fn(x: a, n: Int) a", "n / x", "GENERIC_CONTRACT_UNCOVERED"},
		{"fn(x: a, n: Int) Int", "x", "GENERIC_CONTRACT_BODY_UNSUPPORTED"},
		{"fn(x: a, n: Int) Int", "missing(x)", "GENERIC_CONTRACT_BODY_UNSUPPORTED"},
	} {
		t.Run(tc.signature+tc.body, func(t *testing.T) {
			p, d := checkSource(t, bound+"probe[a: Measured] = "+tc.signature+" { "+tc.body+" }")
			if tc.code != "" {
				if len(d.Diagnostics) != 1 || d.Diagnostics[0].Code != tc.code || len(p.Functions) != 0 {
					t.Fatal(d.Formatted)
				}
				return
			}
			if len(d.Diagnostics) != 0 || !p.Valid() || len(p.Functions) != 1 {
				t.Fatal(d.Formatted)
			}
			fn := p.Functions[0]
			if len(fn.Requirements) != 2 {
				t.Fatal(fn)
			}
			term, _ := p.Types.Find(fn.Requirements[0].Parameters[0])
			if term.Kind != ir.TypeGenericParameter || term.Declaration != fn.Declaration || fn.Requirements[0].Result != term.ID {
				t.Fatal(fn)
			}
		})
	}
}

func TestCoreSquareBound(t *testing.T) {
	data, err := os.ReadFile("../../lib/core-numeric.tup")
	if err != nil {
		t.Fatal(err)
	}
	src, _, ok := strings.Cut(string(data), "\nabs[")
	if !ok {
		t.Fatal("missing boundary")
	}
	p, d := checkSource(t, "Bool = Flag\n"+src)
	if len(d.Diagnostics) != 0 || !p.Valid() || len(p.Functions) != 1 || !p.Functions[0].Generic || len(p.Functions[0].Requirements) == 0 {
		t.Fatal(d.Formatted, p.Dump())
	}
	for _, r := range p.Functions[0].Requirements {
		if r.Name == "neg" {
			t.Fatal("sqr must not require neg")
		}
	}
}

func TestContractCompositionProviders(t *testing.T) {
	const src = `Add[a] = contract(
 add[a] = fn(a,a) a
)
Signed[a] = Add[a] | contract(
 neg[a] = fn(a) a
)
twice[t: Signed] = fn(x: t) t { x + x }
add = fn(x: Word,y: Word) Word { x }
neg = fn(x: Word) Word { x }`
	p, d := checkSource(t, src)
	if len(d.Diagnostics) != 0 || !p.Valid() {
		t.Fatal(d.Formatted)
	}
	scope := ir.ScopeID(p.PrimaryModule)
	word, _ := p.ResolveTypeName(scope, "Word")
	result := p.FindCallCandidatesWithResolution(ir.CallExpr{Scope: scope, Name: "twice", Arguments: []ir.CallArgument{{Type: word}}, Origin: p.Functions[0].Origin})
	if len(result.Functions) != 1 || len(result.OperationEvidence) != 2 {
		t.Fatal(result)
	}
}
func TestNestedContractComposition(t *testing.T) {
	for _, tc := range []struct{ member, code string }{
		{"add[b] = fn(b,b) b", ""},
		{"add[b] = fn(b) b", "GENERIC_CONTRACT_UNCOVERED"},
		{"add[b] = fn(b,b) Word", "GENERIC_CONTRACT_UNCOVERED"},
	} {
		p, d := checkSource(t, `HasID = contract(
 id[a]: Signed[a]
)
get[HasID] = fn(v: HasID) _ { v.id + v.id }
Signed[x] = Base[x] | contract(
 neg[x] = fn(x) x
)
Base[b] = contract(
 `+tc.member+`
)`)
		if tc.code == "" {
			if !p.Valid() || len(d.Diagnostics) != 0 || len(p.Functions) != 1 || len(p.Functions[0].Requirements) != 2 {
				t.Fatal(d.Formatted, p.Dump())
			}
		} else if len(d.Diagnostics) != 1 || d.Diagnostics[0].Code != tc.code {
			t.Error(tc.member, d.Formatted)
		}
	}
}
func TestCoreNumericString(t *testing.T) {
	data, err := os.ReadFile("../../lib/core-numeric.tup")
	if err != nil {
		t.Fatal(err)
	}
	g, err := Load(fixture(t, map[string]string{"app.tup": string(data)}))
	if err != nil {
		t.Fatal(err)
	}
	var helper *ast.FunctionDeclaration
	for _, module := range g.Modules {
		for _, item := range module.TopLevelItems {
			if fn, ok := item.(*ast.FunctionDeclaration); ok && fn.LHS.Name.Name == "format_int" {
				helper = fn
			}
		}
	}
	if helper == nil || helper.LHS.String() != "format_int[a: IntegerFormat]" || helper.Type.String() != "fn(x: a, base: Int) String" {
		t.Fatal("expected private integer helper with explicit radix")
	}
	f := helper
	var loops []string
	for _, stmt := range f.Body.Body.Statements {
		if bind, ok := stmt.(*ast.Assignment); ok {
			if loop, ok := bind.Right.(*ast.ForExpression); ok {
				loops = append(loops, loop.String())
			}
		}
	}
	if len(loops) != 2 || strings.Count(f.Body.String(), "n.mod(base)") != 1 || !strings.Contains(loops[0], "n.mod(base)") || !strings.Contains(loops[1], "source[i]") || !strings.Contains(loops[1], "remaining - 1") {
		t.Fatalf("expected one digit extraction followed by a backward byte copy: %v", loops)
	}
	if strings.Contains(f.Body.String(), "switch ") || !strings.Contains(f.Body.String(), "n.mod(base)") {
		t.Fatal("formatting should use mixed integer arithmetic")
	}
	if !strings.Contains(f.Body.String(), ".abs(") {
		t.Fatal("digit loop must take the remainder magnitude via abs")
	}
	if strings.Contains(f.Body.String(), "-x") || strings.Count(f.Body.String(), ".abs(") != 1 {
		t.Fatal("abs the remainder only")
	}
}
func TestIntegerFormatRequirements(t *testing.T) {
	data, err := os.ReadFile("../../lib/core-numeric.tup")
	if err != nil {
		t.Fatal(err)
	}
	contracts, _, _ := strings.Cut(string(data), "sqr[")
	p, d := checkSource(t, "Bool = Flag\n"+contracts+"probe[t: IntegerFormat] = fn(x: t) t { x * x }")
	if len(d.Diagnostics) != 0 || !p.Valid() {
		t.Fatal(d.Formatted)
	}
	i := slices.IndexFunc(p.Functions, func(fn ir.Function) bool { return fn.Generic })
	if i < 0 {
		t.Fatal("missing probe")
	}
	f := p.Functions[i]
	word, _ := p.ResolveTypeName(ir.ScopeID(p.PrimaryModule), "Int")
	for _, r := range f.Requirements {
		if r.Name == "index" {
			t.Fatal("numeric formatting must not require string indexing")
		}
	}
	if !slices.ContainsFunc(f.Requirements, func(r ir.OperationRequirement) bool {
		return r.Name == "int" && !r.Fallible && r.Result == word && slices.Equal(r.Parameters, []ir.TypeID{f.Result})
	}) {
		t.Fatal("missing int conversion")
	}
	for _, op := range []string{"mod", "div"} {
		for _, rhs := range []ir.TypeID{f.Result, word} {
			result := f.Result
			if !slices.ContainsFunc(f.Requirements, func(r ir.OperationRequirement) bool {
				return r.Name == op && r.Result == result && slices.Equal(r.Parameters, []ir.TypeID{f.Result, rhs})
			}) {
				t.Fatal(op, rhs, result, f.Requirements)
			}
		}
	}
}
