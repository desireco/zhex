package lang

import "testing"

// A value whose making uses the name it gets (#550).
func TestOwnName(t *testing.T) {
	sharedProgram(t, "own-name", `4|5 20 0|d3!3|7|24|13 9|8|60|3 6|10|`)
}
