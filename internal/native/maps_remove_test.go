package native

import (
	"os/exec"
	"strings"
	"testing"
	"time"

	"zhex/internal/lang"
)

func TestNativeMapRemoveKeepsOrder(t *testing.T) {
	t.Parallel()
	diffCase(t, "map-remove-order", `var m: Map<String, Int> = {"a": 1, "b": 2, "c": 3, "d": 4}
map.remove(m, "b")
map.put(m, "b", 5)
for key, value in m
    print(key + ":" + value)
print(map.length(m))
`, "a:1\nc:3\nd:4\nb:5\n4\n")
}

func TestNativeMapRemoveIsNotQuadratic(t *testing.T) {
	source := `var seen: Map<String, Int> = {}
for i in range(0, 100000)
    map.put(seen, int.to-string(i), i)
for r in range(0, 1000)
    map.remove(seen, int.to-string(r * 40))
print(map.length(seen))
`
	binary := compileAndBuild(t, "map-remove-performance", source)
	// The program's own processor time: other packages' tests take the same
	// cores, and a waiting program is not a slow one.
	cmd := exec.Command(binary)
	var out, diag strings.Builder
	cmd.Stdout, cmd.Stderr = &out, &diag
	_ = cmd.Run() // the exit status is read below
	got, stderr, code := out.String(), diag.String(), cmd.ProcessState.ExitCode()
	if code != 0 {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	if got != "99000\n" {
		t.Fatalf("stdout = %q", got)
	}
	if elapsed := cmd.ProcessState.UserTime() + cmd.ProcessState.SystemTime(); elapsed > 3*time.Second {
		t.Fatalf("1000 removals took %s", elapsed)
	}
}

// A removed entry is blank in the native map, so the keys 0 and "" are the ones
// to look at. The rest puts and removes by a fixed rule and reads the map and
// the set in every way that goes through their entries.
func TestNativeMapRemoveMatchesInterpreter(t *testing.T) {
	t.Parallel()
	source := `word shown(m: Map<Int, Int>) -> String
    var out = ""
    for key, value in m
        out = out + key + ":" + value + " "
    out

type Box = record
    m: Map<String, Int>
    s: Set<Int>

let blank: Map<Int, Int> = {5: 1, 0: 2, 7: 3}
map.remove(blank, 5)
map.remove(blank, 7)
print(shown(blank))
let words: Map<String, Int> = {"": 1, "a": 2, "b": 3}
map.remove(words, "a")
print(json.encode(words) try)
map.put(words, "a", 9)
print(text.join(map.keys(words), ","))
let numbers: Set<Int> = set.new()
for n in [3, 0, 4, 9]
    set.add(numbers, n)
set.remove(numbers, 3)
set.remove(numbers, 9)
print(numbers)
print(json.encode(Box(words, numbers)) try)
let seen: Map<Int, Int> = {}
var x = 7
for round in range(0, 1000)
    x = (x * 1103 + 12345) % 65536
    let key = x % 50
    if x % 3 == 0
        map.remove(seen, key)
    else
        map.put(seen, key, round)
    if round % 97 == 0
        print(map.length(seen) + " " + shown(seen))
let more: Map<Int, Int> = {100: 1, 101: 2, 102: 3}
map.remove(more, 101)
map.merge(seen, more)
print(shown(seen))
var sum = 0
for value in seen
    sum = sum + value
print(sum)
for key in map.keys(seen)
    map.remove(seen, key)
print(map.length(seen) + shown(seen))
map.put(seen, 0, 1)
print(shown(seen))
`
	var want strings.Builder
	if err := lang.Run("remove.zhex", source, strings.NewReader(""), &want); err != nil {
		t.Fatal(err)
	}
	diffCase(t, "map-remove-all-ways", source, want.String())
}
