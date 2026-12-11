package ir

import (
	"slices"
	"testing"

	"github.com/rowland/tuppence/tup/ast"
	"github.com/rowland/tuppence/tup/parse"
	"github.com/rowland/tuppence/tup/source"
)

func TestParsedNestedTupleTypeDeclarationInstalls(t *testing.T) {
	const input = "Int: type ()\n\nPairNest = type ((Int, Int), Int)\n"
	src := source.NewSource([]byte(input), "main.tup")
	module, err := parse.Module(src, ast.NewModule("main"))
	if err != nil {
		t.Fatal(err)
	}
	p, report, invalid := BuildIndexedProgramWithParsedModulesReport(
		[]string{"main.tup"},
		CompilationTarget{OS: "linux", Architecture: "amd64", PrimaryPath: "main"},
		PrologConfig{},
		map[ModuleID]*ast.Module{1: module},
		map[FileID]*source.Source{1: src},
	)
	if len(invalid) != 0 || len(report.Diagnostics) != 0 || !report.Valid() || !p.Valid() {
		t.Fatalf("nested tuple type declaration failed: invalid=%v diagnostics=%+v\n%s", invalid, report.Diagnostics, p.Dump())
	}
	intType, intOK := aliasTargetByName(p, "Int")
	pairNest, pairOK := aliasTargetByName(p, "PairNest")
	if !intOK || !pairOK {
		t.Fatalf("missing aliases: int=%v pair=%v\n%s", intOK, pairOK, p.Dump())
	}
	outer, ok := p.Types.Find(pairNest)
	if !ok || outer.Kind != TypeTuple || len(outer.Elements) != 2 || outer.Elements[1] != intType {
		t.Fatalf("PairNest outer tuple = %#v", outer)
	}
	inner, ok := p.Types.Find(outer.Elements[0])
	if !ok || inner.Kind != TypeTuple || !slices.Equal(inner.Elements, []TypeID{intType, intType}) {
		t.Fatalf("nested (Int, Int) member = %#v", inner)
	}
}

func TestParsedNestedTupleInNamedFieldInstalls(t *testing.T) {
	const input = "Int: type ()\n\nWrap = type (payload: ((Int, Int), Int))\n"
	src := source.NewSource([]byte(input), "main.tup")
	module, err := parse.Module(src, ast.NewModule("main"))
	if err != nil {
		t.Fatal(err)
	}
	p, report, invalid := BuildIndexedProgramWithParsedModulesReport(
		[]string{"main.tup"},
		CompilationTarget{OS: "linux", Architecture: "amd64", PrimaryPath: "main"},
		PrologConfig{},
		map[ModuleID]*ast.Module{1: module},
		map[FileID]*source.Source{1: src},
	)
	if len(invalid) != 0 || len(report.Diagnostics) != 0 || !report.Valid() || !p.Valid() {
		t.Fatalf("named field nested tuple failed: invalid=%v diagnostics=%+v\n%s", invalid, report.Diagnostics, p.Dump())
	}
	intType, intOK := aliasTargetByName(p, "Int")
	wrapType, wrapOK := aliasTargetByName(p, "Wrap")
	if !intOK || !wrapOK {
		t.Fatalf("missing aliases: int=%v wrap=%v\n%s", intOK, wrapOK, p.Dump())
	}
	wrap, ok := p.Types.Find(wrapType)
	if !ok || wrap.Kind != TypeTuple || len(wrap.Elements) != 1 || !slices.Equal(wrap.ElementNames, []string{"payload"}) {
		t.Fatalf("Wrap root tuple = %#v", wrap)
	}
	payloadNest, ok := p.Types.Find(wrap.Elements[0])
	if !ok || payloadNest.Kind != TypeTuple || len(payloadNest.Elements) != 2 || payloadNest.Elements[1] != intType {
		t.Fatalf("payload field nested outer = %#v", payloadNest)
	}
	inner, ok := p.Types.Find(payloadNest.Elements[0])
	if !ok || inner.Kind != TypeTuple || !slices.Equal(inner.Elements, []TypeID{intType, intType}) {
		t.Fatalf("payload nested (Int, Int) = %#v", inner)
	}
}
