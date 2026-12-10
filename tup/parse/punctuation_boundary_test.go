package parse

import (
	"bytes"
	"fmt"
	"go/ast"
	"go/format"
	"go/parser"
	"go/token"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/rowland/tuppence/tup/source"
	"github.com/rowland/tuppence/tup/tok"
)

// Punctuation matchers create a fresh leaf context and must not depend on
// parse-owned state, directly or transitively through peek, skipComments or
// skip. Exact AST body checks require review when this boundary changes.
func checkPunctuationBoundary(punctuation, support []byte) error {
	fs := token.NewFileSet()
	p, e := parser.ParseFile(fs, "punctuation.go", punctuation, 0)
	if e != nil {
		return e
	}
	s, e := parser.ParseFile(fs, "support.go", support, 0)
	if e != nil {
		return e
	}
	canonical := func(n ast.Node) string {
		var b bytes.Buffer
		if err := format.Node(&b, fs, n); err != nil {
			panic(err)
		}
		return strings.Join(strings.Fields(b.String()), " ")
	}
	expected := map[string]string{
		"expectFunc":   `{ return func(tokens []tok.Token) (remainder []tok.Token, found bool) { ctx := &parserContext{}; remainder = ctx.skipComments(tokens); if slices.Contains(tokenTypes, ctx.peek(remainder).Type) { return remainder[1:], true }; return tokens, false } }`,
		"peek":         `{ if len(tokens) == 0 { return tok.Token{Type: tok.TokEOF} }; return tokens[0] }`,
		"skip":         `{ for len(tokens) > 0 && slices.Contains(tokenTypes, tokens[0].Type) { tokens = tokens[1:] }; return tokens }`,
		"skipComments": `{ return ctx.skip(tokens, tok.TokComment) }`,
	}
	for _, file := range []*ast.File{p, s} {
		for _, d := range file.Decls {
			fn, ok := d.(*ast.FuncDecl)
			if !ok || fn.Recv == nil {
				continue
			}
			want, ok := expected[fn.Name.Name]
			if !ok {
				continue
			}
			expr, err := parser.ParseFile(fs, "expected.go", "package parse\nfunc f() "+want, 0)
			if err != nil {
				return err
			}
			body := expr.Decls[0].(*ast.FuncDecl).Body
			if canonical(fn.Body) != canonical(body) {
				return fmt.Errorf("%s leaf body changed: got %q want %q", fn.Name.Name, canonical(fn.Body), canonical(body))
			}
			delete(expected, fn.Name.Name)
		}
	}
	if len(expected) != 0 {
		return fmt.Errorf("missing leaf methods: %v", expected)
	}
	callbacks := map[string]bool{}
	for _, n := range strings.Fields("AssignOp At Colon Comma Dollar Dot EOL Pipe PipeForward SemiColon RestOp Star OpenBrace CloseBrace OpenBracket CloseBracket OpenParen CloseParen") {
		callbacks[n] = false
	}
	for _, d := range p.Decls {
		gd, ok := d.(*ast.GenDecl)
		if !ok || gd.Tok != token.VAR {
			continue
		}
		for _, sp := range gd.Specs {
			vs := sp.(*ast.ValueSpec)
			for i, n := range vs.Names {
				if !n.IsExported() {
					continue
				}
				if _, ok := callbacks[n.Name]; !ok {
					return fmt.Errorf("unreviewed public callback %s", n.Name)
				}
				if len(vs.Values) != len(vs.Names) {
					return fmt.Errorf("%s initializer missing", n.Name)
				}
				c, ok := vs.Values[i].(*ast.CallExpr)
				if !ok {
					return fmt.Errorf("%s is not factory call", n.Name)
				}
				id, ok := c.Fun.(*ast.Ident)
				if !ok || id.Name != "expectFunc" {
					return fmt.Errorf("%s does not use expectFunc", n.Name)
				}
				for _, arg := range c.Args {
					sel, ok := arg.(*ast.SelectorExpr)
					if !ok {
						return fmt.Errorf("%s token argument is not a tok constant", n.Name)
					}
					pkg, ok := sel.X.(*ast.Ident)
					if !ok || pkg.Name != "tok" || !strings.HasPrefix(sel.Sel.Name, "Tok") {
						return fmt.Errorf("%s token argument is not a tok constant", n.Name)
					}
				}
				callbacks[n.Name] = true
			}
		}
	}
	for n, found := range callbacks {
		if !found {
			return fmt.Errorf("missing callback %s", n)
		}
	}
	// Also check the package-level factory does not introduce another context path.
	found := false
	for _, d := range p.Decls {
		fn, ok := d.(*ast.FuncDecl)
		if !ok || fn.Recv != nil || fn.Name.Name != "expectFunc" {
			continue
		}
		f, e := parser.ParseFile(fs, "expected.go", "package parse\nfunc f(){ return (&parserContext{}).expectFunc(tokenTypes...) }", 0)
		if e != nil {
			return e
		}
		if canonical(fn.Body) != canonical(f.Decls[0].(*ast.FuncDecl).Body) {
			return fmt.Errorf("factory wrapper changed")
		}
		found = true
	}
	if !found {
		return fmt.Errorf("missing factory wrapper")
	}
	return nil
}
func TestPunctuationInputReadOnly(t *testing.T) {
	for _, text := range []string{"@x", "x@"} {
		t.Run(text, func(t *testing.T) {
			src := source.NewSource([]byte(text), "test.tup")
			tokens, err := tok.Tokenize(src.Contents, src.Filename)
			if err != nil {
				t.Fatal(err)
			}
			beforeTokens := slices.Clone(tokens)
			beforeContents := slices.Clone(src.Contents)
			At(tokens)
			if !slices.Equal(tokens, beforeTokens) || !slices.Equal(src.Contents, beforeContents) {
				t.Fatal("punctuation matcher mutated input")
			}
		})
	}
}

func TestPunctuationLeafBoundary(t *testing.T) {
	p, e := os.ReadFile("punctuation.go")
	if e != nil {
		t.Fatal(e)
	}
	s, e := os.ReadFile("support.go")
	if e != nil {
		t.Fatal(e)
	}
	if e := checkPunctuationBoundary(p, s); e != nil {
		t.Fatal(e)
	}
	mutant := strings.Replace(string(s), "return ctx.skip(tokens, tok.TokComment)", "return ctx.skipTrivia(tokens)", 1)
	if mutant == string(s) {
		t.Fatal("mutation did not apply")
	}
	if e := checkPunctuationBoundary(p, []byte(mutant)); e == nil {
		t.Fatal("stateful dependency mutation escaped boundary check")
	}
}
