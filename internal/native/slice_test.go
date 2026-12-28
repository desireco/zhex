package native

import "testing"

// TestNativeSlice pins list slicing (#247) across bracket syntax and
// list.slice (2-arg and 3-arg): native binaries must agree with the
// interpreter byte-for-byte across clamping, negative bounds, 128-bit
// extremes, fresh-copy independence, active-iteration safety, flows,
// partials, and multiple element types.
func TestNativeSlice(t *testing.T) {
	t.Parallel()
	diffCase(t, "slice",
		`type Tag = record
    name: String

word show-ints(xs: List<Int>) -> Unit
    var parts: List<String> = []
    for x in xs
        list.append(parts, int.to-string(x))
    print("[" + text.join(parts, ", ") + "]")

word show-strings(xs: List<String>) -> Unit
    print("[" + text.join(xs, ", ") + "]")

word show-bools(xs: List<Bool>) -> Unit
    var parts: List<String> = []
    for b in xs
        if b
            list.append(parts, "true")
        else
            list.append(parts, "false")
    print("[" + text.join(parts, ", ") + "]")

word tail(xs)
    xs[1:]

let xs = [10, 20, 30, 40, 50]
show-ints(xs[1:4])
show-ints(xs[:3])
show-ints(xs[2:])
show-ints(xs[:])
show-ints(list.slice(xs, 1, 4))
show-ints(list.slice(xs, 2))
show-ints(xs[-3:])
show-ints(xs[:-2])
show-ints(xs[-4:-1])
show-ints(xs[-100:100])
show-ints(xs[4:1])
show-ints(xs[2:2])
show-ints(xs[-170141183460469231731687303715884105728:170141183460469231731687303715884105727])
show-ints(list.slice(xs, 170141183460469231731687303715884105727))

let copy = xs[1:3]
copy[0] = 99
list.append(copy, 100)
show-ints(xs)
show-ints(copy)

var total = 0
for v in xs
    total = total + v + list.length(xs[1:])
print(total)

let flags = [true, false, true, false]
show-bools(flags[1:3])
let words = ["a", "b", "c", "d"]
show-strings(words[-2:])
let tags = [Tag("x"), Tag("y"), Tag("z")]
let sub = tags[1:]
print(list.length(sub))
print(sub[0].name)
print(sub[1].name)

print(xs[1:5][0])
print(xs[1:5][-1])
show-ints(xs[1:5][1:3])
let tailLen = xs[-3:] |> list.length
print(tailLen)

let piped = flow xs
with list
    slice(1, 4)
show-ints(piped)

let head3: (List<Int>) -> List<Int> = list.slice(_, 0, 3)
let tail2: (List<Int>) -> List<Int> = list.slice(_, -2)
show-ints(head3(xs))
show-ints(tail2(xs))
show-ints(tail(xs))
`, "")
}
