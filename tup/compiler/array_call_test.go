package compiler

import (
	"os"
	"slices"
	"strings"
	"testing"
)

func TestContextualArrayCalls(t *testing.T) {
	const pre = `Small = type(internal.I8)
Wide = type(internal.I16)
small = fn(xs: []Small) Int { 1 }
wide = fn(xs: []Wide) Int { 2 }
fixed = fn(xs: [2]Small) Int { 3 }
Smalls = []Small
Wides = []Wide
choose[Int, Smalls] = fn(xs: Smalls) Int { 1 }
choose[Int, Wides] = fn(xs: Wides) Int { 2 }
pair = fn(n: Int, xs: []Wide) Int { n }
`
	for _, tc := range []struct{ name, body, want, code string }{
		{"overload", "choose([256])", "Wide", ""},
		{"ambiguous", "choose([1])", "", "OVERLOAD_CALL_AMBIGUOUS"},
		{"computed", "wide([x,n * 2])", "", "ARRAY_ELEMENT_TYPE"},
		{"direct", "small([1,2])", "Small", ""},
		{"typed", "wide(Wide[256])", "Wide", ""},
		{"empty", "small([])", "Small", ""},
		{"named formal", "pair(n,xs: [256])", "Wide", ""},
		{"named two", "pair(1,xs: [256,1])", "Wide", ""},
		{"singleton local", "a = [1]\n small(a)", "Small", ""},
		{"single", "wide([256])", "Wide", ""},
		{"named", "pair(1,xs: [256])", "Wide", ""},
		{"multiple contexts", "a = [1,2]\n first = small(a)\n second = fixed(a)\n wide(a)", "Small Small Wide", ""},
		{"alias", "a = [1,2]\n b = a\n wide(b)", "Wide", ""},
		{"parameter", "wide([x,1])", "Wide", ""},
		{"range", "a = [256]\n small(a)", "", "ARRAY_ELEMENT_TYPE"},
		{"explicit type", "a = Wide[1]\n small(a)", "", "ARRAY_TYPE_MISMATCH"},
		{"fixed count", "fixed([1,2,3])", "", "ARRAY_LENGTH_MISMATCH"},
		{"later binding", "first = small(a)\n a = [1]\n 1", "", "PARSED_CALL_ARGS_UNSUPPORTED"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p, d := checkSource(t, pre+"use = fn(x: Wide,n: Int) Int { "+tc.body+" }")
			if tc.code != "" {
				if len(d.Diagnostics) != 1 || d.Diagnostics[0].Code != tc.code || len(p.Calls) != 0 {
					t.Fatal(d.Formatted, p.Calls)
				}
				return
			}
			want := strings.Fields(tc.want)
			if len(d.Diagnostics) != 0 || !p.Valid() || len(p.Calls) != len(want) {
				t.Fatal(d.Formatted, len(p.Calls))
			}
			for i, c := range p.Calls {
				if len(p.FindCallCandidates(c)) != 1 {
					t.Fatal(c)
				}
				id, _ := p.ResolveTypeName(c.Scope, want[i])
				a, _ := p.Types.Find(c.Arguments[len(c.Arguments)-1].Type)
				if a.Element != id {
					t.Fatal(a, id)
				}
			}
		})
	}
}
func TestArrayLocalReturnAndUse(t *testing.T) {
	p, d := checkSource(t, `Small = type(internal.I8)
Wide = type(internal.I16)
take = fn(xs: []Small) Int { 1 }
f = fn() []Wide {
 a = [1,2]
 b = a
 n = take(b)
 a
}`)
	if len(d.Diagnostics) != 0 || !p.Valid() || len(p.Calls) != 1 {
		t.Fatal(d.Formatted)
	}
	for _, fn := range p.Functions {
		if fn.BodyArray != nil {
			if fn.Result == p.Calls[0].Arguments[0].Type {
				t.Fatal("lost result context")
			}
			return
		}
	}
	t.Fatal("missing array return")
}
func TestArrayCallEvidence(t *testing.T) {
	p, d := checkSource(t, `mul = fn(x: Int,y: Int) Int { internal.mul(x.0,y.0) }
take = fn(xs: []Int) Int { 1 }
use = fn(n: Int) Int { take([n * 2,1]) }`)
	if len(d.Diagnostics) != 0 || !p.Valid() || len(p.Calls) != 1 {
		t.Fatal(d.Formatted, p.Calls)
	}
	a := p.Calls[0].Arguments[0].Array
	if a == nil || len(a.Init.Elements) != 2 || len(a.Init.Elements[0].Computation) != 3 {
		t.Fatal(a)
	}
	a.Init.Elements[1].Constructor = 0
	if p.Valid() {
		t.Fatal("accepted missing constructor")
	}
}

// Keep the complete example in the reviewed IR fixture, not a second Go string.
func TestComputedArrayIdentity(t *testing.T) {
	data, err := os.ReadFile("../ir/testdata/input/success/array_computed_alias.tup")
	if err != nil {
		t.Fatal(err)
	}
	g, err := Load(fixture(t, map[string]string{"app.tup": string(data)}))
	if err != nil {
		t.Fatal(err)
	}
	p, d, err := g.Check()
	if err != nil || len(d.Diagnostics) != 0 || !p.Valid() || len(p.Calls) != 2 {
		t.Fatal(err, d.Formatted)
	}
	a, b := p.Calls[0].Arguments[0].Array, p.Calls[1].Arguments[0].Array
	if a == nil || b == nil || a.Local == 0 || a.Local != b.Local || a.Owner != b.Owner || a.Init != nil || b.Init != nil {
		t.Fatal(a, b)
	}
	fn, ok := p.Functions.Find(a.Owner)
	if !ok || len(fn.ArrayLocals) != 1 || fn.ReturnedArray != a.Local {
		t.Fatal(fn)
	}
	a.Init = &fn.ArrayLocals[0].Init
	if p.Calls[0].Arguments[0].Valid() || p.Valid() {
		t.Fatal("accepted both reference and initializer")
	}
	a.Init = nil
	a.Local++
	if p.Valid() {
		t.Fatal("accepted dangling reference")
	}
	a.Local--
	if !p.Valid() {
		t.Fatal("reference not restored")
	}
	fn.ArrayLocals[0].Init.Elements[1].Computation[2].Callee = 0
	if p.Valid() {
		t.Fatal("accepted unresolved multiplication")
	}
}
func TestGeneratorLocalIdentity(t *testing.T) {
	data, err := os.ReadFile("../ir/testdata/input/success/array_generator_dynamic.tup")
	if err != nil {
		t.Fatal(err)
	}
	g, err := Load(fixture(t, map[string]string{"app.tup": string(data)}))
	if err != nil {
		t.Fatal(err)
	}
	p, d, err := g.Check()
	if err != nil || len(d.Diagnostics) != 0 || !p.Valid() || len(p.Calls) != 2 {
		t.Fatal(err, d.Formatted)
	}
	first := p.Calls[0].Arguments[0].Array
	if first == nil || first.Local == 0 {
		t.Fatal("missing local")
	}
	fn, ok := p.Functions.Find(first.Owner)
	if !ok || len(fn.ArrayLocals) != 1 || fn.ReturnedArray != first.Local || fn.BodyArray != nil {
		t.Fatal(fn)
	}
	for _, call := range p.Calls {
		a := call.Arguments[0].Array
		if a == nil || a.Local != first.Local || a.Owner != first.Owner || a.Init != nil {
			t.Fatal("generator repeated at call")
		}
	}
	plan := fn.ArrayLocals[0].Init.Generator
	if plan == nil || len(plan.Body) != 3 || len(plan.Capacity) != 3 {
		t.Fatal(plan)
	}
	old := plan.Capacity[0]
	plan.Capacity[0] = plan.Body[0]
	if p.Valid() {
		t.Fatal("accepted index in capacity")
	}
	plan.Capacity[0] = old
	if !p.Valid() {
		t.Fatal("capacity not restored")
	}
	plan.Body[2].Callee = 0
	if p.Valid() {
		t.Fatal("accepted unresolved generator operation")
	}
}
func TestArrayMultiUseResolution(t *testing.T) {
	for _, tc := range []struct {
		name, order string
		fixed       bool
		bindings    int
	}{
		{"later", "pick list", false, 1},
		{"earlier", "list pick", false, 1},
		{"chain", "pick link list", false, 2},
		{"result", "pick link pair", true, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data, err := os.ReadFile("../ir/testdata/input/success/array_multiuse_" + tc.name + ".tup")
			if err != nil {
				t.Fatal(err)
			}
			g, err := Load(fixture(t, map[string]string{"app.tup": string(data)}))
			if err != nil {
				t.Fatal(err)
			}
			p, d, err := g.Check()
			if err != nil || len(d.Diagnostics) != 0 || !p.Valid() {
				t.Fatal(err, d.Formatted)
			}
			names := strings.Fields(tc.order)
			if len(p.Calls) != len(names) {
				t.Fatal(p.Calls)
			}
			seen := map[uint32]bool{}
			for i, c := range p.Calls {
				if c.Name != names[i] || len(p.FindCallCandidates(c)) != 1 {
					t.Fatal("wrong order or candidate count", c)
				}
				for _, arg := range c.Arguments {
					typ, ok := p.Types.Find(arg.Type)
					if !ok || typ.FixedLength != tc.fixed || arg.Array == nil || arg.Array.Local == 0 || arg.Array.Init != nil {
						t.Fatal(arg)
					}
					seen[arg.Array.Local] = true
				}
			}
			fn, _ := p.Functions.Find(p.Calls[0].Arguments[0].Array.Owner)
			if len(seen) != tc.bindings || len(fn.ArrayLocals) != len(seen) {
				t.Fatal("duplicated or lost binding", fn.ArrayLocals)
			}
			if tc.fixed && fn.ReturnedArray != p.Calls[0].Arguments[0].Array.Local {
				t.Fatal("wrong returned binding")
			}
		})
	}
}
func TestJointArrayUses(t *testing.T) {
	for _, tc := range []struct{ name, calls, shapes string }{
		{"shared", "pick send", "LL"},
		{"reversed", "send pick", "LL"},
		{"chain", "pick link pick send", "PLPLL"},
		{"correlated", "link join", "LPLP"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data, err := os.ReadFile("../ir/testdata/input/success/array_joint_" + tc.name + ".tup")
			if err != nil {
				t.Fatal(err)
			}
			graph, err := Load(fixture(t, map[string]string{"app.tup": string(data)}))
			if err != nil {
				t.Fatal(err)
			}
			p, d, err := graph.Check()
			if err != nil || len(d.Diagnostics) != 0 || !p.Valid() {
				t.Fatal(err, d.Formatted)
			}
			names := strings.Fields(tc.calls)
			if len(p.Calls) != len(names) {
				t.Fatal(p.Calls)
			}
			var shapes strings.Builder
			seen := map[uint32]bool{}
			for i, call := range p.Calls {
				if call.Name != names[i] || len(p.FindCallCandidates(call)) != 1 {
					t.Fatal(call)
				}
				for _, arg := range call.Arguments {
					if arg.Array == nil || arg.Array.Local == 0 || arg.Array.Init != nil {
						t.Fatal(arg)
					}
					seen[arg.Array.Local] = true
					pair, _ := p.ResolveTypeName(call.Scope, "Pair")
					list, _ := p.ResolveTypeName(call.Scope, "List")
					switch arg.Type {
					case pair:
						shapes.WriteByte('P')
					case list:
						shapes.WriteByte('L')
					default:
						t.Fatal("unexpected array type", arg.Type)
					}
				}
			}
			if shapes.String() != tc.shapes {
				t.Fatal(shapes.String(), tc.shapes)
			}
			fn, _ := p.Functions.Find(p.Calls[0].Arguments[0].Array.Owner)
			if len(fn.ArrayLocals) != len(seen) {
				t.Fatal("unexpected initializer count", fn.ArrayLocals)
			}
			if tc.name == "reversed" && (fn.ResultPending || fn.ReturnedArray != p.Calls[0].Arguments[0].Array.Local) {
				t.Fatal("lost inferred return")
			}
		})
	}
}
func TestMutableArraySnapshots(t *testing.T) {
	for _, name := range []string{"snapshot", "restore"} {
		t.Run(name, func(t *testing.T) {
			data, err := os.ReadFile("../ir/testdata/input/success/array_mut_" + name + ".tup")
			if err != nil {
				t.Fatal(err)
			}
			graph, err := Load(fixture(t, map[string]string{"app.tup": string(data)}))
			if err != nil {
				t.Fatal(err)
			}
			p, d, err := graph.Check()
			if err != nil || len(d.Diagnostics) != 0 || !p.Valid() || len(p.Calls) != 2 {
				t.Fatal(err, d.Formatted)
			}
			old, current := p.Calls[0].Arguments[0].Array, p.Calls[1].Arguments[0].Array
			if name == "restore" {
				old, current = current, old
			}
			if old == nil || current == nil || old.Owner != current.Owner || old.Local == 0 || old.Local >= current.Local || old.Init != nil || current.Init != nil {
				t.Fatal(old, current)
			}
			fn, ok := p.Functions.Find(old.Owner)
			if !ok || len(fn.ArrayLocals) != 2 || fn.ReturnedArray != old.Local {
				t.Fatal(fn)
			}
			first, second := fn.ArrayLocals[0], &fn.ArrayLocals[1]
			if first.MutableRoot != old.Local || second.MutableRoot != old.Local || first.Type != second.Type || current.Local != second.Init.Origin.Primary.Start {
				t.Fatal(first, second)
			}
			second.MutableRoot++
			if p.Valid() {
				t.Fatal("accepted dangling mutable root")
			}
			second.MutableRoot = first.MutableRoot
			if !p.Valid() {
				t.Fatal("failed to restore binding")
			}
			firstRoot := &fn.ArrayLocals[0].MutableRoot
			*firstRoot = current.Local
			if p.Valid() {
				t.Fatal("accepted a forward mutable root")
			}
		})
	}
}
func TestArrayTransferIdentity(t *testing.T) {
	for _, tc := range []struct {
		name              string
		locals, transfers int
	}{
		{"generator", 2, 1}, {"snapshot", 4, 1}, {"context", 2, 1}, {"chain", 4, 2}, {"template", 2, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data, err := os.ReadFile("../ir/testdata/input/success/array_transfer_" + tc.name + ".tup")
			if err != nil {
				t.Fatal(err)
			}
			graph, err := Load(fixture(t, map[string]string{"app.tup": string(data)}))
			if err != nil {
				t.Fatal(err)
			}
			p, d, err := graph.Check()
			if err != nil || len(d.Diagnostics) != 0 || !p.Valid() {
				t.Fatal(err, d.Formatted)
			}
			for _, fn := range p.Functions {
				if fn.ReturnedArray == 0 {
					continue
				}
				if len(fn.ArrayLocals) != tc.locals || len(fn.ArrayTransfers) != tc.transfers {
					t.Fatal(fn)
				}
				if tc.transfers == 0 {
					use := &fn.ArrayLocals[1].TemplateUse
					if !use.Valid() || use.Start != fn.ReturnedArray || use.Start <= fn.ArrayLocals[1].Init.Origin.Primary.End {
						t.Fatal(fn)
					}
					use.Start = fn.ArrayLocals[1].Init.Origin.Primary.Start
					if p.Valid() {
						t.Fatal("accepted overlapping template and use")
					}
					return
				}
				for _, edge := range fn.ArrayTransfers {
					if edge.Source != fn.ReturnedArray || edge.Root == edge.Source {
						t.Fatal(edge)
					}
				}
				if len(p.Calls) == 0 || p.Calls[0].Arguments[0].Array.Local != fn.ReturnedArray {
					t.Fatal(p.Calls)
				}
				edge := &fn.ArrayTransfers[0]
				saved := *edge
				edge.Source = 0
				if p.Valid() {
					t.Fatal("accepted missing source")
				}
				*edge = saved
				edge.Site.Start = 1
				if p.Valid() {
					t.Fatal("accepted use before definition")
				}
				*edge = saved
				if !p.Valid() {
					t.Fatal("restoring reference did not restore validity")
				}
				edge.Root = edge.Source
				if p.Valid() {
					t.Fatal("accepted transfer to its own source")
				}
				return
			}
			t.Fatal("missing returned value")
		})
	}
}
func TestArrayCaptureRoots(t *testing.T) {
	data, err := os.ReadFile("../ir/testdata/input/success/array_capture_generator.tup")
	if err != nil {
		t.Fatal(err)
	}
	graph, err := Load(fixture(t, map[string]string{"app.tup": string(data)}))
	if err != nil {
		t.Fatal(err)
	}
	p, d, err := graph.Check()
	if err != nil || len(d.Diagnostics) != 0 || !p.Valid() || len(p.Calls) != 1 {
		t.Fatal(err, d.Formatted)
	}
	value := p.Calls[0].Arguments[0].Array
	fn, ok := p.Functions.Find(value.Owner)
	if !ok || len(fn.ArrayLocals) != 2 || len(fn.ArrayTransfers) != 2 || fn.ReturnedArray != value.Local {
		t.Fatal(fn)
	}
	initial, replacement := fn.ArrayLocals[0], fn.ArrayLocals[1]
	if initial.Init.Generator == nil || initial.Init.Origin.Primary.Start != value.Local || initial.MutableRoot != 0 {
		t.Fatal(initial)
	}
	first, second := &fn.ArrayTransfers[0], &fn.ArrayTransfers[1]
	if first.Root != first.Site.Start || second.Root != second.Site.Start || first.Root == second.Root || first.Source != value.Local || second.Source != value.Local || replacement.MutableRoot != first.Root {
		t.Fatal(first, second)
	}
	saved := *first
	first.Source = second.Root
	if p.Valid() {
		t.Fatal("accepted a transfer as a source value")
	}
	*first = saved
	first.Root = second.Root
	if p.Valid() {
		t.Fatal("accepted forward capture root")
	}
	*first = saved
	if !p.Valid() {
		t.Fatal("failed to restore valid roots")
	}
	first.Site.End = replacement.Init.Origin.Primary.End
	if p.Valid() {
		t.Fatal("accepted a capture overlapping its own reassignment")
	}
}
func TestNestedArrayResultEdges(t *testing.T) {
	for _, name := range []string{"siblings", "chain", "overload", "local", "mixed", "scalar"} {
		t.Run(name, func(t *testing.T) {
			data, err := os.ReadFile("../ir/testdata/input/success/array_nested_call_" + name + ".tup")
			if err != nil {
				t.Fatal(err)
			}
			graph, err := Load(fixture(t, map[string]string{"app.tup": string(data)}))
			if err != nil {
				t.Fatal(err)
			}
			p, d, err := graph.Check()
			if err != nil || len(d.Diagnostics) != 0 || !p.Valid() {
				t.Fatal(err, d.Formatted)
			}
			expected := map[string][]int{"siblings": {1, 2}, "chain": {1, 2}, "overload": {1}, "local": {1, 3}, "mixed": {1}, "scalar": {1}}[name]
			var edges []int
			for _, call := range p.Calls {
				if len(p.FindCallCandidates(call)) != 1 {
					t.Fatal("unresolved call", call)
				}
				for _, arg := range call.Arguments {
					if arg.FromCall.Valid() {
						edges = append(edges, int(arg.FromCall))
					}
				}
			}
			if !slices.Equal(edges, expected) {
				t.Fatal(edges, expected)
			}
			if name != "siblings" {
				return
			}
			if len(p.Calls) != 3 {
				t.Fatal(p.Calls)
			}
			args := p.Calls[2].Arguments
			args[0].FromCall, args[1].FromCall = args[1].FromCall, args[0].FromCall
			if p.Valid() {
				t.Fatal("accepted swapped siblings")
			}
			args[0].FromCall = args[1].FromCall
			if p.Valid() {
				t.Fatal("accepted duplicate child")
			}
			args[1].FromCall = p.Calls[2].ID
			if p.Valid() {
				t.Fatal("accepted self reference")
			}
			args[1].FromCall = p.Calls[1].ID
			if !p.Valid() {
				t.Fatal("failed to restore call edges")
			}
			args[1].Type = p.Functions[1].Result
			if p.Valid() {
				t.Fatal("accepted wrong result type")
			}
		})
	}
}
func TestArrayCallLocalIdentity(t *testing.T) {
	data, err := os.ReadFile("../ir/testdata/input/success/array_call_local_reuse.tup")
	if err != nil {
		t.Fatal(err)
	}
	graph, err := Load(fixture(t, map[string]string{"app.tup": string(data)}))
	if err != nil {
		t.Fatal(err)
	}
	p, d, err := graph.Check()
	if err != nil || len(d.Diagnostics) != 0 || !p.Valid() || len(p.Calls) != 3 {
		t.Fatal(err, d.Formatted)
	}
	producer := p.Calls[0]
	ref := p.Calls[1].Arguments[0].Array
	if ref == nil || ref.Local == 0 || ref.Init != nil || producer.Name != "transform" {
		t.Fatal(ref)
	}
	owner, ok := p.Functions.Find(ref.Owner)
	if !ok || len(owner.ArrayLocals) != 1 || owner.ReturnedArray != ref.Local {
		t.Fatal(owner)
	}
	for _, call := range p.Calls[1:] {
		arg := call.Arguments[0]
		if arg.Array == nil || *arg.Array != *ref || arg.FromCall.Valid() {
			t.Fatal(arg)
		}
	}
	local := &owner.ArrayLocals[0]
	saved := *local
	if local.Producer != producer.ID || local.CallSite != producer.Origin.Primary || local.Init.Origin.Valid() {
		t.Fatal(local)
	}
	local.Producer = p.Calls[1].ID
	if p.Valid() {
		t.Fatal("accepted unrelated producer")
	}
	*local = saved
	local.Init = *producer.Arguments[0].Array.Init
	if p.Valid() {
		t.Fatal("accepted duplicate construction")
	}
	*local = saved
	local.CallSite.End--
	if p.Valid() {
		t.Fatal("accepted truncated call site")
	}
	*local = saved
	local.Producer = 0
	if p.Valid() {
		t.Fatal("accepted absent producer")
	}
	*local = saved
	if !p.Valid() {
		t.Fatal("restored producer is invalid")
	}
}
func TestMutableArrayCallVersions(t *testing.T) {
	data, err := os.ReadFile("../ir/testdata/input/success/array_call_mut_snapshot.tup")
	if err != nil {
		t.Fatal(err)
	}
	graph, err := Load(fixture(t, map[string]string{"app.tup": string(data)}))
	if err != nil {
		t.Fatal(err)
	}
	p, d, err := graph.Check()
	if err != nil || len(d.Diagnostics) != 0 || !p.Valid() || len(p.Calls) != 4 {
		t.Fatal(err, d.Formatted)
	}
	old := p.Calls[1].Arguments[0].Array
	saved := p.Calls[2].Arguments[0].Array
	current := p.Calls[3].Arguments[0].Array
	if old == nil || saved == nil || current == nil || *old != *saved || current.Owner != old.Owner || current.Local <= old.Local {
		t.Fatal(old, saved, current)
	}
	owner, ok := p.Functions.Find(old.Owner)
	if !ok || owner.ReturnedArray != old.Local || len(owner.ArrayLocals) != 2 {
		t.Fatal(owner)
	}
	first, second := owner.ArrayLocals[0], &owner.ArrayLocals[1]
	if first.Producer != p.Calls[0].ID || second.Producer != p.Calls[1].ID || first.MutableRoot != old.Local || second.MutableRoot != old.Local || current.Local != second.CallSite.Start {
		t.Fatal(first, second)
	}
	old.Local = current.Local
	if p.Valid() {
		t.Fatal("accepted a producer consuming its own result")
	}
	old.Local = saved.Local
	second.MutableRoot = old.Local + 1
	if p.Valid() {
		t.Fatal("accepted a replacement with a dangling root")
	}
	second.MutableRoot = old.Local
	if !p.Valid() {
		t.Fatal("failed to restore array versions")
	}
}
