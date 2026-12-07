package ir

import (
	"strings"

	"github.com/rowland/tuppence/tup/tok"
)

// DeclKind identifies the declaration category visible to semantic analysis.
type DeclKind uint8

const (
	DeclValue DeclKind = iota + 1
	DeclFunction
	DeclType
	DeclParameter
)

// Valid reports whether the declaration kind is recognized.
func (k DeclKind) Valid() bool {
	return k >= DeclValue && k <= DeclParameter
}

// Declaration records the source identity and lexical owner of one declaration.
type Declaration struct {
	ID        DeclID
	Scope     ScopeID
	Name      string
	Kind      DeclKind
	OwnerType DeclID
	Exported  bool
	Origin    Origin
	// IntegerLiteral is present only for a supported exported value template.
	IntegerLiteral *IntegerLiteralTemplate
}

// IntegerLiteralTemplate preserves the exact spelling for contextual typing at
// use sites, without assigning a runtime type or allocating storage.
type IntegerLiteralTemplate struct {
	Text   string
	Origin Origin
}

// Match the same non-invalid single token as the parser's integer production.
// Requiring full coverage also rejects trivia around an otherwise valid token.
func isIntegerLiteralSpelling(text string) bool {
	token := tok.NewTokenizer([]byte(text), "").Next()
	if token.Invalid || token.Offset != 0 || int(token.Length) != len(text) {
		return false
	}
	switch token.Type {
	case tok.TokBinLit, tok.TokOctLit, tok.TokDecLit, tok.TokHexLit:
		return true
	default:
		return false
	}
}

// Valid reports whether the declaration has the required identity and source data.
func (d Declaration) Valid() bool {
	if !d.ID.Valid() || !d.Scope.Valid() || strings.TrimSpace(d.Name) == "" || !d.Kind.Valid() || !d.Origin.Valid() {
		return false
	}
	if literal := d.IntegerLiteral; literal != nil {
		span := literal.Origin.Primary
		return d.Kind == DeclValue && d.Exported && !d.OwnerType.Valid() && literal.Origin.Valid() &&
			span.End-span.Start == uint32(len(literal.Text)) && d.Origin.Primary.Start < span.Start &&
			d.Origin.Primary.contains(span) && isIntegerLiteralSpelling(literal.Text)
	}
	return true
}
