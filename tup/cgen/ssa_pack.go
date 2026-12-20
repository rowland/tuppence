package cgen

import "github.com/rowland/tuppence/tup/ir"

// All calls in one program agree on the Bytes ABI. Only pack and concat
// introduce owners; otherwise the ordinary two-field span suffices.
func usesOwnedBytes(p ir.SSAProgram) bool {
	if p.Bytes != 0 {
		for _, f := range p.Functions {
			for _, b := range f.Blocks {
				for _, op := range b.Instructions {
					if op.Op == ir.SSAPackBytes || op.Op == ir.SSAConcatBytes {
						return true
					}
				}
			}
		}
	}
	return false
}

// A null owner denotes static or empty data. Packed data never moves:
// array append can relocate its own buffer without invalidating any span.
const packedBytesRuntime = `typedef struct { uint64_t refs; uint8_t data[]; } tu_string;
typedef struct { const uint8_t *data; size_t len; tu_string *owner; } tu_bytes;

static tu_bytes tu_share_string(tu_bytes s) {
    if (s.owner) ++s.owner->refs;
    return s;
}
static void tu_drop_string(tu_bytes s) {
    if (s.owner && --s.owner->refs == 0) free(s.owner);
}
static void tu_take_string(tu_bytes *dst, tu_bytes owned) {
    tu_drop_string(*dst);
    *dst = owned;
}
`

const concatBytesRuntime = `#include <string.h>
static tu_status tu_concat_bytes(tu_bytes a, tu_bytes b, tu_bytes *out) {
    if (a.len > SIZE_MAX - b.len) return TU_ERROR;
    size_t len = a.len + b.len;
    if (!len) {
        *out = (tu_bytes){0};
        return TU_OK;
    }
    if (len > SIZE_MAX - sizeof(tu_string)) return TU_ERROR;
    tu_string *s = malloc(sizeof *s + len);
    if (!s) return TU_ERROR;
    s->refs = 0;
    if (a.len) memcpy(s->data, a.data, a.len);
    if (b.len) memcpy(s->data + a.len, b.data, b.len);
    *out = tu_share_string((tu_bytes){s->data, len, s});
    return TU_OK;
}
`

const packBytesRuntime = `static tu_status tu_pack_bytes(tu_byte_array a, tu_bytes *out) {
    if (!a.len) {
        *out = (tu_bytes){0};
        return TU_OK;
    }
    if (a.len > SIZE_MAX - sizeof(tu_string)) return TU_ERROR;
    tu_string *s = malloc(sizeof *s + a.len);
    if (!s) return TU_ERROR;
    s->refs = 0;
    memcpy(s->data, a.buf->data, a.len);
    *out = tu_share_string((tu_bytes){s->data, a.len, s});
    return TU_OK;
}
`
