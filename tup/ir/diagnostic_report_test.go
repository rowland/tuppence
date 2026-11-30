package ir

import (
	"testing"

	"github.com/rowland/tuppence/tup/source"
)

func TestNewDiagnosticReportRetainsStructuredAndFormattedDiagnostics(t *testing.T) {
	diagnostics := []Diagnostic{{Severity: SeverityError, Code: "TYPE_BODY_INVALID", Message: "bad nested union", Origin: testOrigin()}}
	report := NewDiagnosticReport(diagnostics, map[FileID]*source.Source{testOrigin().Primary.File: source.NewSource([]byte("bad"), "nested.tup")})
	if !report.Valid() || len(report.Diagnostics) != 1 || len(report.Formatted) != 1 {
		t.Fatalf("invalid diagnostic report: %#v", report)
	}
	if report.Diagnostics[0].Code != diagnostics[0].Code || report.Formatted[0] == "" {
		t.Fatalf("report lost diagnostic data: %#v", report)
	}
	diagnostics[0].Code = "CHANGED"
	if report.Diagnostics[0].Code == "CHANGED" {
		t.Fatal("diagnostic report must copy its structured slice")
	}
}

func TestInstallCollectedTypeDeclarationsReportRetainsCollectionDiagnostics(t *testing.T) {
	program := IndexedProgram{}
	collected := CollectedTypeDeclarations{Diagnostics: []Diagnostic{{Severity: SeverityError, Code: "TYPE_BODY_INVALID", Message: "bad nested union", Origin: testOrigin()}}}
	installed, report := program.InstallCollectedTypeDeclarationsReport(ModuleID(1), collected, nil)
	if installed || !report.Valid() || len(program.Diagnostics) != 1 || report.Diagnostics[0].Code != "TYPE_BODY_INVALID" {
		t.Fatalf("collection diagnostics must be retained in the report: installed=%t report=%#v program=%#v", installed, report, program)
	}
}

func TestIndexedProgramBuildsDiagnosticReport(t *testing.T) {
	diagnostic := Diagnostic{Severity: SeverityError, Code: "IR001", Message: "bad", Origin: testOrigin()}
	program := IndexedProgram{Diagnostics: []Diagnostic{diagnostic}}
	report := program.DiagnosticReport(nil)
	if !report.Valid() || len(report.Diagnostics) != 1 || len(report.Formatted) != 1 || report.Diagnostics[0].Code != "IR001" {
		t.Fatalf("indexed program diagnostic report is incomplete: %#v", report)
	}
}

func TestDiagnosticReportRejectsMismatchedEntries(t *testing.T) {
	report := DiagnosticReport{Diagnostics: []Diagnostic{{Severity: SeverityError, Code: "IR001", Message: "bad", Origin: testOrigin()}}, Formatted: nil}
	if report.Valid() {
		t.Fatal("diagnostic report must reject mismatched structured and formatted entries")
	}
}
