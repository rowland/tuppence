package ir

import (
	"fmt"
	"strings"
	"testing"
)

func TestParsedGenericAdditionSharesProjectionPath(t *testing.T) {
	for _, test := range []struct {
		body string
		want bool
	}{
		{"a.b.c + (a.b).c", true},
		{"return a.b.c + a.b.c", true},
		{"a.b.c + a.b.d", false},
		{"a.b.c + other.b.c", false},
		{"a.b.c ?+ a.b.c", false},
	} {
		t.Run(test.body, func(t *testing.T) {
			input := "combine[t, u] = fn(a: t) u { " + test.body + " }\n"
			program := buildParsedSignatureTestProgram(t, input)
			f := program.Functions[0]
			if !program.Valid() || len(program.Calls) != 0 || len(f.GenericParameters) != 2 {
				t.Fatalf("invalid compile-time snapshot:\n%s", program.Dump())
			}
			if !test.want {
				if len(f.Requirements) != 0 || len(f.FieldRequirements) != 0 || len(program.Types) != 2 {
					t.Fatalf("unsupported body must not publish a partial path:\n%s", program.Dump())
				}
				return
			}
			if len(f.FieldRequirements) != 2 || len(f.Requirements) != 1 || len(program.Types) != 3 {
				t.Fatalf("expected a single shared projection path and add requirement:\n%s", program.Dump())
			}
			first, last, add := f.FieldRequirements[0], f.FieldRequirements[1], f.Requirements[0]
			if first.Receiver != f.Parameters[0].Type || first.Name != "b" || last.Receiver != first.Result || last.Name != "c" || last.Result != f.Result ||
				add.Name != "add" || len(add.Parameters) != 2 || add.Parameters[0] != last.Result || add.Parameters[1] != last.Result || add.Result != last.Result {
				t.Fatalf("addition must use the final term of the receiver's contract:\n%s", program.Dump())
			}
			for i, item := range []struct {
				text   string
				origin Origin
			}{{"a.b", first.Origin}, {"a.b.c", last.Origin}, {strings.TrimPrefix(test.body, "return "), add.Origin}} {
				start := uint32(strings.Index(input, item.text))
				if want := (Span{File: 1, Start: start, End: start + uint32(len(item.text))}); item.origin.Primary != want {
					t.Fatalf("requirement %d span = %+v, want %+v", i, item.origin.Primary, want)
				}
			}
		})
	}
}

func TestParsedGenericAdditionInfersRequirement(t *testing.T) {
	const input = "double[t] = fn(v: t) t { v  +  v }\n"
	program := buildParsedSignatureTestProgram(t, input)
	function := program.Functions[0]
	if !program.Valid() || len(function.Requirements) != 1 {
		t.Fatalf("want a valid snapshot with one inferred requirement:\n%s", program.Dump())
	}
	req := function.Requirements[0]
	binder := function.Parameters[0].Type
	start := uint32(strings.Index(input, "v  +  v"))
	want := Span{File: 1, Start: start, End: start + uint32(len("v  +  v"))}
	if req.Name != "add" || len(req.Parameters) != 2 || req.Parameters[0] != binder || req.Parameters[1] != binder ||
		req.Result != binder || req.Effect != EffectPure || req.Origin.Primary != want || len(program.Calls) != 0 {
		t.Fatalf("want a compile-time add(t, t) -> t requirement at %+v, got %+v", want, req)
	}
}

func TestParsedGenericAdditionLeavesUnsupportedBodiesUnchanged(t *testing.T) {
	for _, input := range []string{
		"f[t] = fn(v: t) t { v ?+ v }",
		"f[t] = fn(v: t) t { v + other }",
		"f[t] = fn(v: t) t { v = other; v + v }",
		"f[t] = fn(v: t) _ { v + v }",
		"f[t, u] = fn(v: t) u { v + v }",
		"f[t] = fn(t) t { arg0 + arg0 }",
		"f[t] = fn(_: t) t { _ + _ }",
	} {
		t.Run(input, func(t *testing.T) {
			program := buildParsedSignatureTestProgram(t, input+"\n")
			if !program.Valid() || len(program.Functions) != 1 || len(program.Functions[0].Requirements) != 0 {
				t.Fatalf("unsupported bodies should not gain requirements:\n%s", program.Dump())
			}
		})
	}
}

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
			p.Types = append(p.Types, Type{ID: 98, Kind: TypeImplicitNil, Origin: testOrigin()}, Type{ID: 99, Kind: TypeUnion, Elements: []TypeID{p.Functions[1].Result, 98}, Origin: testOrigin()})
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
