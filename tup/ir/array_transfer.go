package ir

import (
	"slices"

	"github.com/rowland/tuppence/tup/ast"
)

// ArrayTransfer records capture of an existing value, not a construction.
// Root == Site.Start introduces a new mutable binding (target = mut source).
// Root identifies the receiving series. Source identifies the captured version,
// which can belong to a different mutable series or be immutable.
type ArrayTransfer struct {
	Site         Span
	Root, Source uint32
}

// A mutable series starts with either a construction or a capture. A
// capture points directly to the original initializer, never another edge.
func (fn Function) arrayRoot(key uint32) *ArrayLocal {
	if local := fn.arrayLocal(key); local != nil {
		if local.MutableRoot == key {
			return local
		}
		return nil
	}
	for _, edge := range fn.ArrayTransfers {
		if edge.Root == key && edge.Site.Start == key {
			return fn.arrayLocal(edge.Source)
		}
	}
	return nil
}

func (b arrayBuilder) transferArray(def arrayBinding, root uint32, target TypeID, body *ast.BlockBody, index int) *Diagnostic {
	at := parsedFunctionOriginNode(def.assignment, b.p.SourceFiles)
	if def.template != nil {
		id, init, d := b.build(def.template, target)
		if d != nil {
			return d
		}
		b.p.bindArray(b.owner.ID, ArrayLocal{Type: id, Init: *init, MutableRoot: root, TemplateUse: at.Primary})
		return nil
	}
	key := parsedFunctionOriginNode(def.source, b.p.SourceFiles).Primary.Start
	owner, _ := b.p.Functions.Find(b.owner.ID)
	local := owner.arrayLocal(key)
	if local == nil {
		// A computed literal may be waiting for its first concrete context.
		// Bind its own initializer once, even if several destinations refer to it.
		if !target.Valid() && index > 0 {
			// Earlier calls may have constrained the computed source. A later
			// call on the mutable name must not retroactively change its type.
			prefix := *body
			prefix.Statements = body.Statements[:index]
			prefix.Expression = nil
			scope := b.scope
			if inner, ok := b.p.functionBodyScope(owner.ID); ok {
				scope = inner
			}
			contexts := b.p.arrayUseContexts(owner, scope, &prefix)
			if contexts.incompatible[key] {
				return &Diagnostic{Severity: SeverityError, Code: "ARRAY_LOCAL_CONFLICT", Message: "no common array type satisfies earlier uses of the captured value", Origin: at}
			}
			if shape, constrained := contexts.shapes[key]; constrained {
				if !shape.Valid() {
					return &Diagnostic{Severity: SeverityError, Code: "OVERLOAD_CALL_AMBIGUOUS", Message: "earlier calls leave the captured array type ambiguous", Origin: at}
				}
				target = shape
			}
		}
		id, init, d := b.buildSource(def.source, target)
		if d != nil {
			return d
		}
		b.p.bindArray(b.owner.ID, ArrayLocal{Type: id, Init: *init})
	} else if target.Valid() && !b.p.sameArrayShape(local.Type, target) {
		return &Diagnostic{Severity: SeverityError, Code: "ARRAY_TYPE_MISMATCH", Message: "source array does not match the destination's element type and shape", Origin: at}
	} else if local.MutableRoot == root {
		// Restoring a snapshot in its own series already has a checked root.
		return nil
	}
	for i := range b.p.Functions {
		fn := &b.p.Functions[i]
		if fn.ID == b.owner.ID {
			// Call-dependent transfers arrive after declaration-time captures.
			// Merge by source position, not by compiler pass.
			j := len(fn.ArrayTransfers)
			for j > 0 && fn.ArrayTransfers[j-1].Site.Start > at.Primary.Start {
				j--
			}
			fn.ArrayTransfers = slices.Insert(fn.ArrayTransfers, j, ArrayTransfer{Site: at.Primary, Root: root, Source: key})
			break
		}
	}
	return nil
}

func (p IndexedProgram) validArrayTransfers(fn Function) bool {
	var end uint32
	for _, transfer := range fn.ArrayTransfers {
		site := transfer.Site
		source := fn.arrayLocal(transfer.Source)
		if !site.Valid() || site.Start >= site.End || site.Start < end || !fn.Origin.Primary.contains(site) {
			return false
		}
		if source == nil || source.site().End > site.Start || source.MutableRoot == transfer.Root {
			return false
		}
		for _, local := range fn.ArrayLocals {
			span := local.site()
			if span.Start >= site.End {
				break
			}
			if site.Start < span.End {
				return false
			}
		}
		if transfer.Root != site.Start {
			root := fn.arrayRoot(transfer.Root)
			if root == nil || transfer.Root >= site.Start || root.site().End > site.Start || !p.sameArrayShape(root.Type, source.Type) {
				return false
			}
		}
		end = site.End
	}
	return true
}
