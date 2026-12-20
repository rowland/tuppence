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
		if s.Name == "format_float" {
			fmt.Fprintf(&smoke, "{ tu_float_buffer buf; tu_bytes out; assert(%s(1.25,&buf,&out)==TU_OK && out.len==4 && !memcmp(out.data,\"1.25\",4)); }\n", def.Symbol)
			continue
		}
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
 double wide; int64_t integer;
 assert(tu_to_int_U64_I64(UINT64_MAX,&integer)==TU_OK && integer==INT64_MAX);
 assert(tu_to_int_U64_I64(7,&integer)==TU_OK && integer==7);
 assert(tu_to_int_F16_I64(-3.75,&integer)==TU_OK && integer==-3);
 assert(tu_to_int_F32_I64(3.75f,&integer)==TU_OK && integer==3);
 assert(tu_to_int_F64_I64(-0.75,&integer)==TU_OK && integer==0);
 assert(tu_to_int_F64_I64(NAN,&integer)==TU_OK && integer==0);
 assert(tu_to_int_F64_I64(INFINITY,&integer)==TU_OK && integer==INT64_MAX);
 assert(tu_to_int_F64_I64(-INFINITY,&integer)==TU_OK && integer==INT64_MIN);
 assert(tu_to_int_F64_I64(0x1p63,&integer)==TU_OK && integer==INT64_MAX);
 assert(tu_to_int_F64_I64(-0x1p63,&integer)==TU_OK && integer==INT64_MIN);
 assert(tu_to_int_F64_I64(0x1.fffffffffffffp62,&integer)==TU_OK && integer==INT64_MAX-1023);
 assert(tu_widen_F32_F64(-0.0f,&wide)==TU_OK && signbit(wide));
 assert(tu_widen_F32_F64(0.1f,&wide)==TU_OK && wide==(double)0.1f);
 assert(tu_widen_U32_F64(UINT32_MAX,&wide)==TU_OK && wide==4294967295.0);
 assert(tu_widen_U32_I64(UINT32_MAX,&integer)==TU_OK && integer==4294967295LL);
 assert(tu_widen_I32_I64(INT32_MIN,&integer)==TU_OK && integer==INT32_MIN);
 tu_float_buffer first, second;
 tu_bytes text, other;
 assert(tu_format_float_F64_BYTES(-0.0,&first,&text)==TU_OK && text.len==4 && !memcmp(text.data,"-0.0",4));
 assert(tu_format_float_F64_BYTES(INFINITY,&second,&other)==TU_OK && other.len==3 && !memcmp(other.data,"Inf",3));
 assert(!memcmp(text.data,"-0.0",4));
 assert(tu_format_float_F64_BYTES(-INFINITY,&first,&text)==TU_OK && text.len==4 && !memcmp(text.data,"-Inf",4));
 assert(tu_format_float_F64_BYTES(NAN,&first,&text)==TU_OK && text.len==3 && !memcmp(text.data,"NaN",3));
 assert(tu_format_float_F64_BYTES(1e100,&first,&text)==TU_OK && text.len==6 && !memcmp(text.data,"1e+100",6));
 assert(tu_format_float_F64_BYTES(42,&first,&text)==TU_OK && text.len==4 && !memcmp(text.data,"42.0",4));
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
 assert(tu_index_BYTES_U64_U8(a,0,&flag)==TU_OK && flag=='a');
 assert(tu_index_BYTES_U64_U8(a,UINT64_MAX,&flag)==TU_ERROR && flag=='a');
 assert(tu_index_BYTES_U8_U8(a,3,&flag)==TU_ERROR);
 assert(tu_index_U64_U64_BOOL(UINT64_MAX,UINT64_MAX,&flag)==TU_OK && !flag);
 assert(tu_index_I8_U32_BOOL(-128,7,&flag)==TU_OK && flag);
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
 assert(tu_neg_I64_I64(INT64_MIN,&x)==TU_OK && x==INT64_MIN);
 assert(tu_lt_I64_U64_BOOL(-1,UINT64_MAX,&flag)==TU_OK && flag);
 assert(tu_gt_U64_I64_BOOL(UINT64_MAX,-1,&flag)==TU_OK && flag);
 assert(tu_eq_U64_I64_BOOL(UINT64_MAX,-1,&flag)==TU_OK && !flag);
 assert(tu_compare_to_U64_I64_I64(UINT64_MAX,INT64_MAX,&x)==TU_OK && x==1);
 assert(tu_div_I8_I64_I8(-128,10,&i)==TU_OK && i==-12);
 assert(tu_mod_I8_I64_I8(-128,10,&i)==TU_OK && i==-8);
 assert(tu_mod_U64_I64_U64(UINT64_MAX,INT64_MIN,&u)==TU_OK && u==INT64_MAX);
 assert(tu_mod_I64_U64_I64(INT64_MIN,UINT64_MAX,&x)==TU_OK && x==INT64_MIN);
 assert(tu_div_I64_U64_I64(INT64_MIN,UINT64_MAX,&x)==TU_OK && x==0);
 assert(tu_div_U64_I64_U64(UINT64_MAX,-1,&u)==TU_OK && u==1);
 assert(tu_checked_div_U64_I64_U64(3,-2,&u)==TU_ERROR && u==1);
 assert(tu_checked_div_U64_I64_U64(1,-2,&u)==TU_OK && u==0);
 assert(tu_div_I8_I64_I8(100,256,&i)==TU_OK && i==0);
 assert(tu_mod_I8_I64_I8(100,256,&i)==TU_OK && i==100);
 assert(tu_div_I8_I64_I8(-128,-1,&i)==TU_OK && i==-128);
 assert(tu_checked_div_I8_I64_I8(-128,-1,&i)==TU_ERROR && i==-128);
 assert(tu_div_I64_I8_I64(INT64_MIN,-1,&x)==TU_OK && x==INT64_MIN);
 assert(tu_checked_div_I64_I8_I64(INT64_MIN,-1,&x)==TU_ERROR);
 assert(tu_mod_I64_I64_I64(5,0,&x)==TU_OK && x==0);
 assert(tu_add_I8_I64_I8(127,1,&i)==TU_OK && i==-128);
 assert(tu_mul_I64_U64_I64(INT64_MIN,UINT64_MAX,&x)==TU_OK && x==INT64_MIN);
 assert(tu_checked_add_I64_U64_I64(INT64_MIN,UINT64_MAX,&x)==TU_OK && x==INT64_MAX);
 assert(tu_checked_sub_U64_I64_U64(0,-1,&u)==TU_OK && u==1);
 assert(tu_checked_mul_I8_I64_I8(1,256,&i)==TU_ERROR && i==-128);
 assert(tu_checked_pow_I8_I64_I8(2,7,&i)==TU_ERROR);
 assert(tu_pow_I8_I64_I8(3,-1,&i)==TU_OK && i==0);
 assert(tu_checked_pow_I64_I8_I64(2,-2,&x)==TU_ERROR);
 assert(tu_shr_I64_U64_I64(-3,1,&x)==TU_OK && x==-2);
 assert(tu_shl_I64_U64_I64(1,UINT64_MAX,&x)==TU_OK && x==0);
 assert(tu_xor_U64_I64_U64(UINT64_MAX,-1,&u)==TU_OK && u==0);
 assert(tu_shl_I64_I64_I64(1,64,&x)==TU_OK && x==0);
 assert(tu_shr_I64_I64_I64(1,-1,&x)==TU_OK && x==0);
 assert(tu_checked_mod_I8_I8_I8(1,0,&i)==TU_ERROR);
 assert(tu_pow_I8_I8_I8(2,7,&i)==TU_OK && i==-128);
 return 0; }
`)
	runC(t, c.String())
	t.Logf("compiled and ran %d intrinsic templates (including policy stubs)", len(names))
}

func TestEmitIntrinsicBodies(t *testing.T) {
	dir := t.TempDir()
	const src = `Real = type(internal.F16)
Flag = type(internal.BOOL)
Word = type(internal.I64)
Done = type()
say = fx(n: Word) Done { internal.print_i64_line(n.0) }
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
	if err != nil || len(d.Diagnostics) != 0 || len(p.Intrinsics) != 3 {
		t.Fatal(err, d.Formatted)
	}
	code, err := EmitIntrinsicBodies(p)
	if err != nil {
		t.Fatal(err)
	}
	runC(t, code+fmt.Sprintf(`
#include <assert.h>
int main(void){ uint8_t v;
 assert(tu_body_%d(-17)==TU_OK);
 assert(tu_body_%d(3,2,&v)==TU_OK && v==1);
 assert(tu_body_%d(3,2,&v)==TU_OK && v==0);
 return 0; }
`, p.Intrinsics[0].Owner, p.Intrinsics[1].Owner, p.Intrinsics[2].Owner))
	p.Intrinsics[0].Operands[0] = -1
	if _, err := EmitIntrinsicBodies(p); err == nil {
		t.Fatal("emitted corrupt snapshot")
	}
}
func runC(t *testing.T, code string, flags ...string) {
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
	args = append(args, flags...)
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

// Exercise the actual generated div/mod helpers against an unsigned-magnitude
// oracle for every digit of each signed and unsigned boundary value.
func TestIntegerFormatDigits(t *testing.T) {
	var code, main strings.Builder
	code.WriteString(Preamble + "\n#include <assert.h>\n")
	for k := ir.StorageI8; k <= ir.StorageU64; k++ {
		helper := func(name string, result ir.StorageKind) string {
			def, err := TemplateFor(ir.IntrinsicSignature{Name: name, Inputs: [3]ir.StorageKind{k, ir.StorageI64}, Result: result})
			if err != nil {
				t.Fatal(err)
			}
			code.WriteString(def.Code)
			return def.Symbol
		}
		div, mod := helper("div", k), helper("mod", k)
		width := k.ScalarName()[1:]
		values := "0,1,UINT" + width + "_MAX"
		negative := "0"
		if k <= ir.StorageI64 {
			values = "0,1,-1,INT" + width + "_MIN,INT" + width + "_MAX"
			negative = "n < 0"
		}
		if width == "8" || width == "16" {
			limit := "UINT" + width + "_MAX"
			if k <= ir.StorageI64 {
				limit = "INT" + width + "_MAX"
			}
			start := "0"
			if k <= ir.StorageI64 {
				start = "INT" + width + "_MIN"
			}
			fmt.Fprintf(&main, "{for(int i=%s;i<=%s;i++){%s n=i;\n", start, limit, ctype(k))
		} else {
			fmt.Fprintf(&main, "{%s values[]={%s}; for(size_t i=0;i<sizeof(values)/sizeof(values[0]);i++){%s n=values[i];\n", ctype(k), values, ctype(k))
		}
		fmt.Fprintf(&main, `for(int64_t base=2;base<=16;base++) {
    %s x=n;
    int neg=%s;
    uint64_t magnitude=neg ? 0-(uint64_t)n : (uint64_t)n;
    do {
        %s rem;
        assert(%s(x,base,&rem)==TU_OK);
        assert((int64_t)rem==(neg ? -1 : 1)*(int64_t)(magnitude %% base));
        assert(%s(x,base,&x)==TU_OK);
        magnitude/=base;
        assert((uint64_t)x==(neg ? 0-magnitude : magnitude));
    } while(magnitude);
}}}
`, ctype(k), negative, ctype(k), mod, div)
	}
	runC(t, code.String()+"int main(void){\n"+main.String()+"return 0;}\n")
}

// Compile the shared Float64 formatter through the direct-body ABI.
func TestFloatStringBodies(t *testing.T) {
	dir := t.TempDir()
	data, err := os.ReadFile("../../lib/core-float64.tup")
	if err != nil {
		t.Fatal(err)
	}
	const head = "string[String, Float64]"
	_, rest, ok := strings.Cut(string(data), head)
	if !ok {
		t.Fatal("missing Float64 string")
	}
	body, _, ok := strings.Cut(rest, "\n}")
	if !ok {
		t.Fatal("missing formatter body")
	}
	src := `Byte = type(internal.U8)
String = type([]Byte)
Float64 = type(internal.F64)
` + head + body + "\n}\n"
	if err := os.WriteFile(filepath.Join(dir, "app.tup"), []byte(src), 0600); err != nil {
		t.Fatal(err)
	}
	g, err := compiler.Load(ir.CompilationTarget{OS: "linux", Architecture: "amd64", PrimaryPath: filepath.Join(dir, "app")})
	if err != nil {
		t.Fatal(err)
	}
	p, d, err := g.Check()
	if err != nil || len(d.Diagnostics) != 0 || len(p.Intrinsics) != 1 || !p.Valid() {
		t.Fatal(err, d.Formatted)
	}
	code, err := EmitIntrinsicBodies(p)
	if err != nil {
		t.Fatal(err)
	}
	var main strings.Builder
	main.WriteString("#include <assert.h>\nint main(void){tu_float_buffer buf;tu_bytes text;\n")
	for _, call := range p.Intrinsics {
		fmt.Fprintf(&main, `assert(tu_body_%d(-1.25,&buf,&text)==TU_OK && text.len==5 && !memcmp(text.data,"-1.25",5));
`, call.Owner)
	}
	runC(t, code+main.String()+"return 0;}\n")
}
