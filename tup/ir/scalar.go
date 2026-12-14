package ir

import "github.com/rowland/tuppence/tup/ast"

// These spellings are recognized only under the compiler namespace. A
// one-field wrapper remains a nominal declaration, not a builtin semantic type.
var scalarNames = [...]string{StorageI8: "I8", StorageI16: "I16", StorageI32: "I32", StorageI64: "I64", StorageU8: "U8", StorageU16: "U16", StorageU32: "U32", StorageU64: "U64", StorageF16: "F16", StorageF32: "F32", StorageF64: "F64", StorageBOOL: "BOOL"}

func (k StorageKind) StorageName() string {
	if k == StorageBytes {
		return "BYTES"
	}
	return k.ScalarName()
}

func (k StorageKind) ScalarName() string {
	if int(k) >= len(scalarNames) {
		return ""
	}
	return scalarNames[k]
}

// A module alias named internal is not the compiler namespace. Examine all
// source files before lowering even the first type declaration.
func moduleHasInternalNamespace(module *ast.Module) bool {
	if module == nil {
		return true
	}
	return parsedModuleDeclaredNames(module)["internal"] == 0
}

func scalarReference(node any) StorageKind {
	ref, ok := node.(*ast.TypeReference)
	if !ok || ref == nil || len(ref.Identifiers) != 1 || ref.Identifiers[0] == nil || ref.Identifiers[0].Name != "internal" || ref.TypeIdentifier == nil {
		return 0
	}
	for k, name := range scalarNames {
		if name != "" && ref.TypeIdentifier.Name == name {
			return StorageKind(k)
		}
	}
	return 0
}

func scalarWrapper(tuple *ast.TupleType) StorageKind {
	if len(tuple.Members) != 1 {
		return 0
	}
	m, ok := tuple.Members[0].(*ast.TupleTypeMember)
	if !ok || m == nil || m.Default != nil {
		return 0
	}
	return scalarReference(m.Type)
}
