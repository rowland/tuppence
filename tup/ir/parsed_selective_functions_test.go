package ir

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/rowland/tuppence/tup/ast"
	"github.com/rowland/tuppence/tup/parse"
	"github.com/rowland/tuppence/tup/source"
)

func buildSelectiveFunctions(t *testing.T, provider, library, consumer string) (IndexedProgram, DiagnosticReport) {
	t.Helper()
	names := []string{provider, "main"}
	slices.Sort(names)
	var filenames []string
	parsed := make(map[ModuleID]*ast.Module)
	sources := make(map[FileID]*source.Source)
	for i, name := range names {
		text := library
		if name == "main" {
			text = consumer
		}
		filename := name + ".tup"
		filenames = append(filenames, filename)
		id := ModuleID(i + 1)
		sources[FileID(id)] = source.NewSource([]byte(text), filename)
		var err error
		parsed[id], err = parse.Module(sources[FileID(id)], ast.NewModule(name))
		if err != nil {
			t.Fatal(err)
		}
	}
	p, report, invalid := BuildIndexedProgramWithParsedModulesReport(filenames, CompilationTarget{
		OS: "linux", Architecture: "amd64", PrimaryPath: "main",
	}, PrologConfig{}, parsed, sources)
	if len(invalid) != 0 || !report.Valid() || !p.Valid() {
		t.Fatalf("invalid inputs = %v, report = %+v:\n%s", invalid, report, p.Dump())
	}
	return p, report
}

func TestBuildParsedModulesSelectsExportedFunctions(t *testing.T) {
	const library = `take: fn() _ { 1 }
take: fn(x: any) _ { x }
take = fn(x: any, y: any) _ { x }
other: fn() _ { 1 }
`
	for _, provider := range []string{"alib", "zlib"} {
		for _, spelling := range []string{"take", "pick"} {
			t.Run(provider+"/"+spelling, func(t *testing.T) {
				selection := "take"
				if spelling != "take" {
					selection = spelling + ": take"
				}
				p, report := buildSelectiveFunctions(t, provider, library, fmt.Sprintf("(%s) = import(%q)\n", selection, provider))
				if len(report.Diagnostics) != 0 || len(p.Functions) != 4 || len(p.ImportAliases) != 1 {
					t.Fatal(p.Dump())
				}
				main, _ := p.Modules.Find(p.PrimaryModule)
				if len(main.Imports) != 0 {
					t.Fatal(p.Dump())
				}
				argument := CallArgument{Literal: LiteralInteger}
				for arity, function := range p.Functions[:2] {
					decl, _ := p.Declarations.Find(function.Declaration)
					key, _ := p.FunctionKey(function.ID)
					definition, _ := p.Scopes.Find(decl.Scope)
					if !decl.Exported || key.Name != "take" || definition.Module == main.ID || key.Scope != decl.Scope {
						t.Fatal(p.Dump())
					}
					call := CallExpr{Scope: ScopeID(main.ID), Name: spelling, Arguments: []CallArgument{argument}[:arity], Origin: main.Origin}
					if got := p.FindCallCandidates(call); !slices.Equal(got, []FunctionID{function.ID}) {
						t.Fatalf("arity %d: got %v, want canonical function %d", arity, got, function.ID)
					}
				}
				for _, call := range []CallExpr{
					{Name: spelling, Arguments: []CallArgument{argument, argument}},
					{Name: "other"},
					{Name: "take", Qualifier: provider},
				} {
					call.Scope = ScopeID(main.ID)
					if got := p.FindCallCandidates(call); len(got) != 0 {
						t.Fatalf("unexpected candidates %v for %+v", got, call)
					}
				}
				if spelling != "take" && len(p.FindCallCandidates(CallExpr{Scope: ScopeID(main.ID), Name: "take"})) != 0 {
					t.Fatal("rename exposed original spelling")
				}
			})
		}
	}
}

func TestParsedSelectiveFunctionImportResolvesCallPlan(t *testing.T) {
	const library = `(Unit) = import("main")
take: fn(x: Unit) Unit { x }
other: fn(x: Unit) Unit { x }
`
	for _, tc := range []struct{ name, selection string }{{"take", "take"}, {"pick", "pick: take"}} {
		t.Run(tc.name, func(t *testing.T) {
			p, report := buildSelectiveFunctions(t, "zlib", library, "Unit: type ()\nlib = import(\"zlib\")\n("+tc.selection+") = import(\"zlib\")\n")
			if len(report.Diagnostics) != 0 || len(p.Functions) != 3 || len(p.ImportAliases) != 2 {
				t.Fatal(p.Dump())
			}
			take, other := p.Functions[1], p.Functions[2]
			main, _ := p.Modules.Find(p.PrimaryModule)
			argument := CallArgument{Name: "x", Type: take.Result}
			call := CallExpr{Scope: ScopeID(main.ID), Name: tc.name, Arguments: []CallArgument{argument}, Origin: main.Origin}
			for _, visible := range []CallExpr{call, {Scope: call.Scope, Name: "take", Qualifier: "lib", Arguments: call.Arguments, Origin: call.Origin}} {
				if got := p.FindCallCandidates(visible); !slices.Equal(got, []FunctionID{take.ID}) {
					t.Fatalf("candidates for %+v = %v, want %d", visible, got, take.ID)
				}
				plan, ok := p.ResolveCallPlan(visible, take.ID)
				if !ok || plan.Function != take.ID || len(plan.Arguments) != 1 || plan.Arguments[0].Source != argument ||
					plan.Arguments[0].Parameter != 0 || plan.Arguments[0].Adaptation != AdaptExact {
					t.Errorf("plan for %s.%s = %+v, ok=%t", visible.Qualifier, visible.Name, plan, ok)
				}
			}
			if _, ok := p.ResolveCallPlan(call, other.ID); ok {
				t.Error("unselected export accepted under selected spelling")
			}
			if tc.name != "take" {
				hidden := call
				hidden.Name = "take"
				if _, ok := p.ResolveCallPlan(hidden, take.ID); ok {
					t.Error("renamed import exposed its original spelling")
				}
			}
			invalidQualifier := call
			invalidQualifier.Name, invalidQualifier.Qualifier = "take", "zlib"
			if _, ok := p.ResolveCallPlan(invalidQualifier, take.ID); ok {
				t.Error("module name accepted without a matching qualifier binding")
			}
		})
	}
}

func TestParsedSelectiveFunctionImportDoesNotCreateConstructor(t *testing.T) {
	const library = `(Unit) = import("main")
constructor: fn(x: Unit) Unit { x }
`
	for _, tc := range []struct {
		name, callName, selection string
	}{
		{name: "direct", callName: "constructor", selection: "constructor"},
		{name: "renamed", callName: "local", selection: "local: constructor"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p, report := buildSelectiveFunctions(t, "zlib", library, "Unit: type ()\n("+tc.selection+") = import(\"zlib\")\n")
			if len(report.Diagnostics) != 0 || len(p.ImportAliases) != 2 || len(p.Functions) != 2 {
				t.Fatal(p.Dump())
			}
			constructor := &p.Functions[1]
			constructor.Storage = StorageI32
			unit, _ := p.Types.Find(TypeID(2))
			unit.Name, unit.Kind, unit.Declaration, unit.HomeModule, unit.Origin = "Unit", TypeNominal, DeclID(2), p.PrimaryModule, p.Modules[0].Origin
			unit.DefaultConstructor, unit.Element, unit.Elements, unit.ElementNames, unit.ElementDefaults = 0, 0, nil, nil, nil
			p.Types[0] = unit
			main, _ := p.Modules.Find(p.PrimaryModule)
			call := CallExpr{Scope: ScopeID(main.ID), Name: tc.callName, Arguments: []CallArgument{{Literal: LiteralInteger, LiteralApplicability: IntegerLiteralApplicabilityForMagnitude([]byte{1})}}, Origin: main.Origin}
			if candidates := p.FindCallCandidates(call); len(candidates) != 0 {
				t.Fatalf("ordinary function implicitly adapted literal: %v\n%s", candidates, p.Dump())
			}
			if plan, ok := p.ResolveCallPlan(call, constructor.ID); ok {
				t.Fatalf("ordinary function implicitly constructed Unit: %+v", plan)
			}
			call.Arguments = []CallArgument{{Type: constructor.Result}}
			if candidates := p.FindCallCandidates(call); !slices.Equal(candidates, []FunctionID{constructor.ID}) {
				t.Fatalf("typed candidates = %v, want [%d]\n%s", candidates, constructor.ID, p.Dump())
			}
			if plan, ok := p.ResolveCallPlan(call, constructor.ID); !ok || plan.Function != constructor.ID || len(plan.Arguments) != 1 || plan.Arguments[0].Adaptation != AdaptExact {
				t.Fatalf("typed plan = %+v, ok = %t", plan, ok)
			}
			if tc.callName != "constructor" {
				call.Name = "constructor"
				if candidates := p.FindCallCandidates(call); len(candidates) != 0 {
					t.Fatalf("rename exposed original spelling: %v", candidates)
				}
			}
		})
	}
}

func TestParsedSelectiveFunctionImportKeepsLookupRules(t *testing.T) {
	const library = `(Unit, Other) = import("main")
take: fn(x: Unit) Unit { x }
take[t]: fn(x: t) t { x + x }
take: fn(x: any) _ { x }
add = fn(x: Other, y: Other) Other { x }
`
	const main = `Unit: type ()
Other: type ()
Third: type ()
(pick: take) = import("zlib")
outer = fn() _ {
    pick = fn(x: any, y: any) _ { x }
    1
}
near = fn() _ {
    pick = fn(x: any) _ { x }
    1
}
`
	p, report := buildSelectiveFunctions(t, "zlib", library, main)
	if len(report.Diagnostics) != 0 || len(p.Functions) != 11 {
		t.Fatal(p.Dump())
	}
	outer, _ := p.Declarations.Find(p.Functions[3].Declaration)
	nearBody := ScopeID(0)
	for _, scope := range p.Scopes {
		if scope.Function == p.Functions[5].ID {
			nearBody = scope.ID
			break
		}
	}
	exact, generic, any, operation := p.Functions[7], p.Functions[8], p.Functions[9], p.Functions[10]
	var third TypeID
	for _, d := range p.Declarations {
		if d.Name == "Third" {
			third = TypeID(d.ID)
		}
	}
	if !third.Valid() {
		t.Fatal(p.Dump())
	}
	for _, tc := range []struct {
		name     string
		scope    ScopeID
		argument TypeID
		winner   FunctionID
		evidence []GenericOperationEvidence
	}{
		{"exact tier", ScopeID(p.PrimaryModule), exact.Result, exact.ID, nil},
		{"generic tier at definition site", ScopeID(p.PrimaryModule), operation.Result, generic.ID, []GenericOperationEvidence{{Candidate: generic.ID, Operation: operation.ID}}},
		{"any fallback", ScopeID(p.PrimaryModule), third, any.ID, nil},
		{"inapplicable inner function", outer.Scope, exact.Result, exact.ID, nil},
		{"applicable inner function before outer exact", nearBody, exact.Result, p.Functions[6].ID, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			mod, _ := p.Modules.Find(p.PrimaryModule)
			call := CallExpr{Scope: tc.scope, Name: "pick", Arguments: []CallArgument{{Type: tc.argument}}, Origin: mod.Origin}
			result := p.FindCallCandidatesWithResolution(call)
			if !slices.Equal(result.Functions, []FunctionID{tc.winner}) || !slices.Equal(result.OperationEvidence, tc.evidence) {
				t.Fatalf("got %+v, want candidate %d and evidence %v:\n%s", result, tc.winner, tc.evidence, p.Dump())
			}
		})
	}
}

func TestParsedSelectiveFunctionImportUsesPrivateDefinitionSiteContract(t *testing.T) {
	const library = `(Unit) = import("main")
Addable[a] = contract(
    add[a] = fn(a, a) a
)
twice[t: Addable]: fn(x: t) t { x + x }
add = fn(x: Unit, y: Unit) Unit { x }
`
	const consumer = `Unit: type ()
(double: twice) = import("zlib")
`
	p, report := buildSelectiveFunctions(t, "zlib", library, consumer)
	if len(report.Diagnostics) != 0 || len(p.Functions) != 3 {
		t.Fatal(p.Dump())
	}
	twice, provider := p.Functions[1], p.Functions[2]
	if len(twice.Requirements) != 1 || twice.Requirements[0].Origin.Primary.Start != uint32(strings.Index(library, "add[a]")) {
		t.Fatal(p.Dump())
	}
	argument := CallArgument{Type: provider.Result}
	call := CallExpr{Scope: ScopeID(p.PrimaryModule), Name: "double", Arguments: []CallArgument{argument}}
	got := p.FindCallCandidatesWithResolution(call)
	if !slices.Equal(got.Functions, []FunctionID{twice.ID}) ||
		!slices.Equal(got.OperationEvidence, []GenericOperationEvidence{{Candidate: twice.ID, Operation: provider.ID}}) {
		t.Fatalf("selected operation must come from the exporter's scope, not the caller's: %+v\n%s", got, p.Dump())
	}
}

func TestParsedSelectiveFunctionImportRollback(t *testing.T) {
	const library = `Unit: type ()
take: fn() _ { 1 }
private = fn() _ { 1 }
`
	for _, tc := range []struct{ name, consumer, code string }{
		{"private", `(take, private) = import("zlib")`, "SELECTIVE_IMPORT_FUNCTION_NOT_FOUND"},
		{"missing", `(take, missing) = import("zlib")`, "SELECTIVE_IMPORT_FUNCTION_NOT_FOUND"},

		{"mixed type first", `(Unit, take) = import("zlib")`, "SELECTIVE_IMPORT_UNSUPPORTED"},
		{"mixed function first", `(take, Unit) = import("zlib")`, "SELECTIVE_IMPORT_UNSUPPORTED"},
		{"duplicate", `(take, take) = import("zlib")`, "IMPORT_NAME_DUPLICATE"},
		{"duplicate across lists", "(take) = import(\"zlib\")\n(take) = import(\"zlib\")", "IMPORT_NAME_DUPLICATE"},
		{"declaration collision", "(take, copy: take) = import(\"zlib\")\ncopy = fn() _ { 1 }", "IMPORT_NAME_DUPLICATE"},
		{"value collision", "(take, copy: take) = import(\"zlib\")\ncopy = 1", "IMPORT_NAME_DUPLICATE"},
		{"qualifier collision", "(take, copy: take) = import(\"zlib\")\ncopy = import(\"zlib\")", "IMPORT_NAME_DUPLICATE"},
		{"path", `(take) = import("missing")`, "IMPORT_NOT_FOUND"},
		{"self", `(take) = import("main")`, "IMPORT_SELF"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p, report := buildSelectiveFunctions(t, "zlib", library, tc.consumer+"\n")
			if len(p.ImportAliases) != 0 || !slices.ContainsFunc(report.Diagnostics, func(d Diagnostic) bool {
				return d.Code == tc.code && d.Origin.Primary.File == 1 && d.Origin.Primary.Start < d.Origin.Primary.End
			}) {
				t.Fatalf("expected %s and whole-list rollback:\n%s", tc.code, p.Dump())
			}
		})
	}
}

func TestParsedSelectiveFunctionImportRetainsUnresolvedOverload(t *testing.T) {
	const library = `take: fn() _ { 1 }
take[t]: fn(x: t, y: t | Missing) t { x }
ready: fn() _ { 1 }
`
	const consumer = `(pick: take) = import("zlib")
(ready) = import("zlib")
`
	p, report := buildSelectiveFunctions(t, "zlib", library, consumer)
	if len(report.Diagnostics) != 2 || report.Diagnostics[0].Code != "TYPE_NOT_FOUND" ||
		report.Diagnostics[1].Code != "SELECTIVE_IMPORT_FUNCTION_UNSUPPORTED" || len(p.Functions) != 2 ||
		len(p.ImportAliases) != 1 || len(p.FindCallCandidates(CallExpr{Scope: 1, Name: "ready"})) != 1 ||
		len(p.FindCallCandidates(CallExpr{Scope: 1, Name: "pick"})) != 0 ||
		len(p.FindCallCandidates(CallExpr{Scope: 2, Name: "take"})) != 1 {
		t.Fatal(p.Dump())
	}
	// The rejected overload must not leave its binder, union, or successful
	// references behind.
	if len(p.Types) != 0 || len(p.TypeReferences) != 0 {
		t.Fatal(p.Dump())
	}
}

func TestParsedSelectiveFunctionImportRetainsUnresolvedBoundedOverload(t *testing.T) {
	const library = `take[t: Missing]: fn(x: t) t { x }
take: fn() _ { 1 }
ready: fn() _ { 1 }
`
	const consumer = `(pick: take) = import("zlib")
(ready) = import("zlib")
`
	p, report := buildSelectiveFunctions(t, "zlib", library, consumer)
	if len(report.Diagnostics) != 2 || report.Diagnostics[0].Code != "GENERIC_CONTRACT_BOUND_UNSUPPORTED" ||
		report.Diagnostics[1].Code != "SELECTIVE_IMPORT_FUNCTION_UNSUPPORTED" || len(p.Functions) != 2 ||
		len(p.ImportAliases) != 1 || len(p.FindCallCandidates(CallExpr{Scope: 1, Name: "ready"})) != 1 ||
		len(p.FindCallCandidates(CallExpr{Scope: 1, Name: "pick"})) != 0 ||
		len(p.FindCallCandidates(CallExpr{Scope: 2, Name: "take"})) != 1 ||
		len(p.Types) != 0 || len(p.TypeReferences) != 0 {
		t.Fatal(p.Dump())
	}
}

func TestParsedSelectiveFunctionImportWaitsForValidProviderBatch(t *testing.T) {
	for _, tc := range []struct{ name, second, code string }{
		{"duplicate signature", "take: fn() _ { 2 }", "DUPLICATE_FUNCTION_SIGNATURE"},
		{"duplicate formals", "take: fn(x: any, x: any) _ { x }", "DUPLICATE_FUNCTION_PARAMETER"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p, report := buildSelectiveFunctions(t, "zlib", "take: fn() _ { 1 }\n"+tc.second+"\n", `(pick: take) = import("zlib")`+"\n")
			if len(p.Functions) != 0 || len(p.ImportAliases) != 0 || len(report.Diagnostics) != 2 ||
				report.Diagnostics[0].Code != tc.code || report.Diagnostics[1].Code != "SELECTIVE_IMPORT_FUNCTION_NOT_FOUND" {
				t.Fatal(p.Dump())
			}
		})
	}
}

func TestParsedSelectiveFunctionImportIsolatesUnsupportedExport(t *testing.T) {
	const library = `ready = fn() _ { 1 }
available: fn() _ { 1 }
callback: fn(f: fn() Int) _ { f() }
callback: fn() _ { 1 }
`
	const consumer = `(pick: available) = import("zlib")
(partial: callback, other: available) = import("zlib")
`
	p, report := buildSelectiveFunctions(t, "zlib", library, consumer)
	if len(report.Diagnostics) != 1 || report.Diagnostics[0].Code != "SELECTIVE_IMPORT_FUNCTION_UNSUPPORTED" ||
		report.Diagnostics[0].Origin.Primary.File != 1 || len(p.Functions) != 3 || len(p.ImportAliases) != 1 || p.ImportAliases[0].LocalName != "pick" {
		t.Fatal(p.Dump())
	}
	if len(p.FindCallCandidates(CallExpr{Scope: 2, Name: "ready"})) != 1 ||
		len(p.FindCallCandidates(CallExpr{Scope: 2, Name: "callback"})) != 1 ||
		len(p.FindCallCandidates(CallExpr{Scope: 1, Name: "partial"})) != 0 {
		t.Fatal(p.Dump())
	}
	// The retained fixed overload is callable locally, but it cannot prove
	// completeness of a forged selective alias in the resulting snapshot.
	forged := p
	alias := p.ImportAliases[0]
	callback := p.FindCallCandidates(CallExpr{Scope: 2, Name: "callback"})[0]
	fn, _ := p.Functions.Find(callback)
	alias.LocalName, alias.ExportName, alias.Overloads = "partial", "callback", []DeclID{fn.Declaration}
	forged.ImportAliases = append(slices.Clone(p.ImportAliases), alias)
	if forged.Valid() || len(forged.FindCallCandidates(CallExpr{Scope: 1, Name: "partial"})) != 0 {
		t.Fatal(forged.Dump())
	}
	// With no selection of callback, its unsupported signature does not
	// diagnose or prevent other declarations from being installed.
	p, report = buildSelectiveFunctions(t, "zlib", library, `(pick: available) = import("zlib")`+"\n")
	if len(report.Diagnostics) != 0 || len(p.Functions) != 3 || len(p.ImportAliases) != 1 {
		t.Fatal(p.Dump())
	}
}

func TestParsedSelectiveFunctionImportIgnoresPrivateLocalsInExportedBodies(t *testing.T) {
	const prefix = `ready = fn() _ { 1 }
available: fn() _ { 1 }
`
	const library = prefix + `
unused: fn() _ {
    callback = fn(f: fn() Int) _ { f() }
    1
}
`
	const consumer = "(pick: available) = import(\"zlib\")\n"
	p, report := buildSelectiveFunctions(t, "zlib", library, consumer)
	if len(report.Diagnostics) != 0 || len(p.Functions) != 3 || len(p.ImportAliases) != 1 {
		t.Fatal(p.Dump())
	}
	baseline, baselineReport := buildSelectiveFunctions(t, "zlib", prefix+"\nunused: fn() _ { 1 }\n", consumer)
	if len(baselineReport.Diagnostics) != 0 || len(baseline.Functions) != len(p.Functions) {
		t.Fatal(baseline.Dump())
	}
	for _, call := range []CallExpr{{Scope: 2, Name: "ready"}, {Scope: 2, Name: "unused"}, {Scope: 1, Name: "pick"}} {
		got, want := p.FindCallCandidates(call), baseline.FindCallCandidates(call)
		if len(want) != 1 || !slices.Equal(got, want) {
			t.Fatalf("candidate IDs for %s = %v, want %v:\n%s", call.Name, got, want, p.Dump())
		}
	}
}

func TestParsedSelectiveFunctionImportRetainsMixedBoundedOverload(t *testing.T) {
	const library = `take[Int, t: Addable]: fn(x: t) t { x }
take: fn() _ { 1 }
ready: fn() _ { 1 }
`
	const consumer = `(pick: take) = import("zlib")
(ready) = import("zlib")
`
	p, report := buildSelectiveFunctions(t, "zlib", library, consumer)
	if len(report.Diagnostics) != 2 || report.Diagnostics[0].Code != "BOUNDED_SELECTOR_UNSUPPORTED" ||
		report.Diagnostics[1].Code != "SELECTIVE_IMPORT_FUNCTION_UNSUPPORTED" || len(p.Functions) != 2 ||
		len(p.ImportAliases) != 1 || len(p.FindCallCandidates(CallExpr{Scope: 1, Name: "ready"})) != 1 ||
		len(p.FindCallCandidates(CallExpr{Scope: 1, Name: "pick"})) != 0 ||
		len(p.FindCallCandidates(CallExpr{Scope: 2, Name: "take"})) != 1 {
		t.Fatal(p.Dump())
	}
}

func TestParsedSelectiveFunctionImportIsolatesExportedBodyPreflightFailures(t *testing.T) {
	for _, tc := range []struct{ name, body, code string }{
		{"bounded selector", `    inner[Int, t: Addable] = fn(x: t) t { x }`, "BOUNDED_SELECTOR_UNSUPPORTED"},
		{"inline import", `    Local = import("main").Unit`, "INLINE_IMPORT_TYPE_ALIAS_UNSUPPORTED"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			library := "ready = fn() _ { 1 }\navailable: fn() _ { 1 }\n" +
				"broken: fn() _ {\n" + tc.body + "\n    innerFixed = fn() _ { 1 }\n    1\n}\n" +
				"broken: fn(x: any) _ { x }\n"
			const consumer = "Unit: type ()\n(pick: available) = import(\"zlib\")\n(bad: broken) = import(\"zlib\")\n"
			p, report := buildSelectiveFunctions(t, "zlib", library, consumer)
			if len(report.Diagnostics) != 2 || report.Diagnostics[0].Code != tc.code ||
				report.Diagnostics[1].Code != "SELECTIVE_IMPORT_FUNCTION_UNSUPPORTED" ||
				len(p.Functions) != 4 || len(p.ImportAliases) != 1 || p.ImportAliases[0].LocalName != "pick" {
				t.Fatal(p.Dump())
			}
			if len(p.FindCallCandidates(CallExpr{Scope: 2, Name: "broken"})) != 0 ||
				len(p.FindCallCandidates(CallExpr{Scope: 2, Name: "broken", Arguments: []CallArgument{{Literal: LiteralInteger}}})) != 1 ||
				len(p.FindCallCandidates(CallExpr{Scope: 1, Name: "pick"})) != 1 {
				t.Fatal(p.Dump())
			}
		})
	}
}

func TestParsedExportedFunctionConflictsWithModuleQualifier(t *testing.T) {
	const consumer = `pick = import("zlib")
pick: fn() _ { 1 }
ready = fn() _ { 1 }
`
	p, report := buildSelectiveFunctions(t, "zlib", "take: fn() _ { 1 }\n", consumer)
	main, _ := p.Modules.Find(p.PrimaryModule)
	if len(report.Diagnostics) != 1 || report.Diagnostics[0].Code != "IMPORT_NAME_DUPLICATE" ||
		report.Diagnostics[0].Origin.Primary != (Span{File: 1, Start: 0, End: 4}) ||
		len(main.Imports) != 0 || len(p.Functions) != 3 ||
		len(p.FindCallCandidates(CallExpr{Scope: ScopeID(main.ID), Name: "pick"})) != 1 {
		t.Fatal(p.Dump())
	}
}

func TestParsedSelectiveFunctionImportRejectsRestSignatures(t *testing.T) {
	for _, rest := range []string{"xs: ...Unit", "...Unit"} {
		for _, fixed := range []string{"", "take: fn(xs: Unit) _ { 1 }\n"} {
			t.Run(rest+"/"+fixed, func(t *testing.T) {
				library := "(Unit) = import(\"main\")\nready: fn() _ { 1 }\ntake: fn(" + rest + ") _ { 1 }\n" + fixed
				p, report := buildSelectiveFunctions(t, "zlib", library, "Unit: type ()\n(pick: take, other: ready) = import(\"zlib\")\n")
				if len(report.Diagnostics) != 1 || report.Diagnostics[0].Code != "SELECTIVE_IMPORT_FUNCTION_UNSUPPORTED" ||
					report.Diagnostics[0].Origin.Primary.File != 1 || len(p.ImportAliases) != 1 || p.ImportAliases[0].LocalName != "Unit" {
					t.Fatal(p.Dump())
				}
				wantFunctions := 2
				if fixed != "" {
					wantFunctions++
				}
				if len(p.Functions) != wantFunctions {
					t.Fatal(p.Dump())
				}
			})
		}
	}
}

func TestParsedSelectiveFunctionImportRejectsDuplicateBindings(t *testing.T) {
	const library = `take: fn() _ { 1 }
take: fn(x: any) _ { x }
other: fn() _ { 1 }
`
	p, report := buildSelectiveFunctions(t, "zlib", library, "(pick: take) = import(\"zlib\")\n")
	if len(report.Diagnostics) != 0 || len(p.Functions) != 3 || len(p.ImportAliases) != 1 {
		t.Fatal(p.Dump())
	}
	fixed, unary, other := p.Functions[0].ID, p.Functions[1].ID, p.Functions[2].ID
	binding := p.ImportAliases[0]
	call := CallExpr{Scope: binding.Scope, Name: binding.LocalName}
	if got := p.FindCallCandidates(call); !slices.Equal(got, []FunctionID{fixed}) {
		t.Fatalf("nullary overload: got %v, want [%d]", got, fixed)
	}
	withArg := call
	withArg.Arguments = []CallArgument{{Literal: LiteralInteger}}
	if got := p.FindCallCandidates(withArg); !slices.Equal(got, []FunctionID{unary}) {
		t.Fatalf("unary overload: got %v, want [%d]", got, unary)
	}
	if _, ok := p.ResolveCallPlan(call, fixed); !ok {
		t.Fatal("valid selective import did not yield a call plan")
	}
	conflicting := binding
	conflicting.ExportName, conflicting.Overloads = "other", []DeclID{p.Functions[2].Declaration}
	for _, bindings := range []ImportAliasTable{{binding, conflicting}, {conflicting, binding}} {
		forged := p
		forged.ImportAliases = bindings
		if forged.Valid() {
			t.Error("duplicate selective bindings made a valid snapshot")
		}
		if got := forged.FindCallCandidates(call); len(got) != 0 {
			t.Errorf("duplicate selective bindings supplied candidates %v", got)
		}
		for _, id := range []FunctionID{fixed, other} {
			if _, ok := forged.ResolveCallPlan(call, id); ok {
				t.Errorf("duplicate selective bindings supplied a plan for %d", id)
			}
		}
	}
}

func TestSelectiveFunctionImportCollisionWithLegacyAlias(t *testing.T) {
	const library = "take: fn() _ { 1 }\nother: fn() _ { 2 }\n"
	const consumer = "lib = import(\"zlib\")\n(take: other) = import(\"zlib\")\n"
	p, report := buildSelectiveFunctions(t, "zlib", library, consumer)
	if len(report.Diagnostics) != 0 || !p.Valid() || len(p.ImportAliases) != 1 || len(p.Functions) != 2 {
		t.Fatal(p.Dump())
	}
	selected := p.ImportAliases[0]
	legacy := ImportAlias{Scope: selected.Scope, LocalName: selected.LocalName, Module: selected.Module,
		Declaration: p.Functions[0].Declaration, Source: ImportAliasSourceUser, Origin: selected.Origin}
	call := CallExpr{Scope: selected.Scope, Name: selected.LocalName}
	for _, tc := range []struct {
		name     string
		bindings ImportAliasTable
		want     []FunctionID
	}{
		{"selective alone", ImportAliasTable{selected}, []FunctionID{p.Functions[1].ID}},
		{"legacy alone", ImportAliasTable{legacy}, []FunctionID{p.Functions[0].ID}},
		{"selective first", ImportAliasTable{selected, legacy}, nil},
		{"legacy first", ImportAliasTable{legacy, selected}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fixture := p
			fixture.ImportAliases = tc.bindings
			if fixture.Valid() != (len(tc.want) != 0) {
				t.Fatal(fixture.Dump())
			}
			if got := fixture.FindCallCandidates(call); !slices.Equal(got, tc.want) {
				t.Errorf("candidates = %v, want %v", got, tc.want)
			}
			for _, fn := range fixture.Functions {
				if _, ok := fixture.ResolveCallPlan(call, fn.ID); ok != slices.Contains(tc.want, fn.ID) {
					t.Errorf("unexpected plan visibility %t for %d", ok, fn.ID)
				}
			}
		})
	}
}

func TestCallPlanRequiresLegacyFunctionAliasProvenance(t *testing.T) {
	for _, tc := range []struct {
		name, member, consumer string
		prolog, visible        bool
	}{
		{name: "private without import", member: "hidden"},
		{name: "export without import", member: "take"},
		{name: "private with import", member: "hidden", consumer: "lib = import(\"zlib\")\n"},
		{name: "legacy user", member: "take", consumer: "lib = import(\"zlib\")\n", visible: true},
		{name: "core prolog", member: "take", prolog: true, visible: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p, report := buildSelectiveFunctions(t, "zlib", "hidden = fn() _ { 1 }\ntake: fn() _ { 1 }\n", tc.consumer)
			if len(report.Diagnostics) != 0 || len(p.ImportAliases) != 0 {
				t.Fatal(p.Dump())
			}
			original := p.FindCallCandidates(CallExpr{Scope: 2, Name: tc.member})
			if len(original) != 1 {
				t.Fatal(p.Dump())
			}
			fn, _ := p.Functions.Find(original[0])
			caller, _ := p.Scopes.Find(ScopeID(p.PrimaryModule))
			alias := ImportAlias{Scope: caller.ID, LocalName: tc.member, Module: 2, Declaration: fn.Declaration, Source: ImportAliasSourceUser, Origin: caller.Origin}
			if tc.prolog {
				p.Prolog = PrologConfig{Enabled: true, Modules: []ModuleID{2}, Architecture: "amd64"}
				alias.Scope = caller.Parent
				if !p.AddPrologAlias(alias) {
					t.Fatal("could not install prolog alias")
				}
			} else {
				p.ImportAliases = append(p.ImportAliases, alias)
			}
			if p.Valid() != tc.visible {
				t.Fatal(p.Dump())
			}
			call := CallExpr{Scope: caller.ID, Name: tc.member}
			var want []FunctionID
			if tc.visible {
				want = original
			}
			if got := p.FindCallCandidates(call); !slices.Equal(got, want) {
				t.Errorf("candidates = %v, want %v", got, want)
			}
			if plan, ok := p.ResolveCallPlan(call, fn.ID); ok != tc.visible || ok && plan.Function != fn.ID {
				t.Errorf("plan = %+v, ok = %t, want visible = %t", plan, ok, tc.visible)
			}
		})
	}
}

func TestParsedSelectiveFunctionImportProvenance(t *testing.T) {
	const selection = "pick: take"
	p, report := buildSelectiveFunctions(t, "zlib", "take: fn() _ { 1 }\ntake: fn(x: any) _ { x }\ntake = fn(x: any, y: any) _ { x }\nother: fn() _ { 1 }\n", "("+selection+") = import(\"zlib\")\n")
	if len(report.Diagnostics) != 0 || len(p.ImportAliases) != 1 || len(p.Functions) != 4 {
		t.Fatal(p.Dump())
	}
	alias := p.ImportAliases[0]
	want := []DeclID{p.Functions[0].Declaration, p.Functions[1].Declaration}
	if alias.Scope != ScopeID(p.PrimaryModule) || alias.Source != ImportAliasSourceSelective || alias.ExportName != "take" || alias.ImportPath != "zlib" ||
		alias.Origin.Primary != (Span{File: 1, Start: 1, End: 1 + uint32(len(selection))}) || !slices.Equal(alias.Overloads, want) {
		t.Fatal(p.Dump())
	}
	for _, tc := range []struct {
		name string
		edit func(*IndexedProgram)
	}{
		{"wrong path", func(p *IndexedProgram) { p.ImportAliases[0].ImportPath = "main" }},
		{"wrong module", func(p *IndexedProgram) { p.ImportAliases[0].Module = p.PrimaryModule }},
		{"wrong name", func(p *IndexedProgram) { p.ImportAliases[0].ExportName = "other" }},
		{"wrong origin", func(p *IndexedProgram) { p.ImportAliases[0].Origin.Primary.File = 2 }},
		{"wrong source", func(p *IndexedProgram) { p.ImportAliases[0].Source = ImportAliasSourceUser }},
		{"private overload", func(p *IndexedProgram) {
			p.ImportAliases[0].Overloads = append(slices.Clone(want), p.Functions[2].Declaration)
		}},
		{"truncated set", func(p *IndexedProgram) { p.ImportAliases[0].Overloads = want[:1] }},
		{"duplicate set members", func(p *IndexedProgram) { p.ImportAliases[0].Overloads = []DeclID{want[0], want[0]} }},
		{"missing function", func(p *IndexedProgram) { p.Functions = p.Functions[:1] }},
		{"conflicting named import", func(p *IndexedProgram) {
			p.Modules = slices.Clone(p.Modules)
			p.Modules[0].Imports = []ImportBinding{{LocalName: "pick", Path: "zlib", Target: 2, Origin: alias.Origin}}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			forged := p
			forged.ImportAliases = slices.Clone(p.ImportAliases)
			tc.edit(&forged)
			call := CallExpr{Scope: alias.Scope, Name: alias.LocalName}
			if forged.Valid() || len(forged.FindCallCandidates(call)) != 0 {
				t.Fatal(forged.Dump())
			}
			if _, ok := forged.ResolveCallPlan(call, p.Functions[0].ID); ok {
				t.Fatal("forged alias granted plan visibility")
			}
		})
	}
}
