package cgen

// Inputs borrow valid byte spans for this call only. Never assume UTF-8, NUL
// termination, or that an empty span has a non-null data pointer.
func byteBody(name string) string {
	switch name {
	case "eq?":
		return `*out = a.len == b.len && (!a.len || !memcmp(a.data,b.data,a.len));`
	case "compare_to":
		return `size_t n = a.len < b.len ? a.len : b.len;
int cmp = n ? memcmp(a.data,b.data,n) : 0;
*out = cmp ? (cmp > 0) - (cmp < 0) : (a.len > b.len) - (a.len < b.len);`
	case "contains":
		return `if (!b.len) { *out = 1; return TU_OK; }
*out = 0;
if (a.len >= b.len) {
    for (size_t i=0; i <= a.len-b.len; ++i) {
        if (!memcmp(a.data+i,b.data,b.len)) { *out = 1; break; }
    }
}`
	case "index":
		return `if (b < 0 || (uint64_t)b >= a.len) return TU_ERROR;
*out = a.data[b];`
	case "len":
		return `if (a.len > INT64_MAX) return TU_POLICY;
*out = (int64_t)a.len;`
	// No allocation or borrowed result may escape before the ARC contract is
	// defined. Pattern syntax is also undecided. Do not fabricate success.
	case "slice":
		return `(void)a; (void)b; (void)c; (void)out; return TU_POLICY;`
	case "concat", "repeat", "matches?":
		return `(void)a; (void)b; (void)out; return TU_POLICY;`
	}
	return ""
}
