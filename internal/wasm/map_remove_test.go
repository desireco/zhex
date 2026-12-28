package wasm

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"zhex/internal/lang"
)

func TestWasmMapRemoveMatches(t *testing.T) {
	t.Parallel()
	requireTool(t, "wasm-tools")
	cases := []struct {
		name, source string
	}{
		{"positions-and-readd", `var m: Map<String, Int> = {}
map.put(m, "a", 1)
map.put(m, "b", 2)
map.put(m, "c", 3)
map.remove(m, "a")
map.remove(m, "b")
map.remove(m, "c")
map.remove(m, "missing")
map.put(m, "c", 30)
map.put(m, "d", 4)
print(map.length(m))
for key in map.keys(m)
    print(key)
for value in map.values(m)
    print(value)
for k, v in m
    print(k + ":" + v)
`},
		{"only-entry", `var only: Map<Int, String> = {}
map.put(only, 0, "only")
map.remove(only, 0)
print(map.length(only))
print(map.contains(only, 0))
`},
		{"collisions-and-scalars", `var m: Map<Int, Int> = {}
for i in range(0, 12)
    map.put(m, i * 64, i)
for i in range(0, 12)
    let k = (11 - i) * 64
    map.remove(m, k)
    for j in range(0, 12)
        if j >= 11 - i
            if map.contains(m, j * 64)
                print("bad")
        else
            if not map.contains(m, j * 64)
                print("bad")
print(map.length(m))
`},
		{"zero-empty-and-all-representations", `var ints: Map<Int, String> = {}
var intBools: Map<Int, Bool> = {}
var bools: Map<Bool, Bool> = {}
var boolInts: Map<Bool, Int> = {}
var boolTexts: Map<Bool, String> = {}
var texts: Map<String, String> = {}
var textBools: Map<String, Bool> = {}
map.put(ints, 0, "zero")
map.put(intBools, 1, true)
map.put(bools, false, true)
map.put(boolInts, true, 1)
map.put(boolTexts, false, "value")
map.put(texts, "", "empty")
map.put(texts, "key", "value")
map.put(textBools, "key", false)
map.remove(ints, 0)
map.remove(intBools, 1)
map.remove(bools, false)
map.remove(boolInts, true)
map.remove(boolTexts, false)
map.remove(texts, "")
map.remove(textBools, "key")
print(map.contains(ints, 0))
print(map.contains(bools, false))
print(map.contains(texts, ""))
print(map.contains(texts, "key"))
`},
		{"many-mixed", `var m: Map<Int, Int> = {}
var words: Map<String, Int> = {}
var x = 7
for step in range(0, 3000)
    x = (x * 1103 + 12345) % 65536
    let key = x % 400
    if x % 3 == 0
        map.remove(m, key)
        map.remove(words, "k" + key)
    else
        map.put(m, key, step)
        map.put(words, "k" + key, step)
print(map.length(m))
for k, v in m
    print(k + ":" + v)
for k, v in words
    print(k + ":" + v)
for key in range(0, 400)
    if map.contains(m, key) != map.contains(words, "k" + key)
        print("differs " + key)
`},
		{"merge-and-set", `var m: Map<String, Int> = {}
map.put(m, "a", 1)
map.put(m, "b", 2)
map.put(m, "c", 3)
map.remove(m, "b")
var extra: Map<String, Int> = {}
map.put(extra, "d", 4)
map.merge(m, extra)
for k, v in m
    print(k + ":" + v)
var members: Set<String> = set.new()
set.add(members, "first")
set.add(members, "middle")
set.add(members, "last")
set.remove(members, "middle")
print(set.contains(members, "middle"))
print(set.contains(members, "first"))
print(set.contains(members, "last"))
`},
	}
	for _, skin := range []struct {
		name string
		skin lang.WatSkin
		run  func(string) (string, string, int)
	}{
		{"browser", lang.WatSkinBrowser, func(path string) (string, string, int) { return runNode(t, path) }},
		{"wasi", lang.WatSkinWASI, func(path string) (string, string, int) { return runWasmtime(t, path, t.TempDir(), "", nil) }},
	} {
		for _, tc := range cases {
			t.Run(tc.name+"/"+skin.name, func(t *testing.T) {
				var interpreted bytes.Buffer
				if err := lang.Run("remove.zhex", tc.source, bytes.NewReader(nil), &interpreted); err != nil {
					t.Fatal(err)
				}
				path := filepath.Join(t.TempDir(), "remove.wasm")
				if err := Compile("remove.zhex", tc.source, path, nil, skin.skin); err != nil {
					t.Fatal(err)
				}
				out, stderr, code := skin.run(path)
				if code != 0 || stderr != "" || out != interpreted.String() {
					t.Fatalf("code=%d stderr=%q stdout=%q want %q", code, stderr, out, interpreted.String())
				}
			})
		}
	}
	if err := lang.Run("remove-during-loop.zhex", `var m: Map<String, Int> = {"a": 1}
for key, value in m
    map.remove(m, key)
`, bytes.NewReader(nil), &bytes.Buffer{}); err == nil || !strings.Contains(err.Error(), "collection-iterating") {
		t.Fatalf("removing while iterating: got %v, want collection-iterating", err)
	}
}

func TestWasmMapRemoveIsQuick(t *testing.T) {
	requireTool(t, "wasm-tools")
	source := `var words: Map<String, Int> = {}
var numbers: Map<Int, Int> = {}
for i in range(0, 100000)
    map.put(words, int.to-string(i), i)
    map.put(numbers, i, i)
for i in range(0, 1000)
    map.remove(words, int.to-string(i * 50))
    map.remove(numbers, i * 50)
print(map.length(words) + map.length(numbers))
`
	for _, skin := range []struct {
		name string
		skin lang.WatSkin
		run  func(string) (string, string, int)
	}{
		{"browser", lang.WatSkinBrowser, func(path string) (string, string, int) { return runNode(t, path) }},
		{"wasi", lang.WatSkinWASI, func(path string) (string, string, int) { return runWasmtime(t, path, t.TempDir(), "", nil) }},
	} {
		t.Run(skin.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "remove-quick.wasm")
			if err := Compile("remove-quick.zhex", source, path, nil, skin.skin); err != nil {
				t.Fatal(err)
			}
			start := programTime.Load()
			out, stderr, code := skin.run(path)
			if elapsed := usedSince(start); elapsed > 5*time.Second {
				t.Errorf("%s took %s; want under 5s", skin.name, elapsed)
			} else {
				t.Logf("%s removal run took %s", skin.name, elapsed)
			}
			if code != 0 || stderr != "" || out != "198000\n" {
				t.Fatalf("code=%d stderr=%q stdout=%q", code, stderr, out)
			}
		})
	}
}
