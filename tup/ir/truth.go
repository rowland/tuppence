package ir

import (
	"fmt"

	"github.com/rowland/tuppence/tup/ast"
)

// TruthMode describes a test, not a conversion of the operand to Bool.
type TruthMode uint8

const (
	TruthDefault TruthMode = iota // unannotated: test the concrete member of a union
	TruthTrue
	TruthFalse
	TruthPredicate
	TruthRuntime // plan only: inspect the concrete instance's type metadata
)

type TruthPlan struct {
	Mode      TruthMode
	Predicate FunctionID
}

func declaredTruth(decl *ast.TypeDeclaration) (TruthMode, error) {
	_, isError := decl.RHS.(*ast.ErrorTuple)
	mode := TruthDefault
	if isError {
		mode = TruthFalse
	}
	seen := false
	for _, annotation := range decl.LHS.Annotations {
		a, ok := annotation.(*ast.SimpleAnnotation)
		if !ok || a == nil {
			continue
		}
		var next TruthMode
		switch a.Identifier {
		case "true":
			next = TruthTrue
		case "false":
			next = TruthFalse
		case "bool":
			next = TruthPredicate
		default:
			continue
		}
		if (seen || isError) && mode != next {
			return 0, fmt.Errorf("conflicting truth annotations on %s", decl.LHS.Name.Name)
		}
		switch decl.RHS.(type) {
		case *ast.TypeReference, *ast.InlineImportTypeReference:
			return 0, fmt.Errorf("alias %s inherits truthiness from its target", decl.LHS.Name.Name)
		}
		mode, seen = next, true
	}
	return mode, nil
}

// PlanTruthTest is shared by conditional and short-circuit lowering. A
// constant answer does not authorize dropping evaluation of the operand.
func (p IndexedProgram) PlanTruthTest(id TypeID) (TruthPlan, bool) {
	typ, ok := p.Types.Find(id)
	if !ok || !typ.Valid() {
		return TruthPlan{}, false
	}
	if typ.Truth == TruthDefault {
		switch typ.Kind {
		case TypeGenericParameter, TypeProjectionTerm:
			// Compile-time terms must be specialized before selecting a test.
			return TruthPlan{}, false
		case TypeAny, TypeNilable, TypeUnion:
			return TruthPlan{Mode: TruthRuntime}, true
		}
		return TruthPlan{Mode: TruthTrue}, true
	}
	plan := TruthPlan{Mode: typ.Truth}
	if typ.Truth != TruthPredicate {
		return plan, true
	}
	owner, ok := p.typeDeclaration(typ)
	if !ok {
		return TruthPlan{}, false
	}
	result, ok := p.ResolveTypeName(owner.Scope, "Bool")
	if !ok {
		return TruthPlan{}, false
	}
	for _, fn := range p.Functions {
		if fn.Generic || fn.Effect != EffectPure || fn.Result != result || len(fn.Parameters) != 1 || fn.Parameters[0].Type != id {
			continue
		}
		d, found := p.Declarations.Find(fn.Declaration)
		if !found || d.Scope != owner.Scope || d.OwnerType.Valid() || d.Name != "true?" {
			continue
		}
		if plan.Predicate.Valid() {
			return TruthPlan{}, false
		}
		plan.Predicate = fn.ID
	}
	return plan, plan.Predicate.Valid()
}

// Check predicates only after the complete function inventory is installed.
func (p *IndexedProgram) checkTruthPredicates() {
	for _, typ := range p.Types {
		if typ.Truth != TruthPredicate {
			continue
		}
		if _, ok := p.PlanTruthTest(typ.ID); !ok {
			p.Diagnostics = append(p.Diagnostics, Diagnostic{Severity: SeverityError, Code: "TRUTH_PREDICATE_REQUIRED", Message: "@bool requires one pure true? overload taking this type and returning Bool", Origin: typ.Origin})
		}
	}
}
