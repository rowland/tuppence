package cgen

import "github.com/rowland/tuppence/tup/ir"

// Every managed slot owns one value, from assignment until overwrite or
// function exit. Declare all slots empty before the first possible failure,
// including those reachable only on one branch. Loop storage is bounded by
// the static slots, not the number of iterations.
func ownerSlots(p ir.SSAProgram, f ir.SSAFunction, packed bool) []ir.SSAValue {
	if p.ByteArray == 0 && !packed {
		return nil
	}
	var slots []ir.SSAValue
	for i, b := range f.Blocks {
		if i != 0 { // Entry parameters are borrowed.
			for _, v := range b.Parameters {
				if v.Type == p.ByteArray || packed && v.Type == p.Bytes {
					slots = append(slots, v)
				}
			}
		}
		for _, op := range b.Instructions {
			if p.ByteArray != 0 && op.Result.Type == p.ByteArray || packed && op.Result.Type == p.Bytes && op.Op != ir.SSAConstBytes {
				slots = append(slots, op.Result)
			}
		}
	}
	return slots
}

// The handle never moves. A view can observe only its own immutable prefix;
// extending the longest prefix therefore needs no last-use proof. Refcounts
// cover at most the uint32 value IDs plus one edge's simultaneous snapshots.
const byteArrayRuntime = `#include <string.h>
typedef struct {
    uint64_t refs;
    size_t used, cap;
    uint8_t *data;
} tu_byte_buffer;
typedef struct { tu_byte_buffer *buf; size_t len; } tu_byte_array;

static void tu_drop_bytes(tu_byte_array a) {
    if (a.buf && --a.buf->refs == 0) {
        free(a.buf->data);
        free(a.buf);
    }
}
static tu_byte_array tu_share_bytes(tu_byte_array a) {
    ++a.buf->refs;
    return a;
}
static void tu_take_bytes(tu_byte_array *dst, tu_byte_array owned) {
    tu_drop_bytes(*dst);
    *dst = owned;
}
static tu_status tu_reserve_bytes(int64_t n, tu_byte_array *out) {
    if (n < 0 || (uint64_t)n > SIZE_MAX) return TU_ERROR;
    tu_byte_buffer *b = malloc(sizeof *b);
    if (!b) return TU_ERROR;
    *b = (tu_byte_buffer){.cap = (size_t)n};
    if (n && !(b->data = malloc(b->cap))) {
        free(b);
        return TU_ERROR;
    }
    tu_take_bytes(out, tu_share_bytes((tu_byte_array){b, 0}));
    return TU_OK;
}
`

const insertByteRuntime = `static tu_status tu_insert_byte(tu_byte_array a, uint8_t value, _Bool front, tu_byte_array *out) {
    if (a.len == SIZE_MAX || a.len >= INT64_MAX) return TU_ERROR;
    tu_byte_buffer *b = a.buf;
    size_t index = front ? 0 : a.len;
    if (index < b->used) {
        // Never overwrite a visible byte. Fork directly into the final position.
        tu_byte_array copy = {0};
        if (tu_reserve_bytes((int64_t)(a.len + 1), &copy) != TU_OK) return TU_ERROR;
        if (a.len) memcpy(copy.buf->data + front, b->data, a.len);
        b = copy.buf;
        a.buf = b;
    } else {
        if (a.len == b->cap) {
            size_t cap = b->cap ? b->cap : 1;
            if (cap <= SIZE_MAX / 2) cap *= 2;
            else cap = SIZE_MAX;
            uint8_t *data = realloc(b->data, cap);
            if (!data) return TU_ERROR;
            b->data = data;
            b->cap = cap;
        }
        a = tu_share_bytes(a);
    }
    b->data[index] = value;
    b->used = ++a.len;
    tu_take_bytes(out, a);
    return TU_OK;
}
`
