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

// retiredWordHints is the hint for a removed word, where the edit-distance
// suggestion would miss the replacement or say too little about it.
var retiredWordHints = map[string]string{
	"list.select":        `did you mean "list.filter"?`,
	"map.into":           "use map.merge(target, source): the target now comes first",
	"file.delete-folder": "use file.delete(path) for a file or an empty folder, or file.delete-tree(path) to remove a folder with everything in it",
	"error.has-cause":    "error.cause returns Option<Error>: match on it, and Option.None means there is no cause",
}

// suggestWordHint is suggestHint for word calls, plus one more rule: a bare
// name may spell a used module's importable word — gcd suggests math.gcd.
func suggestWordHint(name string, candidates []string) string {
	if hint, ok := retiredWordHints[name]; ok {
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

// unknownWordHint is the hint for a call that names no word: a closer
// spelling first, else the import a shipped module's name is missing.
func (c *checker) unknownWordHint(name string, local func(string) bool) string {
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

// printHint names the concrete conversion for a printable-but-opaque type.
func printHint(typ valueType) string {
	if typ == procType {
		return "a Proc is a running child process, not text; finish it with proc.wait or stop it with proc.kill"
	}
	if typ == bufferType {
		return "a Buffer holds bytes; convert it with buffer.to-text first, as in print(buffer.to-text(b) try)"
	}
	if typ == jsonType {
		return "a Json value is a tree, not text; encode it with json.encode first, as in print(json.encode(doc) try)"
	}
	if typ == netListenerType {
		return "a NetListener is a bound server socket; read it with net.port"
	}
	if typ == netRequestType {
		return "a NetRequest is a server request; read it with net.method, net.request-url, net.request-headers, or net.request-stream"
	}
	if typ == netResponseWriterType {
		return "a NetResponseWriter is an open streaming response; finish it with net.finish-response"
	}
	if typ == netStreamType {
		return "a NetStream is a body reader handle; keep it and read it with the stream words"
	}
	return tryHint(typ)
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
