package ir

import (
	"io/fs"
	"testing"

	"github.com/rowland/tuppence/lib"
	"github.com/rowland/tuppence/tup/ast"
	"github.com/rowland/tuppence/tup/parse"
	"github.com/rowland/tuppence/tup/source"
)

func TestLiteralNewCore(t *testing.T) {
	files, err := fs.Glob(lib.Core, "core-*.tup")
	if err != nil {
		t.Fatal(err)
	}
	module := ast.NewModule("core")
	for _, file := range files {
		data, err := lib.Core.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		module, err = parse.Module(source.NewSource(data, file), module)
		if err != nil {
			t.Fatal(err)
		}
	}
	p, report, invalid := BuildIndexedProgramWithParsedModulesReport(files, CompilationTarget{OS: "linux", Architecture: "amd64", PrimaryPath: "core"}, PrologConfig{}, map[ModuleID]*ast.Module{1: module}, nil)
	if len(invalid) != 0 || len(report.Diagnostics) != 0 {
		t.Fatal(invalid, report.Formatted)
	}
	q := p.Query()
	for _, tc := range []struct {
		name     string
		storage  StorageKind
		overflow string
	}{
		{"Int", StorageI64, "9223372036854775808"},
		{"Int8", StorageI8, "128"},
		{"Int16", StorageI16, "32768"},
		{"Int32", StorageI32, "2147483648"},
		{"Int64", StorageI64, "9223372036854775808"},
		{"UInt8", StorageU8, "256"},
		{"UInt16", StorageU16, "65536"},
		{"UInt32", StorageU32, "4294967296"},
		{"UInt64", StorageU64, "18446744073709551616"},
	} {
		for _, call := range []CallExpr{{Name: tc.name}, {Qualifier: tc.name, Name: "new"}} {
			call.Scope = ScopeID(p.PrimaryModule)
			call.Arguments = []CallArgument{{Literal: LiteralInteger, LiteralApplicability: IntegerLiteralApplicabilityForMagnitude(nil)}}
			r := q.FindCallCandidatesWithResolution(call)
			if len(r.Functions) != 1 || r.OverloadAmbiguity != nil {
				t.Errorf("%s: candidates %v, ambiguity %v", callLabel(call), r.Functions, r.OverloadAmbiguity)
				continue
			}
			plan, ok := q.ResolveCallPlan(r.Call, r.Functions[0])
			if !ok || len(plan.Arguments) != 1 || plan.Arguments[0].Adaptation != AdaptLiteral || plan.Arguments[0].Storage != tc.storage || plan.Arguments[0].Constructor.Valid() {
				t.Errorf("%s: plan %+v", callLabel(call), plan)
			}
			_, _, mag, ok := integerLiteralFacts(tc.overflow)
			if !ok {
				t.Fatal(tc.overflow)
			}
			call.Arguments[0].LiteralApplicability = IntegerLiteralApplicabilityForMagnitude(mag)
			if ids := q.FindCallCandidates(call); len(ids) != 0 {
				t.Errorf("%s(%s): overflow candidates %v", callLabel(call), tc.overflow, ids)
			}
			for i := range p.visibleFunctions(call) {
				if plan, ok := q.ResolveCallPlan(call, p.functionAt(i).ID); ok {
					t.Errorf("%s(%s): overflow plan %+v", callLabel(call), tc.overflow, plan)
				}
			}
		}
	}
	// Excluding raw storage with a selector must still allow a wrapper conversion.
	scope := ScopeID(p.PrimaryModule)
	wide, narrow := p.FindTypeCandidates(scope, "Int"), p.FindTypeCandidates(scope, "Int8")
	if len(wide) != 1 || len(narrow) != 1 {
		t.Fatal(wide, narrow)
	}
	call := CallExpr{
		Scope: scope, Qualifier: "Int", Name: "new",
		SelectorTypes: []TypeID{wide[0], narrow[0]},
		Arguments:     []CallArgument{{Literal: LiteralInteger, LiteralApplicability: IntegerLiteralApplicabilityForMagnitude(nil)}},
	}
	r := q.FindCallCandidatesWithResolution(call)
	if len(r.Functions) != 1 {
		t.Fatal(r.Functions)
	}
	plan, ok := q.ResolveCallPlan(r.Call, r.Functions[0])
	if !ok || len(plan.Arguments) != 1 || plan.Arguments[0].Storage != StorageI8 || !plan.Arguments[0].Constructor.Valid() {
		t.Fatalf("selected wrapper plan %+v", plan)
	}
	call.Arguments[0].LiteralApplicability = IntegerLiteralApplicabilityForMagnitude([]byte{1, 0, 0}) // 65536
	if ids := q.FindCallCandidates(call); len(ids) != 0 {
		t.Errorf("overflow adapted to Int8: %v", ids)
	}
	if plan, ok := q.ResolveCallPlan(call, r.Functions[0]); ok {
		t.Errorf("overflow adapted to Int8: %+v", plan)
	}
}
