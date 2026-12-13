package ast

import (
	"sort"
	"strings"
)

// typeof_expression = "typeof" "(" expression ")" .

type TypeofExpression struct {
	BaseNode
	Expression Expression // The expression to get the type of
}

func NewTypeofExpression(expression Expression) *TypeofExpression {
	return &TypeofExpression{
		BaseNode:   BaseNode{Type: NodeTypeofExpression},
		Expression: expression,
	}
}

func (t *TypeofExpression) String() string {
	return "typeof(" + t.Expression.String() + ")"
}

// import_expression = "import" "(" string_literal ")" .

type ImportExpression struct {
	BaseNode
	Path *StringLiteral
}

func NewImportExpression(path *StringLiteral) *ImportExpression {
	return &ImportExpression{
		BaseNode: BaseNode{Type: NodeImportExpression},
		Path:     path,
	}
}

func (i *ImportExpression) String() string {
	return "import(" + i.Path.String() + ")"
}

// return_expression = "return" [ expression ] .

type ReturnExpression struct {
	BaseNode
	Expression Expression // Optional expression (may be nil)
}

func NewReturnExpression(expression Expression) *ReturnExpression {
	return &ReturnExpression{
		BaseNode:   BaseNode{Type: NodeReturnExpression},
		Expression: expression,
	}
}

func (r *ReturnExpression) String() string {
	if r.Expression != nil {
		return "return " + r.Expression.String()
	}
	return "return"
}

// break_expression = "break" [ expression ] .

type BreakExpression struct {
	BaseNode
	Expression Expression // Optional expression (may be nil)
}

func NewBreakExpression(expression Expression) *BreakExpression {
	return &BreakExpression{
		BaseNode:   BaseNode{Type: NodeBreakExpression},
		Expression: expression,
	}
}

func (b *BreakExpression) String() string {
	if b.Expression != nil {
		return "break " + b.Expression.String()
	}
	return "break"
}

// continue_expression = "continue" [ expression ] .

type ContinueExpression struct {
	BaseNode
	Expression Expression // Optional expression (may be nil)
}

func NewContinueExpression(expression Expression) *ContinueExpression {
	return &ContinueExpression{
		BaseNode:   BaseNode{Type: NodeContinueExpression},
		Expression: expression,
	}
}

func (c *ContinueExpression) String() string {
	if c.Expression != nil {
		return "continue " + c.Expression.String()
	}
	return "continue"
}

// try_expression = "try" expression .

type TryExpression struct {
	BaseNode
	Expression Expression
}

func NewTryExpression(expression Expression) *TryExpression {
	return &TryExpression{
		BaseNode: BaseNode{Type: NodeTryExpression},

		Expression: expression,
	}
}

func (t *TryExpression) String() string {
	if t.Expression != nil {
		return "try " + t.Expression.String()
	}
	return "try"
}

// meta_expression = "$" labeled_tuple .

// MetaExpression represents a compile-time meta expression (e.g., $(key: value))
type MetaExpression struct {
	BaseNode
	KeyValues map[string]Node // The key-value pairs
}

func NewMetaExpression(keyValues map[string]Node) *MetaExpression {
	return &MetaExpression{
		BaseNode:  BaseNode{Type: NodeMetaExpression},
		KeyValues: keyValues,
	}
}

func (m *MetaExpression) String() string {
	var builder strings.Builder
	builder.WriteString("$(")

	keys := make([]string, 0, len(m.KeyValues))
	for key := range m.KeyValues {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for i, key := range keys {
		if i > 0 {
			builder.WriteString(", ")
		}
		builder.WriteString(key)
		builder.WriteString(": ")
		builder.WriteString(m.KeyValues[key].String())
	}

	builder.WriteString(")")
	return builder.String()
}

// constant = literal
//          | scoped_identifier .

type ConstantValue interface {
	Node
	constantValueNode()
}

func (n *FloatLiteral) constantValueNode()              {}
func (n *IntegerLiteral) constantValueNode()            {}
func (n *BooleanLiteral) constantValueNode()            {}
func (n *StringLiteral) constantValueNode()             {}
func (n *InterpolatedStringLiteral) constantValueNode() {}
func (n *RawStringLiteral) constantValueNode()          {}
func (n *MultiLineStringLiteral) constantValueNode()    {}
func (n *TupleLiteral) constantValueNode()              {}
func (n *ArrayLiteral) constantValueNode()              {}
func (n *SymbolLiteral) constantValueNode()             {}
func (n *RuneLiteral) constantValueNode()               {}
func (n *ScopedIdentifier) constantValueNode()          {}

// Constant represents a constant value reference (e.g., module-level constants)
type Constant struct {
	BaseNode
	Value ConstantValue
}

func NewConstant(value ConstantValue) *Constant {
	return &Constant{
		BaseNode: BaseNode{Type: NodeConstant},
		Value:    value,
	}
}

func (c *Constant) String() string {
	return c.Value.String()
}
