package compiler

import (
	"errors"
	"fmt"

	"github.com/rowland/tuppence/tup/ir"
)

// Stage is the last compilation step requested by the driver.
type Stage uint8

const (
	Syntax Stage = iota
	TypeCheck
	Executable
)

// ErrDiagnostics means the report already describes the failure.
var ErrDiagnostics = errors.New("semantic errors")

// Compile owns the graph and snapshot until lowering finishes. Neither is
// exposed to a caller between parsing, checking and consuming checked bodies.
func Compile(target ir.CompilationTarget, stop Stage) (ir.SSAProgram, ir.DiagnosticReport, error) {
	if stop > Executable {
		return ir.SSAProgram{}, ir.DiagnosticReport{}, fmt.Errorf("invalid compilation stage %d", stop)
	}
	g, err := Load(target)
	if err != nil || stop == Syntax {
		return ir.SSAProgram{}, ir.DiagnosticReport{}, err
	}
	p, report, err := g.Check()
	if err != nil {
		return ir.SSAProgram{}, ir.DiagnosticReport{}, err
	}
	for _, d := range report.Diagnostics {
		if d.Severity == ir.SeverityError {
			return ir.SSAProgram{}, report, ErrDiagnostics
		}
	}
	if !p.Valid() {
		return ir.SSAProgram{}, report, errors.New("internal error: invalid semantic snapshot")
	}
	if stop == TypeCheck {
		return ir.SSAProgram{}, report, nil
	}
	entry, err := lowerExecutable(p, g, true)
	return entry, report, err
}
