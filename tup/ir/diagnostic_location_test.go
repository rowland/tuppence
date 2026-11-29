package ir

import (
	"testing"

	"github.com/rowland/tuppence/tup/source"
)

func TestLocateDiagnosticUsesSourceLineAndColumn(t *testing.T) {
	sources := map[FileID]*source.Source{
		FileID(7): source.NewSource([]byte("one\ntwo\nthree"), "nested.tup"),
	}
	diagnostic := Diagnostic{Origin: Origin{Primary: Span{File: FileID(7), Start: 5}}}
	location := LocateDiagnostic(diagnostic, sources)
	if location.Path != "nested.tup" || location.Line != 2 || location.Column != 2 {
		t.Fatalf("unexpected diagnostic location: %#v", location)
	}
	if got := FormatDiagnosticLocation(diagnostic, sources); got != "nested.tup:2:2" {
		t.Fatalf("unexpected formatted diagnostic location: %s", got)
	}
	formatted := Diagnostic{Severity: SeverityError, Code: "TYPE_BODY_INVALID", Message: "bad nested union", Origin: diagnostic.Origin}
	if got := FormatDiagnostic(formatted, sources); got != "nested.tup:2:2: error[TYPE_BODY_INVALID]: bad nested union" {
		t.Fatalf("unexpected formatted diagnostic: %s", got)
	}
}

func TestLocateDiagnosticHandlesMissingSource(t *testing.T) {
	diagnostic := Diagnostic{Origin: Origin{Primary: Span{File: FileID(7), Start: 5}}}
	if got := FormatDiagnosticLocation(diagnostic, nil); got != "file:7:5" {
		t.Fatalf("unexpected fallback diagnostic location: %s", got)
	}
}
