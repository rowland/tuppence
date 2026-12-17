package compiler

import (
	"fmt"

	"github.com/rowland/tuppence/tup/ast"
	"github.com/rowland/tuppence/tup/ir"
	"github.com/rowland/tuppence/tup/source"
)

// Check builds the semantic snapshot and runs the checks currently implemented
// by IR construction. Source errors are in the report, not the returned error.
func (g *Graph) Check() (ir.IndexedProgram, ir.DiagnosticReport, error) {
	var files []string
	byPath := make(map[string]*source.Source)
	for _, name := range g.Order {
		for _, src := range g.Modules[name].Sources {
			files = append(files, src.Filename)
			byPath[src.Filename] = src
		}
	}
	p, invalid := ir.BuildIndexedProgram(files, g.target, ir.PrologConfig{Enabled: len(g.target.PrologPaths) > 0})
	if len(invalid) > 0 {
		return p, ir.DiagnosticReport{}, fmt.Errorf("invalid module index: %v", invalid)
	}
	parsed := make(map[ir.ModuleID]*ast.Module)
	for _, m := range p.Modules {
		parsed[m.ID] = g.Modules[m.Path]
	}
	sources := make(map[ir.FileID]*source.Source)
	for _, f := range p.SourceFiles {
		sources[f.ID] = byPath[f.Path]
	}
	err := p.CompileParsedModulesWithProlog(parsed, g.target.PrologExclusions)
	return p, p.DiagnosticReport(sources), err
}
