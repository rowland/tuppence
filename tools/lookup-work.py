"""Run single-threaded lookup counters via Go overlay; never ship hooks."""
from pathlib import Path
import json
import subprocess
import tempfile

root = Path(__file__).resolve().parents[1] / "tup"
with tempfile.TemporaryDirectory() as scratch:
    replacements = {}

    def overlay(name, text):
        path = Path(scratch) / Path(name).name
        path.write_text(text)
        replacements[str(root / name)] = str(path)

    def count(file, anchor, field):
        text = Path(replacements.get(str(root / file), root / file)).read_text()
        if text.count(anchor) != 1:
            raise ValueError(anchor)
        overlay(file, text.replace(anchor, anchor + "\n LookupWork." + field + "++"))

    count("ir/query_functions.go", "for i, fn := range p.Functions {", "Rows")
    count("ir/query_functions.go", "for _, i := range p.index.direct[scopedFunctionName{current.ID, c.Name}] {", "Rows")
    count("ir/declaration_table.go", "for i := range t {", "Comparisons")
    count("ir/query.go", "func (p IndexedProgram) Query() Query {", "Builds")
    overlay("ir/work.go", "package ir\ntype Work struct { Rows, Comparisons, Builds int }; var LookupWork Work\n")
    overlay("compiler/work_test.go", r'''package compiler
import("testing"; "github.com/rowland/tuppence/tup/ir")
func TestLookupWork(t *testing.T) {
 for _, n := range []int{0,64,256,1024,2048} {
  p:=scaleCheck(t, unrelatedGraph(t,n))
  if len(p.Functions)!=n+2 || len(p.Calls)!=1 || !p.Valid(){ t.Fatal(n) }
  ir.LookupWork=ir.Work{}
  q:=p.Query()
  if ir.LookupWork.Builds!=1 {t.Fatal(ir.LookupWork)}
  for _, name:=range []string{"take","missing"} {
   c:=p.Calls[0]; c.Name=name
   ir.LookupWork=ir.Work{}
   ids:=p.FindCallCandidates(c)
   w:=ir.LookupWork
   t.Logf("%d %s %+v",n,name,w)
   if (name=="take" && (len(ids)!=1 || ids[0]!=p.Functions[n].ID)) || (name=="missing" && len(ids)!=0){t.Fatal(ids)}
   if w.Rows!=n+2 || w.Comparisons<(n+2)*(n+3)/2 || w.Builds!=0 {t.Error("missing baseline work",w)}
   ir.LookupWork=ir.Work{}
   got:=q.FindCallCandidates(c)
   w=ir.LookupWork
   t.Logf("indexed %d %s %+v",n,name,w)
   if len(got)!=len(ids) || len(got)>0 && got[0]!=ids[0] || w.Rows!=len(ids) || w.Comparisons!=0 || w.Builds!=0 {t.Fatal(got,w)}
  }
 }
}
''')
    config = Path(scratch) / "overlay.json"
    config.write_text(json.dumps({"Replace": replacements}))
    subprocess.run(["go", "test", "-overlay", str(config), "./compiler", "-run", "^TestLookupWork$", "-count=1", "-v"], cwd=root, check=True)
