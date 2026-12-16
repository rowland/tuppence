package compiler

import (
	"fmt"
	"slices"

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
	report := p.CompileParsedModulesReport(parsed, sources)
	if err := installPrologAliases(&p, g.target.PrologExclusions); err != nil {
		return p, report, err
	}
	return p, p.DiagnosticReport(sources), nil
}

func installPrologAliases(p *ir.IndexedProgram, exclusions []string) error {
	if p == nil || !p.Prolog.Enabled {
		return nil
	}
	for _, consumer := range p.Modules {
		if slices.Contains(exclusions, consumer.ResolutionPath()) {
			continue
		}
		moduleScope, ok := p.Scopes.Find(ir.ScopeID(consumer.ID))
		if !ok || !moduleScope.Parent.Valid() {
			return fmt.Errorf("module %q has no prolog scope", consumer.Path)
		}
		var aliases []ir.ImportAlias
		seen := make(map[string]bool)
		for _, providerID := range p.Prolog.Modules {
			for _, declaration := range p.Declarations {
				if !declaration.Exported || declaration.Scope != ir.ScopeID(providerID) {
					continue
				}
				if seen[declaration.Name] {
					return fmt.Errorf("prolog name %q is overloaded or ambiguous; unsupported in this initial prolog slice", declaration.Name)
				}
				seen[declaration.Name] = true
				aliases = append(aliases, ir.ImportAlias{
					Scope: moduleScope.Parent, LocalName: declaration.Name,
					Module: providerID, Declaration: declaration.ID, Origin: moduleScope.Origin,
				})
			}
		}
		if len(aliases) != 0 && !p.AddPrologAliases(aliases) {
			return fmt.Errorf("cannot install prolog aliases for module %q", consumer.Path)
		}
	}
	return nil
}
