package parse

import (
	"reflect"
	"strings"

	"github.com/rowland/tuppence/tup/ast"
	"github.com/rowland/tuppence/tup/source"
	"github.com/rowland/tuppence/tup/tok"
)

// multi_line_string_literal = "```" [ function_call_context ] eol { indented_line } indented_closing .

func (ctx *parserContext) MultiLineStringLiteral(tokens []tok.Token) (*ast.MultiLineStringLiteral, []tok.Token, error) {
	remainder := ctx.skipTrivia(tokens)
	t := ctx.peek(remainder)
	if t.Type != tok.TokMultiStrLit {
		return nil, tokens, ErrNoMatch
	}

	value := t.Value()
	header, body, err := ctx.splitMultiLineStringToken(value)
	if err != nil {
		return nil, remainder, err
	}

	var processor *ast.FunctionCallContext
	if header != "" {
		processor, err = ctx.parseFunctionCallContextText(header, t.File, t.Offset+3)
		if err != nil {
			return nil, remainder, err
		}
	}

	newlineIndex, newlineLength := ctx.firstEOL(value[3:])
	bodyOffset := t.Offset + int32(3+newlineIndex+newlineLength)
	contents, err := ctx.parseMultiLineStringContents(body, t.File, bodyOffset)
	if err != nil {
		return nil, remainder, err
	}

	return &ast.MultiLineStringLiteral{
		BaseNode: ast.BaseNode{
			Type:        ast.NodeMultiLineStringLiteral,
			Source:      t.File,
			StartOffset: t.Offset,
			Length:      t.Length,
		},
		Contents:  contents,
		Processor: processor,
	}, remainder[1:], nil
}

func (ctx *parserContext) splitMultiLineStringToken(value string) (header string, body string, err error) {
	if !strings.HasPrefix(value, "```") {
		return "", "", ErrNoMatch
	}

	// Split the token into:
	// - the optional processor header on the opening fence line
	// - the dedentable body contents
	// - the closing fence line, which is structural and not part of the value
	rest := value[3:]
	newlineIdx, newlineLen := ctx.firstEOL(rest)
	if newlineIdx < 0 {
		return "", "", ErrNoMatch
	}

	header = rest[:newlineIdx]
	bodyAndClosing := rest[newlineIdx+newlineLen:]

	lastNewlineIdx, lastNewlineLen := ctx.lastEOL(bodyAndClosing)
	if lastNewlineIdx < 0 {
		return "", "", ErrNoMatch
	}

	// Preserve the line ending immediately before the closing fence so
	// multiline strings behave like mainstream heredocs/triple-quoted strings.
	body = bodyAndClosing[:lastNewlineIdx+lastNewlineLen]
	closing := bodyAndClosing[lastNewlineIdx+lastNewlineLen:]
	closing = strings.TrimRight(closing, "\r\n")
	// Confirm that our first-EOL / last-EOL split really isolated the closing
	// fence line from the body content within this already-tokenized literal.
	if strings.TrimLeft(closing, " \t") != "```" {
		return "", "", ErrNoMatch
	}

	return header, body, nil
}

func (ctx *parserContext) parseFunctionCallContextText(text string, original *source.Source, offset int32) (*ast.FunctionCallContext, error) {
	src := source.NewSource([]byte(text), "function_call_context.tup")
	tokens, err := tok.Tokenize(src.Contents, src.Filename)
	if err != nil {
		return nil, err
	}
	// The header is an exact byte slice of the original source. Rebase its
	// tokens before parsing so nested expressions retain the same provenance.
	if original != nil {
		for i := range tokens {
			tokens[i].File = original
			tokens[i].Offset += offset
			if tokens[i].Invalid {
				tokens[i].ErrorOffset += offset
			}
		}
	}

	context, remainder, err := ctx.FunctionCallContext(tokens)
	if err != nil {
		return nil, err
	}

	remainder = ctx.skipTrivia(remainder)
	if ctx.peek(remainder).Type != tok.TokEOF {
		return nil, ctx.errorExpectingTokenType(tok.TokEOF, remainder)
	}

	return context, nil
}

func (ctx *parserContext) parseMultiLineStringContents(body string, original *source.Source, bodyOffset int32) (*ast.InterpolatedStringLiteral, error) {
	lines := ctx.splitLinesPreserveEndings(body)
	indent := ctx.firstNonEmptyLineIndent(lines)
	var builder strings.Builder
	var offsets []int32
	var lineOffset int32

	// Record each retained byte's original position, including UTF-8 and CRLF.
	for _, line := range lines {
		dedented := ctx.dedentSegment(line, indent)
		removed := len(line) - len(dedented)
		builder.WriteString(dedented)
		for i := range len(dedented) {
			offsets = append(offsets, bodyOffset+lineOffset+int32(removed+i))
		}
		lineOffset += int32(len(line))
	}

	content := builder.String()
	synthetic := source.NewSource([]byte(content), "multiline-interpolation.tup")
	// The synthetic tree is mutated during remapping. Never retain those nodes
	// in the enclosing expression's cache, including on panic.
	var parts []ast.InterpolatedStringPart
	parts, err := func() ([]ast.InterpolatedStringPart, error) {
		outer := ctx.expressions
		ctx.expressions = make(map[rangeKey]expressionResult)
		defer func() { ctx.expressions = outer }()
		return ctx.parseInterpolatedStringParts(synthetic, 0, content)
	}()
	if err != nil {
		ctx.remapMultilineError(err, synthetic, original, offsets, bodyOffset+int32(len(body)))
		return nil, err
	}

	result := &ast.InterpolatedStringLiteral{
		BaseNode: ast.BaseNode{
			Type: ast.NodeInterpolatedStringLiteral,
		},
		Parts: parts,
	}
	ctx.remapMultilineSyntax(result, synthetic, original, offsets, bodyOffset+int32(len(body)))
	return result, nil
}

func (ctx *parserContext) remapMultilineError(err error, synthetic, original *source.Source, offsets []int32, end int32) {
	e, ok := err.(*Error)
	if !ok {
		return
	}
	for _, sub := range e.SubErrors {
		ctx.remapMultilineError(sub, synthetic, original, offsets, end)
	}
	if e.source != synthetic || original == nil || e.offset < 0 || int(e.offset) > len(offsets) {
		return
	}
	offset := end
	if int(e.offset) < len(offsets) {
		offset = offsets[e.offset]
	}
	e.source, e.offset, e.Filename = original, offset, original.Filename
	e.Line, e.Column = original.Position(int(offset))
}

// Remap after parsing: tokens must continue to read the dedented bytes during
// parsing. Nested multiline strings first map to this synthetic source, so the
// outer walk composes the two mappings.
func (ctx *parserContext) remapMultilineSyntax(root any, synthetic, original *source.Source, offsets []int32, end int32) {
	baseType := reflect.TypeFor[ast.BaseNode]()
	astPackage := baseType.PkgPath()
	seen := map[any]bool{}
	var walk func(reflect.Value)
	walk = func(v reflect.Value) {
		switch v.Kind() {
		case reflect.Interface:
			if !v.IsNil() {
				walk(v.Elem())
			}
		case reflect.Pointer:
			if v.IsNil() || v.Type().Elem().Kind() != reflect.Struct || v.Type().Elem().PkgPath() != astPackage {
				return
			}
			if seen[v.Interface()] {
				return
			}
			seen[v.Interface()] = true
			walk(v.Elem())
		case reflect.Struct:
			if v.Type() == baseType {
				b := v.Addr().Interface().(*ast.BaseNode)
				if b.Source != synthetic {
					return
				}
				start, stop := int(b.StartOffset), int(b.StartOffset+b.Length)
				if start < 0 || stop < start || stop > len(offsets) {
					b.Source = nil
					return
				}
				mappedStart := end
				if start < len(offsets) {
					mappedStart = offsets[start]
				}
				mappedEnd := mappedStart
				if stop > start {
					mappedEnd = offsets[stop-1] + 1
				}
				b.Source, b.StartOffset, b.Length = original, mappedStart, mappedEnd-mappedStart
				return
			}
			if v.Type().PkgPath() == astPackage {
				for i := range v.NumField() {
					if v.Type().Field(i).IsExported() {
						walk(v.Field(i))
					}
				}
			}
		case reflect.Slice, reflect.Array:
			for i := range v.Len() {
				walk(v.Index(i))
			}
		case reflect.Map:
			iter := v.MapRange()
			for iter.Next() {
				walk(iter.Value())
			}
		}
	}
	walk(reflect.ValueOf(root))
}

func (ctx *parserContext) splitLinesPreserveEndings(body string) []string {
	if body == "" {
		return []string{}
	}

	// SplitAfter keeps '\n' attached to each segment, which lets us preserve
	// LF and CRLF exactly while still dedenting line-by-line. The empty-body
	// special case avoids treating "" as a single fake line segment.
	return strings.SplitAfter(body, "\n")
}

func (ctx *parserContext) firstNonEmptyLineIndent(lines []string) string {
	for _, line := range lines {
		if strings.TrimSpace(line) == "" {
			continue
		}
		return ctx.leadingWhitespace(line)
	}
	return ""
}

func (ctx *parserContext) leadingWhitespace(line string) string {
	i := 0
	for i < len(line) && (line[i] == ' ' || line[i] == '\t') {
		i++
	}
	return line[:i]
}

func (ctx *parserContext) dedentSegment(line, indent string) string {
	if strings.TrimSpace(line) == "" {
		return strings.TrimLeft(line, " \t")
	}
	if indent != "" && strings.HasPrefix(line, indent) {
		return line[len(indent):]
	}
	return line
}

func (ctx *parserContext) firstEOL(s string) (index int, length int) {
	for i := 0; i < len(s); i++ {
		if s[i] == '\n' {
			if i > 0 && s[i-1] == '\r' {
				return i - 1, 2
			}
			return i, 1
		}
	}
	return -1, 0
}

func (ctx *parserContext) lastEOL(s string) (index int, length int) {
	for i := len(s) - 1; i >= 0; i-- {
		if s[i] == '\n' {
			if i > 0 && s[i-1] == '\r' {
				return i - 1, 2
			}
			return i, 1
		}
	}
	return -1, 0
}

func MultiLineStringLiteral(tokens []tok.Token) (*ast.MultiLineStringLiteral, []tok.Token, error) {
	return (&parserContext{}).MultiLineStringLiteral(tokens)
}

func splitMultiLineStringToken(value string) (header string, body string, err error) {
	return (&parserContext{}).splitMultiLineStringToken(value)
}

func parseFunctionCallContextText(text string, original *source.Source, offset int32) (*ast.FunctionCallContext, error) {
	return (&parserContext{}).parseFunctionCallContextText(text, original, offset)
}

func parseMultiLineStringContents(body string, original *source.Source, bodyOffset int32) (*ast.InterpolatedStringLiteral, error) {
	return (&parserContext{}).parseMultiLineStringContents(body, original, bodyOffset)
}

func remapMultilineError(err error, synthetic, original *source.Source, offsets []int32, end int32) {
	(&parserContext{}).remapMultilineError(err, synthetic, original, offsets, end)
}

func remapMultilineSyntax(root any, synthetic, original *source.Source, offsets []int32, end int32) {
	(&parserContext{}).remapMultilineSyntax(root, synthetic, original, offsets, end)
}

func splitLinesPreserveEndings(body string) []string {
	return (&parserContext{}).splitLinesPreserveEndings(body)
}

func firstNonEmptyLineIndent(lines []string) string {
	return (&parserContext{}).firstNonEmptyLineIndent(lines)
}

func leadingWhitespace(line string) string { return (&parserContext{}).leadingWhitespace(line) }

func dedentSegment(line, indent string) string { return (&parserContext{}).dedentSegment(line, indent) }

func firstEOL(s string) (index int, length int) { return (&parserContext{}).firstEOL(s) }

func lastEOL(s string) (index int, length int) { return (&parserContext{}).lastEOL(s) }
