package ir

// ArrayPathStep records producers in evaluation order, then the local
// lifetimes ending at this boundary. A call references existing IR, not a
// second invocation. Release ends a local value, not necessarily its backing.
type ArrayPathStep struct {
	Guard     Span // zero for the normal tail
	Producers []ArrayProduction
	Release   []Span
}

type ArrayProduction struct {
	Site  Span
	Build ArrayStoragePlan // absent for an existing call result
	Call  ExprID
}

// Exactly one of Result and Parameter identifies the escaping value.
type ArrayExitPlan struct {
	Owner     FunctionID
	Steps     []ArrayPathStep
	Result    Span
	Parameter string
	Type      TypeID
}

func (g ArrayGuard) depth() int { return max(1, len(g.Blocks)) }

// PlanArrayExit consumes one entered depth per visited guard, stopping
// exactly at a taken exit. A guard without local blocks has one truth test.
// This models completed producers. Failure within a build uses its own
// initialized-prefix plan, not cleanup for a completed local.
func (p IndexedProgram) PlanArrayExit(owner FunctionID, entered []int) (ArrayExitPlan, bool) {
	fn, ok := p.Functions.Find(owner)
	if !ok || fn.Generic || fn.ResultPending || len(entered) > len(fn.ArrayGuards) {
		return ArrayExitPlan{}, false
	}
	d, ok := p.Declarations.Find(fn.Declaration)
	if !ok || !p.validArrayLocals(fn, d.Scope) || !p.validArrayGuards(fn, d.Scope) {
		return ArrayExitPlan{}, false
	}
	path := ArrayExitPlan{Owner: owner}
	var live []Span
	locals := fn.ArrayLocals
	for i := 0; i <= len(fn.ArrayGuards); i++ {
		var step ArrayPathStep
		var stages map[Span]int
		var exit ArrayGuard
		taken := i == len(fn.ArrayGuards)
		if !taken {
			if i >= len(entered) {
				return ArrayExitPlan{}, false
			}
			exit = fn.ArrayGuards[i]
			step.Guard = exit.Site
			depth := entered[i]
			if depth < 0 || depth > exit.depth() {
				return ArrayExitPlan{}, false
			}
			taken = depth == exit.depth()
			if taken && i+1 != len(entered) {
				return ArrayExitPlan{}, false
			}
			stages = exit.producerStages()
		} else {
			exit = ArrayGuard{Type: fn.arrayTailType(), Local: fn.ReturnedArray, Parameter: fn.ArrayTailParameter, Init: fn.BodyArray}
			if fn.ArrayReturn != nil {
				exit.Call = fn.ArrayReturn.Call
				exit.Value = fn.ArrayReturn.Site
			}
		}
		// Top-level producers before the test outlive a failed guard. Branch
		// producers are scoped to this attempt, including the outer-only case.
		mark := len(live)
		for len(locals) > 0 {
			l := &locals[0]
			site := l.site()
			if step.Guard.Valid() && site.Start >= step.Guard.End {
				break
			}
			locals = locals[1:]
			prod := ArrayProduction{Site: site, Call: l.Producer}
			branch := step.Guard.Valid() && step.Guard.contains(site)
			if branch {
				stage, found := stages[site]
				if !found {
					return ArrayExitPlan{}, false
				}
				if stage >= entered[i] {
					continue
				}
			} else {
				if step.Guard.Valid() && site.End > step.Guard.Start {
					return ArrayExitPlan{}, false
				}
				mark++
			}
			if !l.Producer.Valid() {
				prod.Build, ok = p.planArrayInit(owner, l.Type, &l.Init, site, true)
				if !ok {
					return ArrayExitPlan{}, false
				}
				if branch {
					prod.Build.Guard = step.Guard
					prod.Build.Block = exit.Blocks[stages[site]].Site
				}
			}
			live = append(live, site)
			step.Producers = append(step.Producers, prod)
		}
		if taken {
			mark = 0
			path.Type = exit.Type
			switch {
			case exit.Local != 0:
				for _, site := range live {
					if site.Start == exit.Local {
						path.Result = site
						break
					}
				}
				if !path.Result.Valid() {
					return ArrayExitPlan{}, false
				}
			case exit.Parameter != "":
				idx := namedParameterIndex(fn.Parameters, exit.Parameter)
				if idx < 0 || fn.Parameters[idx].Type != exit.Type {
					return ArrayExitPlan{}, false
				}
				path.Parameter = exit.Parameter
			case exit.Call.Valid():
				path.Result = exit.Value
				step.Producers = append(step.Producers, ArrayProduction{Site: exit.Value, Call: exit.Call})
			case exit.Init != nil:
				var plan ArrayStoragePlan
				if step.Guard.Valid() {
					plan, ok = p.guardReturnPlan(owner, exit)
				} else {
					plan, ok = p.PlanArrayReturn(owner)
				}
				if !ok {
					return ArrayExitPlan{}, false
				}
				path.Result = plan.Site
				step.Producers = append(step.Producers, ArrayProduction{Site: plan.Site, Build: plan})
			default:
				return ArrayExitPlan{}, false
			}
		}
		for j := len(live) - 1; j >= mark; j-- {
			if live[j] != path.Result {
				step.Release = append(step.Release, live[j])
			}
		}
		live = live[:mark]
		path.Steps = append(path.Steps, step)
		if taken {
			return path, true
		}
	}
	return ArrayExitPlan{}, false
}

func (p IndexedProgram) guardReturnPlan(owner FunctionID, g ArrayGuard) (ArrayStoragePlan, bool) {
	if g.Init == nil {
		return ArrayStoragePlan{}, false
	}
	a, ok := p.planArrayInit(owner, g.Type, g.Init, g.Value, false)
	if !ok {
		return ArrayStoragePlan{}, false
	}
	a.Guard = g.Site
	if n := len(g.Blocks); n > 0 {
		a.Block = g.Blocks[n-1].Site
	}
	return a, true
}
