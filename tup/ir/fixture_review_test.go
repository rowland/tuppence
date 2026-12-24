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

func TestRestOverlapEvidence(t *testing.T) {
	for _, name := range []string{"alone", "export"} {
		data, err := os.ReadFile("testdata/output/success/rest_overlap_" + name + ".txt")
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range []string{"pick() -> Int; rest args: 0", "pick(Int) -> Int; rest args: 1", "pick(Int, Int) -> Int; rest args: 2"} {
			if !strings.Contains(string(data), "# => "+want) {
				t.Errorf("%s: missing %q", name, want)
			}
		}
	}
}

func TestFixtureSemanticEvidence(t *testing.T) {
	for name, parts := range map[string][]string{
		"bound_helper_default":   {"helper width(t) -> Int; default: radix"},
		"bound_projection":       {"requires field t.item.id -> u"},
		"tuple_integer_template": {"logical order: (7, 0b1_001, 0xFF)"},
		"tuple_nested_result":    {"return ((1, 2), 3) -> ((Int, Int), Int)"},
		"tuple_recursive":        {"Tree[Word]: item: Box[Word], children: []Tree[Word]"},
		"tuple_nested_type":      {"Frame: point: (Word, Word), size: Word"},
		"call_order":             {"pick(1: Tag, 0: Count) -> Count; slots: y, x"},
		"call_defaults":          {"select(Int) -> Int; default: step"},
		"call_curry":             {"partial pick(Count, *)"},
		"literal_float":          {"return [](Half | Float); elements: Float"},
		"literal_rows":           {"return [][]Int; row lengths: 0, 2, 1"},
		"truth_dispatch":         {"Ready: always true", "Alias: always false", "Failure: always false", "Maybe: test active member", "Always: always true", "Never: always false"},
		"truth_predicate":        {"Conditional: true?(Conditional)"},
		"index_keys":             {"f[t: Key](Word) -> Word", "f[0](Word) -> Word"},
		"selector_specialize":    {"deferred selector pick[t](t)", "use[Word](Word)"},
		"storage_order":          {"internal.eq?(b: F16, a: F16) -> BOOL", "internal.eq?(a: F16, b: F16) -> BOOL"},
		"export_forward":         {"Alias() -> Unit"},
	} {
		data, err := os.ReadFile("testdata/output/success/gap_" + name + ".txt")
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range parts {
			if !strings.Contains(string(data), "# => "+p) {
				t.Errorf("%s: missing %q", name, p)
			}
		}
	}
}

func TestReviewValueFlow(t *testing.T) {
	for name, fragments := range map[string][]string{
		"success/checked_choice":          {"if neg from line 10 -> Int"},
		"success/array_storage_rest":      {"if argument 3 stops: discard partial array; drop 2 rest entries"},
		"success/array_storage_arguments": {"if argument 5 stops: discard partial array; release temporaries 3, 1"},
		"success/array_storage_nested":    {"if [1][2] stops after 2 stores: drop prefixes 2, 2, 1; release locals: 9"},
		"success/array_storage_failure":   {"on failure: discard partial array, then release 9, 8", "on failure: discard partial array, then release 12, 9, 8", "on failure: discard partial array, then release 14, 12, 9, 8", "on failure: discard partial array, then release 18, 9, 8"},
		"success/array_storage_exit":      {"release locals: 11, 7", "release locals: 15, 7", "fallthrough releases: 9", "release locals: 15"},
		"success/array_storage_parameter": {"return []Small; value from line 6", "keep parameter xs; release locals: 6"},
		"success/array_storage_guard":     {"indexed stores; drop completed prefix on failure; if taken at line 7", "ordered stores; drop completed prefix on failure; if taken at line 9", "ordered stores; drop completed prefix on failure; if taken at line 15", "return []String; value from line 8"},
		"success/array_storage_snapshot":  {"generate per index; indexed stores; drop completed prefix", "construct []String; ordered stores", "capture value from line 10", "return []String; value from line 7"},
		"success/array_storage_values":    {"bulk scalar data", "ordered stores; drop completed prefix", "fill 4 from one evaluation; repeat", "literal byte data", "empty; no stores"},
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
	if a := t.Application; a != nil {
		return r.typ(a.Base) + "[" + r.types(a.Arguments) + "]"
	}
	if t.Kind == TypeTuple && t.DefaultConstructor.Valid() {
		for _, a := range r.Aliases {
			if a.Target == id {
				if d, ok := r.Declarations.Find(a.Declaration); ok && d.Origin.Primary.contains(t.Origin.Primary) {
					if d.Origin.Primary.File != r.file {
						if src, ok := r.SourceFiles.Find(d.Origin.Primary.File); ok {
							return strings.TrimSuffix(src.Path, ".tup") + "." + d.Name
						}
					}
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
	case TypeCallable:
		var args []string
		for _, a := range t.Callable.Parameters {
			args = append(args, r.typeName(a.Type, seen))
		}
		kind := "fn"
		if t.Callable.Effect == Effectful {
			kind = "fx"
		}
		return kind + "(" + strings.Join(args, ", ") + ") " + r.typeName(t.Callable.Result, seen)
	case TypeImplicitNil:
		return "Nil"
	case TypeOpenError:
		return "error"
	case TypeArray:
		elem := r.typeName(t.Element, seen)
		if e, _ := r.Types.Find(t.Element); e.Kind == TypeUnion {
			elem = "(" + elem + ")"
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
			if len(names) == 1 {
				return "union(" + names[0] + ")"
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

func (r reviewFile) init(a *ArrayInit, id TypeID) string {
	if a == nil {
		return ""
	}
	if a.Fill {
		return fmt.Sprintf("; fill %d from one evaluation", a.Length)
	}
	if s := a.Shift; s != nil {
		left := "inline array"
		if s.Source.Local != 0 {
			left = fmt.Sprintf("line %d", r.line(s.Source.Local)+1)
		}
		kind := "built-in"
		if s.Callee.Valid() {
			kind = "overloaded"
		}
		return fmt.Sprintf("; %s %s(%s, %s: %s)", kind, s.Operator, left, s.Parameter, r.typ(s.Element))
	}
	if g := a.Generator; g != nil {
		if len(g.Body) == 0 {
			return "; reserve only, length 0"
		}
		return "; generate per index"
	}
	var rows []string
	for _, e := range a.Elements {
		if e.Nested != nil {
			rows = append(rows, fmt.Sprint(e.Nested.Length))
		}
	}
	if len(rows) > 0 && len(rows) == len(a.Elements) {
		return "; row lengths: " + strings.Join(rows, ", ")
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
	array, _ := r.Types.Find(id)
	element, _ := r.Types.Find(array.Element)
	if element.Kind == TypeUnion && len(kinds) > 0 {
		return "; elements: " + strings.Join(kinds, ", ")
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
	args := make([]string, len(req.Parameters))
	for i, id := range req.Parameters {
		if id.Valid() {
			args[i] = r.typ(id)
		} else {
			args[i] = operationIntegerText(req.argument(i))
		}
	}
	r.note(at, "requires "+req.Name+"("+strings.Join(args, ", ")+") "+result)
}

func (r reviewFile) reviewSwitch(s *CheckedSwitch) {
	target, _ := r.Functions.Find(s.Equal)
	d, _ := r.Declarations.Find(target.Declaration)
	r.note(s.Origin, fmt.Sprintf("switch via %s, cases: %d, else -> %s", d.Name, len(s.Cases), r.typ(s.Result)))
	region := func(v CheckedRegion) {
		if v.Switch != nil {
			r.reviewSwitch(v.Switch)
			return
		}
		for _, op := range v.Operations {
			if op.Sizeof != 0 {
				r.note(op.Origin, "layout of parameter "+op.Uses[0].Name)
			}
		}
	}
	region(s.Subject)
	for _, arm := range s.Cases {
		var keys []string
		for _, key := range arm.Keys {
			keys = append(keys, key.Operations[0].Integer.IntegerLiteral.Text)
		}
		r.note(arm.Keys[0].Origin, "case "+strings.Join(keys, ", ")+" -> "+r.typ(s.Result))
		region(arm.Body)
	}
	if s.Else != nil {
		region(*s.Else)
	}
}

func (r reviewFile) annotate() {
	r.reviewTruth()
	r.reviewIntrinsics()
	for _, d := range r.Declarations {
		if v := d.IntegerTuple; v != nil {
			var values []string
			for _, src := range v.LogicalSlots {
				values = append(values, v.SourceMembers[src].Literal.Text)
			}
			r.note(d.Origin.Primary, "logical order: ("+strings.Join(values, ", ")+")")
		}
		if d.Exported {
			if c := d.EmptyConstructor; c != nil {
				r.note(d.Origin.Primary, c.Name+"() -> "+r.typ(c.Result))
			}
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
			if len(a.Overloads) > 1 {
				text += fmt.Sprintf(" (%d overloads)", len(a.Overloads))
			}
			r.note(a.Origin.Primary, text)
		}
	}
	for _, t := range r.Types {
		if t.Kind == TypeTuple && len(t.Elements) > 0 && (t.Application != nil || t.DefaultConstructor.Valid() && !strings.HasPrefix(r.typ(t.ID), "(")) {
			var fields []string
			for i, id := range t.Elements {
				field := r.typ(id)
				if i < len(t.ElementNames) && t.ElementNames[i] != "" {
					field = t.ElementNames[i] + ": " + field
				}
				if i < len(t.ElementDefaults) {
					if d, ok := r.Defaults.Find(t.ElementDefaults[i]); ok {
						if expr, ok := r.Expressions.Find(d.Expression); ok && expr.Literal.Valid() {
							field += " = " + expr.LiteralText
						}
					}
				}
				fields = append(fields, field)
			}
			r.note(t.Origin.Primary, r.typ(t.ID)+": "+strings.Join(fields, ", "))
		}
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
		if l := fn.loop; l != nil {
			r.note(l.Condition.Origin, fmt.Sprintf("checked loop: %d carried, result slot %d", len(l.Initial), l.Result))
		}
		if fn.selection != nil {
			r.reviewSwitch(fn.selection)
		}
		if b := fn.StraightLine; b != nil {
			for _, op := range b.Operations {
				if op.Choice != nil {
					def := b.Operations[op.Uses[0].Definition-1]
					r.note(op.Origin, fmt.Sprintf("if %s from line %d -> %s", def.Name, r.line(def.Definition.Start)+1, r.typ(op.Result)))
				}
			}
		}
		header, _, _ := strings.Cut(string(r.data[at.Start:at.End]), "{")
		resultType, _ := r.Types.Find(fn.Result)
		if ref, ok := r.Expressions.Find(fn.BodyReference); ok {
			if decl, ok := r.Declarations.Find(ref.Declaration); ok {
				if src, ok := r.SourceFiles.Find(decl.Origin.Primary.File); ok {
					r.note(ref.Origin.Primary, "refers to "+decl.Name+" in "+src.Path)
				}
			}
		}
		if fn.BodyTuple != nil {
			r.note(at, "return "+r.logicalTuple(fn.BodyTuple)+" -> "+r.typ(fn.Result))
		}
		for _, contract := range r.EffectiveGenericContracts(fn.ID) {
			for _, term := range contract.Terms {
				for _, i := range term.Fields {
					field := fn.FieldRequirements[i]
					path := r.typ(field.Receiver) + "." + field.Name
					if result := r.typ(field.Result); result != path {
						path += " -> " + result
					}
					r.note(at, "requires field "+path)
				}
			}
		}
		if fn.Generic && len(fn.Requirements) == 0 && len(r.Calls) == 0 {
			var args []TypeID
			for _, arg := range fn.Parameters {
				args = append(args, arg.Type)
			}
			r.note(at, "["+strings.Join(fn.GenericParameters, ", ")+"] ("+r.types(args)+") -> "+r.typ(fn.Result))
		} else if fn.ResultPending {
			r.note(at, "result pending")
		} else if fn.Result.Valid() && (strings.HasSuffix(strings.TrimSpace(header), "_") || fn.DeclaredArrayUnion || fn.ArrayTail.Valid() || r.Types.HasOpenError(resultType) || resultType.Kind == TypeUnion && (strings.Contains(header, "!") || strings.Contains(header, "| error"))) {
			r.note(at, "result: "+r.typ(fn.Result))
		}
		for _, req := range fn.Requirements {
			r.requirement(at, req)
		}
		for _, edge := range fn.OpenCalls {
			kind := "requires "
			if !edge.UFCS && !edge.Callee.Valid() && (edge.Name == "shl" || edge.Name == "shr") {
				kind = "array "
			}
			if edge.Callee.Valid() {
				kind = "helper "
			}
			if edge.Qualifier != "" {
				kind = "construct " + edge.Qualifier + "."
			}
			text := kind + edge.Name + "(" + r.types(edge.Arguments) + ") -> " + r.typ(edge.Result)
			if edge.IndexFallback {
				text += "; fallback on failed index"
			}
			if helper, ok := r.Functions.Find(edge.Callee); ok && len(edge.Arguments) < len(helper.Parameters) {
				var omitted []string
				for _, param := range helper.Parameters[len(edge.Arguments):] {
					if param.Default.Valid() {
						omitted = append(omitted, param.Name)
					}
				}
				if len(omitted) > 0 {
					text += "; default: " + strings.Join(omitted, ", ")
				}
			}
			r.note(edge.Origin.Primary, text)
		}
		if len(fn.ArrayLocals) > 0 && (len(fn.ArrayGuards) > 0 || fn.BodyArray != nil || fn.ReturnedArray != 0 || fn.ArrayReturn != nil) {
			r.reviewArrayExits(fn)
		}
		plans := make(map[Span]ArrayStoragePlan)
		if len(fn.ArrayLocals) > 0 {
			straight, _ := r.PlanArrayLocals(fn.ID)
			for _, a := range straight {
				plans[a.Site] = a
			}
			for _, g := range fn.ArrayGuards {
				taken, _ := r.PlanArrayGuard(fn.ID, g.Site, len(g.Blocks))
				for _, a := range taken {
					plans[a.Site] = a
				}
			}
		}
		for _, v := range fn.ArrayLocals {
			if !v.Producer.Valid() {
				text := fmt.Sprintf("line %d: construct %s%s", r.line(v.site().Start)+1, r.typ(v.Type), r.init(&v.Init, v.Type))
				if plan, ok := plans[v.site()]; ok {
					r.reviewNestedFailure(v.site(), plan)
					text += reviewArrayPlan(plan)
					if plan.Block.Valid() {
						text += fmt.Sprintf("; if taken at line %d", r.line(plan.Block.Start)+1)
					}
				}
				r.note(v.site(), text)
			} else {
				producers[v.Producer] = v.site().Start
			}
		}
		for _, x := range fn.ArrayTransfers {
			r.note(x.Site, "capture "+r.ref(x.Source))
		}
		for _, g := range fn.ArrayGuards {
			if len(g.Blocks) > 0 {
				for i, block := range g.Blocks {
					test := g.Condition
					if len(g.Blocks) > 1 {
						test = g.Condition.Operands[i]
					}
					r.note(block.Site, "guard: "+test.String())
					for _, b := range block.Bindings {
						if b.Source != b.RHS {
							r.note(b.RHS, b.Name+": "+r.ref(b.Source.Start))
						}
					}
				}
			} else if len(g.Condition.Operands) > 0 || g.Condition.Op == "true" || g.Condition.Op == "false" {
				r.note(g.Site, "guard: "+g.Condition.String())
			}
			if g.Call.Valid() {
				returns[g.Call] = true
				continue
			}
			extra := r.init(g.Init, g.Type)
			if g.Init != nil {
				if plan, ok := r.guardReturnPlan(fn.ID, g); ok {
					r.reviewNestedFailure(g.Value, plan)
				}
			}
			if len(g.Blocks) > 0 && g.Parameter != "" {
				extra += "; parameter " + g.Parameter
			}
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
			text := tail + r.init(fn.BodyArray, fn.arrayTailType())
			if plan, ok := r.PlanArrayReturn(fn.ID); ok {
				r.reviewNestedFailure(site, plan)
				text += reviewArrayPlan(plan)
			}
			r.note(site, text)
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
		if strings.HasPrefix(c.Qualifier, "$tuple_") {
			continue
		}
		var args []string
		for i, a := range c.Arguments {
			if i > 0 && a.Array != nil && a.Array.Init != nil {
				if _, failure, ok := r.argumentBuild(c, i); ok && (failure.RestPrefix != nil || len(failure.Release) > 0) {
					note := fmt.Sprintf("if argument %d stops: discard partial array", i+1)
					if pack := failure.RestPrefix; pack != nil {
						if pack.Count == 1 {
							note += "; drop 1 rest entry"
						} else {
							note += fmt.Sprintf("; drop %d rest entries", pack.Count)
						}
					}
					if len(failure.Release) > 0 {
						var positions []string
						for _, j := range failure.Release {
							positions = append(positions, fmt.Sprint(j+1))
						}
						note += "; release temporaries " + strings.Join(positions, ", ")
					}
					r.note(c.Origin.Primary, note)
				}
			}
			text := r.typ(a.Type)
			if cb := a.Callback; cb != nil {
				if cb.Function.Valid() {
					text = cb.Name + ": " + text
				} else if e := cb.Expression; e != nil {
					name := "closure"
					if cb.Name != "" {
						name = cb.Name
					}
					text = name + "[" + r.types(e.TypeArguments) + "] " + text + r.callbackBody(e)
				}
			}
			if a.Literal.Valid() {
				text = "literal"
			}
			if a.FromCall.Valid() {
				text = nested[a.FromCall]
			} else if a.Array != nil && a.Array.Local != 0 {
				text += " from line " + fmt.Sprint(r.line(a.Array.Local)+1)
			}
			if a.Ordinal != nil {
				text = fmt.Sprintf("%d: %s", *a.Ordinal, text)
			} else if a.Name != "" {
				text = a.Name + ": " + text
			}
			args = append(args, text)
		}
		name := callLabel(c)
		if callee := c.Indirect; callee != nil {
			text := "invoke parameter " + name + "(" + strings.Join(args, ", ") + ") -> " + r.typ(callee.Result)
			if step := nested[c.ID]; step != "" {
				text = step + ": " + text
			}
			r.note(c.Origin.Primary, text)
			continue
		}
		if idx := c.Indexed; idx != nil {
			key := idx.Key
			if idx.KeyArgument.Type.Valid() {
				key += ": " + r.typ(idx.KeyArgument.Type)
			}
			r.note(c.Origin.Primary, name+"["+key+"]("+strings.Join(args, ", ")+") -> "+r.typ(idx.Result))
			continue
		}
		if c.DeferredOwner.Valid() {
			name = "deferred selector " + name + "[" + r.types(c.SelectorTypes) + "]"
		}
		result := r.FindCallCandidatesWithResolution(c)
		for _, b := range result.GenericBindings {
			if !b.Deferred && len(b.TypeArguments) > 0 {
				name += "[" + r.types(b.TypeArguments) + "]"
			}
		}
		if c.Curry {
			args = append(args, "*")
			name = "partial " + name
		}
		text := name + "(" + strings.Join(args, ", ") + ")"
		if id, ok := r.arrayCallResult(c); ok && !c.Curry {
			text += " -> " + r.typ(id)
		} else if !c.Curry && len(result.Functions) == 1 {
			if fn, ok := r.Functions.Find(result.Functions[0]); ok && fn.Result.Valid() && !fn.Generic {
				text += " -> " + r.typ(fn.Result)
			}
		}
		if len(result.Functions) == 0 && !c.DeferredOwner.Valid() && !c.Callee.Valid() && result.OverloadAmbiguity == nil {
			text += "; no matching candidate"
		}
		if len(result.Functions) == 1 {
			text += r.callSlots(c, result.Functions[0])
			if r.visibleRest(c) {
				if fn, ok := r.Functions.Find(result.Functions[0]); ok && fn.Origin.Primary.File == r.file {
					if fn.GeneratedConstructor {
						text += "; generated constructor"
					} else {
						text += fmt.Sprintf("; overload on line %d", r.line(fn.Origin.Primary.Start)+1)
					}
				}
			} else if c.Name == "new" && c.Qualifier != "" {
				if fn, ok := r.Functions.Find(result.Functions[0]); ok && !fn.GeneratedConstructor && !fn.Storage.Valid() && fn.Origin.Primary.File == r.file {
					text += fmt.Sprintf("; overload on line %d", r.line(fn.Origin.Primary.Start)+1)
				}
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

// Show the whole truth comparison only in programs with an explicit truth
// policy, including ordinary types and aliases alongside annotated ones.
func (r reviewFile) reviewTruth() {
	enabled := false
	for _, t := range r.Types {
		if t.Origin.Primary.File == r.file && t.Truth != TruthDefault {
			enabled = true
			break
		}
	}
	if !enabled {
		return
	}
	for _, a := range r.Aliases {
		d, ok := r.Declarations.Find(a.Declaration)
		if !ok {
			continue
		}
		plan, ok := r.PlanTruthTest(a.Target)
		if !ok {
			continue
		}
		text := ""
		switch plan.Mode {
		case TruthTrue:
			text = "always true"
		case TruthFalse:
			text = "always false"
		case TruthPredicate:
			text = "true?(" + r.typ(a.Target) + ")"
		case TruthRuntime:
			text = "test active member"
		}
		if text != "" {
			r.note(d.Origin.Primary, d.Name+": "+text)
		}
	}
}

// Members retain evaluation order. LogicalSlots maps result positions back
// to source members, independently at each nesting level.
func (r reviewFile) logicalTuple(body *TupleBody) string {
	values := make([]string, len(body.Members))
	for slot := range values {
		i := slot
		if body.LogicalSlots != nil {
			i = int(body.LogicalSlots[slot])
		}
		if i < len(body.Nested) && body.Nested[i] != nil {
			values[slot] = r.logicalTuple(body.Nested[i])
			continue
		}
		if e, ok := r.Expressions.Find(body.Members[i]); ok {
			values[slot] = e.Name
			if e.Literal.Valid() {
				values[slot] = e.LiteralText
			}
		}
	}
	return "(" + strings.Join(values, ", ") + ")"
}

func (r reviewFile) callSlots(c CallExpr, id FunctionID) string {
	fn, ok := r.Functions.Find(id)
	if !ok {
		return ""
	}
	plan, ok := r.ResolveCallPlan(c, id)
	if !ok {
		return ""
	}
	slot := func(i int) string {
		if name := fn.Parameters[i].Name; name != "" {
			return name
		}
		return fmt.Sprint(i)
	}
	var slots, defaults, views []string
	reordered := false
	for i, a := range plan.Arguments {
		reordered = reordered || a.Parameter != i
		slots = append(slots, slot(a.Parameter))
		if a.Adaptation == AdaptFixedToSlice {
			views = append(views, slot(a.Parameter)+": "+r.typ(a.Source.Type)+" -> "+r.typ(a.ResolvedType))
		}
	}
	for _, d := range plan.Defaults {
		defaults = append(defaults, slot(d.Parameter))
	}
	text := ""
	if plan.Rest != nil {
		text = fmt.Sprintf("; rest %s: %d", slot(plan.Rest.Parameter), plan.Rest.Count)
	}
	if reordered {
		text += "; slots: " + strings.Join(slots, ", ")
	}
	if len(views) > 0 {
		text += "; slice " + strings.Join(views, ", ")
	}
	if len(defaults) > 0 {
		text += "; default: " + strings.Join(defaults, ", ")
	}
	return text
}

func (r reviewFile) reviewIntrinsics() {
	for _, call := range r.Intrinsics {
		fn, ok := r.Functions.Find(call.Owner)
		if !ok {
			continue
		}
		var args []string
		for i, k := range call.Signature.Inputs {
			if k.Valid() {
				arg := fn.Parameters[call.Operands[i]]
				args = append(args, arg.Name+": "+k.StorageName())
			}
		}
		r.note(call.Origin.Primary, "internal."+call.Signature.Name+"("+strings.Join(args, ", ")+") -> "+call.Signature.Result.StorageName())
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
func (r reviewFile) callbackBody(e *ScalarSpecialization) string {
	var parts []string
	for _, item := range e.Captures {
		parts = append(parts, fmt.Sprintf("%s from line %d", item.Name, r.line(item.Site.Primary.Start)+1))
	}
	for _, item := range e.Flow {
		value := r.scalarValue(e, item.Value)
		if item.Name != "" {
			parts = append(parts, item.Name+" = "+value)
		} else {
			parts = append(parts, "if "+value+" return "+r.scalarValue(e, item.Return))
		}
	}
	if len(parts) == 0 {
		return " returns " + r.scalarValue(e, e.Body)
	}
	parts = append(parts, "return "+r.scalarValue(e, e.Body))
	return ": " + strings.Join(parts, "; ")
}
func (r reviewFile) scalarValue(e *ScalarSpecialization, code []ArrayStep) string {
	var stack []string
	for _, step := range code {
		var value string
		switch {
		case step.Literal != nil:
			value = step.Literal.Text
		case step.BranchIt:
			value = "guard it"
		case step.InputMember != 0 && step.Parameter != "":
			value = fmt.Sprintf("%s.%d", step.Parameter, step.InputMember-1)
		case step.Binding != 0:
			value = step.Parameter
			if step.Binding < e.Site.Primary.Start {
				value = fmt.Sprintf("%s@%d", value, r.line(step.Binding)+1)
			}
		case step.InputMember != 0:
			value = fmt.Sprintf("it.%d", step.InputMember-1)
		case step.Parameter != "":
			value = "capture " + step.Parameter
			for i, name := range e.Fields {
				if name == step.Parameter {
					value = fmt.Sprintf("it.%d", i)
				}
			}
			if step.Parameter == "it" {
				value = "it"
			}
			for i, name := range e.Parameters {
				if name == step.Parameter {
					value = fmt.Sprintf("$%d", i+1)
				}
			}
		default:
			n := len(stack)
			value = step.Operator + "(" + stack[n-2] + ", " + stack[n-1] + ")"
			stack = stack[:n-2]
		}
		stack = append(stack, value)
	}
	return stack[0]
}

func reviewArrayPlan(plan ArrayStoragePlan) string {
	text := "; " + map[ArrayBuild]string{
		ArrayEmpty:        "empty; no stores",
		ArrayReserve:      "reserve once",
		ArrayBulkScalar:   "bulk scalar data",
		ArrayLiteralBytes: "literal byte data",
		ArrayStores:       "ordered stores",
		ArrayRepeat:       "repeat",
		ArrayGenerate:     "indexed stores",
	}[plan.Build]
	if plan.DropPrefix {
		text += "; drop completed prefix on failure"
	}
	return text
}

// Show the exit obligations for each alternative without enumerating the
// cross product of prior fallthroughs. Earlier branch locals are already gone.
func (r reviewFile) reviewArrayExits(fn Function) {
	depths := make([]int, len(fn.ArrayGuards))
	seen := make(map[Span]bool)
	note := func(i int, at Span, trace []int, label string) {
		plan, ok := r.PlanArrayExit(fn.ID, trace)
		if !ok {
			return
		}
		for _, step := range plan.Steps {
			for _, prod := range step.Producers {
				a := prod.Build
				if !a.DropPrefix || seen[a.Site] {
					continue
				}
				seen[a.Site] = true
				release, ok := a.failureLocals(r.IndexedProgram)
				if !ok || len(release) == 0 {
					continue
				}
				var refs []string
				for _, site := range release {
					refs = append(refs, fmt.Sprint(r.line(site.Start)+1))
				}
				where := a.Site
				if !a.Local && !a.Guard.Valid() {
					where = fn.Origin.Primary
					where.Start = r.tailPos(where)
				}
				r.note(where, "on failure: discard partial array, then release "+strings.Join(refs, ", "))
			}
		}
		if len(fn.ArrayGuards) == 0 {
			return
		}
		var lines []string
		for _, site := range plan.Steps[i].Release {
			lines = append(lines, fmt.Sprint(r.line(site.Start)+1))
		}
		if len(lines) > 0 {
			if i == len(fn.ArrayGuards) && plan.Parameter != "" {
				label = "keep parameter " + plan.Parameter + "; " + label
			}
			r.note(at, label+strings.Join(lines, ", "))
		}
	}
	for i, g := range fn.ArrayGuards {
		depths[i] = g.depth()
		note(i, g.Value, depths[:i+1], "release locals: ")
		for j := 1; j < len(g.Blocks); j++ {
			depths[i] = j
			note(i, g.Blocks[j].Site, depths, "fallthrough releases: ")
		}
		depths[i] = 0
	}
	at := fn.Origin.Primary
	at.Start = r.tailPos(at)
	note(len(depths), at, depths, "release locals: ")
}

// Show one hypothetical interruption along the last nested operand chain.
// The source need not contain an actual early exit.
func (r reviewFile) reviewNestedFailure(at Span, a ArrayStoragePlan) {
	init := a.sourceInit(r.IndexedProgram)
	var path []int
	var label strings.Builder
	for init != nil && len(init.Elements) > 0 {
		i := len(init.Elements) - 1
		child := init.Elements[i].Nested
		if child == nil {
			break
		}
		path = append(path, i)
		fmt.Fprintf(&label, "[%d]", i)
		init = child
	}
	if len(path) == 0 {
		return
	}
	var done uint64
	if init.Length > 0 {
		done = init.Length - 1
	}
	failure, ok := a.PlanNestedFailure(r.IndexedProgram, path, done)
	if !ok {
		return
	}
	var drops, locals []string
	for _, frame := range failure.Inner {
		drops = append(drops, fmt.Sprint(frame.Partial.Drop))
	}
	drops = append(drops, fmt.Sprint(failure.Partial.Drop))
	unit := "stores"
	if done == 1 {
		unit = "store"
	}
	text := fmt.Sprintf("if %s stops after %d %s: drop prefixes %s", label.String(), done, unit, strings.Join(drops, ", "))
	for _, site := range failure.Release {
		locals = append(locals, fmt.Sprint(r.line(site.Start)+1))
	}
	if len(locals) > 0 {
		text += "; release locals: " + strings.Join(locals, ", ")
	}
	r.note(at, text)
}
