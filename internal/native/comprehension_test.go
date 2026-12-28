package native

import "testing"

func TestNativeComprehension(t *testing.T) {
	t.Parallel()
	diffCase(t, "comprehension-clauses", `word mark(n: Int) -> Bool
    print(n)
    n > 1
let ys = [x * 10 + y for x in [1, 2, 3] if mark(x) for y in [4, 5] if y > 4]
print(list.length(ys))
print(ys[0])
print(ys[1])
`, "")
	diffCase(t, "comprehension-splice", `let rows = [[1, 2], [3]]
let flat = [...row for row in rows]
print(list.length(flat))
print(flat[0])
print(flat[2])
list.append(flat, 9)
print(list.length(rows[0]))
print(list.length(flat))
`, "")
	diffCase(t, "comprehension-map-array", `let grid: Array<Int> = array.new([2, 2], 0)
grid[0, 1] = 5
grid[1, 0] = 7
let coords = [c[0] * 10 + c[1] for c, v in grid if v > 0]
print(coords[0])
print(coords[1])
let m: Map<Int, String> = {2: "b", 1: "a"}
let labels = [int.to-string(k) + ":" + v for k, v in m if k > 0]
print(labels[0])
print(labels[1])
`, "")
	diffCase(t, "comprehension-guard", `let xs = [1, 2]
let out = [list.length(list.append(xs, 9)) for x in xs]
`, "")
	diffCase(t, "comprehension-try", `word parse-all(raw: List<String>)
    [text.to-int(s) try for s in raw]
let xs = ["1", "x"]
let kept = parse-all(xs) catch problem
    print(error.code(problem))
    let fallback: List<Int> = list.new()
    fallback
print(list.length(kept))
list.append(xs, "2")
print(list.length(xs))
`, "")
	diffCase(t, "comprehension-nested", `let grid = [[1, 2], [3]]
let doubled = [[x * 2 for x in row] for row in grid]
print(list.length(doubled))
print(doubled[0][1])
print(doubled[1][0])
`, "")
}

func TestNativeComprehensionLimitMatchesInterpreter(t *testing.T) {
	t.Parallel()
	diffCase(t, "comprehension-limit", `let big: List<Int> = list.new()
for n in range(0, 500001)
    list.append(big, n)
print("before")
let out = [...big for x in [1, 2]]
print("after")
`, "")
}
