package native

import "testing"

func TestNativeRangeStep(t *testing.T) {
	t.Parallel()
	diffCase(t, "range-step-up", `for n in range(0, 5, 2)
    print(n)
for n in range(3, 0, -1)
    print(n)
print("done")
`, "")
	diffCase(t, "range-step-away", `for n in range(3, 0)
    print(n)
for n in range(0, 5, -1)
    print(n)
print("empty")
`, "")
	diffCase(t, "range-step-comprehension", `let xs = [n * n for n in range(0, 10, 3)]
print(list.length(xs))
print(xs[3])
let pairs = [x * 10 + y for x in range(2, 0, -1) for y in range(0, 3, 2) if y > 0]
print(list.length(pairs))
print(pairs[1])
`, "")
	diffCase(t, "range-step-collect", `let xs = collect
    for n in range(5, 0, -2)
        n * 2
print(list.length(xs))
print(xs[2])
`, "")
	diffCase(t, "range-step-break-continue", `var total = 0
for n in range(10, 0, -3)
    if n == 7
        continue
    if n == 1
        break
    total = total + n
print(total)
`, "")
	diffCase(t, "range-step-edge", `for n in range(9223372036854775806, 9223372036854775807, 5)
    print(n)
for n in range(-9223372036854775807, -9223372036854775808, -5)
    print(n)
print("done")
`, "")
	diffCase(t, "range-step-zero", `print("before")
var step = 0
for n in range(0, 3, step)
    print(n)
`, "")
	diffCase(t, "range-step-zero-comprehension", `let step = 0
let xs = [n for n in range(0, 3, step)]
print(list.length(xs))
`, "")
}
