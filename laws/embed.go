// Package laws embeds the pinned Zhex Laws Lean model and toolchain pin.
package laws

import _ "embed"

//go:embed Laws.lean
var Model []byte

//go:embed lean-toolchain
var Toolchain string
