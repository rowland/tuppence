package ir

import (
	"testing"

	"github.com/rowland/tuppence/tup/ast"
	"github.com/rowland/tuppence/tup/parse"
	"github.com/rowland/tuppence/tup/source"
)

func TestParsedCallArgumentTypeComparisonLowering(t *testing.T) {
	const src = `Int = Word
String = Text
Text = type(value: String)
Count = type(value: Int)
via_annot = fn(s: String) Count { number_from_string[Count](s is String) }
number_from_string[Count] = fn(s: String) Count { Count.new(0) }
`
	p, report := compileNestedLiteralMain(t, src)
	if len(report.Diagnostics) != 0 {
		t.Fatalf("diagnostics: %+v", report.Diagnostics)
	}
	module, err := parse.Module(source.NewSource([]byte(src), "main.tup"), ast.NewModule("main"))
	if err != nil {
		t.Fatal(err)
	}
	var fd *ast.FunctionDeclaration
	for _, item := range module.TopLevelItems {
		if f, ok := item.(*ast.FunctionDeclaration); ok && f.LHS.Name.Name == "via_annot" {
			fd = f
			break
		}
	}
	if fd == nil {
		t.Fatal("missing via_annot")
	}
	var fnID FunctionID
	for _, fn := range p.Functions {
		decl, ok := p.Declarations.Find(fn.Declaration)
		if ok && decl.Name == "via_annot" {
			fnID = fn.ID
			break
		}
	}
	if !fnID.Valid() {
		t.Fatal("via_annot function missing from snapshot")
	}
	callScope := ScopeID(p.PrimaryModule)
	call := fd.Body.Body.Expression.(*ast.FunctionCall)
	arg := call.Arguments.Args.Args[0].Expr
	lowered, ok := p.parsedCallArgumentFromExpression(callScope, p.Modules[0].Origin, arg, fnID)
	if !ok || !lowered.Type.Valid() {
		t.Fatalf("expected annotated argument type, got ok=%t %+v", ok, lowered)
	}
}

func TestParsedCallArgumentFunctionIdentifierParameterLowering(t *testing.T) {
	const src = `Int = Word
String = Text
Text = type(value: String)
Count = type(value: Int)
via_param = fn(s: String) Count { number_from_string[Count](s) }
number_from_string[Count] = fn(s: String) Count { Count.new(0) }
`
	p, report := compileNestedLiteralMain(t, src)
	if len(report.Diagnostics) != 0 {
		t.Fatalf("diagnostics: %+v", report.Diagnostics)
	}
	var bracketCalls int
	for _, c := range p.Calls {
		if c.Name == "number_from_string" && len(c.Arguments) == 1 && !c.Arguments[0].Literal.Valid() && c.Arguments[0].Type.Valid() {
			bracketCalls++
		}
	}
	if bracketCalls != 1 {
		t.Fatalf("expected 1 typed bracket call, got %d calls=%+v", bracketCalls, p.Calls)
	}
}
