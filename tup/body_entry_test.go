package main

import (
	"crypto/sha256"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/rowland/tuppence/tup/ast"
	"github.com/rowland/tuppence/tup/compiler"
	"github.com/rowland/tuppence/tup/ir"
)

func TestBodyEntrySourceFingerprint(t *testing.T) {
	const src = "main = fx() _ { debug(+42) }"
	want := fmt.Sprintf("    entry_source_sha256=%x\n", sha256.Sum256([]byte(src+"\n")))
	for range 2 {
		p, m := loadCheckedMain(t, src) // independent paths, identical bytes
		if strings.Count(p.Dump(), want) != 1 {
			t.Fatalf("missing stable digest %q", want)
		}
		for _, fn := range p.Functions {
			if b := fn.StraightLine; b != nil && b.EntrySourceSHA256 != [sha256.Size]byte{} {
				b.EntrySourceSHA256[0] ^= 1
				if e, err := compiler.LowerPrimaryMain(p, m); err == nil || len(e.Steps) != 0 {
					t.Fatal("accepted a different digest")
				}
				b.EntrySourceSHA256 = [sha256.Size]byte{}
				if p.Valid() {
					t.Fatal("accepted a missing digest")
				}
			}
		}
	}
}

func TestBodyEntryInterleaved(t *testing.T) {
	p, m := loadCheckedMain(t, `main = fx() _ {
 x = 42
 debug(x)
 y = -17
 debug(y)
 debug(x)
}`)
	// Storage order has no effect on selection or the execution schedule.
	slices.Reverse(p.Calls)
	entry, err := compiler.LowerPrimaryMain(p, m)
	if err != nil || len(entry.Steps) != 3 {
		t.Fatal(entry, err)
	}
	for i, want := range []int64{42, -17, 42} {
		if entry.Steps[i] != (ir.MainStep{Operation: ir.PrintI64Line, Value: want}) {
			t.Fatal(entry)
		}
	}
}

func TestBodyEntryUnsupportedCall(t *testing.T) {
	p, m := loadCheckedMain(t, "main = fx() _ {\n debug(7)\n debug(-9223372036854775809)\n}")
	entry, err := compiler.LowerPrimaryMain(p, m)
	if err == nil || len(entry.Steps) != 0 || !strings.Contains(err.Error(), "app.tup:3:9: CGEN_UNSUPPORTED: integer literal does not fit internal.I64") {
		t.Fatal(entry, err)
	}
	for _, fn := range p.Functions {
		if b := fn.StraightLine; b != nil && b.UnsupportedCall.Valid() {
			b.UnsupportedCall = p.Calls[0].ID
			if p.Valid() {
				t.Fatal("accepted a diagnostic link to a different call")
			}
			return
		}
	}
	t.Fatal("missing failed call identity")
}

func TestBodyEntryGroupedCallee(t *testing.T) {
	for _, expr := range []string{"(debug)(2)", "(( debug ))(2)"} {
		t.Run(expr, func(t *testing.T) {
			p, m := loadCheckedMain(t, "main = fx() _ { "+expr+"\n debug(3) }")
			block := m.TopLevelItems[0].(*ast.FunctionDeclaration).Body.Body
			call := block.Statements[0].(*ast.FunctionCall)
			entry, err := compiler.LowerPrimaryMain(p, m)
			if err != nil || !slices.Equal(entry.Steps, []ir.MainStep{{Operation: ir.PrintI64Line, Value: 2}, {Operation: ir.PrintI64Line, Value: 3}}) {
				t.Fatal(entry, err)
			}
			callee := call.Function.(*ast.FunctionIdentifier)
			callee.Length--
			if e, err := compiler.LowerPrimaryMain(p, m); err == nil || len(e.Steps) != 0 {
				t.Fatal("accepted truncated callee")
			}
			call.Function = block.Expression.(*ast.FunctionCall).Function
			if e, err := compiler.LowerPrimaryMain(p, m); err == nil || len(e.Steps) != 0 {
				t.Fatal("accepted identical token outside grouped call")
			}
		})
	}
}

func TestBodyEntryNameTokens(t *testing.T) {
	const src = "# main\nmain = fx() _ { (# debug\n debug)(2) }"
	p, m := loadCheckedMain(t, src)
	fn := m.TopLevelItems[0].(*ast.FunctionDeclaration)
	if e, err := compiler.LowerPrimaryMain(p, m); err != nil || len(e.Steps) != 1 {
		t.Fatal(e, err)
	}
	callee := fn.Body.Body.Expression.(*ast.FunctionCall).Function.(*ast.FunctionIdentifier)
	for _, id := range []*ast.FunctionIdentifier{fn.LHS.Name, callee} {
		original := id.StartOffset
		id.StartOffset = int32(strings.Index(src, id.Name))
		if e, err := compiler.LowerPrimaryMain(p, m); err == nil || len(e.Steps) != 0 {
			t.Errorf("accepted %s in comment", id.Name)
		}
		id.StartOffset = original
	}
}

func TestBodyEntryLabeled(t *testing.T) {
	a := newBodyApp(t, "debug(1)\ndebug(value: 2)\ndebug(3)")
	a.check(t, "app.tup:3:1: CGEN_UNSUPPORTED:", "-c")
	noBodyFile(t, stagedC(a.app))
}

func TestBodyEntryErasedLabel(t *testing.T) {
	for _, expr := range []string{"debug(value: 2)", "debug(0: 2)"} {
		t.Run(expr, func(t *testing.T) {
			p, m := loadCheckedMain(t, "main = fx() _ { debug(1)\n"+expr+" }")
			args := m.TopLevelItems[0].(*ast.FunctionDeclaration).Body.Body.Expression.(*ast.FunctionCall).Arguments
			args.Args = ast.NewArguments([]*ast.Argument{args.LabeledArgs.Args[0].Argument})
			args.LabeledArgs = nil
			if e, err := compiler.LowerPrimaryMain(p, m); err == nil || len(e.Steps) != 0 {
				t.Fatalf("accepted erased label: %+v %v", e, err)
			}
		})
	}
}

func TestBodyEntryExport(t *testing.T) {
	p, m := loadCheckedMain(t, "main: fx() _ { debug(2) }")
	if e, err := compiler.LowerPrimaryMain(p, m); err != nil || len(e.Steps) != 1 {
		t.Fatal(e, err)
	}
	m.TopLevelItems[0] = m.TopLevelItems[0].(*ast.ExportFunctionDeclaration).Function
	if e, err := compiler.LowerPrimaryMain(p, m); err == nil || len(e.Steps) != 0 {
		t.Fatal("accepted stripped export")
	}
}

func TestBodyEntryIntegrity(t *testing.T) {
	const src = `main = fx() _ {
 x = -42
 y = -42
 debug(x)
 debug(+9)
 debug(y)
}`
	for _, name := range []string{
		"absent", "sign", "inline sign", "callee", "definition", "use", "mutable", "initializer",
		"swap uses", "swap steps", "drop", "duplicate", "callee AST", "sign AST", "use AST", "definition AST",
		"signature and source", "sign and source", "callee and source", "use and source", "definition and source",
		"trivia", "punctuation", "nil assignment", "nil lhs", "nil definition", "nil unary", "nil literal",
		"nil call", "nil use", "nil terminal", "missing source", "negative offset", "stale call source", "unary span",
		"block span", "wrong inline sign", "callee moved to identical token", "bad signature",
		"generic binder", "bounded binder", "return selector", "export wrapper", "callee selector",
	} {
		t.Run(name, func(t *testing.T) {
			p, m := loadCheckedMain(t, src)
			fn := m.TopLevelItems[0].(*ast.FunctionDeclaration)
			var main *ir.Function
			for i, f := range p.Functions {
				if d, _ := p.Declarations.Find(f.Declaration); d.Name == "main" {
					main = &p.Functions[i]
				}
			}
			if main == nil || main.StraightLine == nil || main.StraightLine.Result != 5 {
				t.Fatal("missing checked main")
			}
			if entry, err := compiler.LowerPrimaryMain(p, m); err != nil || len(entry.Steps) != 3 {
				t.Fatal(entry, err)
			}
			ops := main.StraightLine.Operations
			stmts := fn.Body.Body.Statements
			bind := stmts[0].(*ast.Assignment)
			call := stmts[2].(*ast.FunctionCall)
			edit := func(text string, b byte) { fn.Source.Contents[strings.Index(src, text)] = b }
			switch name {
			case "generic binder":
				fn.LHS.ParameterTypes = ast.NewFunctionParameterTypes([]ast.FunctionParameterType{ast.NewIdentifier("t", nil, 0, 1)})
			case "bounded binder":
				fn.LHS.BoundedTypeParameter = &ast.BoundedTypeParameter{Name: ast.NewIdentifier("t", nil, 0, 1), Contract: ast.NewTypeIdentifier("C", nil, 0, 1)}
			case "return selector", "callee selector":
				selector := ast.NewTypeReference(nil, ast.NewTypeIdentifier("Int", nil, 0, 3), nil, 0, 3)
				types := ast.NewFunctionParameterTypes([]ast.FunctionParameterType{selector})
				if name == "return selector" {
					fn.LHS.ParameterTypes = types
				} else {
					call.ParameterTypes = types
				}
			case "export wrapper":
				m.TopLevelItems[0] = ast.NewExportFunctionDeclaration(fn)
			case "block span":
				fn.Body.StartOffset++
			case "wrong inline sign":
				stmts[3].(*ast.FunctionCall).Arguments.Args.Args[0].Expr.(*ast.UnaryExpression).Operator = ast.OpNegSign
			case "callee moved to identical token":
				call.Function = stmts[3].(*ast.FunctionCall).Function
			case "bad signature":
				fn.Type.ReturnType = bind.Right
			case "trivia":
				edit(" x =", '	')
			case "punctuation":
				edit("= -42", ':')
			case "nil assignment":
				stmts[0] = (*ast.Assignment)(nil)
			case "nil lhs":
				bind.Left = (*ast.OrdinalAssignmentLHS)(nil)
			case "nil definition":
				bind.Left.(*ast.OrdinalAssignmentLHS).Identifiers[0] = nil
			case "nil unary":
				bind.Right = (*ast.UnaryExpression)(nil)
			case "nil literal":
				bind.Right.(*ast.UnaryExpression).Expression = (*ast.IntegerLiteral)(nil)
			case "nil call":
				stmts[2] = (*ast.FunctionCall)(nil)
			case "nil use":
				call.Arguments.Args.Args[0].Expr = (*ast.FunctionIdentifier)(nil)
			case "nil terminal":
				fn.Body.Body.Expression = (*ast.FunctionCall)(nil)
			case "missing source":
				call.Function.(*ast.FunctionIdentifier).Source = nil
			case "negative offset":
				call.Function.(*ast.FunctionIdentifier).StartOffset = -1
			case "stale call source":
				other := *call.Source
				other.Contents = slices.Clone(other.Contents)
				other.Contents[call.StartOffset] = 'a'
				call.Source = &other
			case "unary span":
				bind.Right.(*ast.UnaryExpression).Length--
			case "signature and source":
				edit("x()", 'n')
				fn.Type.HasSideEffects = false
			case "sign and source":
				edit("-42", '+')
				bind.Right.(*ast.UnaryExpression).Operator = ast.OpPosSign
			case "callee and source":
				edit("debug", 's')
				call.Function.(*ast.FunctionIdentifier).Name = "sebug"
			case "use and source":
				edit("x)", 'y')
				call.Arguments.Args.Args[0].Expr.(*ast.FunctionIdentifier).Name = "y"
			case "definition and source":
				edit("x =", 'z')
				bind.Left.(*ast.OrdinalAssignmentLHS).Identifiers[0].Name = "z"
			case "absent":
				main.StraightLine = nil
			case "sign":
				edit("-42", '+')
			case "inline sign":
				edit("+9", '-')
			case "callee":
				edit("debug", 's')
			case "definition":
				edit("x =", 'y')
			case "use":
				edit("x)", 'y')
			case "mutable":
				bind.Mut = true
			case "initializer":
				edit("42", '5')
				bind.Right.(*ast.UnaryExpression).Expression.(*ast.IntegerLiteral).Value = "52"
			case "swap uses":
				ops[2].Uses[0].Definition, ops[4].Uses[0].Definition = 2, 1
			case "swap steps":
				ops[2], ops[3] = ops[3], ops[2]
			case "drop":
				main.StraightLine.Operations = append(ops[:3], ops[4])
				main.StraightLine.Result--
			case "duplicate":
				ops[3] = ops[2]
			case "callee AST":
				call.Function.(*ast.FunctionIdentifier).StartOffset++
			case "sign AST":
				bind.Right.(*ast.UnaryExpression).Operator = ast.OpPosSign
			case "use AST":
				call.Arguments.Args.Args[0].Expr.(*ast.FunctionIdentifier).StartOffset++
			case "definition AST":
				bind.Left.(*ast.OrdinalAssignmentLHS).Identifiers[0].StartOffset++
			}
			if e, err := compiler.LowerPrimaryMain(p, m); err == nil || len(e.Steps) != 0 {
				t.Fatalf("accepted stale main: %+v %v", e, err)
			}
		})
	}
}

func TestBodyEntryMutable(t *testing.T) {
	a := newBodyApp(t, "debug(1)\nx = mut 7\ndebug(2)")
	a.check(t, "app.tup:3:1: CGEN_UNSUPPORTED:", "-c")
	noBodyFile(t, stagedC(a.app))
}
