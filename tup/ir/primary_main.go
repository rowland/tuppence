package ir

// PrimaryMain contains a nonempty sequence of effects in execution order.
type PrimaryMain struct{ Steps []MainStep }

// MainStep carries no source names, library types or references to syntax.
type MainStep struct {
	Operation MainOperation
	Value     int64
}

// MainOperation identifies a backend-independent effect. Zero is invalid.
type MainOperation uint8

// PrintI64Line writes a signed decimal integer and newline to standard output.
const PrintI64Line MainOperation = 1
