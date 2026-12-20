package native

import "testing"

func TestNativeListPhaseAWords(t *testing.T) {
	diffCase(t, "list-concat", `let merged = list.concat([[1, 2], [], [3]])
print(list.length(merged))
print(merged[2])
`, "")
	diffCase(t, "list-append-all", `let xs = [1]
let same = list.append-all(xs, [2, 3])
list.append(same, 4)
print(list.length(xs))
`, "")
	diffCase(t, "list-append-all-self", `let xs = [1, 2]
list.append-all(xs, xs)
print(list.length(xs))
print(xs[3])
`, "")
	diffCase(t, "list-reverse", `let xs = list.reverse([1, 2, 3])
print(xs[0])
print(xs[2])
`, "")
	diffCase(t, "list-remove-at", `let xs = [1, 2, 3]
list.remove-at(xs, -1)
print(list.length(xs))
print(xs[1])
let failed = list.remove-at(xs, 5) catch problem
    print(error.code(problem))
    xs
print(list.length(failed))
`, "")
	diffCase(t, "list-unique", `let xs = list.unique([2, 1, 2])
print(list.length(xs))
print(xs[1])
`, "")
	diffCase(t, "list-map-indexed", `word tag(i: Int, n: Int) -> String
    int.to-string(i) + ":" + int.to-string(n)
let xs = list.map-indexed([7, 8], tag(_, _))
print(xs[0])
print(xs[1])
`, "")
	diffCase(t, "list-zip-with", `word add(a: Int, b: Int) -> Int
    a + b
let xs = list.zip-with([1, 2, 3], [10, 20], add(_, _))
print(list.length(xs))
print(xs[1])
`, "")
	diffCase(t, "list-sort-with", `word desc(a: Int, b: Int) -> Int
    b - a
let xs = list.sort-with([1, 3, 2], desc(_, _))
print(xs[0])
print(xs[1])
print(xs[2])
`, "")
	diffCase(t, "list-try-map", `word parse(s: String) -> Result<Int, Error>
    ok(text.to-int(s) try)
let xs = list.try-map(["1", "2"], parse(_)) try
print(list.length(xs))
let failed = list.try-map(["1", "x"], parse(_))
let fallback = failed catch problem
    print(error.code(problem))
    let empty: List<Int> = list.new()
    empty
print(list.length(fallback))
`, "")
}
