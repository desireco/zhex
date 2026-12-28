package native

import "testing"

func TestNativeRecordWith(t *testing.T) {
	t.Parallel()
	diffCase(t, "record-with", `type Land = record
    phase: String
    step: String = ""
    moves: Int = 0
    tags: List<String> = []

word mark(tag: String) -> String
    print(tag)
    tag

word made() -> Land
    print("made")
    Land(phase: "plan", step: "", moves: 0, tags: ["a"])

let next = made().with(phase: mark("p"), moves: 2)
print(next.phase + "," + next.moves + "," + next.tags[0])
let later = next.with(step: "check", moves: next.moves + 1)
print(later.phase + "," + later.step + "," + later.moves)
print(next.step + "|" + next.moves)
list.append(next.tags, "b")
print(later.tags[1])

type Turn = record
    cost: Int
type Farm = record
    turn: Turn
let farm = Farm(Turn(3))
print(farm.turn.with(cost: 1).cost)
print(farm.with(turn: farm.turn.with(cost: 3)).turn.cost)
let items = [Turn(5)]
print(items[0].with(cost: 6).cost)

let point = (cols: 80, rows: 24)
let wide = point.with(cols: 90)
print(wide.cols + "," + wide.rows)
print(point.cols + "," + wide.cols)
print(wide == (rows: 24, cols: 90))
`, "")
}
