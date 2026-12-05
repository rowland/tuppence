package ir

import (
	"fmt"
	"strings"
	"testing"
)

func TestParsedGenericFieldAccessInfersProjection(t *testing.T) {
	for _, test := range []struct{ prefix, access string }{{"", "v.id"}, {"", "(v).id"}, {"return ", "v.id"}} {
		t.Run(test.prefix+test.access, func(t *testing.T) {
			input := "get[t, u] = fn(v: t) u { " + test.prefix + test.access + " # trailing\n}\n"
			program := buildParsedSignatureTestProgram(t, input)
			function := program.Functions[0]
			if !program.Valid() || len(function.FieldRequirements) != 1 || len(function.Requirements) != 0 || len(program.Calls) != 0 {
				t.Fatalf("want one field requirement and no call:\n%s", program.Dump())
			}
			start := uint32(strings.Index(input, test.access))
			span := Span{File: 1, Start: start, End: start + uint32(len(test.access))}
			req := function.FieldRequirements[0]
			if req.Receiver != function.Parameters[0].Type || req.Name != "id" || req.Result != function.Result || req.Origin.Primary != span {
				t.Fatalf("projection = %+v, want v.id at %+v", req, span)
			}
		})
	}
}

func TestParsedGenericFieldAccessLinksTwoHops(t *testing.T) {
	const input = "get[t, u] = fn(a: t) u { return (a.b).c # trailing\n}\n"
	program := buildParsedSignatureTestProgram(t, input)
	f := program.Functions[0]
	if !program.Valid() || len(f.FieldRequirements) != 2 || len(program.Calls) != 0 || len(f.GenericParameters) != 2 {
		t.Fatalf("want a valid two-hop path without synthetic names or calls:\n%s", program.Dump())
	}
	first, second := f.FieldRequirements[0], f.FieldRequirements[1]
	if first.Name != "b" || second.Name != "c" || first.Receiver != f.Parameters[0].Type || first.Result != second.Receiver || second.Result != f.Result {
		t.Fatalf("want linked projection terms: %+v, %+v", first, second)
	}
	intermediate, ok := program.Types.Find(first.Result)
	if !ok || intermediate.Kind != TypeProjectionTerm || intermediate.Name != "" || intermediate.Declaration != f.Declaration || intermediate.Origin.Primary != first.Origin.Primary || first.Result == f.Result || first.Result == first.Receiver {
		t.Fatalf("want an anonymous owned intermediate: %+v", intermediate)
	}
	for i, access := range []string{"a.b", "(a.b).c"} {
		start := uint32(strings.Index(input, access))
		if got, want := f.FieldRequirements[i].Origin.Primary, (Span{File: 1, Start: start, End: start + uint32(len(access))}); got != want {
			t.Fatalf("hop %d span = %+v, want %+v", i, got, want)
		}
	}
	f.FieldRequirements[0], f.FieldRequirements[1] = second, first
	if program.Valid() {
		t.Fatal("consumer must not precede production of the anonymous term")
	}
	f.FieldRequirements[0], f.FieldRequirements[1] = first, second
	program.LiteralDefaults.Int = intermediate.ID
	if program.Valid() {
		t.Fatal("an anonymous term cannot be a concrete literal type")
	}
}

func TestParsedGenericFieldAccessLeavesUnsupportedBodiesUnchanged(t *testing.T) {
	for _, input := range []string{
		"get[t, u] = fn(v: t) u { other.id }",
		"get[t, u] = fn(v: t) u { v.0 }",
		"get[t, u] = fn(v: t) u { v.id.0 }",
		"get[t, u] = fn(v: t) u { v = other; v.id }",
		"get[t, u] = fn(_: t) u { _.id }",
		"get[t, u] = fn(v: t) u { v._ }",
		"get[t] = fn(v: t) _ { v.id }",
		"get[t, u] = fn(v: t) !u { v.id }",
	} {
		t.Run(input, func(t *testing.T) {
			program := buildParsedSignatureTestProgram(t, input+"\n")
			if !program.Valid() || len(program.Functions[0].FieldRequirements) != 0 {
				t.Fatalf("unexpected field requirement:\n%s", program.Dump())
			}
		})
	}
}

func TestIndexedProgramNamedFieldProjectionRequirement(t *testing.T) {
	const input = "get[t, u] = fn(v: t) u { v.id }\n\nother[t] = fn(v: t) t { v }\n\nplain = fn() _ { 1 }\n"
	for _, bad := range []string{"", "blank selector", "missing receiver", "unknown result", "foreign receiver", "unknown file", "non-generic"} {
		t.Run("case="+bad, func(t *testing.T) {
			program := buildParsedSignatureTestProgram(t, input)
			if len(program.Functions) != 3 || !program.Valid() {
				t.Fatalf("invalid fixture:\n%s", program.Dump())
			}
			function := &program.Functions[0]
			start := uint32(strings.Index(input, "v.id"))
			span := Span{File: 1, Start: start, End: start + uint32(len("v.id"))}
			req := FieldProjectionRequirement{Receiver: function.Parameters[0].Type, Name: "id", Result: function.Result, Origin: Origin{Primary: span}}
			switch bad {
			case "blank selector":
				req.Name = " "
			case "missing receiver":
				req.Receiver = 0
			case "unknown result":
				req.Result = 99
			case "foreign receiver":
				req.Receiver = program.Functions[1].Result
			case "unknown file":
				req.Origin.Primary.File = 99
			case "non-generic":
				function = &program.Functions[2]
			}
			function.FieldRequirements = []FieldProjectionRequirement{req}
			if got := program.Valid(); got != (bad == "") {
				t.Fatalf("unexpected validity %t:\n%s", got, program.Dump())
			}
			if bad == "non-generic" && function.Valid() {
				t.Fatal("ordinary function must reject a field requirement locally")
			}
			if bad == "" {
				want := fmt.Sprintf("    field_requirement receiver=%d name=%q result=%d origin_file=%d origin_start=%d origin_end=%d\n",
					req.Receiver, req.Name, req.Result, span.File, span.Start, span.End)
				if len(function.Requirements) != 0 || !strings.Contains(program.Dump(), want) {
					t.Fatalf("projection must be recorded separately from operations:\n%s", program.Dump())
				}
			}
		})
	}
}
