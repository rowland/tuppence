package ir

// ArrayTransfer records a rebinding to an existing value, not a construction.
// Root identifies the receiving series. Source identifies the captured version,
// which can belong to a different mutable series or be immutable.
type ArrayTransfer struct {
	Site         Span
	Root, Source uint32
}

func (b arrayBuilder) transferArray(def arrayBinding, root uint32, target TypeID) *Diagnostic {
	at := parsedFunctionOriginNode(def.assignment, b.p.SourceFiles)
	if def.template != nil {
		_, init, d := b.build(def.template, target)
		if d != nil {
			return d
		}
		b.p.bindArray(b.owner.ID, ArrayLocal{Type: target, Init: *init, MutableRoot: root, TemplateUse: at.Primary})
		return nil
	}
	key := parsedFunctionOriginNode(def.source, b.p.SourceFiles).Primary.Start
	owner, _ := b.p.Functions.Find(b.owner.ID)
	local := owner.arrayLocal(key)
	if local == nil {
		// A computed literal may be waiting for its first concrete context.
		// Bind its own initializer once, even if several destinations refer to it.
		_, init, d := b.buildSource(def.source, target)
		if d != nil {
			return d
		}
		b.p.bindArray(b.owner.ID, ArrayLocal{Type: target, Init: *init})
	} else if !b.p.sameArrayShape(local.Type, target) {
		return &Diagnostic{Severity: SeverityError, Code: "ARRAY_TYPE_MISMATCH", Message: "source array does not match the destination's element type and shape", Origin: at}
	} else if local.MutableRoot == root {
		// Restoring a snapshot in its own series already has a checked root.
		return nil
	}
	for i := range b.p.Functions {
		fn := &b.p.Functions[i]
		if fn.ID == b.owner.ID {
			fn.ArrayTransfers = append(fn.ArrayTransfers, ArrayTransfer{Site: at.Primary, Root: root, Source: key})
			break
		}
	}
	return nil
}

func (p IndexedProgram) validArrayTransfers(fn Function) bool {
	var end uint32
	for _, transfer := range fn.ArrayTransfers {
		site := transfer.Site
		root, source := fn.arrayLocal(transfer.Root), fn.arrayLocal(transfer.Source)
		if !site.Valid() || site.Start >= site.End || site.Start < end || !fn.Origin.Primary.contains(site) {
			return false
		}
		if root == nil || source == nil || root.MutableRoot != transfer.Root || source.MutableRoot == transfer.Root {
			return false
		}
		if root.site().End > site.Start || source.site().End > site.Start || !p.sameArrayShape(root.Type, source.Type) {
			return false
		}
		end = site.End
	}
	return true
}
