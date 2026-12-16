package ir

import (
	"slices"

	"github.com/rowland/tuppence/tup/ast"
)

// Blocks follow the path to a guarded exit. With multiple blocks each
// operand of the outer conjunction gates its corresponding block, not
// the whole list of initializers. Aliases retain the original source.
type ArrayGuardBlock struct {
	Site     Span
	Bindings []ArrayGuardBinding
}

type ArrayGuardBinding struct {
	Name   string
	RHS    Span
	Source Span
}

func (p IndexedProgram) guardProbe() IndexedProgram {
	p = p.constructorProbe()
	p.Functions = slices.Clone(p.Functions)
	p.Types = slices.Clip(p.Types)
	p.Calls = slices.Clip(p.Calls)
	p.Diagnostics = slices.Clip(p.Diagnostics)
	return p
}

func (p *IndexedProgram) materializeGuardLocal(body parsedCallBody, source ast.Expression) bool {
	fn := p.Functions[body.index]
	key := parsedFunctionOriginNode(source, p.SourceFiles).Primary.Start
	if fn.arrayLocal(key) != nil {
		return true
	}
	builder := arrayBuilder{p: p, owner: fn, scope: body.callScope, add: p.callBodyAllocator(), cache: arrayConstructors{}}
	id, init, d := builder.buildSource(source, 0)
	if d != nil {
		p.Diagnostics = append(p.Diagnostics, *d)
		return false
	}
	p.bindArray(fn.ID, ArrayLocal{Type: id, Init: *init})
	return true
}

func guardAssignment(stmt ast.Statement) (*ast.Assignment, string) {
	bind, ok := stmt.(*ast.Assignment)
	if !ok {
		return nil, ""
	}
	lhs, ok := bind.Left.(*ast.OrdinalAssignmentLHS)
	if !ok || len(lhs.Identifiers) != 1 || lhs.RestOperator != nil || lhs.Identifiers[0].Name == "_" {
		return nil, ""
	}
	return bind, lhs.Identifiers[0].Name
}

// Read each RHS before publishing its name. A new block may shadow a
// surrounding name, but may not rebind an immutable name in this block.
func (p *IndexedProgram) guardBindings(body parsedCallBody, block *ast.BlockBody, locals arrayLocals, visit func(parsedCallSite), stage *ArrayGuardBlock, pending *[]ast.Expression) bool {
	seen := map[string]bool{}
	fail := func(node ast.Node, code, msg string) bool {
		p.Diagnostics = append(p.Diagnostics, parsedCallDiagnostic(parsedFunctionOriginNode(node, p.SourceFiles), code, msg))
		return false
	}
	for _, stmt := range block.Statements {
		bind, name := guardAssignment(stmt)
		if bind == nil || bind.Mut {
			return fail(stmt, "ARRAY_GUARD_UNSUPPORTED", "expected one immutable array binding before the guarded return")
		}
		if seen[name] {
			return fail(bind.Left.(*ast.OrdinalAssignmentLHS).Identifiers[0], "ARRAY_IMMUTABLE", arrayBindingMessage("ARRAY_IMMUTABLE"))
		}
		seen[name] = true
		rhs := parsedFunctionOriginNode(bind.Right, p.SourceFiles).Primary
		next := locals[parsedBareName(bind.Right)]
		next.mutable = false
		next.source = locals.source(bind.Right)
		if node, call := bind.Right.(*ast.FunctionCall); call {
			before := len(p.Diagnostics)
			walkParsedCallExpression(node, visit)
			if len(p.Diagnostics) != before {
				return false
			}
			result, found := p.nestedArrayArgument(body.callScope, node)
			typ, _ := p.Types.Find(result.Type)
			if !found || typ.Kind != TypeArray {
				return fail(node, "ARRAY_TYPE_MISMATCH", "guard binding requires an array result")
			}
			p.bindArray(p.Functions[body.index].ID, ArrayLocal{Type: result.Type, Producer: result.FromCall, CallSite: rhs})
			next = arrayBinding{source: node, callDependent: true}
		} else if next.source == nil {
			fn := p.Functions[body.index]
			i := namedParameterIndex(fn.Parameters, parsedBareName(bind.Right))
			if i < 0 {
				return fail(bind.Right, "ARRAY_BLOCK_SCOPE", "expected an array initializer or a visible array binding")
			}
			if typ, _ := p.Types.Find(fn.Parameters[i].Type); typ.Kind != TypeArray {
				return fail(bind.Right, "ARRAY_TYPE_MISMATCH", "guard binding requires an array parameter")
			}
			next.source = bind.Right
		} else if next.source == bind.Right && !templateArray(next.source) {
			*pending = append(*pending, next.source)
		}
		locals[name] = next
		stage.Bindings = append(stage.Bindings, ArrayGuardBinding{Name: name, RHS: rhs, Source: parsedFunctionOriginNode(next.source, p.SourceFiles).Primary})
	}
	return true
}

func (g ArrayGuard) validBlocks() bool {
	if len(g.Blocks) == 0 {
		return true
	}
	if g.Blocks[0].Site != g.Site || len(g.Blocks) > 1 && (g.Condition.Op != "&&" || len(g.Condition.Operands) != len(g.Blocks)) {
		return false
	}
	end := g.Site.Start
	for _, block := range g.Blocks {
		if !block.Site.Valid() || block.Site.Start < end || !g.Site.contains(block.Site) || !block.Site.contains(g.Value) {
			return false
		}
		end = block.Site.Start
		names := map[string]bool{}
		for _, b := range block.Bindings {
			if b.Name == "" || names[b.Name] || !b.RHS.Valid() || !block.Site.contains(b.RHS) || b.RHS.Start < end || b.RHS.End > g.Value.Start || !b.Source.Valid() || b.Source.File != g.Site.File || b.Source != b.RHS && b.Source.End > b.RHS.Start {
				return false
			}
			names[b.Name] = true
			end = b.RHS.End
		}
	}
	return true
}

func (fn Function) guardName(name string) bool {
	for _, g := range fn.ArrayGuards {
		for _, block := range g.Blocks {
			for _, b := range block.Bindings {
				if b.Name == name {
					return true
				}
			}
		}
	}
	return false
}

// Scope IDs are shared by a function's calls. A guarded producer must
// additionally dominate the use within its own conditional branch.
func (fn Function) visibleGuardOperand(site, use Span) bool {
	for _, g := range fn.ArrayGuards {
		if g.Site.contains(site) {
			return g.Site.contains(use)
		}
	}
	return true
}

func (fn Function) inGuard(site Span) bool {
	for _, g := range fn.ArrayGuards {
		if g.Site.contains(site) {
			return true
		}
	}
	return false
}
func (fn Function) guardSourceVisible(g ArrayGuard, site Span) bool {
	if site.End <= g.Site.Start {
		return !fn.inGuard(site)
	}
	for _, block := range g.Blocks {
		for _, b := range block.Bindings {
			if b.RHS == site {
				return true
			}
		}
	}
	return false
}
