package cgen

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rowland/tuppence/tup/compiler"
	"github.com/rowland/tuppence/tup/ir"
)

func TestIntrinsicTemplates(t *testing.T) {
	var c strings.Builder
	c.WriteString(Preamble)
	names := map[string]bool{}
	var smoke strings.Builder
	for _, s := range ir.IntrinsicSignatures() {
		def, err := TemplateFor(s)
		if err != nil || def.Code == "" || names[def.Symbol] {
			t.Fatal(s, err)
		}
		names[def.Symbol] = true
		c.WriteString(def.Code)
		if s.Inputs[0] == ir.StorageBytes {
			continue
		}
		args := "6, 2"
		if s.Inputs[1] == 0 {
			args = "6"
		}
		fmt.Fprintf(&smoke, "{ %s out; assert(%s(%s, &out) == TU_OK); }\n", ctype(s.Result), def.Symbol, args)
	}
	if _, err := TemplateFor(ir.IntrinsicSignature{Name: "unknown"}); err == nil {
		t.Fatal("unknown signature")
	}
	c.WriteString("\n#include <assert.h>\nint main(void){\n")
	c.WriteString(smoke.String())
	c.WriteString(`
 uint8_t flag;
 int8_t i=11;
 int64_t x;
 uint64_t u;
 uint16_t bits;
 tu_bytes a={(const uint8_t*)"a\0b",3},b={(const uint8_t*)"\0b",2},empty={0},dest={0};
 assert(tu_eq_BYTES_BYTES_BOOL(a,b,&flag)==TU_OK && !flag);
 assert(tu_eq_BYTES_BYTES_BOOL(empty,empty,&flag)==TU_OK && flag);
 assert(tu_compare_to_BYTES_BYTES_I64(a,b,&x)==TU_OK && x==1);
 assert(tu_contains_BYTES_BYTES_BOOL(a,b,&flag)==TU_OK && flag);
 assert(tu_contains_BYTES_BYTES_BOOL(a,empty,&flag)==TU_OK && flag);
 assert(tu_index_BYTES_I64_U8(a,2,&flag)==TU_OK && flag=='b');
 assert(tu_index_BYTES_I64_U8(a,-1,&flag)==TU_ERROR);
 assert(tu_index_BYTES_I64_U8(a,3,&flag)==TU_ERROR);
 assert(tu_len_BYTES_I64(a,&x)==TU_OK && x==3);
 assert(tu_concat_BYTES_BYTES_BYTES(a,b,&dest)==TU_POLICY);
 assert(tu_slice_BYTES_I64_I64_BYTES(a,0,1,&dest)==TU_POLICY);
 assert(tu_repeat_BYTES_I64_BYTES(a,2,&dest)==TU_POLICY);
 assert(tu_matches_BYTES_BYTES_BOOL(a,b,&flag)==TU_POLICY);
 assert(tu_eq_F16_F16_BOOL(2,2,&flag)==TU_OK && flag==1);
 assert(tu_lt_F16_F16_BOOL(2,1,&flag)==TU_OK && flag==0);
 assert(tu_bit_cast_F16_U16(1,&bits)==TU_OK && bits==0x3c00);
 assert(tu_checked_add_I8_I8_I8(127,1,&i)==TU_ERROR && i==11);
 assert(tu_checked_mul_U64_U64_U64(UINT64_MAX,2,&u)==TU_ERROR);
 assert(tu_checked_sub_U64_U64_U64(0,1,&u)==TU_ERROR);
 assert(tu_checked_div_I64_I64_I64(INT64_MIN,-1,&x)==TU_ERROR);
 assert(tu_checked_div_I64_I64_I64(1,0,&x)==TU_ERROR);
 assert(tu_div_I64_I64_I64(1,0,&x)==TU_OK && x==0);
 assert(tu_mod_I64_I64_I64(-7,3,&x)==TU_OK && x==-1);
 assert(tu_mod_I64_I64_I64(INT64_MIN,-1,&x)==TU_OK && x==0);
 assert(tu_neg_I64_I64(INT64_MIN,&x)==TU_POLICY);
 assert(tu_shl_I64_I64_I64(1,64,&x)==TU_POLICY);
 assert(tu_shr_I64_I64_I64(1,-1,&x)==TU_POLICY);
 assert(tu_checked_mod_I8_I8_I8(1,0,&i)==TU_ERROR);
 assert(tu_pow_I8_I8_I8(2,7,&i)==TU_POLICY);
 return 0; }
`)
	runC(t, c.String())
	t.Logf("compiled and ran %d intrinsic templates (including policy stubs)", len(names))
}

func TestEmitIntrinsicBodies(t *testing.T) {
	dir := t.TempDir()
	const src = `Real = type(internal.F16)
Flag = type(internal.BOOL)
reverse = fn(a: Real, b: Real) Flag { internal.lt?(b.0,a.0) }
forward = fn(a: Real, b: Real) Flag { internal.lt?[internal.BOOL,internal.F16,internal.F16](a.0,b.0) }
`
	if err := os.WriteFile(filepath.Join(dir, "app.tup"), []byte(src), 0600); err != nil {
		t.Fatal(err)
	}
	g, err := compiler.Load(ir.CompilationTarget{OS: "linux", Architecture: "amd64", PrimaryPath: filepath.Join(dir, "app")})
	if err != nil {
		t.Fatal(err)
	}
	p, d, err := g.Check()
	if err != nil || len(d.Diagnostics) != 0 || len(p.Intrinsics) != 2 {
		t.Fatal(err, d.Formatted)
	}
	code, err := EmitIntrinsicBodies(p)
	if err != nil {
		t.Fatal(err)
	}
	runC(t, code+fmt.Sprintf(`
#include <assert.h>
int main(void){ uint8_t v;
 assert(tu_body_%d(3,2,&v)==TU_OK && v==1);
 assert(tu_body_%d(3,2,&v)==TU_OK && v==0);
 return 0; }
`, p.Intrinsics[0].Owner, p.Intrinsics[1].Owner))
	p.Intrinsics[0].Operands[0] = -1
	if _, err := EmitIntrinsicBodies(p); err == nil {
		t.Fatal("emitted corrupt snapshot")
	}
}
func runC(t *testing.T, code string) {
	t.Helper()
	cc, err := exec.LookPath("cc")
	if err != nil {
		t.Skip("no C compiler")
	}
	dir := t.TempDir()
	src := filepath.Join(dir, "intrinsics.c")
	exe := filepath.Join(dir, "test")
	if err := os.WriteFile(src, []byte(code), 0600); err != nil {
		t.Fatal(err)
	}
	args := []string{"-std=gnu11", "-Wall", "-Wextra", "-Werror", src, "-lm", "-o", exe}
	if os.Getenv("TUP_UBSAN") == "1" {
		args = append(args, "-fsanitize=undefined", "-fno-sanitize-recover=all")
	}
	if data, err := exec.Command(cc, args...).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, data)
	}
	if data, err := exec.Command(exe).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, data)
	}

}
