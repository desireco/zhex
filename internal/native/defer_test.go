package native

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func TestNativeDefer(t *testing.T) {
	t.Parallel()
	diffCase(t, "defer-lifo", `word note(s: String) -> Unit
    print(s)

word work() -> Unit
    defer note("a")
    defer note("b")
    defer note("c")
    print("body")

work()
`, "")
	diffCase(t, "defer-normal-exit", `word cleanup() -> Unit
    print("cleanup")

word unit-word() -> Unit
    defer cleanup()
    print("unit-body")

word value-word() -> Int
    defer cleanup()
    print("value-body")
    42

unit-word()
let v = value-word()
print(int.to-string(v))
defer cleanup()
print("top")
`, "")
	diffCase(t, "defer-explicit-return", `word cleanup() -> Unit
    print("cleanup")

word ok-word() -> Result<Int, Error>
    defer cleanup()
    return ok(7)

word err-word() -> Result<Int, Error>
    defer cleanup()
    return err(error.new("bad", "failed"))

let a = ok-word() try
print(int.to-string(a))
let b = err-word() catch e
    print(error.code(e))
    0
print(int.to-string(b))
`, "")
	diffCase(t, "defer-try-propagation", `word cleanup(label: String) -> Unit
    print(label)

word risky() -> Result<Int, Error>
    return err(error.new("boom", "failed"))

word inner() -> Result<Int, Error>
    defer cleanup("inner")
    let n = risky() try
    return ok(n)

word outer() -> Result<Int, Error>
    defer cleanup("outer")
    let n = inner() try
    return ok(n)

let v = outer() catch e
    print(error.code(e))
    0
print(int.to-string(v))
`, "")
	diffCase(t, "defer-eager-args", `word note(n: Int) -> Unit
    print(int.to-string(n))

word work() -> Unit
    var n = 1
    defer note(n)
    n = 2
    defer note(n)
    n = 3
    print("body")

work()
`, "")
	diffCase(t, "defer-untaken-branch", `word cleanup(label: String) -> Unit
    print(label)

word branch(flag: Bool) -> Unit
    if flag
        defer cleanup("then")
    else
        defer cleanup("else")
    print("branch")

branch(false)

word zero() -> Unit
    for i in range(0, 0)
        defer cleanup("loop")
    print("zero")

zero()

word early(flag: Bool) -> Result<Int, Error>
    if flag
        return ok(1)
    defer cleanup("after")
    return ok(2)

let v = early(true) try
print(int.to-string(v))
`, "")
	diffCase(t, "defer-in-loop", `word note(n: Int) -> Unit
    print(int.to-string(n))

word work() -> Unit
    for i in range(0, 3)
        defer note(i)
    print("after")

work()
`, "")
	diffCase(t, "defer-break-continue", `word note(s: String) -> Unit
    print(s)

word work() -> Unit
    for i in range(0, 5)
        if i == 1
            continue
        if i == 3
            break
        defer note(int.to-string(i))
    print("after-loop")

work()
`, "")
	diffCase(t, "defer-catch", `word risky() -> Result<Unit, Error>
    return err(error.new("boom", "failed"))

word work() -> Unit
    defer risky() catch e
        print("caught " + error.code(e))
    print("body")

work()

word work2() -> Unit
    defer risky() catch print("fallback")
    print("body2")

work2()
`, "")
	diffCase(t, "defer-handler-capture", `word risky() -> Result<Unit, Error>
    return err(error.new("boom", "failed"))

word work() -> Unit
    var label = "first"
    defer risky() catch e
        print(label + " " + error.code(e))
    label = "second"
    print("body")

work()
`, "")
	diffCase(t, "defer-plain-result-dropped", `word maker() -> Int
    7

word work() -> Unit
    defer maker()
    defer text.upper("x")
    print("body")

work()
`, "")
	diffCase(t, "defer-console-exit", `word cleanup() -> Unit
    print("cleanup")

word stop() -> Unit
    defer cleanup()
    console.exit(3)

stop()
`, "")
	t.Run("console-fail", func(t *testing.T) {
		// The interpreter oracle discards console.fail's diagnostics channel,
		// so assert the native binary's stderr directly.
		source := `word cleanup() -> Unit
    print("cleanup")

word halt() -> Unit
    defer cleanup()
    console.fail("halted")

halt()
`
		binary := compileAndBuild(t, "defer-console-fail", source)
		out, stderr, code := runBinary(t, binary, "")
		if out != "cleanup\n" || stderr != "halted\n" || code != 1 {
			t.Fatalf("native code=%d stdout=%q stderr=%q", code, out, stderr)
		}
	})
	diffCase(t, "defer-top-level-exit", `word cleanup() -> Unit
    print("cleanup")

defer cleanup()
console.exit(4)
`, "")
	t.Run("function-value-call", func(t *testing.T) {
		diffCase(t, "defer-function-value", `word note(s: String) -> Unit
    print(s)

word risky(n: Int) -> Result<Unit, Error>
    if n == 0
        return err(error.new("zero", "zero is not allowed"))
    print(int.to-string(n))
    return ok(print("ok"))

word work() -> Unit
    let say = note(_)
    defer say("value")
    let guard = risky(_)
    defer guard(0) catch e
        print("caught " + error.code(e))
    defer guard(5) catch e
        print("caught " + error.code(e))
    print("body")

work()
`, "")
	})
	t.Run("handler-captured-function-value-call", func(t *testing.T) {
		diffCase(t, "defer-handler-fn-call", `word say-first(s: String) -> Unit
    print("first:" + s)

word say-second(s: String) -> Unit
    print("second:" + s)

word risky(n: Int) -> Result<Unit, Error>
    return err(error.new("boom", "failed"))

word work() -> Unit
    var f = say-first(_)
    defer risky(1) catch e
        f("caught")
    f = say-second(_)

work()
`, "")
	})
	t.Run("handler-captured-function-value-mixed", func(t *testing.T) {
		diffCase(t, "defer-handler-fn-mixed", `word say-first(s: String) -> Unit
    print("first:" + s)

word say-second(s: String) -> Unit
    print("second:" + s)

word risky(n: Int) -> Result<Unit, Error>
    return err(error.new("boom", "failed"))

word work() -> Unit
    var f = say-first(_)
    defer risky(1) catch e
        let g = f
        f("direct")
        g("snap")
    f = say-second(_)

work()
`, "")
	})
	t.Run("word-default", func(t *testing.T) {
		diffCase(t, "defer-word-default", `word note(s: String, prefix: String = "> ") -> Unit
    print(prefix + s)

word work() -> Unit
    defer note("bye")
    print("body")

work()
`, "")
	})
	t.Run("word-default-eager-timing", func(t *testing.T) {
		diffCase(t, "defer-word-default-timing", `word stamp() -> String
    print("stamp")
    "> "

word note(s: String, prefix: String = stamp()) -> Unit
    print(prefix + s)

word work() -> Unit
    defer note("bye")
    print("body")

work()
`, "")
	})
	t.Run("runtime-trap-in-body-runs-cleanup", func(t *testing.T) {
		diffCase(t, "defer-trap-in-body", `word cleanup() -> Unit
    print("cleanup")

word work() -> Unit
    defer cleanup()
    print("body")
    let n = 1 / 0
    print(int.to-string(n))

work()
`, "")
	})
	t.Run("top-level-try-failure", func(t *testing.T) {
		diffCase(t, "defer-top-try", `word note(s: String) -> Unit
    print(s)

defer note("cleanup")
let n = text.to-int("bad") try
print(int.to-string(n))
`, "")
	})
	t.Run("file-close-on-error", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "defer.txt")
		if err := os.WriteFile(path, []byte("hi\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		diffCase(t, "defer-file-close", fmt.Sprintf(`word work(f: File) -> Result<Int, Error>
    defer file.close(f)
    let n = text.to-int("nope") try
    return ok(n)

let f = file.open(%q) try
let r = work(f) catch e
    print(error.code(e))
    -1
print(int.to-string(r))
let line = file.read-line(f) catch problem
    print(error.detail(problem, "reason"))
    Option.None
match line
    case Option.None
        print("none")
    case Option.Some(text)
        print(text)
`, path), "")
	})
	t.Run("defer-builtin-write-catch", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "written.txt")
		diffCase(t, "defer-file-write", fmt.Sprintf(`word work(path: String) -> Unit
    defer file.write("bye", path) catch e
        print(error.code(e))
    print("body")

work(%q)
let text = file.read(%q) try
print(text)
`, path, path), "")
	})
	diffCase(t, "defer-inferred-result-word", `word risky() -> Int
    text.to-int("nope") try

word work() -> Unit
    defer risky() catch e
        print(error.code(e))
        0
    print("body")

work()
`, "")
	diffCase(t, "defer-handler-assign", `word risky() -> Result<Unit, Error>
    err(error.new("boom", "bad"))

word work() -> Unit
    var x = 1
    var y = 10
    defer risky() catch e
        x = 2
        y = 20
        print(int.to-string(x))
    x = 3
    print(int.to-string(x))

work()
`, "")
	diffCase(t, "defer-collect-catch", `word work() -> List<String>
    collect
        file.read("/no/such/file") catch e
            defer print("cleaned")
            "fallback"

let ys = work()
print(ys[0])
print("after")
`, "")
	diffCase(t, "defer-checked-op-fails", `word work() -> Unit
    let xs = [1, 2, 3]
    defer list.remove-at(xs, 99)

work()
`, "")
	diffCase(t, "defer-console-exit-releases-guard", `word fix(xs: List<Int>) -> Unit
    xs[0] = 99
    print(int.to-string(xs[0]))

word work() -> Unit
    let xs = [1, 2, 3]
    for x in xs
        defer fix(xs)
        console.exit(0)

work()
`, "")
	diffCase(t, "defer-local-loop-control", `word risky() -> Result<Unit, Error>
    err(error.new("boom", "bad"))

word work() -> Unit
    defer risky() catch e
        var sum = 0
        for i in range(0, 6)
            if i == 1
                continue
            if i == 4
                break
            sum = sum + i
        print(int.to-string(sum))

work()
`, "")
}
