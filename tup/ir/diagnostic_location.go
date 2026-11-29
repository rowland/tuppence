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

// String returns the stable human-readable severity label.
func (s DiagnosticSeverity) String() string {
	switch s {
	case SeverityInfo:
		return "info"
	case SeverityWarning:
		return "warning"
	case SeverityError:
		return "error"
	default:
		return "unknown"
	}
}

// FormatDiagnostic renders a compiler-facing diagnostic with its source location.
func FormatDiagnostic(diagnostic Diagnostic, sources map[FileID]*source.Source) string {
	return fmt.Sprintf("%s: %s[%s]: %s", FormatDiagnosticLocation(diagnostic, sources), diagnostic.Severity.String(), diagnostic.Code, diagnostic.Message)
}

// FormatDiagnostics renders diagnostics in their supplied order.
func FormatDiagnostics(diagnostics []Diagnostic, sources map[FileID]*source.Source) []string {
	formatted := make([]string, 0, len(diagnostics))
	for _, diagnostic := range diagnostics {
		formatted = append(formatted, FormatDiagnostic(diagnostic, sources))
	}
	return formatted
}
