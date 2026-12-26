package ir

// IntegerDefaults resolves omitted slots without adding synthetic source arguments.
// Only fixed, definition-site Int literals with representation constructors
// can be materialized without evaluating a default expression at each call.
func (p IndexedProgram) IntegerDefaults(op BodyOperation) ([]ResolvedCallArgument, bool) {
	plan := op.Plan
	fn, ok := p.findFunction(plan.Function)
	if !ok || fn.GeneratedConstructor || fn.Any || plan.Rest != nil || len(plan.Defaults) == 0 ||
		len(plan.Arguments)+len(plan.Defaults) != len(fn.Parameters) || !p.validBodyCall(op) {
		return nil, false
	}
	return p.integerDefaults(fn, plan)
}

// Use the original signature, before specialization replaces binder types.
// The plan comes from resolution, not a caller-supplied list of slots.
func (p IndexedProgram) integerDefaults(fn Function, plan ResolvedCallPlan) ([]ResolvedCallArgument, bool) {
	decl, ok := p.findDeclaration(fn.Declaration)
	if !ok || len(fn.defaultSpans) != len(fn.Parameters) {
		return nil, false
	}
	args := make([]ResolvedCallArgument, 0, len(plan.Defaults))
	for _, slot := range plan.Defaults {
		formal := fn.Parameters[slot.Parameter]
		d, found := p.Defaults.Find(slot.Default)
		e, exists := p.Expressions.Find(d.Expression)
		span := fn.defaultSpans[slot.Parameter]
		if !found || !exists || !d.matchesSource(e) || !d.Valid() || !e.Valid() || !d.InsertedDefault || !e.InsertedDefault ||
			d.Scope != decl.Scope || e.Scope != d.Scope || d.Origin.Primary != span || e.Origin.Primary != span ||
			!fn.Origin.Primary.contains(span) {
			return nil, false
		}
		if e.Literal != LiteralInteger || e.LiteralNegated || e.LiteralOutOfRange || e.LiteralAmbiguous ||
			!e.LiteralTemplate || e.Adaptation != AdaptLiteral || e.ResolvedType != formal.Type || !p.checkedScalar(formal.Type) {
			return nil, false
		}
		origin := e.Origin
		if e.constant != nil {
			// Computed defaults have no source literal to replay.
			if e.constant.computed {
				return nil, false
			}
			origin = Origin{Primary: e.constant.definition}
		}
		if int(origin.Primary.End-origin.Primary.Start) != len(e.LiteralText) {
			return nil, false
		}
		source, ok := integerArgumentAt(e.LiteralText, origin)
		if !ok || source.LiteralNegated || source.LiteralApplicability != e.LiteralApplicability {
			return nil, false
		}
		ctor, ok := p.defaultLiteralConstructor(CallExpr{Scope: d.Scope}, source, formal.Type)
		provider, found := p.findFunction(ctor)
		if !ok || !found || ctor != e.Constructor || provider.Storage != StorageI64 {
			return nil, false
		}
		args = append(args, ResolvedCallArgument{
			Parameter: slot.Parameter, Source: source, Adaptation: AdaptLiteral,
			Constructor: ctor, Storage: provider.Storage, ResolvedType: formal.Type,
		})
	}
	return args, true
}
