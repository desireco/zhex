package native

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func TestNativeLoopControl(t *testing.T) {
	t.Parallel()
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
`, "")
	diffCase(t, "loop-control-nested", `var hits = 0
for a in range(0, 3)
    for b in range(0, 3)
        if b == 1
            break
        hits = hits + 1
print(int.to-string(hits))
`, "")
	diffCase(t, "loop-control-match-break", `var n = 0
var done = 0
while n < 5
    n = n + 1
    match Option.Some(n)
        case Option.Some(v)
            if v == 3
                break
        case Option.None
            print("none")
done = n
print(int.to-string(done))
`, "")
	diffCase(t, "loop-control-match-continue", `var total = 0
for i in range(0, 6)
    match Option.Some(i)
        case Option.Some(v)
            if v % 2 == 0
                continue
            total = total + v
        case Option.None
            print("none")
print(int.to-string(total))
`, "")
	diffCase(t, "loop-control-match-nested", `var hits = 0
for a in range(0, 3)
    for b in range(0, 3)
        match Option.Some(b)
            case Option.Some(v)
                if v == 1
                    continue
                if v == 2
                    break
            case Option.None
                print("none")
        hits = hits + 1
print(int.to-string(hits))
`, "")
	diffCase(t, "loop-control-match-binding-break", `var n = 0
while n < 5
    n = n + 1
    let value = match Option.Some(n)
        case Option.Some(v)
            if v == 3
                break
            v
        case Option.None
            0
    print(int.to-string(value))
print(int.to-string(n))
`, "")
	diffCase(t, "loop-control-catch-break", `var n = 0
while n < 5
    n = n + 1
    let ignored = text.to-int("bad") catch
        break
print(int.to-string(n))
`, "")
	diffCase(t, "loop-control-map-guard-release", `let m = {"a": 1, "b": 2}
var count = 0
for k, v in m
    if k == "a"
        count = count + v
        break
let updated = map.put(m, "c", 3)
print(int.to-string(count))
print(int.to-string(map.length(updated)))
`, "")
	diffCase(t, "loop-control-array-guard-release", `let a = array.new([3], 0)
a[0] = 1
a[1] = 2
a[2] = 3
var sum = 0
for value in a
    if value == 2
        break
    sum = sum + value
a[0] = 9
print(int.to-string(sum))
print(int.to-string(a[0]))
`, "")
	t.Run("stream-continue", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "stream.txt")
		if err := os.WriteFile(path, []byte("a\nb\nc\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		diffCase(t, "loop-control-stream-continue", fmt.Sprintf(`for line in file.stream(%q)
    if line == "b"
        continue
    print(line)
`, path), "")
	})
	diffCase(t, "loop-control-collect-for-break", `let inner = [1, 2, 3]
for i in range(0, 2)
    let ys = collect
        for x in inner
            text.to-int("bad") catch
                break
    print(int.to-string(i))
list.append(inner, 4)
print(int.to-string(list.length(inner)))
`, "")
	diffCase(t, "loop-control-collect-for-continue", `let inner = [1, 2, 3]
var runs = 0
for i in range(0, 2)
    runs = runs + 1
    let ys = collect
        for x in inner
            text.to-int("bad") catch
                continue
    print(int.to-string(i))
list.append(inner, 4)
print(int.to-string(runs))
print(int.to-string(list.length(inner)))
`, "")
	diffCase(t, "loop-control-diverging-bindings", `var out = 0
for i in range(0, 3)
    if i == 1
        let x: Int = if true
            break
        else
            continue
        out = x
    if i == 0
        out = if false
            break
        else
            continue
print(int.to-string(out))
`, "")
}
