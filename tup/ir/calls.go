package ir

import "strings"

// CallArgument describes one positional or named argument in source order.
type CallArgument struct {
	Enum                     *EnumReference
	Callback                 *CallbackValue
	FromCall                 ExprID // Already evaluated nested call, distinct from array construction.
	Array                    *ArrayOperand
	Name                     string
	Ordinal                  *int
	Type                     TypeID
	Literal                  LiteralKind
	BooleanValue             uint8 // internal.BOOL payload: false = 0, true = 1.
	LiteralTemplate          bool
	LiteralAmbiguous         bool
	LiteralOutOfIntegerRange bool
	// LiteralApplicability carries exact, representation-independent storage facts
	// when the caller has them; zero preserves the legacy category-only state.
	LiteralApplicability IntegerLiteralApplicability
	// LiteralNegated records unary negation separately from semantic typing.
	LiteralNegated bool
	// IntegerLiteral preserves the exact parsed integer argument for backends
	// that need its value, beyond the storage-applicability summary.
	IntegerLiteral *IntegerLiteralTemplate
	StringLiteral  *StringLiteralTemplate
	// FoldedSource retains the original expression when IntegerLiteral is the
	// canonical unsigned decimal result rather than a source literal.
	FoldedSource string
	fold         *foldEvidence
	// Keep the source binding on the operand independently of the call's
	// public links, including for types without an executable body.
	localSource *templateSource
}

type literalBinding struct {
	LocalTemplateUse
	previous *literalBinding
}

type templateSource struct {
	LocalTemplateUse
	alias        *literalBinding
	integerToken Span // excludes the unary sign and intervening trivia
	aliasText    string
	aliasOrigin  Span
}

// Valid reports whether the argument has either a known type or a literal
// category and, when present, a name.
func (a CallArgument) Valid() bool {
	if a.Enum != nil && (!a.Enum.valid() || !a.Type.Valid() || a.Callback != nil || a.Array != nil || a.FromCall != 0 || a.Literal != 0 || a.LiteralNegated) {
		return false
	}
	if s := a.StringLiteral; s != nil {
		span := s.Origin.Primary
		if a.Literal != LiteralString || !a.LiteralTemplate || a.LiteralNegated || a.LiteralOutOfIntegerRange ||
			!span.Valid() || len(s.Origin.DerivedFrom) != 0 || span.End-span.Start != uint32(len(s.Text)) {
			return false
		}
		if decoded, ok := decodeStringLiteral(s.Text); !ok || decoded != s.Value {
			return false
		}
	}
	if source := a.localSource; source != nil {
		if !a.LiteralTemplate || source.integerToken.Valid() != (a.IntegerLiteral != nil) ||
			a.IntegerLiteral != nil && source.integerToken != a.IntegerLiteral.Origin.Primary {
			return false
		}
	}
	if c := a.Callback; c != nil && (!a.Type.Valid() || a.Array != nil || a.FromCall.Valid() || !c.valid()) {
		return false
	}
	if a.FromCall.Valid() && (!a.Type.Valid() || a.Array != nil) {
		return false
	}
	if v := a.Array; v != nil && (!v.Owner.Valid() || !a.Type.Valid() || (v.Local != 0) == (v.Init != nil)) {
		return false
	}
	if a.Literal == LiteralBoolean {
		if a.BooleanValue > 1 || a.LiteralNegated || a.LiteralOutOfIntegerRange {
			return false
		}
	} else if a.BooleanValue != 0 {
		return false
	}
	if a.Ordinal != nil && (a.Name != "" || *a.Ordinal < 0) {
		return false
	}
	if a.Name != "" && strings.TrimSpace(a.Name) == "" {
		return false
	}
	if a.Type.Valid() == a.Literal.Valid() {
		return false
	}
	if a.LiteralTemplate && !a.Literal.Valid() {
		return false
	}
	if a.FoldedSource != "" || a.fold != nil {
		if a.Literal != LiteralInteger || !a.LiteralTemplate || !a.validFold() {
			return false
		}
	} else if a.IntegerLiteral != nil && (a.Literal != LiteralInteger || !a.LiteralTemplate || !a.IntegerLiteral.Valid() || a.LiteralApplicability != a.IntegerLiteral.Applicability()) {
		return false
	}
	if (a.LiteralAmbiguous || a.LiteralOutOfIntegerRange) && !a.Literal.Valid() {
		return false
	}
	if a.Literal != LiteralInteger && (a.LiteralApplicability.Positive != 0 || a.LiteralApplicability.Negated != 0) {
		return false
	}
	return true
}

// LocalTemplateUse links an argument to its earlier immutable initializer.
// Integer magnitude and sign remain on the corresponding CallArgument.
type LocalTemplateUse struct {
	Owner                        FunctionID // defines the template, not necessarily the caller
	Argument                     int
	Name, Text                   string
	Definition, Initializer, Use Span
}

func (u LocalTemplateUse) valid(c CallExpr) bool {
	d, v, s := u.Definition, u.Initializer, u.Use
	if !u.Owner.Valid() || u.Argument < 0 || u.Argument >= len(c.Arguments) || u.Name == "" ||
		!d.Valid() || !v.Valid() || !c.Origin.Primary.contains(s) || d.File != s.File || v.File != s.File ||
		d.End > v.Start || v.End > c.Origin.Primary.Start || d.End-d.Start != uint32(len(u.Name)) || s.End-s.Start != uint32(len(u.Name)) {
		return false
	}
	a := c.Arguments[u.Argument]
	if !a.LiteralTemplate {
		return false
	}
	text := u.Text
	if src := a.localSource; src != nil && (src.alias != nil || src.aliasText != "" || src.aliasOrigin != (Span{})) {
		at := src.aliasOrigin
		if src.alias == nil || a.Literal == LiteralInteger || !at.Valid() || at.File != d.File || at.End > d.Start || at.End-at.Start != uint32(len(src.aliasText)) {
			return false
		}
		text = src.aliasText
	}
	switch a.Literal {
	case LiteralInteger:
		l := a.IntegerLiteral
		if a.FoldedSource != "" {
			return l != nil && v == l.Origin.Primary && u.Text == a.FoldedSource
		}
		return l != nil && v.contains(l.Origin.Primary) && ((a.LiteralNegated && u.Text == "-"+l.Text) || (!a.LiteralNegated && (u.Text == l.Text || u.Text == "+"+l.Text)))
	case LiteralFloat:
		return isFloatLiteralSpelling(text)
	case LiteralBoolean:
		return text == "true" && a.BooleanValue == 1 || text == "false" && a.BooleanValue == 0
	case LiteralString:
		_, ok := decodeStringLiteral(text)
		return ok
	}
	return false
}

// CallExpr records a call site before overload resolution selects a function.
type CallExpr struct {
	Indirect       *ParameterCallee // Call through a lexical parameter, never a named declaration.
	Shorthand      bool             // Source used T(...) for a resolved T.new invocation.
	Constructed    TypeID           // Applied type head, distinct from function overload selectors.
	Indexed        *IndexedCallee   // invoke the function value at Name[Key], not Name
	DeferredOwner  FunctionID       // selector is a type parameter awaiting specialization
	ID             ExprID
	Scope          ScopeID
	Callee         ExprID
	Qualifier      string
	Receiver       string // UFCS parameter spelling; its value occupies argument zero.
	CallReceiver   bool   // UFCS on the result linked by Arguments[0].FromCall.
	receiverSpan   Span   // Written operand, retained even if the body is rejected.
	receiverToken  *receiverToken
	arrayShift     *ArrayShift // Terminal parameter update, before operator normalization.
	Name           string
	SelectorTypes  []TypeID // Optional call-site overload prefix; return type first.
	SelectorRest   int      // One-based rest position in SelectorTypes (result is 1); zero if absent.
	Arguments      []CallArgument
	LocalTemplates []LocalTemplateUse
	Curry          bool
	Origin         Origin
}

// Named receivers have no child call to witness their source after a
// rejected body drops its operations. Keep the parsed identifier and, for
// a computed local, the initializer's source independently of its call ID.
type receiverToken struct {
	curry        bool
	producer     ExprID // named local initializer, not an inline FromCall operand
	producerSpan Span
	literal      *LocalTemplateUse // survives rejection of the enclosing body
	name         string
	span         Span
}

// A local string template retains its use-site adaptation. Its lexical
// default supplies the home module, not a preselected overload.
func (c CallExpr) stringReceiver() bool {
	if c.Receiver == "" || c.CallReceiver || len(c.Arguments) == 0 || c.receiverToken == nil || c.receiverToken.producer.Valid() {
		return false
	}
	a := c.Arguments[0]
	u := a.localSource
	return u != nil && c.receiverToken.literal != nil && *c.receiverToken.literal == u.LocalTemplateUse &&
		u.Name == c.Receiver && u.Use == c.receiverSpan && u.Argument == 0 && a == (CallArgument{Literal: LiteralString, LiteralTemplate: true, localSource: u})
}

func (p IndexedProgram) receiverTypeID(c CallExpr) TypeID {
	if len(c.Arguments) == 0 {
		return 0
	}
	if c.stringReceiver() {
		id, _ := p.defaultLiteralType(c.Scope, c.Arguments[0])
		return id
	}
	return c.Arguments[0].Type
}

func (c CallExpr) hasReceiver() bool { return c.Receiver != "" || c.CallReceiver }

func (c CallExpr) validReceiverSource() bool {
	s := c.receiverSpan
	if c.Receiver != "" {
		if c.receiverToken == nil || c.receiverToken.name != c.Receiver || c.receiverToken.span != s || c.receiverToken.curry != c.Curry {
			return false
		}
		if c.receiverToken.literal != nil && !c.stringReceiver() {
			return false
		}
		if c.receiverToken.producer.Valid() != (c.receiverToken.producerSpan != (Span{})) {
			return false
		}
	} else if c.receiverToken != nil {
		return false
	}
	if !c.hasReceiver() {
		return s == (Span{})
	}
	return c.Origin.Primary.contains(s) && s.End > s.Start && s.End < c.Origin.Primary.End &&
		(c.CallReceiver || s.End-s.Start == uint32(len(c.Receiver)))
}

// Valid reports whether the call site has identity, scope, name, and provenance.
func (c CallExpr) Valid() bool {
	if !c.ID.Valid() || !c.Scope.Valid() || !c.Origin.Valid() {
		return false
	}
	if strings.TrimSpace(c.Qualifier) == "" && c.Qualifier != "" {
		return false
	}
	if !c.validReceiverSource() {
		return false
	}
	if c.hasReceiver() && (strings.TrimSpace(c.Receiver) != c.Receiver || c.Qualifier != "" || c.Callee.Valid() ||
		c.Indirect != nil || c.Indexed != nil || c.Constructed.Valid() || c.DeferredOwner.Valid() || c.Curry && c.CallReceiver || len(c.SelectorTypes) != 0 ||
		len(c.Arguments) == 0 || !c.stringReceiver() && (!c.Arguments[0].Type.Valid() || c.CallReceiver && c.Receiver != "" ||
		c.CallReceiver != c.Arguments[0].FromCall.Valid() || c.Arguments[0] != (CallArgument{Type: c.Arguments[0].Type, FromCall: c.Arguments[0].FromCall}))) {
		return false
	}
	if strings.TrimSpace(c.Name) == "" && !c.Callee.Valid() {
		return false
	}
	if c.Shorthand && (c.Name != "new" || c.Qualifier == "" || c.Constructed.Valid() || c.Callee.Valid() || c.Indexed != nil || len(c.SelectorTypes) > 0) {
		return false
	}
	if v := c.Indirect; v != nil && (!v.Owner.Valid() || v.Position < 0 || !v.Type.Valid() || !v.Result.Valid() || c.Callee.Valid() || c.Shorthand || c.Qualifier != "" || c.Indexed != nil || c.DeferredOwner.Valid() || c.Constructed.Valid() || len(c.SelectorTypes) != 0 || c.Curry) {
		return false
	}
	if !c.validSelectorRest() || c.Callee == c.ID {
		return false
	}
	for i, u := range c.LocalTemplates {
		if !u.valid(c) || i > 0 && c.LocalTemplates[i-1].Argument >= u.Argument {
			return false
		}
	}
	named := false
	seenNames := make(map[string]struct{})
	seenOrdinals := make(map[int]struct{})
	link := 0
	for index, argument := range c.Arguments {
		local := link < len(c.LocalTemplates) && c.LocalTemplates[link].Argument == index
		if source := argument.localSource; source != nil && (!local || source.LocalTemplateUse != c.LocalTemplates[link]) {
			return false
		}
		if local {
			link++
		}
		if argument.fold != nil && !local && !c.Origin.Primary.contains(argument.fold.span) {
			return false
		}
		if s := argument.StringLiteral; s != nil && (local || !c.Origin.Primary.contains(s.Origin.Primary)) {
			return false
		}
		if !argument.Valid() {
			return false
		}
		if argument.Name == "" && argument.Ordinal == nil {
			if named {
				return false
			}
			continue
		}
		named = true
		if argument.Ordinal != nil {
			if _, exists := seenOrdinals[*argument.Ordinal]; exists {
				return false
			}
			seenOrdinals[*argument.Ordinal] = struct{}{}
			continue
		}
		if _, exists := seenNames[argument.Name]; exists {
			return false
		}
		seenNames[argument.Name] = struct{}{}
	}
	return true
}

// CallTable is an ordered collection of unresolved call sites.
type CallTable []CallExpr

// Find returns the call site with the requested identity.
func (t CallTable) Find(id ExprID) (CallExpr, bool) {
	for _, call := range t {
		if call.ID == id {
			return call, true
		}
	}
	return CallExpr{}, false
}

// Valid reports whether every call site is valid and IDs are unique.
func (t CallTable) Valid() bool {
	seen := make(map[ExprID]struct{}, len(t))
	for _, call := range t {
		if !call.Valid() {
			return false
		}
		if _, exists := seen[call.ID]; exists {
			return false
		}
		seen[call.ID] = struct{}{}
	}
	return true
}
