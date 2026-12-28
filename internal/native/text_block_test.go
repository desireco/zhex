package native

import "testing"

// Text blocks (#507): the native target reads the same several-line String
// the interpreter lexes — nothing escaped, closing indentation stripped.
func TestNativeTextBlocks(t *testing.T) {
	t.Parallel()
	diffCase(t, "text-blocks", `let old = """
    word a()
        print("x\n")
    """
print(old)
let empty = """
"""
print("[" + empty + "]")
let breaks = """
a

b

"""
print("[" + breaks + "]")
let quotes = """
say "hi" # no comment {brace} """ mid-line too
back\slash n stays
"""
print(quotes)
word banner() -> String
    """
    ====
    """
print(banner())
`, "")
}
