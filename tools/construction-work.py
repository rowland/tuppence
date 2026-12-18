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

    def edit(name, anchor, replacement):
        key = root / 'ir' / name
        text = Path(files.get(str(key), key)).read_text()
        if text.count(anchor) != 1:
            raise ValueError((name, anchor))
        put('ir/' + name, text.replace(anchor, replacement))

    def count(name, anchor, code):
        edit(name, anchor, anchor + '\n' + code + '\n')

    put('ir/construction_meter.go', '''package ir
    import ("runtime"; "unsafe"; "strings"; "slices")
    type Movement struct {Cloned, Moved, Added, Edited, Bytes int}
    type Work struct {
        Tables map[string]*Movement
        Callers map[string][3]int // requests, misses, raw comparisons
        Builds, Indexed, Signatures, Rejected, Shapes, Queries, Rows int
    }
    var Meter Work
    var stage string
    func ResetMeter(){Meter=Work{Tables:map[string]*Movement{},Callers:map[string][3]int{}}}
    func init(){ResetMeter()}
    func MovementControl() bool {
        ResetMeter()
        s:=cloneRows("control",[]int{1,2})
        _=addRows("control",s[:2:2],3)
        m:=movement("control")
        return m.Cloned==2 && m.Moved==2 && m.Added==1 && m.Bytes==4*int(unsafe.Sizeof(int(0)))
    }
    func movement(name string)*Movement {
        if Meter.Tables[name]==nil {Meter.Tables[name]=new(Movement)}
        return Meter.Tables[name]
    }
    func cloneRows[S ~[]E,E any](name string,s S) S {
        m:=movement(name);m.Cloned+=len(s);m.Bytes+=len(s)*int(unsafe.Sizeof(*new(E)))
        return slices.Clone(s)
    }
    func addRows[S ~[]E,E any](name string,s S, suffix ...E) S {
        m:=movement(name);m.Added+=len(suffix)
        if len(s)+len(suffix)>cap(s){m.Moved+=len(s);m.Bytes+=len(s)*int(unsafe.Sizeof(*new(E)))}
        return append(s,suffix...)
    }
    func raw(rows int, miss bool){
        var pc [12]uintptr
        frames:=runtime.CallersFrames(pc[:runtime.Callers(2,pc[:])]);key:=stage
        for i:=0;i<3;i++ {f,more:=frames.Next();if i>0 {key+="/"+strings.TrimPrefix(f.Function,"github.com/rowland/tuppence/tup/ir.")} ;if !more {break}}
        v:=Meter.Callers[key];v[0]++;if miss {v[1]++};v[2]+=rows;Meter.Callers[key]=v;Meter.Rows+=rows
    }
    ''')
    for file, anchor, phase in [
            ('semantic.go', 'func (p IndexedProgram) Valid() bool {', 'valid'),
            ('parsed_functions.go', 'phase *signaturePhase) (installed bool, reported []Diagnostic) {', 'signature')]:
        count(file, anchor, f'previous:=stage;stage="{phase}"; defer func(){{stage=previous}}()')
    count('parsed_functions.go', 'var exportDiagnostics []Diagnostic',
          'defer func(){if !installed {Meter.Rejected++}}()')
    count('signature_phase.go', 'func newSignaturePhase(p IndexedProgram) *signaturePhase {', 'Meter.Signatures++')
    count('query.go', 'func positions[T any, K comparable](rows []T, key func(T) K) map[K]int {',
          'Meter.Builds++;Meter.Indexed+=len(rows)')
    count('query.go', 'func (p IndexedProgram) findType(id TypeID) (Type, bool) {', 'Meter.Queries++')
    count('parsed_functions.go', 'func (types TypeTable) bodyShape(t Type) TypeID {\n\tfor _, old := range types {', 'Meter.Shapes++')
    count('overload_selectors.go', 'existing[member.functionIdx].OverloadSelectors = selectors', 'movement("Functions").Edited++')
    edit('type_table.go', 'for _, typ := range t {\n\t\tif typ.ID == id {',
         'for i, typ := range t {\n if typ.ID == id {raw(i+1,false)')
    edit('type_table.go', 'return Type{}, false', 'raw(len(t),true);return Type{}, false')
    f = 'parsed_functions.go'
    for table, source in [('Scopes', 'program.Scopes'), ('Functions', 'staged.Functions'),
                          ('Scopes', 'staged.Scopes'), ('Entries', 'staged.Scopes[rootIndex].Entries')]:
        edit(f, f'slices.Clone({source})', f'cloneRows("{table}",{source})')
    count(f, 'staged.Scopes[rootIndex].Entries = cloneRows("Entries",staged.Scopes[rootIndex].Entries)',
          'movement("Scopes").Edited++')
    for table, arg in [('Scopes', 'Scope{ID: id'), ('Declarations', 'candidate.declaration'),
                       ('Functions', 'candidate.function'), ('Types', 'stagedTypes...'),
                       ('Types', 't)'), ('TypeReferences', 'publishedResolved...'),
                       ('Scopes[i].Entries', 'candidate.entry')]:
        edit(f, f'append(staged.{table}, {arg}',
             f'addRows("{table.split(".")[-1]}",staged.{table}, {arg}')
    put('compiler/construction_meter_test.go', '''package compiler
    import ("testing";"github.com/rowland/tuppence/tup/ir")
    func TestConstructionMeter(t *testing.T){
        if !ir.MovementControl(){t.Fatal("inactive movement control")}
        for _,axis:=range []string{"types","joint","uses"} {
            for _,size:=range []int{1,64,128,256} {
                m,k,n,u:=1,size,256,1
                if axis=="joint" {m,n=size,size}
                if axis=="uses" {m,k,u=8,256,size}
                g:=scaleLoad(t,inventoryTarget(t,m,k,n,u,axis=="uses"))
                ir.ResetMeter();p:=scaleCheck(t,g);c:=ir.Meter;ir.ResetMeter()
                inventoryVerify(t,p,m,k,n,u)
                t.Logf("%s/%d scopes/decls/functions/types/refs=%d/%d/%d/%d/%d %+v",axis,size,len(p.Scopes),len(p.Declarations),len(p.Functions),len(p.Types),len(p.TypeReferences),c)
                for name,x:=range c.Tables {t.Logf("%s %+v",name,*x)}
                if c.Signatures!=1 || c.Builds==0 || c.Indexed==0 || c.Queries==0 || c.Tables["Functions"].Added!=len(p.Functions) {t.Fatal("inactive meter",c)}
                inventory:=len(p.Scopes)+len(p.Functions)+len(p.Types)+len(p.Declarations)+len(p.TypeReferences)
                moved:=0
                for _,x:=range c.Tables {moved+=x.Cloned+x.Moved}
                if moved>6*inventory+32 {t.Errorf("signature prefix movement %d for %d rows",moved,inventory)}
                if c.Rows>c.Queries+8 {t.Errorf("raw type work %d for %d identity requests",c.Rows,c.Queries)}
                if c.Builds>40 || c.Indexed>12*inventory {t.Errorf("position rebuilds %+v",c)}
                ir.ResetMeter();p.Types.Find(0);p.Types.Find(p.Types[len(p.Types)-1].ID)
                if ir.Meter.Rows!=2*len(p.Types){t.Fatal("raw control",ir.Meter)}
            }
        }
    }
    ''')
    count('signature_phase_test.go', 'func TestSignaturePhaseRollback(t *testing.T) {',
          'ResetMeter(); defer func(){if Meter.Rejected!=2 {t.Fatal(Meter)}; t.Logf("rollback %+v",Meter);for name,x:=range Meter.Tables {t.Logf("%s %+v",name,*x)}}()')
    put('ir/missing_meter_test.go', '''package ir
    import "testing"
    func TestMissingMeter(t *testing.T){
        for _,n:=range []int{64,128,256}{
            p:=IndexedProgram{}
            for i:=0;i<n;i++ {p.Types=append(p.Types,Type{ID:TypeID(2*i+1)})}
            phase:=newSignaturePhase(p);p.builderRows=&phase.rows
            ResetMeter()
            for i:=0;i<n;i++ {
                if _,ok:=p.findType(TypeID(2*i));ok {t.Fatal(i)}
                if v,ok:=p.findType(TypeID(2*i+1));!ok || v.ID!=TypeID(2*i+1){t.Fatal(i)}
            }
            if Meter.Queries!=2*n || Meter.Rows!=0 || Meter.Builds!=0 {t.Errorf("hit/miss work n=%d %+v",n,Meter)}
        }
    }
    ''')
    cfg = Path(tmp) / 'overlay.json'
    cfg.write_text(json.dumps({'Replace': files}))
    subprocess.run(['go', 'test', '-overlay', str(cfg), '-p=1', './ir', './compiler', '-run',
                    '^(TestConstructionMeter|TestSignaturePhaseRollback|TestMissingMeter)$', '-v', '-count=1'], cwd=root, check=True)
