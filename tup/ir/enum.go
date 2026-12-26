package ir

import (
	"fmt"
	"math/big"

	"github.com/rowland/tuppence/tup/ast"
)

// EnumMember belongs to one nominal type. Decimal is canonical and exact;
// the compiler need not choose a storage width to bind a constant.
type EnumMember struct {
	Name, Decimal string
	Origin        Origin
}

func validEnumMembers(members []EnumMember) bool {
	if len(members) == 0 {
		return false
	}
	names := make([]string, len(members))
	for i, m := range members {
		if m.Name == "" || m.Name == "_" || !m.Origin.Valid() || m.Decimal == "" || len(m.Decimal) > 1 && m.Decimal[0] == '0' {
			return false
		}
		for _, d := range m.Decimal {
			if d < '0' || d > '9' {
				return false
			}
		}
		names[i] = m.Name
	}
	return invalidTupleElementName(names) < 0
}

func collectEnum(rhs *ast.EnumDeclaration, file FileID, origin Origin) ([]EnumMember, Diagnostic) {
	invalid := Diagnostic{Severity: SeverityError, Code: "ENUM_MEMBER_INVALID", Message: "expected a named enum member with an optional integer value", Origin: origin}
	if rhs == nil || rhs.Members == nil || len(rhs.Members.Members) == 0 {
		return nil, invalid
	}
	seen := make(map[string]bool)
	var members []EnumMember
	var value big.Int
	one := big.NewInt(1)
	for _, m := range rhs.Members.Members {
		if m == nil || m.Name == nil {
			return nil, invalid
		}
		name := m.Name.Name
		at := Origin{Primary: Span{File: file, Start: uint32(m.Name.StartOffset), End: uint32(m.Name.StartOffset + m.Name.Length)}}
		invalid.Origin = at
		if name == "" || name == "_" || invalidTupleElementName([]string{name}) >= 0 {
			return nil, invalid
		}
		if seen[name] {
			return nil, Diagnostic{Severity: SeverityError, Code: "ENUM_MEMBER_DUPLICATE", Message: fmt.Sprintf("duplicate enum member %q", name), Origin: at}
		}
		seen[name] = true
		if m.Value != nil {
			_, _, magnitude, ok := integerLiteralFacts(m.Value.Value)
			if !ok {
				return nil, invalid
			}
			value.SetBytes(magnitude)
		}
		members = append(members, EnumMember{Name: name, Decimal: value.String(), Origin: at})
		value.Add(&value, one)
	}
	return members, Diagnostic{}
}
