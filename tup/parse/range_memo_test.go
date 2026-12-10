package parse

import (
	"fmt"
	"reflect"
	"sync"
	"testing"

	"github.com/rowland/tuppence/tup/tok"
)

func TestRangeMemoContracts(t *testing.T) {
	for _, input := range []string{"identifier", "!", "1..", "1..2", "(a, b)", "  identifier"} {
		t.Run(input, func(t *testing.T) {
			tokens, err := tok.Tokenize([]byte(input), "memo.tup")
			if err != nil {
				t.Fatal(err)
			}
			ctx := &parserContext{}
			want, wantRest, wantErr := ctx.rangeUncached(tokens)
			for i := 0; i < 2; i++ {
				got, rest, err := ctx.Range(tokens)
				if !reflect.DeepEqual(got, want) || fmt.Sprint(err) != fmt.Sprint(wantErr) || (err == ErrNoMatch) != (wantErr == ErrNoMatch) || !reflect.DeepEqual(rest, wantRest) || (rest == nil) != (wantRest == nil) || len(rest) != len(wantRest) || cap(rest) != cap(wantRest) {
					t.Fatalf("result differs for %q: %v %v", input, got, err)
				}
				if cap(rest) > 0 && &rest[:1][0] != &wantRest[:1][0] {
					t.Fatal("remainder backing address differs")
				}
			}
		})
	}
}

func TestRangeMemoKeysAndLimit(t *testing.T) {
	ts, err := tok.Tokenize([]byte("identifier other"), "memo.tup")
	if err != nil {
		t.Fatal(err)
	}
	ctx := &parserContext{}
	copies := append([]tok.Token(nil), ts...)
	for _, s := range [][]tok.Token{ts, ts[:len(ts):len(ts)], ts[:len(ts)-1], copies} {
		_, _, _ = ctx.Range(s)
	}
	// Compare distinct slice identities, including capacity, without assuming tokenizer capacity.
	unique := map[rangeKey]bool{}
	for _, s := range [][]tok.Token{ts, ts[:len(ts):len(ts)], ts[:len(ts)-1], copies} {
		unique[rangeKey{&s[0], len(s), cap(s)}] = true
	}
	if len(ctx.rangeNegative) != len(unique) {
		t.Fatalf("entries = %d, want %d", len(ctx.rangeNegative), len(unique))
	}
	before := len(ctx.rangeNegative)
	_, _, _ = ctx.Range(nil)
	_, _, _ = ctx.Range(ts[:0])
	if len(ctx.rangeNegative) != before {
		t.Fatal("empty slice cached")
	}
	for i := 0; i < rangeNegativeLimit+20; i++ {
		s := append([]tok.Token(nil), ts...)
		_, _, _ = ctx.Range(s)
	}
	if len(ctx.rangeNegative) != rangeNegativeLimit {
		t.Fatalf("cache size %d", len(ctx.rangeNegative))
	}
	other := &parserContext{}
	if len(other.rangeNegative) != 0 {
		t.Fatal("contexts share state")
	}
}

func TestRangeMemoSliceIdentity(t *testing.T) {
	tokens, err := tok.Tokenize([]byte("identifier other"), "memo.tup")
	if err != nil {
		t.Fatal(err)
	}
	backing := make([]tok.Token, len(tokens), len(tokens)+8)
	copy(backing, tokens)
	ctx := &parserContext{}
	for _, input := range [][]tok.Token{backing, backing[:len(backing):len(backing)], backing[:len(backing)-1], append([]tok.Token(nil), backing...)} {
		want, wantRest, wantErr := ctx.rangeUncached(input)
		for i := 0; i < 2; i++ {
			got, rest, err := ctx.Range(input)
			if !reflect.DeepEqual(got, want) || err != wantErr || len(rest) != len(wantRest) || cap(rest) != cap(wantRest) || (rest == nil) != (wantRest == nil) || (cap(rest) > 0 && &rest[:1][0] != &wantRest[:1][0]) {
				t.Fatalf("different result or remainder for len=%d cap=%d", len(input), cap(input))
			}
		}
	}
	if len(ctx.rangeNegative) != 4 {
		t.Fatalf("got %d entries, want 4", len(ctx.rangeNegative))
	}
}

func TestRangeMemoErrorsNotCached(t *testing.T) {
	for _, input := range []string{"1..", "1..2"} {
		tokens, err := tok.Tokenize([]byte(input), "memo.tup")
		if err != nil {
			t.Fatal(err)
		}
		ctx := &parserContext{}
		want, wantRest, wantErr := ctx.rangeUncached(tokens)
		for i := 0; i < 2; i++ {
			got, rest, err := ctx.Range(tokens)
			if !reflect.DeepEqual(got, want) || fmt.Sprint(err) != fmt.Sprint(wantErr) || !reflect.DeepEqual(rest, wantRest) || len(rest) != len(wantRest) || cap(rest) != cap(wantRest) || (rest == nil) != (wantRest == nil) || (cap(rest) > 0 && &rest[:1][0] != &wantRest[:1][0]) {
				t.Fatalf("mismatched result for %q", input)
			}
		}
		if len(ctx.rangeNegative) != 0 {
			t.Fatalf("cached error or AST for %q", input)
		}
	}
}

func TestRangeMemoSwitchRemainder(t *testing.T) {
	for _, input := range []string{"switch value { 1..2 { 3 } else { 4 } } trailing", "switch value { 1.. { 3 } } trailing"} {
		tokens, err := tok.Tokenize([]byte(input), "switch.tup")
		if err != nil {
			t.Fatal(err)
		}
		ctx := &parserContext{}
		want, wantRest, wantErr := ctx.SwitchExpression(tokens)
		got, rest, gotErr := ctx.SwitchExpression(tokens)
		if !reflect.DeepEqual(got, want) || fmt.Sprint(gotErr) != fmt.Sprint(wantErr) || !reflect.DeepEqual(rest, wantRest) || len(rest) != len(wantRest) || cap(rest) != cap(wantRest) || (rest == nil) != (wantRest == nil) || (cap(rest) > 0 && &rest[:1][0] != &wantRest[:1][0]) {
			t.Fatalf("switch differs after warming cache for %q", input)
		}
	}
}

func TestRangeMemoFreshContexts(t *testing.T) {
	tokens, err := tok.Tokenize([]byte("identifier"), "memo.tup")
	if err != nil {
		t.Fatal(err)
	}
	first, second := &parserContext{}, &parserContext{}
	first.Range(tokens)
	if len(first.rangeNegative) != 1 || len(second.rangeNegative) != 0 {
		t.Fatal("cache leaked across contexts")
	}
	second.Range(tokens)
	if len(second.rangeNegative) != 1 {
		t.Fatal("second context did not populate its cache")
	}
	delete(first.rangeNegative, rangeKey{&tokens[0], len(tokens), cap(tokens)})
	if len(second.rangeNegative) != 1 {
		t.Fatal("contexts share cache storage")
	}
}

func TestRangeMemoConcurrentContexts(t *testing.T) {
	ts, err := tok.Tokenize([]byte("identifier"), "memo.tup")
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ctx := &parserContext{}
			for j := 0; j < 10; j++ {
				_, _, err := ctx.Range(ts)
				if err != ErrNoMatch {
					t.Errorf("unexpected %v", err)
					return
				}
			}
		}()
	}
	wg.Wait()
}

func TestRangeRepeatedNoMatchAvoidsParsing(t *testing.T) {
	tokens, err := tok.Tokenize([]byte("identifier"), "memo.tup")
	if err != nil {
		t.Fatal(err)
	}
	ctx := &parserContext{}
	if _, _, err := ctx.Range(tokens); err != ErrNoMatch {
		t.Fatalf("got %v", err)
	}
	allocs := testing.AllocsPerRun(10, func() { _, _, _ = ctx.Range(tokens) })
	if allocs != 0 {
		t.Fatalf("repeated no-match allocates %v times; expected cached result", allocs)
	}
}
