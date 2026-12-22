package native

import "testing"

func TestNativeStdModule(t *testing.T) {
	diffCase(t, "std-math", "use std/math\nprint(math.min(3, 5))\nprint(math.clamp(12, 0, 10))\n", "")
}
