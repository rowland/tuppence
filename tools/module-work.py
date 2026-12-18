"""Meter preloaded Check in a serial Go overlay; never time instrumented code."""
import json
from pathlib import Path
import subprocess
import tempfile

root = Path(__file__).resolve().parents[1] / 'tup'
with tempfile.TemporaryDirectory() as tmp:
    files = {}

    def put(name, text):
        path = Path(tmp) / Path(name).name
        path.write_text(text)
        files[str(root / name)] = str(path)

    def count(name, anchor, code):
        key = root / 'ir' / name
        text = Path(files.get(str(key), key)).read_text()
        if text.count(anchor) != 1:
            raise ValueError((name, anchor))
        put('ir/' + name, text.replace(anchor, anchor + '\n' + code + '\n'))

    put('ir/inventory_meter.go', '''package ir
    type InventoryCounts struct {Valid, Builds, Modules, Files, Decls, Types, Families int}
    var Counts InventoryCounts
    var validating int
    func InventoryControl(p IndexedProgram) {
        validating++
        p.Modules.Find(0); p.SourceFiles.Find(0)
        validating--
        p.Declarations.Find(0); p.Types.Find(0)
    }
    ''')
    count('semantic.go', 'func (p IndexedProgram) Valid() bool {',
          'Counts.Valid++; validating++; defer func(){validating--}()')
    count('query.go', 'func (p IndexedProgram) Query() Query {', 'Counts.Builds++')
    count('module_table.go', 'func (t ModuleTable) Find(id ModuleID) (Module, bool) {\n\tfor _, module := range t {',
          'if validating>0 {Counts.Modules++}')
    count('source_files.go', 'func (t SourceFileTable) Find(id FileID) (SourceFile, bool) {\n\tfor _, file := range t {',
          'if validating>0 {Counts.Files++}')
    count('declaration_table.go', 'for i := range t {', 'Counts.Decls++')

    count('type_table.go', 'func (t TypeTable) Find(id TypeID) (Type, bool) {\n\tfor _, typ := range t {', 'Counts.Types++')
    count('overload_selectors.go', 'for i := range existing {', 'Counts.Families++')
    count('overload_selectors.go', 'candidate := &pending[i]', 'Counts.Families++')
    put('compiler/inventory_meter_test.go', '''package compiler
    import ("testing";"github.com/rowland/tuppence/tup/ir")
    func TestInventoryMeter(t *testing.T) {
        for _,m:=range []int{1,8,32,64,128,256} {
            g:=scaleLoad(t, inventoryTarget(t,m,256,256,1,false))
            ir.Counts=ir.InventoryCounts{}
            p:=scaleCheck(t,g)
            c:=ir.Counts
            t.Logf("providers=%d %+v",m,c)
            ir.Counts=ir.InventoryCounts{}
            inventoryVerify(t,p,m,256,256,1)
            if ir.Counts.Valid!=1 || ir.Counts.Builds!=2 {t.Fatal("inactive pass meter",ir.Counts)}
            if c.Decls!=0 || c.Families!=len(p.Functions) {t.Errorf("repeated family or identity scan: %+v",c)}
            if c.Files!=0 || c.Modules!=0 {t.Errorf("raw ownership scan: %+v",c)}
            if c.Valid!=2 || c.Builds!=3 {t.Errorf("repeated installation work: %+v",c)}
            ir.Counts=ir.InventoryCounts{}
            ir.InventoryControl(p)
            x:=ir.Counts
            if x.Modules!=len(p.Modules) || x.Files!=len(p.SourceFiles) ||
                x.Decls<len(p.Declarations) || x.Types<len(p.Types) || c.Families==0 {
                t.Fatal("inactive meter",x,c)
            }
        }
    }
    ''')
    cfg = Path(tmp) / 'overlay.json'
    cfg.write_text(json.dumps({'Replace': files}))
    subprocess.run(['go', 'test', '-overlay', str(cfg), './compiler', '-run',
                    '^TestInventoryMeter$', '-v', '-count=1'], cwd=root, check=True)
