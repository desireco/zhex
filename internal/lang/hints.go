package lang

import (
	"fmt"
	"slices"
	"strings"
)

// suggestHint returns a did-you-mean line for the closest candidate, in the
// spirit of Elixir's UndefinedFunctionError and Ruby's did_you_mean.
func suggestHint(name string, candidates []string) string {
	if best, ok := closestName(name, candidates); ok {
		return fmt.Sprintf("did you mean %q?", best)
	}
	return ""
}

// otherWordHints is the hint for a name that is no word here: a removed one,
// where the edit distance would miss the replacement or say too little about
// it, or one that people bring from another language (#522). A call in a hint
// is a call that compiles with that many arguments; TestOtherWordHints holds
// every entry to it.
var otherWordHints = map[string]string{
	"println":            "use print(value)",
	"printf":             "use print(value) with values in the text: print($\"{name}: {count}\")",
	"echo":               "use print(value)",
	"console.log":        "use print(value)",
	"console.print":      "use print(value), or console.err(text) for stderr",
	"console.read-line":  "use read-line(prompt)",
	"input":              "use read-line(prompt)",
	"len":                "use list.length(values), text.length(raw) or map.length(values)",
	"str":                "use int.to-string(n), or put the value in a text: $\"{n}\"",
	"exit":               "use console.exit(status), or console.fail(message) for status 1",
	"panic":              "use console.fail(message) to end the program, or fail(code, message) to let the caller decide",
	"sleep":              "use duration.sleep(time), with a time such as duration.from-milliseconds(200)",
	"int.max":            "use math.max(a, b) with `use std/math`",
	"int.min":            "use math.min(a, b) with `use std/math`",
	"max":                "use math.max(a, b) with `use std/math`",
	"min":                "use math.min(a, b) with `use std/math`",
	"int.parse":          "use text.to-int(raw)",
	"int.from-string":    "use text.to-int(raw)",
	"int.to-text":        "use int.to-string(n), or put the value in a text: $\"{n}\"",
	"text.from-int":      "use int.to-string(n), or put the value in a text: $\"{n}\"",
	"text.uppercase":     "use text.upper(raw)",
	"text.to-upper":      "use text.upper(raw)",
	"text.lowercase":     "use text.lower(raw)",
	"text.to-lower":      "use text.lower(raw)",
	"text.substring":     "use text.slice(raw, start, end)",
	"text.strip":         "use text.trim(raw)",
	"text.includes":      "use text.contains(raw, part)",
	"text.find":          "use text.index-of(raw, part)",
	"text.size":          "use text.length(raw)",
	"text.concat":        "use `+`, or text.join(parts, separator) for a list",
	"text.format":        "put the values in the text: $\"{name}: {count}\"",
	"list.push":          "use list.append(values, value)",
	"list.add":           "use list.append(values, value)",
	"list.extend":        "use list.append-all(values, more)",
	"list.size":          "use list.length(values)",
	"list.count":         "use list.length(values)",
	"list.copy":          "use list.slice(values, 0): a new list with the same elements",
	"list.join":          "use text.join(parts, separator)",
	"list.includes":      "use list.contains(values, value)",
	"list.reduce":        "use list.fold(values, start, step)",
	"list.delete":        "use list.remove-at(values, index)",
	"list.select":        "did you mean \"list.filter\"?",
	"map.has":            "use map.contains(values, key)",
	"map.has-key":        "use map.contains(values, key)",
	"map.set":            "use map.put(values, key, value)",
	"map.insert":         "use map.put(values, key, value)",
	"map.delete":         "use map.remove(values, key)",
	"map.size":           "use map.length(values)",
	"map.entries":        "read keys and values in a loop: for key, value in values",
	"map.new":            "write an empty map with its type: let counts: Map<String, Int> = {}",
	"map.copy":           "merge into an empty map: map.merge({}, values) gives a new one",
	"map.into":           "use map.merge(target, source): the target now comes first",
	"set.has":            "use set.contains(values, value)",
	"set.from-list":      "add each value to a new set: set.add(values, value) in a loop over the list",
	"set.to-list":        "use set.values(values)",
	"instant.add":        "use instant.add-duration(start, time)",
	"instant.plus":       "use instant.add-duration(start, time)",
	"env.var":            "use env.get(name)",
	"file.remove":        "use file.delete(path)",
	"file.rename":        "use file.move(source, target)",
	"file.mkdir":         "use file.make-folder(path)",
	"file.append":        "use file.write(contents, path, true)",
	"file.delete-folder": "use file.delete(path) for a file or an empty folder, or file.delete-tree(path) to remove a folder with everything in it",
	"process.exec":       "use process.run(argv, options) with `use std/process`",
	"json.stringify":     "use json.encode(value)",
	"json.dumps":         "use json.encode(value)",
	"json.loads":         "use json.parse(raw), or json.decode(raw, defaults) for a record",
	"Json.Array":         "use Json.List(values)",
	"Json.String":        "use Json.Text(raw)",
	"error.has-cause":    "error.cause returns Option<Error>: match on it, and Option.None means there is no cause",
}

// suggestWordHint is suggestHint for word calls, plus one more rule: a bare
// name may spell a used module's importable word — gcd suggests math.gcd.
func suggestWordHint(name string, candidates []string) string {
	if hint, ok := otherWordHints[name]; ok {
		return hint
	}
	if hint := suggestHint(name, candidates); hint != "" {
		return hint
	}
	if strings.Contains(name, ".") {
		return ""
	}
	for _, candidate := range candidates {
		if _, word, _ := strings.Cut(candidate, "."); word == name {
			return fmt.Sprintf("did you mean %q?", candidate)
		}
	}
	return ""
}

// stdUseHint names the missing import when name is qualified by a shipped
// standard module that the current file has not bound. local reports a value
// of that name in scope, which explains the dot better than a module does.
func (c *checker) stdUseHint(name string, local func(string) bool) string {
	module, _, ok := strings.Cut(name, ".")
	if !ok || (local != nil && local(module)) || c.used(module) || c.usedModule(module) != nil {
		return ""
	}
	return shippedModuleHint(module)
}

// shippedModuleHint is empty unless name is a shipped standard module.
func shippedModuleHint(name string) string {
	if _, ok := StdModule(name); !ok {
		return ""
	}
	return fmt.Sprintf("`%s` is a shipped standard module; add `use std/%s`", name, name)
}

// unknownWordHint is the hint for a call that names no word: a word of the
// program that is close, then the closest of all, else the import a shipped
// module's name is missing.
func (c *checker) unknownWordHint(name string, local func(string) bool) string {
	own := make([]string, 0, len(c.words))
	for word, w := range c.words {
		if w.field == "" {
			own = append(own, word)
		}
	}
	if hint := suggestHint(name, own); hint != "" {
		return hint
	}
	if hint := suggestWordHint(name, c.wordNames()); hint != "" {
		return hint
	}
	return c.stdUseHint(name, local)
}

// nameHint suggests the likely fix for a failed name lookup: the closest
// known name, else the hyphenated-name gotcha, since hyphens join one
// identifier and subtraction needs spaces.
func nameHint(name string, candidates []string) string {
	if suffix, ok := strings.CutPrefix(name, "print"); ok {
		digits := true
		for _, c := range suffix {
			if c < '0' || c > '9' {
				digits = false
				break
			}
		}
		if digits {
			return "write print(expression) to call print"
		}
	}
	if hint := suggestHint(name, candidates); hint != "" {
		return hint
	}
	if strings.Contains(name, "-") {
		return fmt.Sprintf("%q is one name; hyphens join a single identifier. For subtraction write %q with spaces.", name, strings.ReplaceAll(name, "-", " - "))
	}
	return ""
}

// closestName returns the closest candidate within a length-aware edit
// distance, using the thresholds Ruby's did_you_mean popularized: one edit
// for short names, two otherwise. Candidates arrive in Go map iteration
// order, so they are sorted first — an exact tie goes to the
// lexicographically first candidate, keeping the hint stable across runs.
func closestName(name string, candidates []string) (string, bool) {
	limit := 2
	if len(name) <= 3 {
		limit = 1
	}
	ordered := append([]string(nil), candidates...)
	slices.Sort(ordered)
	best, bestDistance := "", limit+1
	for _, candidate := range ordered {
		if candidate == name {
			continue
		}
		// An edit distance is at least the difference of the two lengths,
		// so a candidate beyond the limit by length cannot win and the
		// dynamic program is skipped for it.
		if lengthGap := len(candidate) - len(name); lengthGap > limit || lengthGap < -limit {
			continue
		}
		if d := editDistance(name, candidate); d < bestDistance {
			best, bestDistance = candidate, d
		}
	}
	return best, best != ""
}

// editDistance is the Levenshtein distance between two ASCII names.
func editDistance(a, b string) int {
	prev := make([]int, len(b)+1)
	curr := make([]int, len(b)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(a); i++ {
		curr[0] = i
		for j := 1; j <= len(b); j++ {
			cost := 1
			if a[i-1] == b[j-1] {
				cost = 0
			}
			curr[j] = min(prev[j]+1, curr[j-1]+1, prev[j-1]+cost)
		}
		prev, curr = curr, prev
	}
	return prev[len(b)]
}

// tryHint explains the most common type mistake: a Result reaching a
// position that needs a plain value. Any Result<_,_> earns the hint.
func tryHint(types ...valueType) string {
	for _, typ := range types {
		if isResult(typ) {
			return `this value is a Result; add postfix try to unwrap it, as in text.to-int("N: ") try`
		}
	}
	return ""
}

// tryInputError refuses a try or catch whose left side it cannot unwrap.
func tryInputError(pos position, form string, found valueType) error {
	if form == "catch" {
		return errorAt(pos, CodeTryInput, "catch requires a Result or an Option, found %s", found)
	}
	err := errorAt(pos, CodeTryInput, "try requires a Result, found %s", found)
	if _, ok := optionInner(found); ok {
		return withHint(err, "None has no error to pass on; give a fallback with catch, or read it with match")
	}
	return err
}

// printHint names the concrete conversion for a printable-but-opaque
// type; value.show is the general way to look at any other value.
func printHint(typ valueType) string {
	if typ == procType {
		return "a Proc is a running child process, not text; finish it with proc.wait or stop it with proc.kill, or show it with value.show"
	}
	if typ == bufferType {
		return "a Buffer holds bytes; convert it with buffer.to-text first, as in print(buffer.to-text(b) try), or show it with value.show(b)"
	}
	if typ == jsonType {
		return "a Json value is a tree, not text; encode it with json.encode first, as in print(json.encode(doc) try), or show it with value.show(doc)"
	}
	if typ == netListenerType {
		return "a NetListener is a bound server socket; read it with net.port, or show it with value.show"
	}
	if typ == netRequestType {
		return "a NetRequest is a server request; read it with net.method, net.request-url, net.request-headers, or net.request-stream, or show it with value.show"
	}
	if typ == netResponseWriterType {
		return "a NetResponseWriter is an open streaming response; finish it with net.finish-response, or show it with value.show"
	}
	if typ == netStreamType {
		return "a NetStream is a body reader handle; keep it and read it with the stream words, or show it with value.show"
	}
	if hint := tryHint(typ); hint != "" {
		return hint
	}
	return "convert it to text with value.show first"
}

// isSuccessOf reports that typ is the success type of the Result type
// declared, so a plain value of typ was written where the Result belongs.
func isSuccessOf(typ, declared valueType) bool {
	inner, ok := resultInner(declared)
	return ok && inner == typ
}

// successValueHint names both fixes for a word that declares a Result and
// ends with its plain success value.
func successValueHint(success valueType) string {
	return fmt.Sprintf("declare the success type with `-> %s`, or wrap the value with ok(...)", success)
}

// branchMismatchHint names both actions for a branch whose value a
// reader consumes (#229): the arms must agree, or the block can stand as
// an ordinary line — #226 made that line drop what the arms produce, so
// the receiver-binding work-around is gone. One hint for `if` and
// `match`, since the checker enforces the same rule at both.
const branchMismatchHint = "give both arms the same type, or put the block on an ordinary line to drop what the arms produce"
