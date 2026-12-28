package native

import "testing"

// The details of error.new and error.wrap (#396) read the same compiled and
// interpreted: the copy, the empty default, a wrapped error and its cause,
// partials, and the std/http reasons built on them.
func TestNativeErrorDetails(t *testing.T) {
	t.Parallel()
	source := `use std/http

word _fail(problem: Error) -> Result<Int, Error>
    err(problem)

word full(build: (String, Map<String, String>) -> Error)
    print(error.detail(build("m", {"reason": "hole"}), "reason"))

word show(build: (String) -> Error)
    print("[" + error.detail(build("m"), "reason") + "]")

var found: Map<String, String> = {"reason": "used", "path": "a"}
let made = error.new("app-bad", "bad", found)
map.put(found, "reason", "changed")
map.put(found, "extra", "late")
print(error.detail(made, "reason"))
print(error.detail(made, "path"))
print("[" + error.detail(made, "extra") + "]")
print("[" + error.detail(error.new("app-bad", "bad"), "reason") + "]")
print("[" + error.detail(error.new("app-bad", "bad", {}), "reason") + "]")
let wrapped = error.wrap("app-outer", "outer", made, {"reason": "outer-reason"})
print(error.detail(wrapped, "reason"))
print("[" + error.detail(wrapped, "path") + "]")
match error.cause(wrapped)
    case Option.Some(cause)
        print(error.detail(cause, "reason"))
    case Option.None
        print("no cause")
print("[" + error.detail(error.wrap("app-outer", "outer", made), "reason") + "]")
show(error.new("app-bad", _))
show(error.new("app-bad", _, {"reason": "captured"}))
full(error.new("app-bad", _, _))
let line = http.body-read-line(http.body-empty()) catch problem
    print(error.detail(problem, "reason"))
    Option.None
let text = http.body-text(http.body-empty(), 300, -1) catch problem
    print(error.detail(problem, "reason"))
    ""
let n = text.to-int("x") catch problem
    print(error.detail(error.wrap("app-n", "no number", problem, {"reason": "nan"}), "reason"))
    0
let bad = _fail(wrapped) try
`
	diffCase(t, "error-details", source, "")
}
