package lang

import "testing"

// count += 1 and count -= 1 (#544).
func TestUpdateAssign(t *testing.T) {
	sharedProgram(t, "update-assign", "121|ab12|[6, 4, -4]|21|-1|[1, 3, 2]|[[1], [42]]|128|125|xy|")
	checkPrints(t, "", [][2]string{
		{"let a = array.new([2, 2], 0)\na[1, 1] += 5\na[1, 1] -= 1\nprint(a[1, 1])", "4\n"},
		{"var n = 1\nn+=1\nn-=3\nprint(n)", "-1\n"},
		{"var s = \"\"\ns += $\"{1}x\"\nprint(s)", "1x\n"},
		// The right side is one value.
		{"var n = 10\nn -= 3 - 1\nprint(n)\nvar s = \"\"\ns += 1 + 2\nprint(s)", "8\n3\n"},
	})
	if got, err := FormatSource("var n = 1\nn+=1\nn   -=  2\n"); err != nil || got != "var n = 1\nn += 1\nn -= 2\n" {
		t.Errorf("error %v, formatted %q", err, got)
	}
	// The formatter leaves the long form as it is written.
	if got, err := FormatSource("var n = 1\nn = n + 1\n"); err != nil || got != "var n = 1\nn = n + 1\n" {
		t.Errorf("error %v, formatted %q", err, got)
	}
}

func TestUpdateAssignRefused(t *testing.T) {
	const statement = "work the value out in a let first, and write += and its name"
	checkRefused(t, "var n = 1\n", []refused{
		{"let m = 1\nm += 1", "3:1", "cannot assign to immutable name \"m\"", ""},
		{"cout += 1", "2:1", "unknown name \"cout\"", ""},
		{"n -= \"a\"", "2:3", "operator \"-\" has incompatible operand types Int and String", ""},
		{"let m = {\"a\": 1}\nm[\"a\"] += 1", "3:8", "operator \"+\" has incompatible operand types Option<Int> and Int", "as in ages[name] = (ages[name] catch 0) + 1"},
		{"let xs = [1]\nword at() -> Int\n    0\nxs[at()] += 1", "5:4", "the place before += and -= is worked out once", "give the value a name with let"},
		{"print(n += 1)", "2:9", "expected ), found \"+=\"", ""},
		{"n += match n\n    case _\n        3", "2:6", "+= takes one value in the same line", statement},
		{"n += text.to-int(\"x\") catch\n    2", "2:6", "+= takes one value in the same line", statement},
		{"n++", "2:3", "expected an expression, found \"+\"", "add one with count += 1"},
		{"n--", "2:4", "expected an expression", "take one away with count -= 1"},
		{"n *= 2", "2:4", "expected an expression, found \"=\"", "only += and -= exist; write count = count * 2"},
		{"let xs = [1]\nxs[5] += 1", "3:3", "list index is out of range", ""},
	})
}
