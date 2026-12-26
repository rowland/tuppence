package ir

import (
	"math/big"
	"reflect"
	"slices"

	"github.com/rowland/tuppence/tup/ast"
	"github.com/rowland/tuppence/tup/parse"
	"github.com/rowland/tuppence/tup/source"
	"github.com/rowland/tuppence/tup/tok"
)

// Private witness of a source-checked evaluation. Each edge records only
// the directly read binding, never its expression tree or dependencies.
type foldEvidence struct {
	applicability             IntegerLiteralApplicability
	source, result, magnitude string
	span                      Span
	negative                  bool
	reads                     []foldRead
}

type foldRead struct {
	Owner                        FunctionID
	Name                         string
	Definition, Initializer, Use Span
	Value                        string
}

func (a CallArgument) cloneFold() CallArgument {
	if a.fold != nil {
		proof := *a.fold
		proof.reads = slices.Clone(proof.reads)
		a.fold = &proof
		lit := *a.IntegerLiteral
		lit.Magnitude = slices.Clone(lit.Magnitude)
		a.IntegerLiteral = &lit
	}
	return a
}

type integerFold struct {
	// Declaration defaults supply a definition-site resolver instead of body reads.
	resolve     func(ast.Expression) *big.Int
	env         templateEnvironment
	files       SourceFileTable
	reads       []foldRead
	diagnostics *[]Diagnostic // nil during speculative evaluation
}

func (f *integerFold) report(e ast.Expression, code, message string) {
	if f.diagnostics != nil {
		at := parsedFunctionOriginNode(e, f.files)
		*f.diagnostics = append(*f.diagnostics, parsedCallDiagnostic(at, code, message))
	}
}

func (p *IndexedProgram) diagnoseFold(e ast.Expression, env templateEnvironment) bool {
	if foldRoot(e) == nil {
		return false
	}
	before := len(p.Diagnostics)
	fold := integerFold{env: env, files: p.SourceFiles, diagnostics: &p.Diagnostics}
	fold.eval(e)
	return len(p.Diagnostics) != before
}

// Reusing results can double bit length per statement. Bound intermediates
// before they can feed another multiplication, not after decimal formatting.
const maxTemplateBits = 65536

func (f *integerFold) eval(e ast.Expression) *big.Int {
	start := len(f.reads)
	x := f.evaluate(e)
	if x != nil && (f.resolve != nil || len(f.reads) > start) && x.BitLen() > maxTemplateBits {
		f.report(e, "INTEGER_FOLD_LIMIT", "integer template expression exceeds compiler resource limit")
		return nil
	}
	return x
}

func (f *integerFold) evaluate(e ast.Expression) *big.Int {
	if nilBodyNode(e) {
		return nil
	}
	if f.resolve != nil {
		switch e.(type) {
		case *ast.Identifier, *ast.FunctionIdentifier, *ast.MemberAccess:
			return f.resolve(e)
		}
	}
	switch n := e.(type) {
	case *ast.Identifier, *ast.FunctionIdentifier:
		name := parsedCallArgumentValueName(e)
		local := f.env[name]
		if local.Name == nil {
			return nil
		}
		var x *big.Int
		if a := local.folded; a != nil {
			x = new(big.Int).SetBytes(a.IntegerLiteral.Magnitude)
			if a.LiteralNegated {
				x.Neg(x)
			}
		} else if signedInteger(local.Initializer) {
			x = f.eval(local.Initializer)
		}
		if x == nil {
			return nil
		}
		f.reads = append(f.reads, foldRead{Owner: local.owner, Name: name, Definition: parsedFunctionOriginNode(local.Name, f.files).Primary, Initializer: parsedFunctionOriginNode(local.Initializer, f.files).Primary, Use: parsedFunctionOriginNode(e, f.files).Primary, Value: x.String()})
		return x
	case *ast.UnaryExpression:
		x := f.eval(n.Expression)
		if x != nil {
			switch n.Operator {
			case ast.OpPosSign:
				return x
			case ast.OpNegSign:
				return x.Neg(x)
			}
		}
	case *ast.AddSubExpression:
		x, y := f.eval(n.Left), f.eval(n.Right)
		if x != nil && y != nil {
			switch n.Operator {
			case ast.OpAdd:
				return x.Add(x, y)
			case ast.OpSub:
				return x.Sub(x, y)
			}
		}
	case *ast.IntegerLiteral:
		_, base, m, ok := integerLiteralFacts(n.Value)
		if ok && n.Base == base {
			return new(big.Int).SetBytes(m)
		}
	case *ast.MulDivExpression:
		x, y := f.eval(n.Left), f.eval(n.Right)
		if x != nil && y != nil {
			switch n.Operator {
			case ast.OpMul:
				return x.Mul(x, y)
			case ast.OpDiv, ast.OpMod:
				if y.Sign() == 0 {
					f.report(n.Right, "INTEGER_DIVISION_BY_ZERO", "division or remainder by zero in untyped integer constant")
					return nil
				}
				if n.Operator == ast.OpDiv {
					return x.Quo(x, y)
				}
				return x.Rem(x, y)
			}
		}
	}
	return nil
}

func foldRoot(e ast.Expression) *ast.BaseNode {
	if nilBodyNode(e) {
		return nil
	}
	switch n := e.(type) {
	// An immutable alias is a one-read fold. Keep its own source span and
	// the edge to its initializer rather than copying the original literal.
	case *ast.Identifier:
		return &n.BaseNode
	case *ast.FunctionIdentifier:
		return &n.BaseNode
	case *ast.UnaryExpression:
		if !signedInteger(e) {
			return &n.BaseNode
		}
	case *ast.AddSubExpression:
		return &n.BaseNode
	case *ast.MulDivExpression:
		return &n.BaseNode
	}
	return nil
}

func (p *IndexedProgram) foldInteger(e ast.Expression, env templateEnvironment) (CallArgument, bool) {
	n := foldRoot(e)
	if n == nil || n.Source == nil || n.StartOffset < 0 || n.Length <= 0 || int64(n.StartOffset)+int64(n.Length) > int64(len(n.Source.Contents)) {
		return CallArgument{}, false
	}
	f := integerFold{env: env, files: p.SourceFiles}
	x := f.eval(e)
	if x == nil {
		return CallArgument{}, false
	}
	span := parsedFunctionOriginNode(e, p.SourceFiles).Primary
	neg := x.Sign() < 0
	text := x.Abs(x).String()
	sign, base, m, ok := integerLiteralFacts(text)
	if !ok {
		return CallArgument{}, false
	}
	l := &IntegerLiteralTemplate{Origin: Origin{Primary: span}, Text: text, Base: base, Sign: sign, Magnitude: m}
	src := string(n.Source.Contents[span.Start:span.End])
	proof := &foldEvidence{source: src, result: text, magnitude: string(m), span: span, negative: neg, reads: f.reads}
	a := CallArgument{Literal: LiteralInteger, LiteralTemplate: true, LiteralNegated: neg, IntegerLiteral: l, LiteralApplicability: l.Applicability(), FoldedSource: src, fold: proof}
	proof.applicability = a.LiteralApplicability
	return a, a.matchesFoldSyntax(e, span, n.Source)
}

func (a CallArgument) validFold() bool {
	l, f := a.IntegerLiteral, a.fold
	if l == nil || f == nil || !l.Origin.Valid() || f.source != a.FoldedSource || f.span != l.Origin.Primary ||
		f.result != l.Text || f.negative != a.LiteralNegated || l.Base != 10 || l.Sign != IntegerLiteralSignPositive || string(l.Magnitude) != f.magnitude {
		return false
	}
	if f.applicability != a.LiteralApplicability || f.span.End-f.span.Start != uint32(len(f.source)) {
		return false
	}
	end := f.span.Start
	for _, r := range f.reads {
		if !r.Owner.Valid() || r.Name == "" || !r.Definition.Valid() || !r.Initializer.Valid() ||
			r.Definition.File != f.span.File || r.Initializer.File != f.span.File || r.Definition.End-r.Definition.Start != uint32(len(r.Name)) ||
			r.Definition.End > r.Initializer.Start || r.Initializer.End > f.span.Start || !f.span.contains(r.Use) ||
			r.Use.Start < end || r.Use.End <= r.Use.Start || f.source[r.Use.Start-f.span.Start:r.Use.End-f.span.Start] != r.Name {
			return false
		}
		end = r.Use.End
	}
	return true
}

// Match direct edges to earlier checked operations. Never recursively expand
// the producer: it has already passed this check in statement order.
func (b *CheckedBody) validFoldReads(a CallArgument, before int) bool {
	if a.fold == nil {
		return true
	}
	for _, r := range a.fold.reads {
		pos := b.definition(r.Name)
		if r.Owner != b.Owner || pos == 0 || pos > before {
			return false
		}
		op := b.Operations[pos-1]
		if op.Definition != r.Definition || op.Origin != r.Initializer || op.Integer == nil || op.Integer.IntegerLiteral == nil {
			return false
		}
		x := new(big.Int).SetBytes(op.Integer.IntegerLiteral.Magnitude)
		if op.Integer.LiteralNegated {
			x.Neg(x)
		}
		if x.String() != r.Value {
			return false
		}
	}
	return true
}

// MatchesFold checks the entry AST against the checked value and source bytes.
func (a CallArgument) MatchesFold(e ast.Expression, span Span, src *source.Source) bool {
	if src == nil || a.FoldedSource == "" || !a.Valid() || span != a.IntegerLiteral.Origin.Primary || int64(span.End) > int64(len(src.Contents)) || string(src.Contents[span.Start:span.End]) != a.FoldedSource {
		return false
	}
	return a.matchesFoldSyntax(e, span, src)
}

func (a CallArgument) matchesFoldSyntax(e ast.Expression, span Span, src *source.Source) bool {
	tokens, err := tok.Tokenize([]byte(a.FoldedSource), src.Filename)
	if err != nil {
		return false
	}
	for i := range tokens {
		tokens[i].Offset += int32(span.Start)
		tokens[i].File = src
	}
	parsed, rest, err := parse.Expression(tokens)
	return err == nil && len(rest) == 1 && rest[0].Type == tok.TokEOF && reflect.DeepEqual(parsed, e)
}
