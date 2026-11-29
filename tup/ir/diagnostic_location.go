package ir

import (
	"fmt"

	"github.com/rowland/tuppence/tup/source"
)

// DiagnosticLocation is a human-readable source location for a diagnostic.
type DiagnosticLocation struct {
	Path   string
	Line   int
	Column int
}

// LocateDiagnostic maps a diagnostic byte span through the source contents.
// Line and Column are one-based. Missing source contents leave the line and
// column at zero while preserving the diagnostic's file identity.
func LocateDiagnostic(diagnostic Diagnostic, sources map[FileID]*source.Source) DiagnosticLocation {
	location := DiagnosticLocation{}
	if sourceFile, ok := sources[diagnostic.Origin.Primary.File]; !ok || sourceFile == nil {
		return location
	} else {
		location.Path = sourceFile.Filename
		line, column := sourceFile.Position(int(diagnostic.Origin.Primary.Start))
		location.Line = line + 1
		location.Column = column + 1
	}
	return location
}

// FormatDiagnosticLocation formats a diagnostic's source location.
func FormatDiagnosticLocation(diagnostic Diagnostic, sources map[FileID]*source.Source) string {
	location := LocateDiagnostic(diagnostic, sources)
	if location.Path == "" {
		return fmt.Sprintf("file:%d:%d", diagnostic.Origin.Primary.File, diagnostic.Origin.Primary.Start)
	}
	return fmt.Sprintf("%s:%d:%d", location.Path, location.Line, location.Column)
}
