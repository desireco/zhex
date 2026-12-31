package lang

import (
	"strings"
	"sync"
)

// watIDChar marks bytes valid inside a WAT $identifier (WebAssembly Text
// Format spec §6.3.5 idchar). Declared as a static literal so it emits no
// package init code and stays dead-code-eliminated in non-WAT binaries.
var watIDChar = [256]bool{
	'0': true, '1': true, '2': true, '3': true, '4': true,
	'5': true, '6': true, '7': true, '8': true, '9': true,
	'A': true, 'B': true, 'C': true, 'D': true, 'E': true,
	'F': true, 'G': true, 'H': true, 'I': true, 'J': true,
	'K': true, 'L': true, 'M': true, 'N': true, 'O': true,
	'P': true, 'Q': true, 'R': true, 'S': true, 'T': true,
	'U': true, 'V': true, 'W': true, 'X': true, 'Y': true, 'Z': true,
	'a': true, 'b': true, 'c': true, 'd': true, 'e': true,
	'f': true, 'g': true, 'h': true, 'i': true, 'j': true,
	'k': true, 'l': true, 'm': true, 'n': true, 'o': true,
	'p': true, 'q': true, 'r': true, 's': true, 't': true,
	'u': true, 'v': true, 'w': true, 'x': true, 'y': true, 'z': true,
	'!': true, '#': true, '$': true, '%': true, '&': true, '\'': true,
	'*': true, '+': true, '-': true, '.': true, '/': true, ':': true,
	'<': true, '=': true, '>': true, '?': true, '@': true, '\\': true,
	'^': true, '_': true, '`': true, '|': true, '~': true,
}

type watTopDef struct {
	kind   string
	names  []string
	deps   []int
	text   string
	pinned bool
}

// watPreludeIndex caches the parsed top-level s-expressions of the runtime
// prelude + host layer and their inter-definition dependency graph so each
// compiled program can emit only the reachable subset in O(reachable) time.
type watPreludeIndex struct {
	defs   []watTopDef
	bySym  map[string][]int
	pinned []int
}

var (
	watPreludeIndexBrowserOnce sync.Once
	watPreludeIndexBrowserVal  *watPreludeIndex
	watPreludeIndexWASIOnce    sync.Once
	watPreludeIndexWASIVal     *watPreludeIndex
)

func watPreludeIndexBrowser() *watPreludeIndex {
	watPreludeIndexBrowserOnce.Do(func() {
		watPreludeIndexBrowserVal = buildWatPreludeIndex(watFullPrelude() + "\n" + watHostFuncs(WatSkinBrowser))
	})
	return watPreludeIndexBrowserVal
}

func watPreludeIndexWASI() *watPreludeIndex {
	watPreludeIndexWASIOnce.Do(func() {
		watPreludeIndexWASIVal = buildWatPreludeIndex(watFullPrelude() + "\n" + watHostFuncs(WatSkinWASI))
	})
	return watPreludeIndexWASIVal
}

func watPreludeIndexFor(skin WatSkin) *watPreludeIndex {
	if skin == WatSkinWASI {
		return watPreludeIndexWASI()
	}
	return watPreludeIndexBrowser()
}

// buildWatPreludeIndex splits src into top-level WAT s-expressions, records
// every defined $ident symbol (including all types inside a (rec ...) group),
// and computes integer-indexed dependency edges from every referenced $ident.
func buildWatPreludeIndex(src string) *watPreludeIndex {
	defs := parseWatTopDefs(src)
	bySym := make(map[string][]int, len(defs))
	var pinned []int
	for i := range defs {
		for _, name := range defs[i].names {
			bySym[name] = append(bySym[name], i)
		}
		if defs[i].pinned {
			pinned = append(pinned, i)
		}
	}
	seen := make([]int, len(defs))
	for i := range defs {
		stamp := i + 1
		seen[i] = stamp
		scanWatIdents(defs[i].text, func(sym string) {
			for _, target := range bySym[sym] {
				if seen[target] != stamp {
					seen[target] = stamp
					defs[i].deps = append(defs[i].deps, target)
				}
			}
		})
	}
	return &watPreludeIndex{
		defs:   defs,
		bySym:  bySym,
		pinned: pinned,
	}
}

// shake writes only the definitions reachable from pinned roots and from
// $ident references in userWat, preserving original declaration order.
func (idx *watPreludeIndex) shake(out *strings.Builder, userWat string) {
	reachable := make([]bool, len(idx.defs))
	queue := make([]int, 0, 64)
	mark := func(i int) {
		if !reachable[i] {
			reachable[i] = true
			queue = append(queue, i)
		}
	}
	for _, i := range idx.pinned {
		mark(i)
	}
	scanWatIdents(userWat, func(sym string) {
		for _, i := range idx.bySym[sym] {
			mark(i)
		}
	})
	for head := 0; head < len(queue); head++ {
		for _, dep := range idx.defs[queue[head]].deps {
			mark(dep)
		}
	}
	out.WriteByte('\n')
	for i, keep := range reachable {
		if keep {
			out.WriteString(idx.defs[i].text)
			out.WriteByte('\n')
		}
	}
}

// skipWatSpace advances pos past ASCII whitespace, ;; line comments, and
// nested (; ... ;) block comments.
func skipWatSpace(s string, pos int) int {
	n := len(s)
	for pos < n {
		switch s[pos] {
		case ' ', '\t', '\n', '\r':
			pos++
		case ';':
			if pos+1 < n && s[pos+1] == ';' {
				pos += 2
				for pos < n && s[pos] != '\n' {
					pos++
				}
				continue
			}
			return pos
		case '(':
			if pos+1 < n && s[pos+1] == ';' {
				pos = skipWatBlockComment(s, pos)
				continue
			}
			return pos
		default:
			return pos
		}
	}
	return pos
}

// skipWatBlockComment advances past a (; ... ;) block comment (which nests
// in WAT) starting at pos.
func skipWatBlockComment(s string, pos int) int {
	n := len(s)
	depth := 1
	pos += 2
	for pos < n && depth > 0 {
		if pos+1 < n && s[pos] == '(' && s[pos+1] == ';' {
			depth++
			pos += 2
			continue
		}
		if pos+1 < n && s[pos] == ';' && s[pos+1] == ')' {
			depth--
			pos += 2
			continue
		}
		pos++
	}
	return pos
}

// skipWatString advances past a "..." string literal starting at pos.
func skipWatString(s string, pos int) int {
	n := len(s)
	pos++ // opening '"'
	for pos < n {
		if s[pos] == '\\' {
			pos += 2
			continue
		}
		if s[pos] == '"' {
			return pos + 1
		}
		pos++
	}
	return pos
}

// readWatToken reads one contiguous WAT atom (keyword or $ident) starting at pos.
func readWatToken(s string, pos int) (string, int) {
	start := pos
	for pos < len(s) && watIDChar[s[pos]] {
		pos++
	}
	return s[start:pos], pos
}

// parseWatTopDefs splits src into its top-level parenthesized forms.
func parseWatTopDefs(src string) []watTopDef {
	var defs []watTopDef
	n := len(src)
	depth := 0
	start := -1
	for i := 0; i < n; {
		switch src[i] {
		case ';':
			if i+1 < n && src[i+1] == ';' {
				i += 2
				for i < n && src[i] != '\n' {
					i++
				}
				continue
			}
			i++
		case '"':
			i = skipWatString(src, i)
		case '(':
			if i+1 < n && src[i+1] == ';' {
				i = skipWatBlockComment(src, i)
				continue
			}
			if depth == 0 {
				start = i
			}
			depth++
			i++
		case ')':
			depth--
			i++
			if depth == 0 && start >= 0 {
				defs = append(defs, parseWatDefHeader(src[start:i]))
				start = -1
			}
		default:
			i++
		}
	}
	return defs
}

// parseWatDefHeader inspects one top-level s-expression to classify its kind,
// extract all top-level $ident symbols it defines, and determine whether it
// must be pinned as a root (exports, memory, table, elem, start, active data).
func parseWatDefHeader(text string) watTopDef {
	def := watTopDef{text: text}
	pos := skipWatSpace(text, 1) // past leading '('
	kind, pos := readWatToken(text, pos)
	def.kind = kind

	switch kind {
	case "rec":
		// Collect every (type $name ...) direct child inside (rec ...).
		def.names = parseWatRecTypeNames(text, pos)
		if len(def.names) == 0 {
			def.pinned = true
		}
	case "func", "type", "global", "memory", "data", "table", "elem":
		pos = skipWatSpace(text, pos)
		if pos < len(text) && text[pos] == '$' {
			name, next := readWatToken(text, pos)
			if len(name) > 1 {
				def.names = []string{name}
			}
			pos = next
		}
		switch kind {
		case "memory", "table", "elem":
			def.pinned = true
		case "data":
			// Unnamed (active) data segments write into memory at startup.
			if len(def.names) == 0 {
				def.pinned = true
			}
		case "func", "global":
			if len(def.names) == 0 || watHasInlineExport(text, pos) {
				def.pinned = true
			}
		case "type":
			if len(def.names) == 0 {
				def.pinned = true
			}
		}
	default:
		// start, export, import, or any unrecognized top-level form: pin safely.
		def.pinned = true
	}
	return def
}

// parseWatRecTypeNames collects the $name of every direct child (type $name ...)
// inside a (rec ...) group starting at pos (immediately after "rec").
func parseWatRecTypeNames(text string, pos int) []string {
	var names []string
	n := len(text)
	depth := 1
	for i := pos; i < n && depth > 0; {
		switch text[i] {
		case ';':
			if i+1 < n && text[i+1] == ';' {
				i += 2
				for i < n && text[i] != '\n' {
					i++
				}
				continue
			}
			i++
		case '"':
			i = skipWatString(text, i)
		case '(':
			if i+1 < n && text[i+1] == ';' {
				i = skipWatBlockComment(text, i)
				continue
			}
			if depth == 1 {
				p := skipWatSpace(text, i+1)
				kw, p := readWatToken(text, p)
				if kw == "type" {
					p = skipWatSpace(text, p)
					if p < n && text[p] == '$' {
						name, _ := readWatToken(text, p)
						if len(name) > 1 {
							names = append(names, name)
						}
					}
				}
			}
			depth++
			i++
		case ')':
			depth--
			i++
		default:
			i++
		}
	}
	return names
}

// watHasInlineExport reports whether a top-level definition starting its body
// scan at pos contains a direct child (export ...) form.
func watHasInlineExport(text string, pos int) bool {
	n := len(text)
	depth := 1
	for i := pos; i < n && depth > 0; {
		switch text[i] {
		case ';':
			if i+1 < n && text[i+1] == ';' {
				i += 2
				for i < n && text[i] != '\n' {
					i++
				}
				continue
			}
			i++
		case '"':
			i = skipWatString(text, i)
		case '(':
			if i+1 < n && text[i+1] == ';' {
				i = skipWatBlockComment(text, i)
				continue
			}
			if depth == 1 {
				p := skipWatSpace(text, i+1)
				kw, _ := readWatToken(text, p)
				if kw == "export" {
					return true
				}
			}
			depth++
			i++
		case ')':
			depth--
			i++
		default:
			i++
		}
	}
	return false
}

// scanWatIdents visits every $ident token in s outside strings and comments.
func scanWatIdents(s string, visit func(sym string)) {
	n := len(s)
	for i := 0; i < n; {
		switch s[i] {
		case ';':
			if i+1 < n && s[i+1] == ';' {
				i += 2
				for i < n && s[i] != '\n' {
					i++
				}
				continue
			}
			i++
		case '"':
			i = skipWatString(s, i)
		case '(':
			if i+1 < n && s[i+1] == ';' {
				i = skipWatBlockComment(s, i)
				continue
			}
			i++
		case '$':
			start := i
			i++
			for i < n && watIDChar[s[i]] {
				i++
			}
			if i > start+1 {
				visit(s[start:i])
			}
		default:
			i++
		}
	}
}
