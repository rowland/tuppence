package ir

import "testing"

func TestUnsupportedExportBodyStillChecksDuplicateSignature(t *testing.T) {
	for _, text := range []string{
		"f: fn() _ { (0: 1) }\nf: fn() _ { 1 }\n",
		"f: fn() _ { 1 }\nf: fn() _ { (0: 1) }\n",
	} {
		t.Run(text, func(t *testing.T) {
			program, report := buildModuleInlineImportFixture(t, []string{"main.tup"}, []string{text}, CompilationTarget{OS: "linux", Architecture: "amd64", PrimaryPath: "main"})
			var numeric, duplicate int
			for _, diagnostic := range report.Diagnostics {
				switch diagnostic.Code {
				case "NUMERIC_TUPLE_UNSUPPORTED":
					numeric++
				case "DUPLICATE_FUNCTION_SIGNATURE":
					duplicate++
				}
			}
			if numeric != 1 || duplicate != 1 {
				t.Fatalf("expected numeric tuple and duplicate signature diagnostics, got %+v", report.Diagnostics)
			}
			if len(program.Functions) != 0 {
				t.Fatalf("duplicate signatures must not publish functions: %+v", program.Functions)
			}
		})
	}
}
