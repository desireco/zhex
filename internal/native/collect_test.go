package native

import "testing"

func TestNativeCollectPhaseB(t *testing.T) {
	t.Parallel()
	diffCase(t, "collect-entries", `let left = [1, 2]
let merged = collect
    0
    ...left
    if true
        3
    else
        4
    for i, n in left
        n + i
print(list.length(merged))
print(merged[0])
print(merged[2])
print(merged[4])
`, "")
	diffCase(t, "collect-map", `let m: Map<Int, String> = {2: "b", 1: "a"}
let labels = collect
    for k, v in m
        int.to-string(k) + ":" + v
print(labels[0])
print(labels[1])
`, "")
	diffCase(t, "collect-guard", `let xs = [1, 2]
let out = collect
    for x in xs
        list.append(xs, 9)
`, "")
	diffCase(t, "collect-try", `word parse-all(raw: List<String>)
    collect
        for s in raw
            text.to-int(s) try
let xs = ["1", "2"]
let nums = parse-all(xs) try
print(list.length(nums))
let fallback = parse-all(["1", "x"]) catch problem
    print(error.code(problem))
    let empty: List<Int> = list.new()
    empty
print(list.length(fallback))
`, "")
}

func TestNativeCollectLimitMatchesInterpreter(t *testing.T) {
	t.Parallel()
	diffCase(t, "collect-limit", `let big: List<Int> = list.new()
for n in range(0, 500001)
    list.append(big, n)
print("before")
let out = collect
    ...big
    ...big
print("after")
`, "")
}
