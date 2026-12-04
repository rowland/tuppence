package ir

import (
	"fmt"
	"strings"
	"testing"
)

func operationRequirementFixture(t *testing.T) (IndexedProgram, OperationRequirement) {
	t.Helper()
	const input = "double[t] = fn(v: t) t { v + v }\n\nsibling[t] = fn(v: t) t { v }\n\nplain = fn() _ { 1 }\n"
	program := buildParsedSignatureTestProgram(t, input)
	if len(program.Functions) != 3 || !program.Valid() {
		t.Fatalf("invalid starting snapshot:\n%s", program.Dump())
	}
	binder := program.Functions[0].Result
	start := uint32(strings.Index(input, "v + v"))
	return program, OperationRequirement{
		Name: "add", Parameters: []TypeID{binder, binder}, Result: binder, Effect: EffectPure,
		Origin: Origin{Primary: Span{File: 1, Start: start, End: start + uint32(len("v + v"))}},
	}
}

func TestIndexedProgramPreservesGenericOperationRequirement(t *testing.T) {
	program, requirement := operationRequirementFixture(t)
	program.Functions[0].Requirements = []OperationRequirement{requirement}
	if !program.Valid() {
		t.Fatalf("a requirement can use its owner's generic parameter:\n%s", program.Dump())
	}
	span := requirement.Origin.Primary
	want := fmt.Sprintf("    requirement name=add parameters=%v result=%d effect=%d origin_file=%d origin_start=%d origin_end=%d\n",
		requirement.Parameters, requirement.Result, requirement.Effect, span.File, span.Start, span.End)
	if got := program.Dump(); !strings.Contains(got, want) {
		t.Fatalf("dump missing %q:\n%s", want, got)
	}
}

func TestIndexedProgramRejectsInvalidOperationRequirements(t *testing.T) {
	for _, test := range []struct {
		name string
		edit func(*IndexedProgram, *OperationRequirement) int
	}{
		{"blank operation", func(_ *IndexedProgram, req *OperationRequirement) int { req.Name = " "; return 0 }},
		{"missing parameter type", func(_ *IndexedProgram, req *OperationRequirement) int { req.Parameters[1] = 0; return 0 }},
		{"unknown result type", func(_ *IndexedProgram, req *OperationRequirement) int { req.Result = 99; return 0 }},
		{"missing effect", func(_ *IndexedProgram, req *OperationRequirement) int { req.Effect = 0; return 0 }},
		{"unknown source file", func(_ *IndexedProgram, req *OperationRequirement) int { req.Origin.Primary.File = 99; return 0 }},
		{"foreign binder inside a structural type", func(p *IndexedProgram, req *OperationRequirement) int {
			p.Types = append(p.Types, Type{ID: 99, Kind: TypeNilable, Element: p.Functions[1].Result, Origin: testOrigin()})
			req.Parameters[1] = 99
			return 0
		}},
		{"non-generic owner", func(p *IndexedProgram, req *OperationRequirement) int {
			id := DeclID(99)
			p.Declarations = append(p.Declarations, Declaration{ID: id, Scope: 1, Name: "Value", Kind: DeclType, Origin: testOrigin()})
			p.Types = append(p.Types, Type{ID: TypeID(id), Kind: TypeNominal, Name: "Value", Declaration: id, HomeModule: 1, Origin: testOrigin()})
			req.Parameters, req.Result = []TypeID{TypeID(id), TypeID(id)}, TypeID(id)
			return 2
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			program, requirement := operationRequirementFixture(t)
			owner := test.edit(&program, &requirement)
			program.Functions[owner].Requirements = []OperationRequirement{requirement}
			if program.Valid() {
				t.Fatalf("snapshot accepted an invalid requirement:\n%s", program.Dump())
			}
		})
	}
}
