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

func TestParsedGenericFieldAccessLeavesUnsupportedBodiesUnchanged(t *testing.T) {
	for _, input := range []string{
		"get[t, u] = fn(v: t) u { other.id }",
		"get[t, u] = fn(v: t) u { v.0 }",
		"get[t, u] = fn(v: t) u { v.id.more }",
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
