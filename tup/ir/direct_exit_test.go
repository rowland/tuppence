package ir

import (
	"slices"
	"testing"

	"github.com/rowland/tuppence/tup/ast"
	"github.com/rowland/tuppence/tup/parse"
	"github.com/rowland/tuppence/tup/source"
)

const directDeclarations = `Word = type(internal.I64)
Problem = error ()
Other = error ()
`

func TestSingleExitInference(t *testing.T) {
	for _, tc := range []struct {
		result, body string
		want         []string
		bad          bool
	}{
		{"!Word", "w", []string{"Word"}, false},
		{"!Word", "e", []string{"Word", "Problem"}, false},
		{"!Word", "return both", []string{"Word", "Problem", "Other"}, false},
		{"error", "e", []string{"Problem"}, false},
		{"error", "both", []string{"Problem", "Other"}, false},
		{"Word | Problem | error", "both", []string{"Word", "Problem", "Other"}, false},
		{"error", "w", nil, true},
		{"error", "mixed", nil, true},
		{"!Word", "try fail(e)", nil, false},
		{"!Word", "fail(e) || w", nil, false},
		{"!Word", "if w { return e }\n w", nil, false},
		{"!Word", "fail(e)", nil, false},
		{"!Word", "alias = w\n alias", nil, false},
	} {
		t.Run(tc.result+"/"+tc.body, func(t *testing.T) {
			src := directDeclarations + `fetch = fn(w: Word,e: Problem,both: (Problem | Other),mixed: (Word | Problem)) ` + tc.result + ` { ` + tc.body + ` }
fail = fn(e: Problem) !Word { e }`
			p, _, decl := exitHeaders(t, src)
			fn, _ := functionByName(p, "fetch")
			original, _ := p.findType(fn.Result)
			before := slices.Clone(original.Elements)
			for _, q := range []IndexedProgram{p, p.Query().program} {
				got, diag := q.directErrorResult(fn, decl)
				if (diag != nil) != tc.bad || diag != nil && (diag.Code != "BODY_RESULT_MISMATCH" || !diag.Origin.Valid() || src[diag.Origin.Primary.Start:diag.Origin.Primary.End] != tc.body) {
					t.Fatal(tc, diag)
				}
				if tc.want == nil {
					if got.Valid() {
						t.Fatal("unproven exit closed result", got.Elements)
					}
					continue
				}
				var names []string
				for _, id := range got.Elements {
					v, _ := q.findType(id)
					decl, _ := q.typeDeclaration(v)
					names = append(names, decl.Name)
				}
				if !got.Valid() || got.ID != fn.Result || got.Kind != TypeUnion || !slices.Equal(names, tc.want) || q.Types.HasOpenError(got) {
					t.Fatal(names, tc.want)
				}
				got.Elements[0] = 0
			}
			if !slices.Equal(before, original.Elements) {
				t.Fatal("rewrote source declaration")
			}
		})
	}
}

func exitHeaders(t *testing.T, src string) (IndexedProgram, *ast.Module, *ast.FunctionDeclaration) {
	t.Helper()
	mod, err := parse.Module(source.NewSource([]byte(src), "main.tup"), ast.NewModule("main"))
	if err != nil {
		t.Fatal(err)
	}
	p, invalid := BuildIndexedProgram([]string{"main.tup"}, CompilationTarget{OS: "linux", Architecture: "amd64", PrimaryPath: "main"}, PrologConfig{})
	if len(invalid) != 0 {
		t.Fatal(invalid)
	}
	if _, _, err := p.compileParsedModuleTypes(map[ModuleID]*ast.Module{1: mod}, nil); err != nil {
		t.Fatal(err)
	}
	ok, ds := CompileParsedModuleFunctionDeclarations(&p, mod, 1, 1, p.SourceFiles, nextDeclarationID(p.Declarations))
	if !ok || len(ds) != 0 || len(p.Diagnostics) != 0 {
		t.Fatal(ds, p.Diagnostics)
	}
	for _, item := range mod.TopLevelItems {
		if top, ok := parseModuleTopLevelFunction(item); ok && top.declaration.LHS.Name.Name == "fetch" {
			return p, mod, top.declaration
		}
	}
	t.Fatal("missing producer")
	return p, nil, nil
}

const exitBase = directDeclarations + `Box[a] = type(value: a)
makebox[t] = fn(v: t) Box[t] { (value: v) }
`

func TestDirectErrorExit(t *testing.T) {
	for _, tc := range []struct {
		result, body string
		want         []string
	}{
		{"!Word", "w", []string{"Word"}},
		{"!Word", "e", []string{"Word", "Problem"}},
		{"!Word", "return both", []string{"Word", "Problem", "Other"}},
		{"error", "e", []string{"Problem"}},
		{"error", "both", []string{"Problem", "Other"}},
	} {
		for _, order := range []string{"producerFirst", "consumerFirst"} {
			for _, outer := range []string{"Box", "makebox"} {
				t.Run(tc.result+"/"+tc.body+"/"+outer+"/"+order, func(t *testing.T) {
					producer := `fetch = fn(w: Word,e: Problem,both: (Problem | Other)) ` + tc.result + ` { ` + tc.body + ` }
`
					caller := `run = fx(w: Word,e: Problem,both: (Problem | Other)) { ` + outer + `(fetch(w,e,both))
Box(w) }
`
					if order == "consumerFirst" {
						caller, producer = producer, caller
					}
					p, mod, decl := exitHeaders(t, exitBase+producer+caller)
					fn, _ := functionByName(p, "fetch")
					inferred, diag := p.Query().program.directErrorResult(fn, decl)
					if !inferred.Valid() || diag != nil {
						t.Fatal(inferred, diag)
					}
					// Only feed a completed candidate into the real call collectors. Production
					// publication waits for the dependency graph and all signature readers.
					for i := range p.Types {
						if p.Types[i].ID == fn.Result {
							p.Types[i] = inferred
							break
						}
					}
					pending, reads := p.collectParsedOverloadBracketCallSites(map[ModuleID]*ast.Module{1: mod}, map[ModuleID]map[string]int{1: parsedModuleDeclaredNames(mod)})
					selected, _ := p.appendRecordedCallOverloadDiagnostics(reads)
					p.publishCheckedBodies(pending, selected)
					p.index = nil
					if !p.Valid() {
						t.Fatal(p.Dump())
					}
					if len(p.Diagnostics) != 0 || len(p.Calls) != 3 {
						t.Fatal(p.Diagnostics, len(p.Calls))
					}

					for _, q := range []IndexedProgram{p, p.Query().program} {
						u, _ := q.findType(fn.Result)
						var names []string
						for _, id := range u.Elements {
							v, _ := q.findType(id)
							decl, _ := q.typeDeclaration(v)
							names = append(names, decl.Name)
						}
						if u.Kind != TypeUnion || !slices.Equal(names, tc.want) || q.exactValueType(u.ID, u.Elements[0]) {
							t.Fatalf("result kind=%d members=%q want %q", u.Kind, names, tc.want)
						}
						c := q.Calls[1]
						a := c.Arguments[0]
						box, _ := q.resolvedCallResult(c, true)
						v, _ := q.findType(box)
						r := q.FindCallCandidatesWithResolution(c)
						if c.Name != outer || len(r.Functions) != 1 || a.FromCall != q.Calls[0].ID || a.Type != u.ID || v.Application == nil || v.Application.Arguments[0] != u.ID || v.Elements[0] != u.ID || !q.validGeneratedConstructor(v) || q.exactValueType(box, q.Calls[2].Constructed) {
							t.Fatal("lost union argument or constructor", c.Name, a.Type, u.ID, box)
						}
						if _, ok := q.ResolveCallPlan(c, r.Functions[0]); !ok {
							t.Fatal("plan")
						}
					}
				})
			}
		}
	}
}
func TestIndependentExitResults(t *testing.T) {
	first := "fetch = fn(w: Word,e: Problem) !Word { w }\n"
	second := "other = fn(w: Word,e: Problem) !Word { e }\n"
	for _, src := range []string{first + second, second + first} {
		p, mod, _ := exitHeaders(t, directDeclarations+src)
		q := p.Query().program
		for _, item := range mod.TopLevelItems {
			top, ok := parseModuleTopLevelFunction(item)
			if !ok {
				continue
			}
			decl := top.declaration
			name := decl.LHS.Name.Name
			fn, _ := functionByName(p, name)
			u, d := q.directErrorResult(fn, decl)
			want := 1
			if name == "other" {
				want = 2
			}
			if d != nil || len(u.Elements) != want || p.Types.HasOpenError(u) {
				t.Fatal(name, u, d)
			}
			for _, n := range []string{"fetch", "other"} {
				f, _ := functionByName(p, n)
				old, _ := q.findType(f.Result)
				if !p.Types.HasOpenError(old) {
					t.Fatal("changed provisional header", n)
				}
			}
		}
	}
}

// directErrorResult is a private analysis of a single exit, not a signature
// update. No prefix or nested expression is assumed to be free of transfers.
// Return no candidate for incomplete evidence; only a proven mismatch owns a
// diagnostic. The caller supplies the matched declaration and its bound header.
func (p IndexedProgram) directErrorResult(fn Function, decl *ast.FunctionDeclaration) (Type, *Diagnostic) {
	if fn.Generic || fn.ResultPending {
		return Type{}, nil
	}
	u, ok := p.findType(fn.Result)
	if !ok || u.Kind != TypeUnion {
		return Type{}, nil
	}
	marker := slices.IndexFunc(u.Elements, func(id TypeID) bool { v, _ := p.findType(id); return v.Kind == TypeOpenError })
	if marker < 0 {
		return Type{}, nil
	}
	node, _, ok := statementFreeBodyExpression(decl)
	if !ok {
		return Type{}, nil
	}
	expr, ok := node.(ast.Expression)
	if !ok {
		return Type{}, nil
	}
	reads := bodyReads{p: &p, fn: &fn}
	actual, d := p.checkReturnValue(fn.Result, reads.returnOperand(expr, 0), nil)
	if !actual.Valid() {
		return Type{}, d
	}
	src, _ := p.findType(actual)
	ids := []TypeID{actual}
	if src.Kind == TypeUnion {
		ids = src.Elements
	}
	// Preserve explicit alternatives and declaration order. Removing the marker
	// never changes a singleton union to the identity of its sole member.
	members := slices.Delete(slices.Clone(u.Elements), marker, marker+1)
	for _, id := range ids {
		v, ok := p.findType(id)
		if !ok || v.Kind == TypeOpenError {
			return Type{}, nil
		}
		if v.IsError && !slices.Contains(members, id) {
			members = append(members, id)
		}
	}
	if len(members) == 0 {
		return Type{}, nil
	}
	u.Elements = members
	return u, nil
}
