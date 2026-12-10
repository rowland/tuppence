package ir

import (
	"strings"
	"testing"
)

func TestInterpolatedNumericTupleDiagnosticProvenance(t *testing.T) {
	paths := []string{"/app/main-a.tup", "/app/main-b.tup", "/lib/other.tup"}
	texts := []string{`a = "first \((0: 1))"` + "\n", `b = "é\n \(1) then \((0: 3))"` + "\n", `c = "nested \("inner \((0: 5))")"` + "\n"}
	p, report := buildModuleInlineImportFixture(t, paths, texts, CompilationTarget{OS: "linux", Architecture: "amd64", PrimaryPath: "/app/main"})
	want := map[Span]bool{}
	for i, text := range texts {
		var id FileID
		for _, f := range p.SourceFiles {
			if f.Path == paths[i] {
				id = f.ID
			}
		}
		if id == 0 {
			t.Fatalf("missing file %s", paths[i])
		}
		needle := []string{"0: 1", "0: 3", "0: 5"}[i]
		offset := strings.Index(text, needle)
		want[Span{File: id, Start: uint32(offset), End: uint32(offset + 1)}] = true
	}
	for _, d := range report.Diagnostics {
		if d.Code == "NUMERIC_TUPLE_UNSUPPORTED" {
			if !want[d.Origin.Primary] {
				t.Errorf("unexpected span %+v, want %v", d.Origin.Primary, want)
			}
			delete(want, d.Origin.Primary)
		}
	}
	if len(want) != 0 {
		t.Fatalf("missing spans %v; diagnostics %+v", want, report.Diagnostics)
	}
}
