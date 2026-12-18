"""Instrument real Graph.Check work in a serial Go test, never in shipped code."""
from pathlib import Path
import json
import subprocess
import tempfile
import sys

root = Path(__file__).resolve().parents[1] / 'tup'
with tempfile.TemporaryDirectory() as tmp:
    replacements = {}

    def overlay(file, text):
        dest = Path(tmp) / Path(file).name
        dest.write_text(text)
        replacements[str(root / file)] = str(dest)

    def after(file, anchor, code):
        path = root / 'ir' / file
        text = Path(replacements.get(str(path), path)).read_text()
        if text.count(anchor) != 1:
            raise ValueError((file, anchor))
        overlay('ir/' + file, text.replace(anchor, anchor + '\n' + code))

    overlay('ir/check_work.go', '''package ir
    type CheckCounts struct { Builds, Nonempty, Setup, Queries, Direct, Owned, Parents, Scan, Linear, Comparisons, TupleComparisons, Rows, Delta, Installs int }
    var Measured CheckCounts
    var Winners [][]FunctionID
    var collecting bool
    func ResetCheckWork(){ Measured=CheckCounts{}; Winners=nil; collecting=false }
    ''')
    after('query.go', 'func (p IndexedProgram) Query() Query {', 'Measured.Builds++')
    after('query.go', 'func (p IndexedProgram) Query() Query {', 'if len(p.Functions)>0 {Measured.Nonempty++}')
    after('query.go', 'for _, f := range p.Functions {', 'Measured.Setup++')
    after('parsed_call_sites.go', 'prefixes := make(map[*ast.FunctionDeclaration]templatePrefix)', 'collecting=true')
    after('program_build.go', 'program.publishCheckedBodies(pending, selected)', 'collecting=false')
    after('program_build.go', 'program.lowerParsedPositionalTupleBodies(tupleBodies)', 'beforeTuples := Measured.Comparisons')
    after('program_build.go', 'program.installAnonymousResultConstructorsAndAttachBodies()', 'Measured.TupleComparisons = Measured.Comparisons - beforeTuples')
    after('call_site_selectors.go', 'result := p.FindCallCandidatesWithResolution(call)', 'Winners=append(Winners,result.Functions)')
    after('declaration_table.go', 'for i := range t {', 'Measured.Comparisons++; if collecting {Measured.Linear++}')
    for table, row in [('Function','function'), ('Scope','scope'), ('Type','typ')]:
        anchor = f'func (t {table}Table) Find(id {table}ID) ({table}, bool) {{\n\tfor _, {row} := range t {{'
        after(table.lower()+'_table.go', anchor, 'Measured.Rows++')
    after('query_growth.go', 'p.Functions = append(p.Functions, f)', 'if collecting {Measured.Installs++}')
    after('query_growth.go', 'for j, r := range p.delta.rows {', 'Measured.Delta++')
    for anchor, field in [
        ('func (p IndexedProgram) visibleFunctions(c CallExpr) iter.Seq2[int, int] {', 'Queries'),
        ('for _, i := range p.index.direct[scopedFunctionName{current.ID, c.Name}] {', 'Direct'),
        ('for _, i := range p.ownedPositions(memberName{p.memberOwner(owner), name}) {', 'Owned'),
        ('for depth := 0; ; depth++ {', 'Parents'),
    ]:
        after('query_functions.go', anchor, f'Measured.{field}++')
    for file, anchor in [('query_functions.go','for i, fn := range p.Functions {'),
                         ('query_functions.go','for i := range p.Functions {'),
                         ('result_type_constructors.go','for _, fn := range p.Functions {')]:
        after(file, anchor, 'Measured.Scan++')
    # Negative control: force the real compatibility scan in the overlay only.
    if '--mutate' in sys.argv:
        sys.argv.remove('--mutate')
        after('query_functions.go', 'func (p IndexedProgram) visibleFunctions(c CallExpr) iter.Seq2[int, int] {', 'if c.Name == "take" {p.index = nil}')
    replacements[str(root / 'compiler/check_work_test.go')] = str(Path(__file__).with_name('check-work_test.go').resolve())
    config = Path(tmp) / 'overlay.json'
    config.write_text(json.dumps({'Replace': replacements}))
    raise SystemExit(subprocess.run(['go','test','-overlay',str(config),'./compiler','-run','^TestProductionCheckWork$','-count=1','-v',*sys.argv[1:]],cwd=root).returncode)
