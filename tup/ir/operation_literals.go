package ir

import (
	"slices"
	"strings"

	"github.com/rowland/tuppence/tup/ast"
)

// An open requirement may be queried with any concrete substitution, even
// when no source call constructs that type. Publish applicable storage rows
// before body resolution so read-only queries always return stable IDs.
func (p *IndexedProgram) prepareRequirementConstructors() {
	var kinds StorageKindSet
	collect := func(reqs []OperationRequirement) {
		for _, r := range reqs {
			for _, a := range r.Literals {
				if a.LiteralNegated {
					kinds |= a.LiteralApplicability.Negated
				} else {
					kinds |= a.LiteralApplicability.Positive
				}
			}
		}
	}
	for i := range p.Functions {
		collect(p.Functions[i].Requirements)
	}
	for i := range p.Types {
		if t := p.Types[i].Template; t != nil {
			collect(t.Requirements)
		}
	}
	if kinds == 0 {
		return
	}
	*p = p.Query().program
	for i := range p.Types {
		if t := &p.Types[i]; kinds.Has(t.Representation) {
			p.ensureStorageConstructor(t.ID)
		}
	}
	p.index = nil
}

// Keep type-only requirements compact while constructing mixed signatures
// from the same arguments used by ordinary calls.
func (r *OperationRequirement) appendArgument(a CallArgument) {
	if a.IntegerLiteral != nil && r.Literals == nil {
		r.Literals = make([]CallArgument, len(r.Parameters))
	}
	r.Parameters = append(r.Parameters, a.Type)
	if r.Literals != nil {
		if a.Type.Valid() {
			a = CallArgument{}
		}
		r.Literals = append(r.Literals, a)
	}
}

func (r OperationRequirement) argument(i int) CallArgument {
	if !r.Parameters[i].Valid() && i < len(r.Literals) {
		return r.Literals[i]
	}
	return CallArgument{Type: r.Parameters[i]}
}

func sameOperationArguments(a, b OperationRequirement) bool {
	return slices.Equal(a.Parameters, b.Parameters) && slices.EqualFunc(a.Literals, b.Literals, sameOperationArgument)
}

// Ignore source spelling and provenance. Exact templates use canonical
// unsigned magnitudes, and the separate unary sign does not distinguish zero.
func sameOperationArgument(a, b CallArgument) bool {
	x, y := a.IntegerLiteral, b.IntegerLiteral
	if x == nil || y == nil {
		return x == y && a.Type == b.Type
	}
	return operationIntegerKey(a) == operationIntegerKey(b)
}

type integerRequirementKey struct {
	magnitude string
	negative  bool
}

func operationIntegerKey(a CallArgument) integerRequirementKey {
	m := string(a.IntegerLiteral.Magnitude)
	return integerRequirementKey{m, a.LiteralNegated && m != "\x00"}
}

func operationIntegerText(a CallArgument) string {
	if a.LiteralNegated {
		return "-" + a.IntegerLiteral.Text
	}
	return a.IntegerLiteral.Text
}

func (p IndexedProgram) operationInteger(scope ScopeID, origin Origin, node ast.Node) (CallArgument, bool) {
	// Metadata includes the sign. Ordinary call templates retain only the
	// magnitude token; derive its span from the end even with intervening trivia.
	if lit, ok := node.(*ast.IntegerLiteral); ok && lit != nil && strings.HasPrefix(lit.Value, "-") {
		unsigned := *lit
		unsigned.Value = lit.Value[1:]
		unsigned.StartOffset += unsigned.Length - int32(len(unsigned.Value))
		unsigned.Length = int32(len(unsigned.Value))
		node = &ast.UnaryExpression{Operator: ast.OpNegSign, Expression: &unsigned}
	}
	switch node.(type) {
	case *ast.IntegerLiteral, *ast.UnaryExpression:
		a, ok := p.parsedCallArgumentFromExpression(scope, origin, node.(ast.Expression), 0)
		return a, ok && a.IntegerLiteral != nil
	}
	return CallArgument{}, false
}
