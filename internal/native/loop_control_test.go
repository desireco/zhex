package native

import "testing"

func TestNativeLoopControl(t *testing.T) {
	diffCase(t, "loop-control-while", `var n = 0
while true
    n = n + 1
    if n == 3
        break
print(int.to-string(n))
var seen = 0
var i = 0
while i < 6
    i = i + 1
    if i % 2 == 0
        continue
    seen = seen + 1
print(int.to-string(seen))
`, "")
	diffCase(t, "loop-control-range", `var total = 0
for i in range(0, 10)
    if i == 4
        break
    if i == 1
        continue
    total = total + i
print(int.to-string(total))
`, "")
	diffCase(t, "loop-control-collection-guard", `let xs = [1, 2, 3]
var total = 0
for x in xs
    if x == 2
        break
    total = total + x
list.append(xs, 4)
print(int.to-string(total))
print(int.to-string(list.length(xs)))
`, "")
	diffCase(t, "loop-control-untaken-break", `let xs = [1, 2, 3]
var total = 0
for x in xs
    if x == 99
        break
    total = total + x
list.append(xs, 4)
print(int.to-string(total))
print(int.to-string(list.length(xs)))
`, "")
	diffCase(t, "loop-control-map", `let m = {"a": 1, "b": 2}
for k, v in m
    if k == "b"
        break
    print(k)
`, "b\n")
	diffCase(t, "loop-control-nested", `var hits = 0
for a in range(0, 3)
    for b in range(0, 3)
        if b == 1
            break
        hits = hits + 1
print(int.to-string(hits))
`, "")
}
