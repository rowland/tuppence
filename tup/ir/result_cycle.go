package ir

import (
	"slices"
	"strings"
)

type resultLink struct {
	producer TypeID
	site     Span
}

// Each unresolved direct forwarder has one successor. Walk each path once,
// excluding incoming relays, and report at the first declaration in the
// cycle regardless of which relay discovered it. Never close a signature.
func (p IndexedProgram) resultCycles(bodies []parsedCallBody, links map[TypeID]resultLink) map[TypeID]Diagnostic {
	if len(links) == 0 {
		return nil
	}
	order := make(map[TypeID]int, len(links))
	for i, b := range bodies {
		order[p.Functions[b.index].Result] = i
	}
	seen := make(map[TypeID]bool, len(links))
	reports := make(map[TypeID]Diagnostic)
	for _, b := range bodies {
		id := p.Functions[b.index].Result
		var path []TypeID
		for !seen[id] {
			link, ok := links[id]
			if !ok {
				break
			}
			seen[id] = true
			path = append(path, id)
			id = link.producer
		}
		i := slices.Index(path, id)
		if i < 0 {
			continue
		}
		first := id
		for _, v := range path[i:] {
			if order[v] < order[first] {
				first = v
			}
		}
		var names []string
		for v := first; ; v = links[v].producer {
			fn := p.Functions[bodies[order[v]].index]
			decl, _ := p.findDeclaration(fn.Declaration)
			names = append(names, decl.Name)
			if links[v].producer == first {
				break
			}
		}
		chain := strings.Join(append(names, names[0]), " -> ")
		reports[first] = Diagnostic{Severity: SeverityError, Code: "RESULT_INFERENCE_CYCLE", Origin: Origin{Primary: links[first].site}, Message: "cannot infer errors from recursive returns (" + chain + "); write an explicit result type on " + names[0]}
	}
	return reports
}
