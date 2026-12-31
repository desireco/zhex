package lang

import (
	"bytes"
	"strings"
	"testing"
)

func TestConstCollections(t *testing.T) {
	sharedProgram(t, "const-collections", `mon wed 3|mon|tue|wed|Ada 36|Bob 41|36|false|0|4 3|4 4 3|3 2|[[1, 2], [3, 4]]|[5, 10, 15] [5, 10]|mon|42|{1: ["one", "uno"], 2: ["two"]}|tue 3 3|2 2|3|mon,tue,wed,thu,fri|MON,TUE,WED|MON,TUE,WED|true|tue,wed|3|5 3|`)
}

const collectionHead = "type Stop = record\n    minutes: List<Int>\nconst days = [\"mon\", \"tue\"]\nconst ages = {\"Ada\": 36}\nconst grid = [[1], [2]]\nconst stop = Stop([1])\n"

func TestConstCollectionsRefused(t *testing.T) {
	const cannot, own = `cannot change constant "days"`, "make a copy first, as in let mine = days, and change that"
	checkRefused(t, collectionHead, []refused{
		{"list.append(days, \"wed\")", "7:13", cannot, own},
		{"days[0] = \"x\"", "7:1", cannot, own},
		{"let all = list.append-all(days, days)", "7:27", cannot, own},
		{"list.insert(days, 0, \"x\") catch []", "7:13", cannot, own},
		{"list.remove-at(days, 0)", "7:16", cannot, own},
		{"let f = list.append(days, _)", "7:21", cannot, own},
		{"const f = list.append(days, _)", "7:23", cannot, own},
		{"let all = flow days\n    list.append(\"x\")", "7:16", cannot, own},
		{"let all = days |> list.append(\"x\")", "7:11", cannot, own},
		{"flow days\nwith list\n    length()\n    append(\"x\")", "7:6", cannot, own},
		{"map.put(ages, \"Eve\", 1)", "7:9", `cannot change constant "ages"`, "let mine = ages"},
		{"map.remove(ages, \"Ada\")", "7:12", `cannot change constant "ages"`, "let mine = ages"},
		{"map.merge(ages, ages)", "7:11", `cannot change constant "ages"`, "let mine = ages"},
		{"ages[\"Eve\"] = 1", "7:1", `cannot change constant "ages"`, "let mine = ages"},
		{"list.append(grid[0], 3)", "7:13", `cannot change constant "grid"`, "let mine = grid"},
		{"grid[0][0] += 3", "7:1", `cannot change constant "grid"`, "let mine = grid"},
		{"list.append(stop.minutes, 3)", "7:13", `cannot change constant "stop"`, "let mine = stop.minutes"},
		{"days = [\"x\"]", "7:1", `cannot assign to constant "days"`, ""},
		{"const none = []", "7:14", "empty list requires an expected List type", "const names: List<String> = []"},
		{"const none = {}", "7:14", "empty map requires an expected Map type", "const ages: Map<String, Int> = {}"},
		{"const mixed = [1, \"a\"]", "7:19", "list element has type String; expected Int", ""},
		{"const twice = {1: 2, 1: 3}", "7:22", "duplicate map key", ""},
		{"const mixed = {1: 2, 2: \"a\"}", "7:25", "map values must have one type", ""},
		{"const seen: Set<Int> = set.new()", "7:7", "a constant holds Int, Bool, String, Bytes, words, and lists, maps, records or choices of those", ""},
		{"const up = [text.upper(\"a\")]", "7:13", "constant expression cannot call \"text.upper\"", ""},
		{"const up = [day for day in days]", "7:12", "constant initializer must be a compile-time constant expression", ""},
	})
}

// A local with the constant's elements is the program's own.
func TestConstCollectionsCopies(t *testing.T) {
	checkPrints(t, collectionHead, [][2]string{{`let mine = days
list.append(mine, "wed")
mine[0] = "x"
print(list.length(mine) + " " + days[0])
let own = stop.with(minutes: stop.minutes)
list.append(own.minutes, 2)
print(list.length(own.minutes) + " " + list.length(stop.minutes))
for line in grid
    line[0] += 1
print(grid[0][0])
`, "3 mon\n2 1\n1\n"}})
}

func TestConstCollectionsAcrossFiles(t *testing.T) {
	modulePrints(t, "const days = [\"mon\", \"tue\"]\nword count() -> Int\n    list.length(days)\n",
		"use m\nlet mine = m.days\nlist.append(mine, \"x\")\nfor day in m.days\n    print(day)\nprint(m.count())\n", "mon\ntue\n2\n")
}

func TestConstCollectionsInTools(t *testing.T) {
	info, err := Inspect("app.zhex", "const days = [\"mon\", \"tue\"]\nprint(days[0])\n", nil)
	if err != nil {
		t.Fatal(err)
	}
	if hover, ok := info.HoverAt(2, 8); !ok || !strings.Contains(hover.Contents, `const days: List<String> = ["mon", "tue"]`) {
		t.Errorf("hover %+v, %v", hover, ok)
	}
	var out bytes.Buffer
	session := NewSession(strings.NewReader(""), &out, nil, nil)
	for _, entry := range []struct{ source, want string }{
		{"const days = [1, 2]", ""}, {"let mine = days", ""}, {"list.append(mine, 3)", "list(3 elements)"}, {"days", "list(2 elements)"},
	} {
		if value, err := session.Enter(entry.source); err != nil || value != entry.want {
			t.Fatalf("%q: %q, %v", entry.source, value, err)
		}
	}
}

func TestConstCollectionsEscapingArgsCopy(t *testing.T) {
	source := `const empty-list: List<Int> = []
const empty-map: Map<String, Int> = {}
const seed: List<Int> = [10]

word push(acc: List<Int>, x: Int) -> List<Int>
    list.append(acc, x)

let m: Map<String, List<Int>> = {}
let got = map.get(m, "missing", empty-list)
list.append(got, 99)
print(list.length(empty-list))

let nested: Map<String, Map<String, Int>> = {}
let gm = map.get(nested, "missing", empty-map)
map.put(gm, "a", 1)
print(map.length(empty-map))

let folded = list.fold([1, 2], seed, push)
print(list.length(folded) + " " + list.length(seed))

let none: List<Int> = []
let folded-empty = list.fold(none, seed, push)
list.append(folded-empty, 77)
print(list.length(seed))
`
	var out bytes.Buffer
	if err := Run("test.zhex", source, strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	if want := "0\n0\n3 1\n1\n"; out.String() != want {
		t.Fatalf("got %q, want %q", out.String(), want)
	}
}
