// Package lib embeds the standard library sources from their canonical location.
package lib

import "embed"

// Core contains the source files of the core module, in filename order.
//
//go:embed core-*.tup
var Core embed.FS
