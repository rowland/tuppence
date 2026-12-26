package ir

import (
	"fmt"
	"strings"
)

func dumpIntegerLiteral(out *strings.Builder, literal *IntegerLiteralTemplate) {
	span := literal.Origin.Primary
	fmt.Fprintf(out, ":integer=%q:sign=%d:base=%d:magnitude=%x:literal_origin_file=%d:literal_origin_start=%d:literal_origin_end=%d", literal.Text, literal.Sign, literal.Base, literal.Magnitude, span.File, span.Start, span.End)
}

func dumpOperationLiterals(out *strings.Builder, requirement OperationRequirement) {
	for i, a := range requirement.Literals {
		if a.IntegerLiteral != nil {
			fmt.Fprintf(out, " argument=%d:negated=%t", i, a.LiteralNegated)
			dumpIntegerLiteral(out, a.IntegerLiteral)
		}
	}
}

// Keep the original tuple template format without printing literal pointers.
func dumpTupleTemplate(out *strings.Builder, tmpl *TupleTemplate) {
	fmt.Fprintf(out, " template={Parameters:%v Fields:%+v Requirements:[", tmpl.Parameters, tmpl.Fields)
	for i, req := range tmpl.Requirements {
		if i != 0 {
			out.WriteByte(' ')
		}
		fmt.Fprintf(out, "{Fallible:%t Name:%s Parameters:%v", req.Fallible, req.Name, req.Parameters)
		dumpOperationLiterals(out, req)
		fmt.Fprintf(out, " Result:%d Effect:%d Origin:%+v UFCS:%t}", req.Result, req.Effect, req.Origin, req.UFCS)
	}
	out.WriteString("]}")
}

// Dump returns a stable, human-readable representation of the indexed tables.
// Tables and entries are emitted in their stored order.
func (p IndexedProgram) Dump() string {
	var out strings.Builder

	out.WriteString("modules:\n")
	for _, module := range p.Modules {
		fmt.Fprintf(&out, "  %d name=%s path=%s files=%v imports=[", module.ID, module.Name, module.Path, module.Files)
		for i, importBinding := range module.Imports {
			if i > 0 {
				out.WriteString(",")
			}
			fmt.Fprintf(&out, "%s:%s:%d", importBinding.LocalName, importBinding.Path, importBinding.Target)
		}
		out.WriteString("]\n")
	}

	out.WriteString("source_files:\n")
	for _, file := range p.SourceFiles {
		fmt.Fprintf(&out, "  %d path=%s module=%s constraints=%v\n", file.ID, file.Path, file.Module.ModuleName, file.Module.Constraints)
	}

	out.WriteString("primary_module:\n")
	fmt.Fprintf(&out, "  id=%d\n", p.PrimaryModule)

	out.WriteString("types:\n")
	for _, typ := range p.Types {
		fmt.Fprintf(&out, "  %d kind=%d name=%s declaration=%d home_module=%d default_constructor=%d element=%d elements=%v error_placeholder=%t fixed_length=%t length=%d", typ.ID, typ.Kind, typ.Name, typ.Declaration, typ.HomeModule, typ.DefaultConstructor, typ.Element, typ.Elements, p.Types.HasOpenError(typ), typ.FixedLength, typ.Length)
		for _, member := range typ.Members {
			fmt.Fprintf(&out, " %s=%s", member.Name, member.Decimal)
		}
		if typ.Kind == TypeCallable {
			fmt.Fprintf(&out, " signature=%+v", *typ.Callable)
		}
		if typ.Application != nil {
			fmt.Fprintf(&out, " application=%d%v", typ.Application.Base, typ.Application.Arguments)
		}
		if typ.Template != nil {
			dumpTupleTemplate(&out, typ.Template)
		}
		if typ.Truth == TruthTrue {
			out.WriteString(" truth=true")
		} else if typ.Truth == TruthFalse {
			out.WriteString(" truth=false")
		} else if typ.Truth == TruthPredicate {
			out.WriteString(" truth=true?")
		}
		if typ.IsError {
			out.WriteString(" error_type=true")
		}
		if typ.Representation != 0 {
			fmt.Fprintf(&out, " storage=%s", typ.Representation.ScalarName())
		}
		if typ.ElementNames != nil {
			fmt.Fprintf(&out, " element_names=%q", typ.ElementNames)
		}
		if typ.ElementDefaults != nil {
			fmt.Fprintf(&out, " element_defaults=%v", typ.ElementDefaults)
		}
		out.WriteByte('\n')
	}

	out.WriteString("type_references:\n")
	for _, reference := range p.TypeReferences {
		ref := reference.Reference
		fmt.Fprintf(&out, "  %d scope=%d name=%s", ref.ID, ref.Scope, ref.Name)
		if reference.Qualifier != "" {
			fmt.Fprintf(&out, " qualifier=%s", reference.Qualifier)
		}
		if reference.ImportModule.Valid() {
			fmt.Fprintf(&out, " import_path=%q import_module=%d", reference.ImportPath, reference.ImportModule)
		}
		fmt.Fprintf(&out, " type=%d origin_file=%d generic_declaration=%d\n", reference.Type, ref.Origin.Primary.File, reference.GenericDeclaration)
	}

	out.WriteString("constructors:\n")
	for _, constructor := range p.Constructors {
		fmt.Fprintf(&out, "  type=%d storage=%d\n", constructor.Type, constructor.Storage)
	}

	out.WriteString("scopes:\n")
	for _, scope := range p.Scopes {
		fmt.Fprintf(&out, "  %d module=%d parent=%d kind=%d initial=%t origin_file=%d entries=[", scope.ID, scope.Module, scope.Parent, scope.Kind, scope.Initial, scope.Origin.Primary.File)
		for i, entry := range scope.Entries {
			if i > 0 {
				out.WriteString(",")
			}
			fmt.Fprintf(&out, "%s:%d", entry.Name, entry.Declaration)
		}
		out.WriteByte(']')
		if scope.Function.Valid() {
			fmt.Fprintf(&out, " function=%d", scope.Function)
		}
		out.WriteByte('\n')
	}

	out.WriteString("declarations:\n")
	for _, declaration := range p.Declarations {
		span := declaration.Origin.Primary
		originPath := ""
		if file, ok := p.SourceFiles.Find(span.File); ok {
			originPath = file.Path
		}
		fmt.Fprintf(&out, "  %d scope=%d kind=%d name=%s owner_type=%d exported=%t declaration_origin_file=%d declaration_origin_path=%q declaration_origin_start=%d declaration_origin_end=%d declaration_origin_derived_from=%v", declaration.ID, declaration.Scope, declaration.Kind, declaration.Name, declaration.OwnerType, declaration.Exported, span.File, originPath, span.Start, span.End, declaration.Origin.DerivedFrom)
		if literal := declaration.IntegerLiteral; literal != nil {
			span := literal.Origin.Primary
			fmt.Fprintf(&out, " integer_literal=%q sign=%d base=%d magnitude=%x origin_file=%d origin_start=%d origin_end=%d", literal.Text, literal.Sign, literal.Base, literal.Magnitude, span.File, span.Start, span.End)
		}
		if literal := declaration.StringLiteral; literal != nil {
			span := literal.Origin.Primary
			fmt.Fprintf(&out, " string_literal=%q string_value=%q origin_file=%d origin_start=%d origin_end=%d", literal.Text, literal.Value, span.File, span.Start, span.End)
		}
		if c := declaration.EmptyConstructor; c != nil {
			fmt.Fprintf(&out, " empty_constructor=%d result=%d type_name=%q origin_start=%d origin_end=%d", c.Constructor, c.Result, c.Name, c.Origin.Primary.Start, c.Origin.Primary.End)
		}
		if tuple := declaration.IntegerTuple; tuple != nil {
			span := tuple.Origin.Primary
			fmt.Fprintf(&out, " integer_tuple origin_file=%d origin_start=%d origin_end=%d source=[", span.File, span.Start, span.End)
			for i, member := range tuple.SourceMembers {
				if i > 0 {
					out.WriteByte(',')
				}
				memberSpan := member.Origin.Primary
				literalSpan := member.Literal.Origin.Primary
				fmt.Fprintf(&out, "{slot=%d label=%q member_origin_file=%d member_origin_start=%d member_origin_end=%d literal=%q sign=%d base=%d magnitude=%x literal_origin_file=%d literal_origin_start=%d literal_origin_end=%d}", member.Slot, member.Label, memberSpan.File, memberSpan.Start, memberSpan.End, member.Literal.Text, member.Literal.Sign, member.Literal.Base, member.Literal.Magnitude, literalSpan.File, literalSpan.Start, literalSpan.End)
			}
			out.WriteString("] logical=[")
			for slot, sourceIndex := range tuple.LogicalSlots {
				if slot > 0 {
					out.WriteByte(',')
				}
				fmt.Fprintf(&out, "%d:%d", slot, sourceIndex)
			}
			out.WriteByte(']')
		}
		out.WriteByte('\n')
	}

	out.WriteString("bindings:\n")
	for _, binding := range p.Bindings {
		fmt.Fprintf(&out, "  %d scope=%d previous=%d name=%s type=%d value=%d mutable=%t\n", binding.ID, binding.Scope, binding.Previous, binding.Name, binding.TypeSlot, binding.Value, binding.Mutable)
	}

	out.WriteString("functions:\n")
	for _, function := range p.Functions {
		if function.loop != nil {
			function.loop.dump(&out)
		}
		if sw := function.selection; sw != nil {
			sw.dump(&out)
		}
		for c := function.Conditional; c != nil; c = c.Next {
			fmt.Fprintf(&out, "  checked_conditional owner=%d scope=%d at=%v truth=%d predicate=%d\n", c.Owner, c.Scope, c.Origin, c.Truth.Mode, c.Truth.Predicate)
			if len(c.Prefix) > 0 {
				fmt.Fprintf(&out, "    prefix=%d\n", len(c.Prefix))
			}
			ops := c.path(c.Condition).Operations
			if c.Next != nil {
				fmt.Fprintf(&out, "    guard_return=%v next=%v\n", c.GuardReturn, c.Next.Origin)
			} else if c.GuardReturn.Valid() {
				fmt.Fprintf(&out, "    guard_return=%v fallthrough=%v\n", c.GuardReturn, c.False.Origin)
			}
			if c.Right != nil {
				fmt.Fprintf(&out, "    logical=%s\n", c.Logical)
				ops = append(ops, *c.Right)
			}
			ops = append(ops, c.True)
			if c.Next == nil {
				ops = append(ops, c.False)
			}
			dumpBodyOperations(&out, ops)
			if c.Next != nil && c.Next.Origin.Start <= c.Origin.Start {
				break // malformed or cyclic
			}
		}
		if body := function.StraightLine; body != nil {
			body.dump(&out)
		}
		fmt.Fprintf(&out, "  %d declaration=%d parameters=[", function.ID, function.Declaration)
		for i, parameter := range function.Parameters {
			if i > 0 {
				out.WriteByte(' ')
			}
			if parameter.Rest {
				fmt.Fprintf(&out, "...pack=%d", parameter.RestArray)
			}
			fmt.Fprintf(&out, "{%q %d storage=%d default=%d}", parameter.Name, parameter.Type, parameter.Storage, parameter.Default)
		}
		fmt.Fprintf(&out, "] result=%d result_pending=%t effect=%d generic=%t generated_constructor=%t overload_selectors=%v generic_parameters=%v any=%t cast=%t storage=%d", function.Result, function.ResultPending, function.Effect, function.Generic, function.GeneratedConstructor, function.OverloadSelectors, function.GenericParameters, function.Any, function.Cast, function.Storage)
		for _, local := range function.ArrayLocals {
			if local.Producer.Valid() {
				fmt.Fprintf(&out, " array_local@%d type=%d from_call=%d", local.site().Start, local.Type, local.Producer)
				if local.MutableRoot != 0 {
					fmt.Fprintf(&out, " mutable_root@%d", local.MutableRoot)
				}
				continue
			}
			fmt.Fprintf(&out, " array_local@%d type=%d length=%d fill=%t", local.site().Start, local.Type, local.Init.Length, local.Init.Fill)
			if local.MutableRoot != 0 {
				fmt.Fprintf(&out, " mutable_root@%d", local.MutableRoot)
			}
			if local.TemplateUse.Valid() {
				fmt.Fprintf(&out, " template@%d", local.Init.Origin.Primary.Start)
			}
			dumpGenerator(&out, &local.Init)
			for _, e := range local.Init.Elements {
				dumpArrayElement(&out, e)
			}
		}
		for _, transfer := range function.ArrayTransfers {
			fmt.Fprintf(&out, " array_transfer@%d root@%d source@%d", transfer.Site.Start, transfer.Root, transfer.Source)
		}
		if function.DeclaredArrayUnion {
			out.WriteString(" declared_array_union")
		}
		if function.ArrayTailParameter != "" {
			fmt.Fprintf(&out, " return_parameter=%s", function.ArrayTailParameter)
		}
		if function.ArrayTail.Valid() {
			fmt.Fprintf(&out, " array_tail=%d", function.ArrayTail)
		}
		for _, g := range function.ArrayGuards {
			fmt.Fprintf(&out, " guard@%d if=%s return@%d type=%d", g.Site.Start, g.Condition, g.Value.Start, g.Type)
			if len(g.Blocks) > 0 {
				fmt.Fprintf(&out, " blocks=%+v", g.Blocks)
			}
			switch {
			case g.Init != nil:
				fmt.Fprintf(&out, " length=%d fill=%t", g.Init.Length, g.Init.Fill)
				dumpGenerator(&out, g.Init)
				for _, e := range g.Init.Elements {
					dumpArrayElement(&out, e)
				}
			case g.Call.Valid():
				fmt.Fprintf(&out, " from_call=%d", g.Call)
			case g.Local != 0:
				fmt.Fprintf(&out, " local@%d", g.Local)
			default:
				fmt.Fprintf(&out, " parameter=%s", g.Parameter)
			}
		}
		if ret := function.ArrayReturn; ret != nil {
			fmt.Fprintf(&out, " return_call=%d@%d", ret.Call, ret.Site.Start)
		}
		if function.ReturnedArray != 0 {
			fmt.Fprintf(&out, " return_local@%d", function.ReturnedArray)
		}
		if a := function.BodyArray; a != nil {
			fmt.Fprintf(&out, " array_init length=%d fill=%t", a.Length, a.Fill)
			dumpGenerator(&out, a)
			for _, e := range a.Elements {
				dumpArrayElement(&out, e)
			}
		}
		if function.BodyReference.Valid() {
			fmt.Fprintf(&out, " body_reference=%d", function.BodyReference)
		}
		if function.BodyConstructor.Valid() {
			fmt.Fprintf(&out, " body_constructor=%d", function.BodyConstructor)
		}
		if function.BodyCall.Valid() {
			fmt.Fprintf(&out, " body_call=%d", function.BodyCall)
		}
		if function.BodyTuple != nil {
			fmt.Fprintf(&out, " body_tuple=%v", function.BodyTuple.Members)
			if function.BodyTuple.LogicalSlots != nil {
				fmt.Fprintf(&out, " logical=%v", function.BodyTuple.LogicalSlots)
			}
			if function.BodyTuple.Nested != nil {
				fmt.Fprintf(&out, " nested=%v", dumpTupleBodyNested(function.BodyTuple))
			}
			if function.BodyTuple.NestedCall != nil {
				fmt.Fprintf(&out, " nested_call=%v", function.BodyTuple.NestedCall)
			}
		}
		out.WriteByte('\n')
		if a := function.relayAliases; a != nil {
			for _, v := range a.aliases {
				fmt.Fprintf(&out, "    relay_alias %s@%v rhs=%+v\n", v.name, v.at, v.rhs)
			}
			fmt.Fprintf(&out, "    relay_reads=%+v labels=%v\n", a.reads, a.source.labels)
		}
		if r := function.arrayRelay; r != nil && r.shift != nil {
			s := r.shift
			binder := s.Element
			if s.Slot == 0 {
				binder = s.Input
			}
			fmt.Fprintf(&out, "    array_relay name=%s scope=%d site=%v written=%t receiver=%t left=%s@%v right=%s@%v binder=%d", s.Operator, s.Scope, r.site, s.written, s.receiver, s.leftName, s.Left, s.Parameter, s.Right, binder)
			if r.labels != ([2]relayLabel{}) {
				fmt.Fprintf(&out, " labels=%v", r.labels)
			}
			out.WriteByte('\n')
		}
		for _, edge := range function.OpenCalls {
			if edge.Qualifier != "" {
				fmt.Fprintf(&out, "    constructor_owner=%s\n", edge.Qualifier)
			}
			fmt.Fprintf(&out, "    open_call name=%s callee=%d ufcs=%t index_fallback=%t type_argument=%d arguments=%v result=%d origin_file=%d origin_start=%d origin_end=%d\n", edge.Name, edge.Callee, edge.UFCS, edge.IndexFallback, edge.TypeArgument, edge.Arguments, edge.Result, edge.Origin.Primary.File, edge.Origin.Primary.Start, edge.Origin.Primary.End)
		}
		for _, requirement := range function.Requirements {
			span := requirement.Origin.Primary
			fmt.Fprintf(&out, "    requirement name=%s parameters=%v result=%d effect=%d origin_file=%d origin_start=%d origin_end=%d", requirement.Name, requirement.Parameters, requirement.Result, requirement.Effect, span.File, span.Start, span.End)
			dumpOperationLiterals(&out, requirement)
			if requirement.Fallible {
				out.WriteString(" fallible=true")
			}
			if requirement.UFCS {
				out.WriteString(" ufcs=true")
			}
			out.WriteByte('\n')
		}
		for _, requirement := range function.FieldRequirements {
			span := requirement.Origin.Primary
			fmt.Fprintf(&out, "    field_requirement receiver=%d name=%q result=%d origin_file=%d origin_start=%d origin_end=%d\n", requirement.Receiver, requirement.Name, requirement.Result, span.File, span.Start, span.End)
		}
	}

	out.WriteString("aliases:\n")
	for _, alias := range p.Aliases {
		fmt.Fprintf(&out, "  declaration=%d target=%d", alias.Declaration, alias.Target)
		if alias.NamedImportRHS.Valid() {
			fmt.Fprintf(&out, " named_import_rhs=%d", alias.NamedImportRHS)
		}
		if alias.InlineImportRHS.Valid() {
			fmt.Fprintf(&out, " inline_import_rhs=%d", alias.InlineImportRHS)
		}
		out.WriteByte('\n')
	}

	out.WriteString("expressions:\n")
	for _, expression := range p.Expressions {
		fmt.Fprintf(&out, "  %d scope=%d declaration=%d function=%d value=%d", expression.ID, expression.Scope, expression.Declaration, expression.Function, expression.Value)
		if c := expression.constant; c != nil {
			fmt.Fprintf(&out, " constant=%s definition=%v", c.spelling, c.definition)
			if c.computed {
				fmt.Fprintf(&out, " computed=true negative=%t", c.negative)
			}
		}
		if expression.Enum.Member != "" {
			fmt.Fprintf(&out, " enum=%s resolved_type=%d", expression.Enum, expression.ResolvedType)
		}
		if expression.Literal.Valid() {
			fmt.Fprintf(&out, " literal=%d literal_text=%q resolved_type=%d constructor=%d adaptation=%d", expression.Literal, expression.LiteralText, expression.ResolvedType, expression.Constructor, expression.Adaptation)
			if expression.Literal == LiteralString {
				fmt.Fprintf(&out, " literal_value=%q", expression.LiteralValue)
			}
			if expression.InsertedDefault {
				out.WriteString(" inserted_default=true")
			}
		}
		if expression.Name != "" {
			span := expression.Origin.Primary
			fmt.Fprintf(&out, " name=%q", expression.Name)
			if expression.Qualifier != "" {
				fmt.Fprintf(&out, " qualifier=%s", expression.Qualifier)
			}
			if expression.ImportPath != "" {
				fmt.Fprintf(&out, " import_path=%q import_module=%d", expression.ImportPath, expression.ImportModule)
			}
			fmt.Fprintf(&out, " origin_file=%d origin_start=%d origin_end=%d", span.File, span.Start, span.End)
		}
		out.WriteByte('\n')
	}

	out.WriteString("defaults:\n")
	for _, defaultValue := range p.Defaults {
		if defaultValue.InsertedDefault {
			fmt.Fprintf(&out, "  inserted_default=%d\n", defaultValue.ID)
		}
		fmt.Fprintf(&out, "  %d expression=%d scope=%d origin_file=%d origin_start=%d origin_end=%d\n", defaultValue.ID, defaultValue.Expression, defaultValue.Scope, defaultValue.Origin.Primary.File, defaultValue.Origin.Primary.Start, defaultValue.Origin.Primary.End)
	}

	for _, call := range p.Intrinsics {
		sig := call.Signature
		fmt.Fprintf(&out, "intrinsic owner=%d internal.%s inputs=%s,%s,%s operands=%v result=%s checked=%t file=%d start=%d\n", call.Owner, sig.Name, sig.Inputs[0].StorageName(), sig.Inputs[1].StorageName(), sig.Inputs[2].StorageName(), call.Operands, sig.Result.StorageName(), sig.Checked, call.Origin.Primary.File, call.Origin.Primary.Start)
	}
	out.WriteString("calls:\n")
	for _, call := range p.Calls {
		if call.Constructed.Valid() {
			fmt.Fprintf(&out, " constructed=%d", call.Constructed)
		}
		if call.CallReceiver {
			fmt.Fprintln(&out, "  ufcs receiver=call-result")
		} else if call.Receiver != "" {
			fmt.Fprintf(&out, "  ufcs receiver=%s\n", call.Receiver)
		}
		if s := call.arrayShift; s != nil {
			fmt.Fprintf(&out, "  array_return_call=%s owner=%d callee=%d result=%d written=%t receiver=%t left=%s@%v right=%s@%v slot=%d\n", s.Operator, s.Owner, s.Callee, s.Result, s.written, s.receiver, s.leftName, s.Left, s.Parameter, s.Right, s.Slot)
		}
		if c := call.Indirect; c != nil {
			fmt.Fprintf(&out, "  parameter_call owner=%d slot=%d type=%d result=%d\n", c.Owner, c.Position, c.Type, c.Result)
		}
		if c := call.Indexed; c != nil {
			fmt.Fprintf(&out, "  indexed_call owner=%d array=%d key=%s element=%d result=%d\n", c.Owner, c.Array, c.Key, c.Element, c.Result)
		}
		if call.DeferredOwner.Valid() {
			fmt.Fprintf(&out, "  deferred_selector owner=%d\n", call.DeferredOwner)
		}
		fmt.Fprintf(&out, "  %d scope=%d callee=%d qualifier=%s name=%s curry=%t overload_selectors=%v arguments=[", call.ID, call.Scope, call.Callee, call.Qualifier, call.Name, call.Curry, call.SelectorTypes)
		for i, argument := range call.Arguments {
			if i > 0 {
				out.WriteString(",")
			}
			if argument.Ordinal != nil {
				fmt.Fprintf(&out, "ordinal=%d:", *argument.Ordinal)
			}
			fmt.Fprintf(&out, "%s:%d:literal=%d:template=%t", argument.Name, argument.Type, argument.Literal, argument.LiteralTemplate)
			if argument.Enum != nil {
				fmt.Fprintf(&out, ":enum=%s", *argument.Enum)
			}
			for _, u := range call.LocalTemplates {
				if u.Argument == i {
					fmt.Fprintf(&out, ":owner=%d:local=%q@%v:initializer=%q@%v:use=%v", u.Owner, u.Name, u.Definition, u.Text, u.Initializer, u.Use)
				}
			}
			if argument.FoldedSource != "" {
				fmt.Fprintf(&out, ":folded=%q", argument.FoldedSource)
				if f := argument.fold; f != nil && len(f.reads) > 0 {
					fmt.Fprintf(&out, ":reads=%+v", f.reads)
				}
			}
			if literal := argument.IntegerLiteral; literal != nil {
				dumpIntegerLiteral(&out, literal)
			}
			if s := argument.StringLiteral; s != nil {
				fmt.Fprintf(&out, ":string=%q value=%q at=%v", s.Text, s.Value, s.Origin.Primary)
			}
			if argument.Callback != nil {
				cb := argument.Callback
				if e := cb.Expression; e != nil {
					fmt.Fprintf(&out, ":specialization owner=%d definition=%d site=%d:%d..%d types=%v parameters=%q fields=%q", e.Owner, e.Definition, e.Site.Primary.File, e.Site.Primary.Start, e.Site.Primary.End, e.TypeArguments, e.Parameters, e.Fields)
					if len(e.CaptureSites) != 0 {
						fmt.Fprintf(&out, " capture_sites=%v", e.CaptureSites)
					}
					out.WriteString(" body=")
					for _, group := range []struct {
						label string
						items []ScalarStatement
					}{{"capture", e.Captures}, {"stmt", e.Flow}} {
						for _, item := range group.items {
							fmt.Fprintf(&out, "%s:%s@%d..%d=", group.label, item.Name, item.Site.Primary.Start, item.Site.Primary.End)
							if item.Mutable {
								out.WriteString("mut ")
							}
							dumpArraySteps(&out, item.Value)
							if len(item.Return) != 0 {
								out.WriteString(" return=")
								dumpArraySteps(&out, item.Return)
							}
							out.WriteString("; ")
						}
					}
					dumpArraySteps(&out, e.Body)
				} else {
					fmt.Fprintf(&out, ":callback={Function:%d Name:%s}", cb.Function, cb.Name)
				}
			}
			if argument.FromCall.Valid() {
				fmt.Fprintf(&out, ":from_call=%d", argument.FromCall)
			}
			if a := argument.Array; a != nil && a.Local != 0 {
				fmt.Fprintf(&out, ":array_ref owner=%d local@%d", a.Owner, a.Local)
				if a.ShiftSite.Valid() {
					fmt.Fprintf(&out, " shift_site=%v", a.ShiftSite)
				}
			} else if a != nil && a.Init != nil {
				fmt.Fprintf(&out, ":array owner=%d length=%d fill=%t", a.Owner, a.Init.Length, a.Init.Fill)
				dumpGenerator(&out, a.Init)
				for _, e := range a.Init.Elements {
					dumpArrayElement(&out, e)
				}
			}
			if argument.Literal == LiteralBoolean {
				fmt.Fprintf(&out, ":bool=%d", argument.BooleanValue)
			}
		}
		out.WriteString("]")
		if call.SelectorRest != 0 {
			fmt.Fprintf(&out, " rest_selector=%d", call.SelectorRest)
		}
		if call.Shorthand {
			out.WriteString(" shorthand=true")
		}
		if p.visibleArrayGeneric(call) {
			result := p.FindCallCandidatesWithResolution(call)
			for _, binding := range result.GenericBindings {
				if fn, ok := p.Functions.Find(binding.Candidate); ok && p.hasArrayBinder(fn) {
					fmt.Fprintf(&out, " array_generic=%d types=%v deferred=%t", binding.Candidate, binding.TypeArguments, binding.Deferred)
				}
			}
		}
		out.WriteString("\n")
	}

	out.WriteString("import_aliases:\n")
	for _, alias := range p.ImportAliases {
		fmt.Fprintf(&out, "  scope=%d name=%s module=%d declaration=%d source=%d", alias.Scope, alias.LocalName, alias.Module, alias.Declaration, alias.Source)
		if len(alias.Overloads) != 0 {
			fmt.Fprintf(&out, " overloads=%v", alias.Overloads)
		}
		if alias.Source == ImportAliasSourceSelective {
			span := alias.Origin.Primary
			fmt.Fprintf(&out, " import_path=%q export=%q origin_file=%d origin_start=%d origin_end=%d", alias.ImportPath, alias.ExportName, span.File, span.Start, span.End)
		}
		out.WriteByte('\n')
	}

	out.WriteString("literal_defaults:\n")
	fmt.Fprintf(&out, "  int=%d int_constructor=%d float=%d float_constructor=%d\n", p.LiteralDefaults.Int, p.LiteralDefaults.IntConstructor, p.LiteralDefaults.Float, p.LiteralDefaults.FloatConstructor)

	out.WriteString("module_resolution:\n")
	fmt.Fprintf(&out, "  program_root=%s search_paths=%v\n", p.ModuleResolution.ProgramRoot, p.ModuleResolution.SearchPaths)

	out.WriteString("prolog:\n")
	fmt.Fprintf(&out, "  enabled=%t modules=%v architecture=%s\n", p.Prolog.Enabled, p.Prolog.Modules, p.Prolog.Architecture)

	out.WriteString("diagnostics:\n")
	for _, diagnostic := range p.Diagnostics {
		originPath := ""
		if file, ok := p.SourceFiles.Find(diagnostic.Origin.Primary.File); ok {
			originPath = file.Path
		}
		fmt.Fprintf(&out, "  severity=%d code=%s message=%s origin_file=%d origin_path=%s origin_start=%d origin_end=%d canonical_module=%d canonical_declaration=%d import_path=%s import_candidates=%v import_search_roots=%v import_resolved_path=%s\n", diagnostic.Severity, diagnostic.Code, diagnostic.Message, diagnostic.Origin.Primary.File, originPath, diagnostic.Origin.Primary.Start, diagnostic.Origin.Primary.End, diagnostic.CanonicalModule, diagnostic.CanonicalDeclaration, diagnostic.ImportPath, diagnostic.ImportCandidates, diagnostic.ImportSearchRoots, diagnostic.ImportResolvedPath)
	}

	return out.String()
}

func dumpTupleBodyNested(body *TupleBody) []string {
	if body == nil || body.Nested == nil {
		return nil
	}
	out := make([]string, len(body.Nested))
	for i, nested := range body.Nested {
		if nested == nil {
			continue
		}
		out[i] = fmt.Sprintf("m=%v", nested.Members)
	}
	return out
}
func dumpArrayElement(out *strings.Builder, e ArrayElement) {
	fmt.Fprintf(out, " [%d", e.Type)
	if e.Label != "" {
		fmt.Fprintf(out, " label=%q", e.Label)
	}
	if e.Computation != nil {
		dumpArraySteps(out, e.Computation)
	} else if e.Nested != nil {
		fmt.Fprintf(out, " array_init length=%d fill=%t", e.Nested.Length, e.Nested.Fill)
		for _, child := range e.Nested.Elements {
			dumpArrayElement(out, child)
		}
	} else if e.Fields != nil {
		for _, field := range e.Fields {
			dumpArrayElement(out, field)
		}
	} else {
		fmt.Fprintf(out, " %q ctor=%d", e.Text, e.Constructor)
	}
	out.WriteByte(']')
}
func dumpArraySteps(out *strings.Builder, steps []ArrayStep) {
	out.WriteString("[")
	for _, s := range steps {
		switch {
		case s.Literal != nil:
			dumpArrayElement(out, *s.Literal)
		case s.BranchIt:
			fmt.Fprintf(out, " guard-it:%d", s.Type)
		case s.InputMember != 0 && s.Parameter != "":
			fmt.Fprintf(out, " %s@%d.%d:%d", s.Parameter, s.Binding, s.InputMember-1, s.Type)
		case s.Binding != 0:
			fmt.Fprintf(out, " local:%s@%d:%d", s.Parameter, s.Binding, s.Type)
		case s.InputMember != 0:
			fmt.Fprintf(out, " it.%d:%d", s.InputMember-1, s.Type)
		case s.Index:
			fmt.Fprintf(out, " index:%d", s.Type)
		case s.Parameter != "":
			fmt.Fprintf(out, " parameter:%s:%d", s.Parameter, s.Type)
		default:
			fmt.Fprintf(out, " %s:%d:%d", s.Operator, s.Callee, s.Type)
		}
	}
	out.WriteString("]")
}
func dumpGenerator(out *strings.Builder, a *ArrayInit) {
	if s := a.Shift; s != nil {
		fmt.Fprintf(out, " shift=%s owner=%d scope=%d callee=%d result=%d site=%v left=%v input=%d local@%d right=%v parameter=%s@%d element=%d", s.Operator, s.Owner, s.Scope, s.Callee, s.Result, a.Origin.Primary, s.Left, s.Input, s.Source.Local, s.Right, s.Parameter, s.Slot, s.Element)
		fmt.Fprintf(out, " checked=local@%d %s%v %s", s.producer, s.operator, s.middle, s.parameter)
		if s.prefix.Valid() || s.suffix.Valid() {
			fmt.Fprintf(out, " grouping=%v,%v", s.prefix, s.suffix)
		}
		if s.Source.ShiftSite.Valid() {
			fmt.Fprintf(out, " input_shift=%v", s.Source.ShiftSite)
		}
		if s.Source.Init != nil && s.Source.Init.Shift == nil {
			dumpGenerator(out, s.Source.Init)
		}
	}
	if g := a.Generator; g != nil {
		out.WriteString(" capacity=")
		dumpArraySteps(out, g.Capacity)
		fmt.Fprintf(out, " binder=%q generator=", g.Binder)
		dumpArraySteps(out, g.Body)
	}
}
