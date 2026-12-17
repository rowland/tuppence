package ir

// PrimaryMain is a lowered, single-operation entry point. It carries no
// source names, library types or references to mutable syntax.
type PrimaryMain struct {
	Operation MainOperation
	Value     int64
}

// MainOperation identifies a backend-independent effect. Zero is invalid.
type MainOperation uint8

// PrintI64Line writes a signed decimal integer and newline to standard output.
const PrintI64Line MainOperation = 1
