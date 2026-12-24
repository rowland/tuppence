package ir

import (
	"fmt"
	"github.com/rowland/tuppence/tup/ast"
	"slices"
	"strconv"
)

// TupleTemplate is declaration-site metadata, not a runtime tuple layout.
type TupleTemplate struct {
	Parameters   []TypeID
	Fields       []TupleFieldTerm
	Requirements []OperationRequirement
}

type TupleFieldTerm struct {
	Name      string
	Type      TypeID
	Arguments []TupleFieldTerm
	Array     bool
	Origin    Origin
}

type pendingTupleTemplate struct {
	id          TypeID
	declaration *ast.TypeDeclaration
}

func (p *IndexedProgram) installTupleTemplates(batch CollectedTypeDeclarations, root *Scope) []Diagnostic {
	if len(batch.templates) == 0 {
		return nil
	}
	scope := root.ID
	var contracts contractIndex
	var ordered []*localContract
	if batch.syntax != nil {
		var diagnostics []Diagnostic
		contracts, ordered, diagnostics = resolveModuleContracts(batch.syntax, p.SourceFiles)
		if len(diagnostics) > 0 {
			return diagnostics
		}
	}
	// Preview whole, validated type selections for contract signatures only.
	// The import phase owns publication and any import diagnostics.
	view := *p
	if len(contracts) != 0 {
		lists, _ := collectSelectiveImports(batch.syntax, scope, p.SourceFiles)
		if len(lists) != 0 {
			view.ImportAliases = slices.Clone(p.ImportAliases)
			view.Diagnostics = slices.Clone(p.Diagnostics)
			view.installSelectiveImports(root.Module, lists, parsedModuleDeclaredNames(batch.syntax), batch, false)
		}
	}
	fail := func(o Origin, code, format string, args ...any) []Diagnostic {
		return []Diagnostic{parsedCallDiagnostic(o, code, fmt.Sprintf(format, args...))}
	}
	next := TypeID(0x74000000)
	for _, pending := range batch.templates {
		typ, _ := p.Types.Find(pending.id)
		d := pending.declaration
		tmpl := &TupleTemplate{}
		for _, param := range d.LHS.TypeParameters.Parameters {
			if param == nil || param.Identifier == nil {
				return fail(typ.Origin, "TUPLE_PARAMETER", "expected a type parameter")
			}
			name := param.Identifier.Name
			origin := parsedFunctionOriginNode(param.Identifier, p.SourceFiles)
			if !origin.Valid() {
				origin = typ.Origin
			}
			if name == "_" || tmpl.parameter(p.Types, name).Valid() {
				return fail(origin, "TUPLE_PARAMETER_DUPLICATE", "invalid or duplicate parameter %q", name)
			}
			for {
				if _, ok := p.Types.Find(next); !ok {
					break
				}
				next++
			}
			p.Types = append(p.Types, Type{ID: next, Kind: TypeGenericParameter, Declaration: typ.Declaration, Name: name, Origin: origin})
			tmpl.Parameters = append(tmpl.Parameters, next)
			if param.Contract != nil {
				matches := contracts[param.Contract.Name]
				if len(matches) != 1 {
					return fail(parsedFunctionOriginNode(param.Contract, p.SourceFiles), "TUPLE_BOUND", "expected a local contract, got %q", param.Contract.Name)
				}
				view.Types = p.Types
				// Finish all selector checks before any failed member rolls
				// back local types. Unrelated errors alone don't reject a tuple.
				failedBound := func(extra ...Diagnostic) []Diagnostic {
					if batch.boundRejected != nil {
						*batch.boundRejected = true
						// The module driver checks unrelated contracts after all
						// their providers are available, not during installation.
						return append(view.checkContractBodies(scope, matches, p.SourceFiles), extra...)
					}
					ds := append(view.checkContractBodies(scope, ordered, p.SourceFiles), extra...)
					slices.SortStableFunc(ds, compareNumericTupleDiagnostics)
					return ds
				}
				if len(view.checkContractBodies(scope, matches, p.SourceFiles)) > 0 {
					return failedBound()
				}
				requirements, diag := view.lowerExplicitOperations(scope, matches[0], next, p.SourceFiles)
				if diag != nil {
					return failedBound(*diag)
				}
				tmpl.Requirements = append(tmpl.Requirements, requirements...)
			}
			next++
		}
		for i := range p.Types {
			if p.Types[i].ID == typ.ID {
				p.Types[i].Template = tmpl
				break
			}
		}
	}
	// All headers and binders exist before fields, including recursive edges.
	for _, pending := range batch.templates {
		typ, _ := p.Types.Find(pending.id)
		tuple := pending.declaration.RHS.(*ast.TypeTuple).TupleType
		if i := invalidTupleElementName(parsedTupleElementNames(tuple)); i >= 0 {
			origin := typ.Origin
			if field, ok := tuple.Members[i].(*ast.LabeledTupleTypeMember); ok && field.Identifier != nil {
				origin = parsedFunctionOriginNode(field.Identifier, p.SourceFiles)
			}
			return fail(origin, "TUPLE_FIELD_NAMES_INVALID", "tuple field names must be unique")
		}
		for _, m := range tuple.Members {
			var name string
			var node ast.Node
			var def ast.Expression
			switch v := m.(type) {
			case *ast.TupleTypeMember:
				node, def = v.Type, v.Default
			case *ast.LabeledTupleTypeMember:
				node, def = v.Type, v.Default
				if v.Identifier != nil {
					name = v.Identifier.Name
				}
			}
			if def != nil || node == nil {
				return fail(typ.Origin, "TUPLE_FIELD_TYPE", "expected an explicit field type without a default")
			}
			field, ok := p.tupleFieldTerm(scope, typ.Template, node)
			if !ok {
				return fail(parsedFunctionOriginNode(node, p.SourceFiles), "TUPLE_FIELD_TYPE", "unknown or invalid field type %s", node.String())
			}
			field.Name = name
			typ.Template.Fields = append(typ.Template.Fields, field)
		}
	}
	return nil
}
func tupleError(o Origin, code, format string, args ...any) *Diagnostic {
	d := parsedCallDiagnostic(o, code, fmt.Sprintf(format, args...))
	return &d
}
func (t *TupleTemplate) parameter(types TypeTable, name string) TypeID {
	for _, id := range t.Parameters {
		v, _ := types.Find(id)
		if v.Name == name {
			return id
		}
	}
	return 0
}
func (p IndexedProgram) tupleFieldTerm(scope ScopeID, t *TupleTemplate, node ast.Node) (TupleFieldTerm, bool) {
	f := TupleFieldTerm{Origin: parsedFunctionOriginNode(node, p.SourceFiles)}
	var ref *ast.TypeReference
	switch v := node.(type) {
	case *ast.Identifier:
		f.Type = t.parameter(p.Types, v.Name)
		return f, f.Type.Valid()
	case *ast.TypeReference:
		ref = v
	case *ast.GenericType:
		ref = v.BaseType
		if v.TypeArgs == nil {
			return f, false
		}
		for _, a := range v.TypeArgs.Arguments {
			arg, ok := p.tupleFieldTerm(scope, t, a.Type)
			if !ok {
				return f, false
			}
			f.Arguments = append(f.Arguments, arg)
		}
	case *ast.DynamicArrayType:
		child, ok := p.tupleFieldTerm(scope, t, v.ElementType)
		f.Array = true
		f.Arguments = []TupleFieldTerm{child}
		return f, ok
	default:
		return f, false
	}
	id, ok := p.parsedCallArgumentTypeFromTypeReference(scope, f.Origin, ref)
	if !ok {
		return f, false
	}
	f.Type = id
	base, ok := p.Types.Find(id)
	if !ok {
		return f, false
	}
	if base.Template != nil {
		return f, len(f.Arguments) == len(base.Template.Parameters)
	}
	return f, len(f.Arguments) == 0
}

func (p IndexedProgram) validTupleTemplate(typ Type) bool {
	t := typ.Template
	if typ.Kind != TypeNominal || typ.Representation != 0 || typ.Callable != nil || typ.DefaultConstructor.Valid() || len(t.Parameters) == 0 {
		return false
	}
	for i, id := range t.Parameters {
		v, ok := p.Types.Find(id)
		if !ok || v.Kind != TypeGenericParameter || v.Declaration != typ.Declaration || slices.Contains(t.Parameters[:i], id) {
			return false
		}
	}
	var valid func(TupleFieldTerm) bool
	valid = func(f TupleFieldTerm) bool {
		for _, child := range f.Arguments {
			if !valid(child) {
				return false
			}
		}
		if f.Array {
			return f.Type == 0 && len(f.Arguments) == 1
		}
		v, ok := p.Types.Find(f.Type)
		if !ok || v.Kind == TypeProjectionTerm || v.Kind == TypeGenericParameter && !slices.Contains(t.Parameters, v.ID) {
			return false
		}
		if v.Template != nil {
			return len(f.Arguments) == len(v.Template.Parameters)
		}
		return len(f.Arguments) == 0
	}
	var names []string
	for _, f := range t.Fields {
		if !valid(f) {
			return false
		}
		names = append(names, f.Name)
	}
	for _, req := range t.Requirements {
		if !req.Valid() || !moduleOwnsOrigin(p.Modules, typ.HomeModule, req.Origin) {
			return false
		}
		for _, id := range append(slices.Clone(req.Parameters), req.Result) {
			if id.Valid() && !p.validTypeForGenericOwner(id, typ.Declaration, map[TypeID]bool{}, false) {
				return false
			}
		}
	}
	return invalidTupleElementName(names) < 0
}

// TupleApplication identifies a nominal tuple even when none of its fields
// use a parameter. An argument may itself be a function-owned symbolic term.
type TupleApplication struct {
	FirstUse  Origin // Keep definition provenance on Type.Origin.
	Base      TypeID
	Arguments []TypeID
}
type tupleBuilder struct {
	base  TypeTable
	extra *TypeTable
	add   func(Type) TypeID
	err   *Diagnostic
}

func (t *TupleTemplate) acceptsArity(n int) bool {
	return t != nil && len(t.Parameters) == n
}

// Both replay and construction compare the original ordered argument IDs.
func findApplication(base, staged TypeTable, id TypeID, args []TypeID) TypeID {
	for _, table := range []TypeTable{base, staged} {
		for _, v := range table {
			if a := v.Application; a != nil && a.Base == id && slices.Equal(a.Arguments, args) {
				return v.ID
			}
		}
	}
	return 0
}

func (f frozenResults) application(id TypeID, args []TypeID, _ Origin) TypeID {
	base, _ := TypeTable(f).Find(id)
	if !base.Template.acceptsArity(len(args)) {
		return 0
	}
	return findApplication(TypeTable(f), nil, id, args)
}

func (b *tupleBuilder) application(id TypeID, args []TypeID, origin Origin) TypeID {
	return b.apply(id, args, origin, 0)
}

func (b *tupleBuilder) apply(id TypeID, args []TypeID, origin Origin, depth int) TypeID {
	if b.err != nil {
		return 0
	}
	base, _ := b.base.Find(id)
	t := base.Template
	if !t.acceptsArity(len(args)) {
		b.err = tupleError(origin, "TYPE_ARGUMENTS", "wrong type arguments for %s", base.Name)
		return 0
	}
	if found := findApplication(b.base, *b.extra, id, args); found.Valid() {
		return found
	}
	if depth >= 64 {
		b.err = tupleError(origin, "TYPE_EXPANSION", "type application expands too deeply")
		return 0
	}
	v := Type{Kind: TypeTuple, HomeModule: base.HomeModule, Declaration: base.Declaration, Origin: base.Origin, Truth: base.Truth, Application: &TupleApplication{Base: id, Arguments: slices.Clone(args), FirstUse: origin}, Elements: make([]TypeID, len(t.Fields))}
	// Reserve identity before visiting members; recursive edges reuse it.
	v.ID = b.add(v)
	index := len(*b.extra) - 1
	var field func(TupleFieldTerm) TypeID
	field = func(f TupleFieldTerm) TypeID {
		if i := slices.Index(t.Parameters, f.Type); i >= 0 {
			return args[i]
		}
		if len(f.Arguments) == 0 {
			return f.Type
		}
		var children []TypeID
		for _, a := range f.Arguments {
			children = append(children, field(a))
		}
		if f.Array {
			for _, table := range []TypeTable{b.base, *b.extra} {
				for _, existing := range table {
					if existing.Kind == TypeArray && !existing.FixedLength && existing.Element == children[0] && existing.Origin.Primary == f.Origin.Primary {
						return existing.ID
					}
				}
			}
			return b.add(Type{Kind: TypeArray, Element: children[0], Origin: f.Origin})
		}
		return b.apply(f.Type, children, f.Origin, depth+1)
	}
	for i, f := range t.Fields {
		v.Elements[i] = field(f)
		if f.Name != "" {
			if v.ElementNames == nil {
				v.ElementNames = make([]string, len(t.Fields))
			}
			v.ElementNames[i] = f.Name
		}
	}
	(*b.extra)[index] = v
	return v.ID
}
func (p IndexedProgram) validTupleApplication(v Type) bool {
	a := v.Application
	if !a.FirstUse.Valid() {
		return false
	}
	base, ok := p.Types.Find(a.Base)
	t := base.Template
	if !ok || t == nil || v.Kind != TypeTuple || v.HomeModule != base.HomeModule || v.Declaration != base.Declaration || v.Truth != base.Truth || len(a.Arguments) != len(t.Parameters) || len(v.Elements) != len(t.Fields) {
		return false
	}
	for _, arg := range a.Arguments {
		if x, ok := p.Types.Find(arg); !ok || x.Template != nil || x.Kind == TypeProjectionTerm {
			return false
		}
	}
	for _, other := range p.Types {
		if other.ID == v.ID {
			break
		}
		if x := other.Application; x != nil && x.Base == a.Base && slices.Equal(x.Arguments, a.Arguments) {
			return false
		}
	}
	var matches func(TupleFieldTerm, TypeID) bool
	matches = func(f TupleFieldTerm, id TypeID) bool {
		if i := slices.Index(t.Parameters, f.Type); i >= 0 {
			return a.Arguments[i] == id
		}
		if len(f.Arguments) == 0 {
			return f.Type == id
		}
		x, ok := p.Types.Find(id)
		if !ok {
			return false
		}
		if f.Array {
			return x.Kind == TypeArray && !x.FixedLength && matches(f.Arguments[0], x.Element)
		}
		if x.Application == nil || x.Application.Base != f.Type || len(f.Arguments) != len(x.Application.Arguments) {
			return false
		}
		for i, c := range f.Arguments {
			if !matches(c, x.Application.Arguments[i]) {
				return false
			}
		}
		return true
	}
	for i, f := range t.Fields {
		name := ""
		if len(v.ElementNames) > i {
			name = v.ElementNames[i]
		}
		if name != f.Name || !matches(f, v.Elements[i]) {
			return false
		}
	}
	return true
}

// Resolve statically known fields before deriving structural requirements.
// A projection on an applied tuple is not a requirement on its argument.
func (p IndexedProgram) checkTupleProjections(c *pendingFunction, types TypeTable, files SourceFileTable) *Diagnostic {
	fn := &c.function
	if !slices.ContainsFunc(fn.Parameters, func(param FunctionParameter) bool { v, _ := types.Find(param.Type); return v.Application != nil }) {
		return nil
	}
	expr, _, _ := statementFreeBodyExpression(c.parsed)
	if expr == nil {
		return nil
	}
	var diag *Diagnostic
	var term func(ast.Node) (TypeID, bool)
	term = func(n ast.Node) (TypeID, bool) {
		if access, ok := n.(*ast.MemberAccess); ok {
			id, applied := term(access.Object)
			v, _ := types.Find(id)
			if !applied || v.Kind != TypeTuple {
				return 0, false
			}
			name := access.Member.String()
			index := slices.Index(v.ElementNames, name)
			if _, ok := access.Member.(*ast.IntegerLiteral); ok {
				if i, err := strconv.Atoi(name); err == nil {
					index = i
				}
			}
			if index < 0 || index >= len(v.Elements) || name == "_" {
				diag = tupleError(parsedFunctionOriginNode(access.Member, files), "TUPLE_FIELD_UNKNOWN", "unknown tuple field %q", name)
				return 0, false
			}
			return v.Elements[index], true
		}
		name := parsedBareName(n)
		for _, param := range fn.Parameters {
			if name != "" && name == param.Name {
				v, _ := types.Find(param.Type)
				return param.Type, v.Application != nil
			}
		}
		return 0, false
	}
	if _, ok := expr.(*ast.MemberAccess); ok {
		id, known := term(expr)
		if diag != nil {
			return diag
		}
		if known && fn.Result.Valid() && fn.Result != id {
			result, _ := p.Types.Find(fn.Result)
			if result.Kind != TypeAny && result.Kind != TypeUnion {
				return tupleError(parsedFunctionOriginNode(expr, files), "TUPLE_FIELD_RESULT", "field does not match function result")
			}
		}
		return nil
	}
	var visit func(ast.Node)
	visit = func(n ast.Node) {
		if diag != nil {
			return
		}
		switch v := n.(type) {
		case *ast.LogicalAndExpression:
			for _, operand := range v.Operands {
				visit(operand)
			}
		case *ast.LogicalOrExpression:
			for _, operand := range v.Operands {
				visit(operand)
			}
		case *ast.RelationalComparison:
			left, l := term(v.Left)
			right, r := term(v.Right)
			if diag != nil || !fn.Generic || (!l && !r) || left == 0 || right == 0 {
				return
			}
			name := map[ast.RelOp]string{ast.OpGte: "gte?", ast.OpLte: "lte?", ast.OpGt: "gt?", ast.OpLt: "lt?", ast.OpEq: "eq?"}[v.Operator]
			if name == "" {
				return
			}
			origin := parsedFunctionOriginNode(v, files)
			result, ok := p.ResolveTypeName(c.declaration.Scope, "Bool")
			if !ok {
				diag = tupleError(origin, "TYPE_NOT_FOUND", "comparison requires Bool")
				return
			}
			fn.Requirements = append(fn.Requirements, OperationRequirement{Name: name, Parameters: []TypeID{left, right}, Result: result, Effect: EffectPure, Origin: origin})
		}
	}
	visit(expr)
	return diag
}

// Check after all providers have been installed, including forward references.
func (p *IndexedProgram) checkTupleBounds() {
	for _, v := range p.Types {
		a := v.Application
		if a == nil {
			continue
		}
		base, _ := p.Types.Find(a.Base)
		t := base.Template
		if t == nil || len(t.Requirements) == 0 {
			continue
		}
		if !p.validTypeForGenericOwner(v.ID, 0, map[TypeID]bool{}, false) {
			continue
		}
		owner, _ := p.typeDeclaration(base)
		fn := Function{Declaration: owner.ID}
		for _, id := range t.Parameters {
			param, _ := p.Types.Find(id)
			fn.GenericParameters = append(fn.GenericParameters, param.Name)
		}
		for _, req := range t.Requirements {
			id, code, msg := p.checkDirectOperation(fn, req, owner.Scope, genericArgumentMatch{TypeArguments: a.Arguments}, 0)
			if !id.Valid() {
				if code == "" {
					code = "TUPLE_BOUND_UNRESOLVED"
					msg = "could not resolve " + req.Name
				}
				p.Diagnostics = append(p.Diagnostics, *tupleError(a.FirstUse, code, "%s: %s", base.Name, msg))
			}
		}
	}
}

// A type application carries the constraints of its declaration even when
// the function does nothing but project a field. Substitute by identity.
func (p IndexedProgram) inheritTupleBounds(fn *Function, types TypeTable) {
	seen := map[TypeID]bool{}
	var walk func(TypeID)
	walk = func(id TypeID) {
		if seen[id] {
			return
		}
		seen[id] = true
		v, ok := types.Find(id)
		if !ok {
			return
		}
		if v.Element.Valid() {
			walk(v.Element)
		}
		for _, child := range v.Elements {
			walk(child)
		}
		a := v.Application
		if a == nil {
			return
		}
		base, _ := p.Types.Find(a.Base)
		t := base.Template
		for _, arg := range a.Arguments {
			walk(arg)
		}
		for _, req := range t.Requirements {
			open := false
			substitute := func(term TypeID) TypeID {
				if i := slices.Index(t.Parameters, term); i >= 0 {
					x := a.Arguments[i]
					if binding, ok := types.Find(x); ok && binding.Kind == TypeGenericParameter && binding.Declaration == fn.Declaration {
						open = true
					}
					return x
				}
				return term
			}
			req.Parameters = slices.Clone(req.Parameters)
			for i, param := range req.Parameters {
				req.Parameters[i] = substitute(param)
			}
			req.Result = substitute(req.Result)
			if open && !slices.ContainsFunc(fn.Requirements, func(r OperationRequirement) bool { return sameTupleOperation(r, req) }) {
				fn.Requirements = append(fn.Requirements, req)
			}
		}
	}
	for _, param := range fn.Parameters {
		walk(param.Type)
	}
	walk(fn.Result)
}
func sameTupleOperation(a, b OperationRequirement) bool {
	return a.Name == b.Name && a.Fallible == b.Fallible && a.Result == b.Result && a.Effect == b.Effect && a.UFCS == b.UFCS && sameOperationArguments(a, b)
}
