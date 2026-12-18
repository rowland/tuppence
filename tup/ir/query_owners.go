package ir

import "sort"

type bodyScopeMatch struct {
	id     ScopeID
	unique bool
}

func indexBodyScopes(scopes ScopeTable) map[FunctionID]bodyScopeMatch {
	m := make(map[FunctionID]bodyScopeMatch)
	for _, s := range scopes {
		if s.Kind == ScopeFunction {
			_, seen := m[s.Function]
			m[s.Function] = bodyScopeMatch{s.ID, !seen}
		}
	}
	return m
}

// Source functions are nested or disjoint. Sort outer before inner for a
// common start; equal spans prefer the last table row, like templateFunction.
type functionSpan struct {
	Span
	position, parent int
}

func indexFunctionSpans(functions FunctionTable) map[FileID][]functionSpan {
	files := make(map[FileID][]functionSpan)
	for i := range functions {
		fn := &functions[i]
		if fn.GeneratedConstructor {
			continue
		}
		s := fn.Origin.Primary
		files[s.File] = append(files[s.File], functionSpan{s, i, -1})
	}
	for file, spans := range files {
		orderFunctionSpans(spans)
		for i, s := range spans {
			parent := i - 1
			for parent >= 0 && spans[parent].End <= s.Start {
				parent = spans[parent].parent
			}
			if !functions[s.position].ID.Valid() || s.End < s.Start || parent >= 0 && spans[parent].End < s.End {
				// Crossing spans and invalid IDs require the original table order.
				files[file] = nil
				break
			}
			spans[i].parent = parent
		}
	}
	return files
}

// Stable byte passes keep setup linear even for a reordered function table.
// Eight passes return the result to the original slice. Skip sorted files.
func orderFunctionSpans(spans []functionSpan) {
	key := func(s functionSpan) uint64 { return uint64(s.Start)<<32 | uint64(^s.End) }
	if sort.SliceIsSorted(spans, func(i, j int) bool { return key(spans[i]) < key(spans[j]) }) {
		return
	}
	tmp := make([]functionSpan, len(spans))
	for shift := 0; shift < 64; shift += 8 {
		var offsets [256]int
		for _, s := range spans {
			offsets[byte(key(s)>>shift)]++
		}
		start := 0
		for i, n := range offsets {
			offsets[i] = start
			start += n
		}
		for _, s := range spans {
			b := byte(key(s) >> shift)
			tmp[offsets[b]] = s
			offsets[b]++
		}
		spans, tmp = tmp, spans
	}
}

func spansOwner(functions FunctionTable, spans []functionSpan, at Span) FunctionID {
	end := sort.Search(len(spans), func(i int) bool { return spans[i].Start > at.Start })
	for i := end - 1; i >= 0; i = spans[i].parent {
		if spans[i].contains(at) {
			return functions[spans[i].position].ID
		}
	}
	return 0
}
