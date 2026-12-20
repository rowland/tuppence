package ir

import (
	"bytes"
	"math/big"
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
	// IntegerLiteral is present only for a supported module value template.
	IntegerLiteral *IntegerLiteralTemplate
	// StringLiteral is present only for a supported exported value template.
	StringLiteral *StringLiteralTemplate
	// FloatLiteral is present only for a supported exported value template.
	FloatLiteral *FloatLiteralTemplate
	// IntegerTuple is present only for a supported exported tuple whose direct
	// members are untyped integer literal templates.
	IntegerTuple *IntegerTupleTemplate
	// EmptyConstructor is a typed initializer, not a context-dependent literal.
	EmptyConstructor *EmptyConstructorTemplate
}

// EmptyConstructorTemplate names a generated zero-field constructor.
// Origin identifies the type reference in the initializer.
type EmptyConstructorTemplate struct {
	Name        string
	Result      TypeID
	Constructor DeclID
	Origin      Origin
}

// IntegerTupleTemplate retains source evaluation order separately from the
// canonical logical-slot order. LogicalSlots maps each slot to a SourceMembers
// index; it does not assign a tuple type, constructor, layout, or storage.
type IntegerTupleTemplate struct {
	Origin        Origin
	SourceMembers []IntegerTupleMemberTemplate
	LogicalSlots  []uint32
}

// IntegerTupleMemberTemplate is one direct integer member in source order.
// Label is the exact explicit decimal spelling, or empty for a positional member.
type IntegerTupleMemberTemplate struct {
	Label   string
	Slot    uint32
	Origin  Origin
	Literal IntegerLiteralTemplate
}

func parsedIntegerTupleSlot(label string, positional, memberCount int) (int, bool) {
	if label == "" {
		return positional, positional >= 0 && positional < memberCount
	}
	sign, base, magnitude, ok := integerLiteralFacts(label)
	if !ok || sign != IntegerLiteralSignPositive || base != 10 {
		return 0, false
	}
	value := new(big.Int).SetBytes(magnitude)
	if !value.IsUint64() || value.Uint64() >= uint64(memberCount) {
		return 0, false
	}
	return int(value.Uint64()), true
}

// IntegerLiteralTemplate preserves the exact spelling for contextual typing at
// use sites, without assigning a runtime type or allocating storage.
type IntegerLiteralTemplate struct {
	Text      string
	Origin    Origin
	Sign      IntegerLiteralSign
	Base      int
	Magnitude []byte
}

// Applicability derives storage facts for this untyped integer template. The
// returned facts retain separate positive and negated possibilities; no type or
// runtime representation is assigned.
func (l IntegerLiteralTemplate) Applicability() IntegerLiteralApplicability {
	return IntegerLiteralApplicabilityForMagnitude(l.Magnitude)
}

func integerArgumentAt(text string, origin Origin) (CallArgument, bool) {
	sign, base, magnitude, ok := integerLiteralFacts(text)
	if !ok {
		return CallArgument{}, false
	}
	l := &IntegerLiteralTemplate{Text: text, Origin: origin, Sign: sign, Base: base, Magnitude: magnitude}
	a := CallArgument{Literal: LiteralInteger, LiteralTemplate: true, IntegerLiteral: l, LiteralApplicability: l.Applicability(), LiteralNegated: sign == IntegerLiteralSignNegative}
	return a, a.Valid()
}

// Valid reports whether the literal facts agree with the parser-accepted text.
func (l IntegerLiteralTemplate) Valid() bool {
	if !l.Origin.Valid() {
		return false
	}
	sign, base, magnitude, ok := integerLiteralFacts(l.Text)
	return ok && l.Sign == sign && l.Base == base && bytes.Equal(l.Magnitude, magnitude)
}

// IntegerLiteralSign records the source sign accepted by the integer-literal
// production. Unary minus is a separate expression, so parsed integer literals
// currently always have the positive sign.
type IntegerLiteralSign int8

const (
	IntegerLiteralSignNegative IntegerLiteralSign = -1
	IntegerLiteralSignPositive IntegerLiteralSign = 1
)

// StringLiteralTemplate preserves both the decoded value and exact source
// spelling for contextual typing at use sites, without assigning a runtime type
// or allocating storage.
type StringLiteralTemplate struct {
	Text   string
	Value  string
	Origin Origin
}

// FloatLiteralTemplate preserves the exact spelling for contextual typing at
// use sites, without assigning a runtime type or allocating storage.
type FloatLiteralTemplate struct {
	Text   string
	Origin Origin
}

// Match the parser's integer-literal production without treating machine-sized
// conversion as syntax validation. The exact spelling and EOF remainder prevent
// integers with trailing trivia or tokens from being accepted as templates.
func isIntegerLiteralSpelling(text string) bool {
	tokens, err := tok.Tokenize([]byte(text), "")
	if err != nil {
		return false
	}
	literal, remainder, err := parse.IntegerLiteral(tokens)
	return err == nil && literal != nil && literal.Value == text && len(remainder) == 1 && remainder[0].Type == tok.TokEOF
}

// integerLiteralFacts derives an exact, representation-independent magnitude
// from the parser's accepted spelling. Magnitudes are minimal big-endian bytes;
// zero is represented as []byte{0}.
func integerLiteralFacts(text string) (sign IntegerLiteralSign, base int, magnitude []byte, ok bool) {
	tokens, err := tok.Tokenize([]byte(text), "")
	if err != nil {
		return 0, 0, nil, false
	}
	literal, remainder, err := parse.IntegerLiteral(tokens)
	if err != nil || literal == nil || literal.Value != text || len(remainder) != 1 || remainder[0].Type != tok.TokEOF {
		return 0, 0, nil, false
	}
	digits := literal.Value
	if literal.Base != 10 {
		digits = digits[2:]
	}
	digits = strings.ReplaceAll(digits, "_", "")
	value, parsed := new(big.Int).SetString(digits, literal.Base)
	if !parsed {
		return 0, 0, nil, false
	}
	magnitude = value.Bytes()
	if len(magnitude) == 0 {
		magnitude = []byte{0}
	}
	return IntegerLiteralSignPositive, literal.Base, magnitude, true
}

func isStringLiteralSpelling(text string) bool {
	token := tok.NewTokenizer([]byte(text), "").Next()
	return !token.Invalid && token.Offset == 0 && int(token.Length) == len(text) && token.Type == tok.TokStrLit
}

// Match the parser's float-literal production without treating float64 range as
// syntax validation. The exact spelling and EOF remainder prevent integers or
// trailing trivia/tokens from being accepted as float templates.
func isFloatLiteralSpelling(text string) bool {
	tokens, err := tok.Tokenize([]byte(text), "")
	if err != nil {
		return false
	}
	literal, remainder, err := parse.FloatLiteral(tokens)
	return err == nil && literal != nil && literal.Value == text && len(remainder) == 1 && remainder[0].Type == tok.TokEOF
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
	return d.IntegerLiteral != nil || d.StringLiteral != nil || d.FloatLiteral != nil || d.IntegerTuple != nil || d.EmptyConstructor != nil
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
	if d.IntegerTuple != nil {
		templateCount++
	}
	if c := d.EmptyConstructor; c != nil {
		return templateCount == 0 && d.Kind == DeclValue && d.Exported && !d.OwnerType.Valid() && c.Result.Valid() && c.Constructor.Valid() && c.Name != "" && c.Origin.Valid() && d.Origin.Primary.Start < c.Origin.Primary.Start && d.Origin.Primary.contains(c.Origin.Primary)
	}
	if templateCount > 1 {
		return false
	}
	if literal := d.IntegerLiteral; literal != nil {
		if d.StringLiteral != nil {
			return false
		}
		span := literal.Origin.Primary
		sign, base, magnitude, factsOK := integerLiteralFacts(literal.Text)
		return d.Kind == DeclValue && !d.OwnerType.Valid() && literal.Origin.Valid() &&
			span.End-span.Start == uint32(len(literal.Text)) && d.Origin.Primary.Start < span.Start &&
			d.Origin.Primary.contains(span) && factsOK && literal.Sign == sign && literal.Base == base && bytes.Equal(literal.Magnitude, magnitude)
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
		return d.Kind == DeclValue && d.Exported && !d.OwnerType.Valid() && literal.Origin.Valid() &&
			span.End-span.Start == uint32(len(literal.Text)) && d.Origin.Primary.Start < span.Start &&
			d.Origin.Primary.contains(span) && isFloatLiteralSpelling(literal.Text)
	}
	if tuple := d.IntegerTuple; tuple != nil {
		if d.Kind != DeclValue || !d.Exported || d.OwnerType.Valid() || !tuple.Origin.Valid() || d.Origin.Primary.Start >= tuple.Origin.Primary.Start || !d.Origin.Primary.contains(tuple.Origin.Primary) || len(tuple.SourceMembers) == 0 || len(tuple.SourceMembers) != len(tuple.LogicalSlots) {
			return false
		}
		seen := make([]bool, len(tuple.SourceMembers))
		numericSeen := false
		var previousEnd uint32
		for i, member := range tuple.SourceMembers {
			slot, slotOK := parsedIntegerTupleSlot(member.Label, i, len(tuple.SourceMembers))
			if member.Label == "" {
				if numericSeen {
					return false
				}
			} else {
				numericSeen = true
			}
			memberSpan := member.Origin.Primary
			if !slotOK || uint32(slot) != member.Slot || seen[member.Slot] || tuple.LogicalSlots[member.Slot] != uint32(i) || !member.Origin.Valid() || !tuple.Origin.Primary.contains(memberSpan) || i > 0 && memberSpan.Start <= previousEnd {
				return false
			}
			seen[member.Slot] = true
			span := member.Literal.Origin.Primary
			sign, base, magnitude, ok := integerLiteralFacts(member.Literal.Text)
			if !ok || !member.Literal.Origin.Valid() || !tuple.Origin.Primary.contains(span) || span.End-span.Start != uint32(len(member.Literal.Text)) || member.Literal.Sign != sign || member.Literal.Base != base || !bytes.Equal(member.Literal.Magnitude, magnitude) {
				return false
			}
			if member.Label == "" {
				if memberSpan != span {
					return false
				}
			} else if memberSpan.End-memberSpan.Start != uint32(len(member.Label)) || memberSpan.End >= span.Start {
				return false
			}
			previousEnd = span.End
		}
		first := tuple.SourceMembers[0]
		last := tuple.SourceMembers[len(tuple.SourceMembers)-1]
		return numericSeen && tuple.Origin.Primary.Start == first.Origin.Primary.Start && tuple.Origin.Primary.End == last.Literal.Origin.Primary.End
	}
	return true
}
