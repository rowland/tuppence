package ir

import "github.com/rowland/tuppence/tup/source"

// InstallCollectedTypeDeclarationsReport installs collected declarations and returns the resulting report.
func (p *IndexedProgram) InstallCollectedTypeDeclarationsReport(module ModuleID, collected CollectedTypeDeclarations, sources map[FileID]*source.Source) (bool, DiagnosticReport) {
	installed := p.InstallCollectedTypeDeclarations(module, collected)
	return installed, p.DiagnosticReport(sources)
}

// DiagnosticReport returns the snapshot's diagnostics in structured and formatted forms.
func (p IndexedProgram) DiagnosticReport(sources map[FileID]*source.Source) DiagnosticReport {
	return NewDiagnosticReport(p.Diagnostics, sources)
}

// DiagnosticReport carries structured diagnostics alongside their rendered form.
type DiagnosticReport struct {
	Diagnostics []Diagnostic
	Formatted   []string
}

// NewDiagnosticReport builds an ordered report without discarding structured data.
func NewDiagnosticReport(diagnostics []Diagnostic, sources map[FileID]*source.Source) DiagnosticReport {
	structured := append([]Diagnostic(nil), diagnostics...)
	return DiagnosticReport{
		Diagnostics: structured,
		Formatted:   FormatDiagnostics(structured, sources),
	}
}

// Valid reports whether the report retains matching ordered diagnostic entries.
func (r DiagnosticReport) Valid() bool {
	if len(r.Diagnostics) != len(r.Formatted) {
		return false
	}
	for i, diagnostic := range r.Diagnostics {
		if !diagnostic.Valid() || r.Formatted[i] == "" {
			return false
		}
	}
	return true
}
