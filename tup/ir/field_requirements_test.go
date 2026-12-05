package ir

import (
	"fmt"
	"strings"
	"testing"
)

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
