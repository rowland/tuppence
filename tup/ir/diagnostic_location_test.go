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

func TestFormatDiagnosticsPreservesOrder(t *testing.T) {
	sources := map[FileID]*source.Source{FileID(7): source.NewSource([]byte("one"), "nested.tup")}
	diagnostics := []Diagnostic{
		{Severity: SeverityWarning, Code: "FIRST", Message: "first", Origin: Origin{Primary: Span{File: FileID(7), Start: 0}}},
		{Severity: SeverityError, Code: "SECOND", Message: "second", Origin: Origin{Primary: Span{File: FileID(7), Start: 1}}},
	}
	got := FormatDiagnostics(diagnostics, sources)
	if len(got) != 2 || got[0] != "nested.tup:1:1: warning[FIRST]: first" || got[1] != "nested.tup:1:2: error[SECOND]: second" {
		t.Fatalf("batch diagnostic formatting changed order: %#v", got)
	}
}

func TestLocateDiagnosticHandlesMissingSource(t *testing.T) {
	diagnostic := Diagnostic{Origin: Origin{Primary: Span{File: FileID(7), Start: 5}}}
	if got := FormatDiagnosticLocation(diagnostic, nil); got != "file:7:5" {
		t.Fatalf("unexpected fallback diagnostic location: %s", got)
	}
}
