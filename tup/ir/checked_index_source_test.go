package ir

import (
	"strings"
	"testing"

	"github.com/rowland/tuppence/tup/ast"
	"github.com/rowland/tuppence/tup/parse"
	"github.com/rowland/tuppence/tup/source"
)

func TestCheckedIndexSourceAgreement(t *testing.T) {
	for _, fixture := range []struct{ name, src, consumer, changed string }{
		{"total", loopIndexTypes + loopIndexSrc, "int(b)", "int(n)"},
		{"read", indexProvider + indexReader, "widen(value)", "widen(other)"},
		{"read", strings.Replace(indexProvider, "widen", "int", 1) + strings.NewReplacer("i: Int", "pos: Int", "[i]", "[pos]").Replace(parameterReader), "int(b)", "int(n)"},
	} {
		for _, tc := range []struct{ name, from, to string }{
			{"operator", "||", "&&"},
			{"access", "[pos]", "(pos)"},
			{"return", "return", "      "},
			{"consumer", fixture.consumer, fixture.changed},
			{"AST access span", "", ""},
			{"grouped", fixture.consumer, "(  " + fixture.consumer + "  )"},
		} {
			t.Run(fixture.name+"/"+tc.name, func(t *testing.T) {
				src := fixture.src
				valid := tc.name == "grouped"
				if valid {
					src = strings.Replace(src, tc.from, tc.to, 1)
					src = strings.Replace(src, "[pos] || { return", "[pos]   ||  {   return", 1)
				}
				s := source.NewSource([]byte(src), "main.tup")
				m, err := parse.Module(s, ast.NewModule("main"))
				if err != nil {
					t.Fatal(err)
				}
				if tc.from == "" {
					decl := m.TopLevelItems[len(m.TopLevelItems)-1].(*ast.FunctionDeclaration)
					stmts := decl.Body.Body.Statements
					if loop, _ := loopExpression(decl); loop != nil {
						stmts = loop.Block.Statements
					}
					_, rhs := immutableBinding(stmts[len(stmts)-1])
					rhs.(*ast.LogicalOrExpression).Operands[0].(*ast.IndexedAccess).Length++
				} else if !valid {
					at := strings.LastIndex(src, tc.from)
					if at < 0 || len(tc.from) != len(tc.to) {
						t.Fatal("bad mutation")
					}
					copy(s.Contents[at:], tc.to)
				}
				p, d, invalid := BuildIndexedProgramWithParsedModulesReport([]string{"main.tup"}, CompilationTarget{
					OS: "linux", Architecture: "amd64", PrimaryPath: "main",
				}, PrologConfig{}, map[ModuleID]*ast.Module{1: m}, map[FileID]*source.Source{1: s})
				f, ok := functionByName(p, fixture.name)
				checked := f.loop != nil || f.StraightLine != nil && len(f.StraightLine.Operations) > 0
				if !ok || len(invalid) != 0 || !p.Valid() || checked != valid || !valid && len(p.Calls) != 0 || valid && len(d.Diagnostics) != 0 {
					t.Fatalf("checked=%v calls=%d invalid=%v diagnostics=%v", checked, len(p.Calls), invalid, d.Formatted)
				}
			})
		}
	}
}
