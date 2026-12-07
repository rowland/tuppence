package ir

import (
	"math"
	"strings"

	"github.com/rowland/tuppence/tup/parse"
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
	// StringLiteral is present only for a supported exported value template.
	StringLiteral *StringLiteralTemplate
	// FloatLiteral is present only for a supported exported value template.
	FloatLiteral *FloatLiteralTemplate
}

// IntegerLiteralTemplate preserves the exact spelling for contextual typing at
// use sites, without assigning a runtime type or allocating storage.
type IntegerLiteralTemplate struct {
	Text   string
	Origin Origin
}

// StringLiteralTemplate preserves both the decoded value and exact source
// spelling for contextual typing at use sites, without assigning a runtime type
// or allocating storage.
type StringLiteralTemplate struct {
	Text   string
	Value  string
	Origin Origin
}

// FloatLiteralTemplate preserves the exact spelling and parser-decoded value
// for contextual typing at use sites, without assigning a runtime type or
// allocating storage.
type FloatLiteralTemplate struct {
	Text   string
	Value  float64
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

func isStringLiteralSpelling(text string) bool {
	token := tok.NewTokenizer([]byte(text), "").Next()
	return !token.Invalid && token.Offset == 0 && int(token.Length) == len(text) && token.Type == tok.TokStrLit
}

func decodeFloatLiteral(text string) (float64, bool) {
	tokens, err := tok.Tokenize([]byte(text), "")
	if err != nil {
		return 0, false
	}
	literal, remainder, err := parse.FloatLiteral(tokens)
	if err != nil || literal == nil || literal.Value != text || len(remainder) != 1 || remainder[0].Type != tok.TokEOF || math.IsNaN(literal.FloatValue) || math.IsInf(literal.FloatValue, 0) {
		return 0, false
	}
	return literal.FloatValue, true
}

func decodeStringLiteral(text string) (string, bool) {
	tokens, err := tok.Tokenize([]byte(text), "")
	if err != nil {
		return "", false
	}
	literal, remainder, err := parse.StringLiteral(tokens)
	if err != nil || literal == nil || literal.Value != text || len(remainder) != 1 || remainder[0].Type != tok.TokEOF {
		return "", false
	}
	return literal.StringValue, true
}

func (d Declaration) hasSupportedValueTemplate() bool {
	return d.IntegerLiteral != nil || d.StringLiteral != nil || d.FloatLiteral != nil
}

// Valid reports whether the declaration has the required identity and source data.
func (d Declaration) Valid() bool {
	if !d.ID.Valid() || !d.Scope.Valid() || strings.TrimSpace(d.Name) == "" || !d.Kind.Valid() || !d.Origin.Valid() {
		return false
	}
	templateCount := 0
	if d.IntegerLiteral != nil {
		templateCount++
	}
	if d.StringLiteral != nil {
		templateCount++
	}
	if d.FloatLiteral != nil {
		templateCount++
	}
	if templateCount > 1 {
		return false
	}
	if literal := d.IntegerLiteral; literal != nil {
		if d.StringLiteral != nil {
			return false
		}
		span := literal.Origin.Primary
		return d.Kind == DeclValue && d.Exported && !d.OwnerType.Valid() && literal.Origin.Valid() &&
			span.End-span.Start == uint32(len(literal.Text)) && d.Origin.Primary.Start < span.Start &&
			d.Origin.Primary.contains(span) && isIntegerLiteralSpelling(literal.Text)
	}
	if literal := d.StringLiteral; literal != nil {
		span := literal.Origin.Primary
		decoded, decodedOK := decodeStringLiteral(literal.Text)
		return d.Kind == DeclValue && d.Exported && !d.OwnerType.Valid() && literal.Origin.Valid() &&
			span.End-span.Start == uint32(len(literal.Text)) && d.Origin.Primary.Start < span.Start &&
			d.Origin.Primary.contains(span) && isStringLiteralSpelling(literal.Text) && decodedOK && decoded == literal.Value
	}
	if literal := d.FloatLiteral; literal != nil {
		if d.IntegerLiteral != nil || d.StringLiteral != nil {
			return false
		}
		span := literal.Origin.Primary
		decoded, decodedOK := decodeFloatLiteral(literal.Text)
		return d.Kind == DeclValue && d.Exported && !d.OwnerType.Valid() && literal.Origin.Valid() &&
			span.End-span.Start == uint32(len(literal.Text)) && d.Origin.Primary.Start < span.Start &&
			d.Origin.Primary.contains(span) && decodedOK && decoded == literal.Value
	}
	return true
}
