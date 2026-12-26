package ir

import (
	"fmt"
	"math/big"
	"slices"

	"github.com/rowland/tuppence/tup/ast"
)

// Environments travel with initializers. A use in another module must not
// rebind any name in the initializer, including a private dependency.
type constantEnv struct {
	local   *defaultLexical
	scope   ScopeID
	binders []string
}

type constantResult struct {
	literal    ast.Expression
	number     *big.Int
	definition Span
	member     ReferenceExpr
}

// Per-use memoization keeps diamonds linear without retaining AST nodes
// after resolving the default. A present nil is an active dependency.
type constantResolver struct {
	index constantIndex
	p     IndexedProgram
	use   ScopeID
	at    Origin
	seen  map[ast.Expression]*constantResult
	issue Diagnostic
}

func (idx constantIndex) resolve(p IndexedProgram, scope ScopeID, node ast.Expression, at Origin) (defaultInput, Diagnostic) {
	return idx.bind(p, constantEnv{scope: scope}, node, at)
}

func (idx constantIndex) bind(p IndexedProgram, env constantEnv, node ast.Expression, at Origin) (defaultInput, Diagnostic) {
	switch node.(type) {
	case *ast.Identifier, *ast.ScopedIdentifier:
	default:
		return defaultInput{value: node}, Diagnostic{}
	}
	r := constantResolver{index: idx, p: p, use: env.scope, at: at, seen: make(map[ast.Expression]*constantResult)}
	v := r.read(env, node)
	if r.issue.Code != "" {
		return defaultInput{}, r.issue
	}
	if v != nil && (!v.member.ResolvedType.Valid() || p.validEnumReference(env.scope, v.member.ResolvedType, v.member.Enum)) {
		if v.member.ResolvedType.Valid() {
			return defaultInput{member: v.member}, Diagnostic{}
		}
		c := &constantUse{spelling: node.String(), definition: v.definition, use: at.Primary}
		if v.number != nil {
			c.computed = true
			c.negative = v.number.Sign() < 0
			c.text = new(big.Int).Abs(v.number).String()
		} else {
			_, c.text, _ = fieldDefaultLiteral(v.literal)
		}
		return defaultInput{value: v.literal, source: c}, Diagnostic{}
	}
	return defaultInput{}, Diagnostic{Severity: SeverityError, Code: "CONSTANT_DEFAULT_UNRESOLVED", Message: fmt.Sprintf("%s does not resolve to a visible compile-time constant", node), Origin: at}
}

// Parameter names and initializer expressions have different AST shapes.
// Normalize just their name components, never an arbitrary expression.
func constantName(node ast.Expression) (qualifier, owner, name string) {
	switch n := node.(type) {
	case *ast.ScopedIdentifier:
		if ref, ok := enumName(n); ok {
			return ref.Qualifier, ref.Owner, ref.Member
		}
		if len(n.Path) == 2 {
			return parsedBareName(n.Path[0]), "", parsedBareName(n.Path[1])
		}
	case *ast.MemberAccess:
		name = parsedBareName(n.Member)
		switch x := n.Object.(type) {
		case *ast.TypeIdentifier:
			return "", x.Name, name
		case *ast.TypeReference:
			q, t, ok := parsedTypeConstructorHead(x)
			if ok {
				return q, t, name
			}
		default:
			if q := parsedBareName(n.Object); q != "" {
				return q, "", name
			}
		}
	default:
		return "", "", parsedBareName(node)
	}
	return "", "", ""
}

func (r *constantResolver) read(env constantEnv, node ast.Expression) *constantResult {
	if r.issue.Code != "" {
		return nil
	}
	q, owner, name := constantName(node)
	if name == "" {
		return nil
	}
	first := q
	if first == "" && owner == "" {
		first = name
	}
	if first != "" && slices.Contains(env.binders, first) {
		return nil
	}
	if rhs, before, hit := env.local.lookup(first); hit {
		if q != "" || rhs == nil {
			return nil
		}
		return r.evaluate(constantEnv{scope: env.scope, local: before}, rhs)
	}
	from := r.p.scopeModule(env.scope)
	target := from
	if q != "" {
		target = r.p.qualifiedImportTarget(env.scope, q)
	}
	src, found := r.index[constantKey{target, owner, name}]
	if owner != "" {
		ref := EnumReference{Qualifier: q, Owner: owner, Member: name}
		id, m, ok := r.p.enumMember(env.scope, ref)
		if ok {
			ref.Definition = m.Origin.Primary
			return &constantResult{member: ReferenceExpr{Scope: r.use, Enum: ref, ResolvedType: id, Origin: r.at}}
		}
		if !found {
			r.issue = Diagnostic{Severity: SeverityError, Code: "ENUM_DEFAULT_UNRESOLVED", Message: fmt.Sprintf("cannot resolve enum default %s", ref), Origin: r.at}
			return nil
		}
		if q == "" {
			if _, ok := r.p.moduleScopeTypeDeclaration(ScopeID(from), owner); !ok {
				return nil
			}
		} else if len(r.p.findExportedModuleTypeDeclarations(target, owner)) != 1 {
			return nil
		}
	}
	if !found || !target.Valid() || from != target && !src.exported {
		return nil
	}
	v := r.evaluate(constantEnv{scope: ScopeID(target)}, src.rhs)
	if v == nil || from == target || !v.member.ResolvedType.Valid() {
		return v
	}
	// The cached result belongs to the provider. Carry the actual import
	// binding across this edge, checking that its exported type resolves to
	// exactly the same member. Never look up a provider-local name unqualified
	// in the consumer or change the memoized result for another import.
	bound := *v
	bound.member.Enum.Qualifier = q
	if !r.p.validEnumReference(env.scope, bound.member.ResolvedType, bound.member.Enum) {
		return nil
	}
	return &bound
}

func (r *constantResolver) evaluate(env constantEnv, rhs ast.Expression) *constantResult {
	if nilBodyNode(rhs) {
		return nil
	}
	if v, found := r.seen[rhs]; found {
		if v == nil {
			r.issue = Diagnostic{Severity: SeverityError, Code: "CONSTANT_DEFAULT_CYCLE", Message: "cyclic dependency in named default", Origin: r.at}
		}
		return v
	}
	r.seen[rhs] = nil
	v := r.initializer(env, rhs)
	if v == nil && r.issue.Code == "" {
		// Do not revisit an invalid shared initializer through each incoming edge.
		r.issue = Diagnostic{Severity: SeverityError, Code: "CONSTANT_DEFAULT_UNRESOLVED", Message: "initializer is not a supported compile-time constant", Origin: r.at}
	}
	r.seen[rhs] = v
	return v
}

func (r *constantResolver) initializer(env constantEnv, rhs ast.Expression) *constantResult {
	switch rhs.(type) {
	case *ast.Identifier, *ast.FunctionIdentifier, *ast.MemberAccess:
		return r.read(env, rhs)
	}
	def := parsedFunctionOriginNode(rhs, r.p.SourceFiles).Primary
	module, ok := r.p.findModule(r.p.scopeModule(env.scope))
	if !ok || !slices.Contains(module.Files, def.File) || !def.Valid() || def.End <= def.Start {
		return nil
	}
	if _, text, ok := fieldDefaultLiteral(rhs); ok && def.End-def.Start == uint32(len(text)) {
		return &constantResult{literal: rhs, definition: def}
	}
	var ds []Diagnostic
	fold := integerFold{files: r.p.SourceFiles, diagnostics: &ds, resolve: func(e ast.Expression) *big.Int {
		v := r.read(env, e)
		if v == nil {
			return nil
		}
		if v.number != nil {
			return new(big.Int).Set(v.number)
		}
		if lit, ok := v.literal.(*ast.IntegerLiteral); ok {
			_, _, m, valid := integerLiteralFacts(lit.Value)
			if valid {
				return new(big.Int).SetBytes(m)
			}
		}
		return nil
	}}
	x := fold.eval(rhs)
	if len(ds) != 0 && r.issue.Code == "" {
		r.issue = ds[0]
	}
	if x == nil {
		return nil
	}
	return &constantResult{number: x, definition: def}
}
