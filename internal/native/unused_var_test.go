package native

import "testing"

// A variable written but never read is valid Zhex at both scopes.
func TestNativeAssignedUnreadVarParity(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, source string
	}{
		{"top", "var x = 1\nx = 2\nprint(\"hi\")\n"},
		{"word", "word demo() -> Unit\n    var x = 1\n    x = 2\n    print(\"hi\")\n\ndemo()\n"},
		{"effects", `word tick(n: Int) -> Int
    print(n)
    n

var x = tick(1)
x = if true
    tick(2)
else
    tick(3)
print("done")
`},
		{"block", `word demo() -> Unit
    var x = if true
        1
    else
        2
    if true
        x = 3
    print("done")

demo()
`},
		{"failure", `var x = 1
let zero = 0
x = 2 / zero
print("unreachable")
`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			diffCase(t, tc.name, tc.source, "")
		})
	}
}
