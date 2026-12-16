package ir

import (
	"bytes"
	"fmt"

	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rowland/tuppence/tup/source"
)

func TestReviewShowsExitTypesAtSource(t *testing.T) {
	data, err := os.ReadFile("testdata/output/success/array_declared_guard.txt")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"if stop { return [1, 2, 3] }\n    # => return [3]Small", "return [4, 5]\n    # => return [2]Small"} {
		if !strings.Contains(string(data), want) {
			t.Errorf("missing %q", want)
		}
	}
}

func TestReviewValueFlow(t *testing.T) {
	for name, fragments := range map[string][]string{
		"success/array_apply_chain":       {"step 1: keep[Small]([]Small)", "step 2: keep[Small](step 1)", "inspect(step 2)"},
		"success/array_call_mut_snapshot": {"inspect([2]Small from line 9)", "inspect([2]Small from line 11)", "return [2]Small; value from line 9"},
		"error/array_declared_ambiguous":  {"{ [1] }\n# => main.tup:9:37: error[ARRAY_RESULT_AMBIGUOUS]"},
	} {
		data, err := os.ReadFile("testdata/output/" + name + ".txt")
		if err != nil {
			t.Fatal(err)
		}
		for _, part := range fragments {
			if !strings.Contains(string(data), part) {
				t.Errorf("%s: missing %q", name, part)
			}
		}
	}
}

func checkFixtureText(t *testing.T, path, got string) {
	t.Helper()
	if os.Getenv("UPDATE_IR_GOLDEN") == "1" {
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(got), 0644); err != nil {
			t.Fatal(err)
		}
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) == got {
		return
	}
	want, actual := strings.Split(string(data), "\n"), strings.Split(got, "\n")
	for i := 0; i < max(len(want), len(actual)); i++ {
		line := func(lines []string) string {
			if i >= len(lines) {
				return "<end>"
			}
			return lines[i]
		}
		if i >= len(want) || i >= len(actual) || want[i] != actual[i] {
			t.Fatalf("golden mismatch %s:%d\n- %.200s\n+ %.200s", path, i+1, line(want), line(actual))
		}
	}
}

// Keep reviews independent of the debug dump and its allocation order.
// Only source text comes from the fixture; all annotations come from checked IR.
type reviewFile struct {
	IndexedProgram
	data  []byte
	file  FileID
	notes map[int][]string
}

func fixtureReview(p IndexedProgram, sources map[FileID]*source.Source, report DiagnosticReport) string {
	var out strings.Builder
	for _, file := range p.SourceFiles {
		src := sources[file.ID]
		if src == nil {
			continue
		}
		r := reviewFile{p, src.Contents, file.ID, map[int][]string{}}
		if len(sources) > 1 {
			fmt.Fprintf(&out, "# %s\n", file.Path)
		}
		if len(report.Diagnostics) == 0 {
			r.annotate()
		} else {
			for i, d := range report.Diagnostics {
				r.note(d.Origin.Primary, report.Formatted[i])
			}
		}
		for i, line := range strings.Split(strings.TrimSuffix(string(r.data), "\n"), "\n") {
			fmt.Fprintln(&out, strings.TrimRight(line, " \t\r"))
			indent := line[:len(line)-len(strings.TrimLeft(line, " \t"))]
			if strings.HasSuffix(strings.TrimSpace(line), "{") {
				indent += "    "
			}
			for _, note := range r.notes[i] {
				fmt.Fprintf(&out, "%s# => %s\n", indent, note)
			}
		}
		if len(sources) > 1 {
			out.WriteString("\n")
		}
	}
	return strings.TrimRight(out.String(), "\n") + "\n"
}

func (r reviewFile) line(pos uint32) int { return bytes.Count(r.data[:pos], []byte("\n")) }

func (r reviewFile) note(at Span, text string) {
	if at.File == r.file && text != "" {
		i := r.line(at.Start)
		r.notes[i] = append(r.notes[i], text)
	}
}

func (r reviewFile) typ(id TypeID) string { return r.typeName(id, map[TypeID]bool{}) }

func (r reviewFile) typeName(id TypeID, seen map[TypeID]bool) string {
	t, ok := r.Types.Find(id)
	if !ok {
		return "_"
	}
	if t.Kind == TypeTuple && t.DefaultConstructor.Valid() {
		for _, a := range r.Aliases {
			if a.Target == id {
				if d, ok := r.Declarations.Find(a.Declaration); ok && d.Origin.Primary.contains(t.Origin.Primary) {
					return d.Name
				}
			}
		}
	}
	if t.Name != "" {
		return t.Name
	}
	if seen[id] {
		return "…"
	}
	seen[id] = true
	defer delete(seen, id)
	switch t.Kind {
	case TypeArray, TypeNilable:
		elem := r.typeName(t.Element, seen)
		if e, _ := r.Types.Find(t.Element); e.Kind == TypeUnion {
			elem = "(" + elem + ")"
		}
		if t.Kind == TypeNilable {
			return "?" + elem
		}
		if t.FixedLength {
			return fmt.Sprintf("[%d]%s", t.Length, elem)
		}
		return "[]" + elem
	case TypeTuple, TypeUnion:
		var names []string
		for i, x := range t.Elements {
			name := r.typeName(x, seen)
			if i < len(t.ElementNames) && t.ElementNames[i] != "" {
				name = t.ElementNames[i] + ": " + name
			}
			names = append(names, name)
		}
		if t.Kind == TypeUnion {
			if t.ErrorPlaceholder {
				names = append(names, "error")
			}
			return strings.Join(names, " | ")
		}
		return "(" + strings.Join(names, ", ") + ")"
	case TypeProjectionTerm:
		for _, fn := range r.Functions {
			for _, field := range fn.FieldRequirements {
				if field.Result == id {
					return r.typeName(field.Receiver, seen) + "." + field.Name
				}
			}
		}
	case TypeAny:
		return "any"
	}
	return "_"
}

func (r reviewFile) types(ids []TypeID) string {
	names := []string{}
	for _, id := range ids {
		names = append(names, r.typ(id))
	}
	return strings.Join(names, ", ")
}

func (r reviewFile) ref(pos uint32) string { return fmt.Sprintf("value from line %d", r.line(pos)+1) }

func (r reviewFile) init(a *ArrayInit) string {
	if a == nil {
		return ""
	}
	if a.Fill {
		return fmt.Sprintf("; fill %d from one evaluation", a.Length)
	}
	if g := a.Generator; g != nil {
		if len(g.Body) == 0 {
			return "; reserve only, length 0"
		}
		return "; generate per index"
	}
	var ops []string
	for _, e := range a.Elements {
		for _, step := range e.Computation {
			if step.Operator != "" {
				ops = append(ops, step.Operator)
			}
		}
	}
	if len(ops) > 0 {
		return "; compute " + strings.Join(ops, ", ")
	}
	var kinds []string
	for _, e := range a.Elements {
		kinds = append(kinds, r.typ(e.Type))
	}
	if len(kinds) > 1 {
		for _, k := range kinds[1:] {
			if k != kinds[0] {
				return "; elements: " + strings.Join(kinds, ", ")
			}
		}
	}
	return ""
}

func (r reviewFile) requirement(at Span, req OperationRequirement) {
	result := r.typ(req.Result)
	if req.Fallible {
		result = "!" + result
	}
	r.note(at, "requires "+req.Name+"("+r.types(req.Parameters)+") "+result)
}

func (r reviewFile) annotate() {
	for _, d := range r.Declarations {
		if d.Exported {
			if d.IntegerLiteral != nil {
				r.note(d.Origin.Primary, "exported integer literal")
			}
			if d.StringLiteral != nil {
				r.note(d.Origin.Primary, "exported string literal")
			}
		}
	}
	for _, a := range r.ImportAliases {
		if a.Source == ImportAliasSourceSelective {
			text := a.LocalName + " refers to " + a.ImportPath + "." + a.ExportName
			if len(a.Overloads) > 0 {
				text += fmt.Sprintf(" (%d overloads)", len(a.Overloads))
			}
			r.note(a.Origin.Primary, text)
		}
	}
	for _, t := range r.Types {
		if t.Template != nil {
			for _, req := range t.Template.Requirements {
				r.requirement(t.Origin.Primary, req)
			}
		}
	}
	for _, a := range r.Aliases {
		d, _ := r.Declarations.Find(a.Declaration)
		t, _ := r.Types.Find(a.Target)
		if t.Kind == TypeUnion {
			r.note(d.Origin.Primary, "alternatives: "+r.typ(a.Target))
		}
		if (t.Kind == TypeTuple || t.Name != "") && r.typ(a.Target) != d.Name {
			r.note(d.Origin.Primary, "type: "+r.typ(a.Target))
		}
	}
	returns := map[ExprID]bool{}
	producers := map[ExprID]uint32{}
	nested := map[ExprID]string{}
	for _, c := range r.Calls {
		if c.Origin.Primary.File == r.file {
			for _, a := range c.Arguments {
				if a.FromCall.Valid() {
					nested[a.FromCall] = fmt.Sprintf("step %d", len(nested)+1)
				}
			}
		}
	}

	for _, fn := range r.Functions {
		at := fn.Origin.Primary
		if at.File != r.file || fn.Storage.Valid() || fn.GeneratedConstructor {
			continue
		}
		header, _, _ := strings.Cut(string(r.data[at.Start:at.End]), "{")
		resultType, _ := r.Types.Find(fn.Result)
		if fn.Generic && len(fn.Requirements) == 0 && len(r.Calls) == 0 {
			var args []TypeID
			for _, arg := range fn.Parameters {
				args = append(args, arg.Type)
			}
			r.note(at, "["+strings.Join(fn.GenericParameters, ", ")+"] ("+r.types(args)+") -> "+r.typ(fn.Result))
		} else if fn.ResultPending {
			r.note(at, "result pending")
		} else if fn.Result.Valid() && (strings.HasSuffix(strings.TrimSpace(header), "_") || fn.DeclaredArrayUnion || fn.ArrayTail.Valid() || resultType.ErrorPlaceholder) {
			r.note(at, "result: "+r.typ(fn.Result))
		}
		for _, req := range fn.Requirements {
			r.requirement(at, req)
		}
		for _, edge := range fn.OpenCalls {
			kind := "requires "
			if edge.Callee.Valid() {
				kind = "helper "
			}
			r.note(edge.Origin.Primary, kind+edge.Name+"("+r.types(edge.Arguments)+") -> "+r.typ(edge.Result))
		}
		for _, v := range fn.ArrayLocals {
			if !v.Producer.Valid() {
				r.note(v.site(), fmt.Sprintf("line %d: construct %s%s", r.line(v.site().Start)+1, r.typ(v.Type), r.init(&v.Init)))
			} else {
				producers[v.Producer] = v.site().Start
			}
		}
		for _, x := range fn.ArrayTransfers {
			r.note(x.Site, "capture "+r.ref(x.Source))
		}
		for _, g := range fn.ArrayGuards {
			if g.Call.Valid() {
				returns[g.Call] = true
				continue
			}
			extra := r.init(g.Init)
			if g.Local != 0 {
				extra = "; " + r.ref(g.Local)
			}
			r.note(g.Value, "return "+r.typ(g.Type)+extra)
		}
		tail := "return " + r.typ(fn.arrayTailType())
		switch {
		case fn.BodyArray != nil:
			site := fn.BodyArray.Origin.Primary
			if site.Start < at.Start || r.line(site.Start) < r.endLine(at) {
				site.Start = r.tailPos(at)
			}
			r.note(site, tail+r.init(fn.BodyArray))
		case fn.ReturnedArray != 0, fn.ArrayTailParameter != "":
			site := at
			site.Start = r.tailPos(at)
			if fn.ReturnedArray != 0 {
				tail += "; " + r.ref(fn.ReturnedArray)
			}
			r.note(site, tail)
		case fn.ArrayReturn != nil:
			returns[fn.ArrayReturn.Call] = true
		}
	}
	for _, c := range r.Calls {
		if c.Origin.Primary.File != r.file {
			continue
		}
		var args []string
		for _, a := range c.Arguments {
			text := r.typ(a.Type)
			if a.FromCall.Valid() {
				text = nested[a.FromCall]
			} else if a.Array != nil && a.Array.Local != 0 {
				text += " from line " + fmt.Sprint(r.line(a.Array.Local)+1)
			}
			if a.Name != "" {
				text = a.Name + ": " + text
			}
			args = append(args, text)
		}
		name := c.Name
		if c.Qualifier != "" {
			name = c.Qualifier + "." + name
		}
		result := r.FindCallCandidatesWithResolution(c)
		for _, b := range result.GenericBindings {
			if !b.Deferred && len(b.TypeArguments) > 0 {
				name += "[" + r.types(b.TypeArguments) + "]"
			}
		}
		text := name + "(" + strings.Join(args, ", ") + ")"
		if id, ok := r.arrayCallResult(c); ok {
			text += " -> " + r.typ(id)
		} else if len(result.Functions) == 1 {
			if fn, ok := r.Functions.Find(result.Functions[0]); ok && fn.Result.Valid() && !fn.Generic {
				text += " -> " + r.typ(fn.Result)
			}
		}
		if returns[c.ID] {
			text = "return " + text
		}
		if step := nested[c.ID]; step != "" {
			text = step + ": " + text
		}
		if pos, ok := producers[c.ID]; ok {
			text = fmt.Sprintf("line %d: %s", r.line(pos)+1, text)
		}
		r.note(c.Origin.Primary, text)
	}
}

// Local-return IR retains the definition rather than the use span. Place
// its evidence at the last expression, not at the initial binding.
func (r reviewFile) tailPos(at Span) uint32 {
	body := bytes.TrimRight(r.data[at.Start:at.End], " \t\r\n}")
	if len(body) == 0 {
		return at.Start
	}
	return at.Start + uint32(len(body)-1)
}

func (r reviewFile) endLine(at Span) int { return r.line(r.tailPos(at)) }
