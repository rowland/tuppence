package ir

import (
	"fmt"

	"github.com/rowland/tuppence/tup/ast"
)

// EnumReference retains the written type name (possibly an alias) and
// the selected member's declaration span. The value lives on the type.
type EnumReference struct {
	Qualifier, Owner, Member string
	Definition               Span
}

func (r EnumReference) String() string {
	if r.Qualifier != "" {
		return r.Qualifier + "." + r.Owner + "." + r.Member
	}
	return r.Owner + "." + r.Member
}

func enumName(node ast.Node) (EnumReference, bool) {
	s, ok := node.(*ast.ScopedIdentifier)
	if !ok || s == nil || len(s.Path) != 2 {
		return EnumReference{}, false
	}
	t, ok := s.Path[0].(*ast.TypeReference)
	m, member := s.Path[1].(*ast.Identifier)
	if !ok || !member || m == nil || t == nil || t.TypeIdentifier == nil || len(t.Identifiers) > 1 {
		return EnumReference{}, false
	}
	q, owner, ok := parsedTypeConstructorHead(t)
	return EnumReference{Qualifier: q, Owner: owner, Member: m.Name}, ok
}

func (r EnumReference) valid() bool {
	return r.Owner != "" && r.Member != "" && r.Definition.Valid() && r.Definition.End > r.Definition.Start
}

func (p IndexedProgram) validEnumReference(scope ScopeID, typ TypeID, ref EnumReference) bool {
	id, m, ok := p.enumMember(scope, ref)
	return ok && ref.valid() && id == typ && ref.Definition == m.Origin.Primary
}

func (p IndexedProgram) validEnumArgument(scope ScopeID, arg CallArgument) bool {
	return arg.Enum == nil || arg.Valid() && p.validEnumReference(scope, arg.Type, *arg.Enum)
}

func (p IndexedProgram) enumArgument(scope ScopeID, node *ast.MemberAccess) (CallArgument, bool) {
	if node == nil {
		return CallArgument{}, false
	}
	ref := EnumReference{Member: parsedBareName(node.Member)}
	switch owner := node.Object.(type) {
	case *ast.TypeIdentifier:
		if owner != nil {
			ref.Owner = owner.Name
		}
	case *ast.TypeReference:
		ref.Qualifier, ref.Owner, _ = parsedTypeConstructorHead(owner)
	}
	if ref.Member == "" || ref.Owner == "" {
		return CallArgument{}, false
	}
	id, m, ok := p.enumMember(scope, ref)
	if !ok {
		return CallArgument{}, false
	}
	ref.Definition = m.Origin.Primary
	return CallArgument{Type: id, Enum: &ref}, true
}

func (p IndexedProgram) enumMember(scope ScopeID, ref EnumReference) (TypeID, EnumMember, bool) {
	var id TypeID
	if ref.Qualifier == "" {
		id, _ = p.ResolveTypeName(scope, ref.Owner)
	} else {
		module := p.qualifiedImportTarget(scope, ref.Qualifier)
		matches := p.findExportedModuleTypeCandidates(module, ref.Owner)
		if len(matches) == 1 {
			id = matches[0]
		}
	}
	if typ, ok := p.findType(id); ok && typ.Valid() {
		for _, m := range typ.Members {
			if m.Name == ref.Member {
				return id, m, true
			}
		}
	}
	return 0, EnumMember{}, false
}

func (p IndexedProgram) enumDefault(scope ScopeID, name *ast.ScopedIdentifier, origin Origin) (ReferenceExpr, Diagnostic) {
	ref, ok := enumName(name)
	if !ok {
		return ReferenceExpr{}, Diagnostic{Severity: SeverityError, Code: "CONSTANT_DEFAULT_UNSUPPORTED", Message: "expected an enum type and member for this default", Origin: origin}
	}
	id, m, ok := p.enumMember(scope, ref)
	if !ok {
		return ReferenceExpr{}, Diagnostic{Severity: SeverityError, Code: "ENUM_DEFAULT_UNRESOLVED", Message: fmt.Sprintf("cannot resolve enum default %s", ref), Origin: origin}
	}
	ref.Definition = m.Origin.Primary
	return ReferenceExpr{Scope: scope, Enum: ref, ResolvedType: id, Origin: origin}, Diagnostic{}
}
