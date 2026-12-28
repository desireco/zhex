package lang

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"testing"
)

// editorFiles are the syntax surfaces that enumerate built-in words plus the
// editor configuration files that carry the auto-indent patterns; the repo
// root sits two levels above this package.
var editorFiles = struct {
	vim, vscode, treeSitterHighlights, zedHighlights, vscodeConfig, zedConfig string
}{
	vim:                  filepath.Join("..", "..", "editors", "vim", "syntax", "zhex.vim"),
	vscode:               filepath.Join("..", "..", "editors", "vscode", "syntaxes", "zhex.tmLanguage.json"),
	treeSitterHighlights: filepath.Join("..", "..", "editors", "tree-sitter-zhex", "queries", "highlights.scm"),
	zedHighlights:        filepath.Join("..", "..", "editors", "zed", "languages", "zhex", "highlights.scm"),
	vscodeConfig:         filepath.Join("..", "..", "editors", "vscode", "language-configuration.json"),
	zedConfig:            filepath.Join("..", "..", "editors", "zed", "languages", "zhex", "config.toml"),
}

func hostWordSet(t *testing.T) map[string]bool {
	t.Helper()
	words := make(map[string]bool, len(hostWords))
	for _, word := range hostWords {
		words[word] = true
	}
	return words
}

func assertSameWords(t *testing.T, surface string, listed []string) {
	t.Helper()
	host := hostWordSet(t)
	seen := make(map[string]bool, len(listed))
	var missing, extra []string
	for _, name := range listed {
		if seen[name] {
			t.Errorf("%s: duplicate builtin %q", surface, name)
		}
		seen[name] = true
		if !host[name] {
			extra = append(extra, name)
		}
	}
	for _, name := range hostWords {
		if !seen[name] {
			missing = append(missing, name)
		}
	}
	if len(missing) > 0 || len(extra) > 0 {
		sort.Strings(missing)
		sort.Strings(extra)
		t.Errorf("%s: builtin words drifted from internal/lang hostWords (add them to the editor's word list): missing %v, extra %v", surface, missing, extra)
	}
}

// TestVimBuiltinsMatchHostWords pins the vim syntax keyword list to hostWords.
func TestVimBuiltinsMatchHostWords(t *testing.T) {
	source, err := os.ReadFile(editorFiles.vim)
	if err != nil {
		t.Fatal(err)
	}
	line := regexp.MustCompile(`(?m)^syntax keyword zhexBuiltin (.*)$`).FindSubmatch(source)
	if line == nil {
		t.Fatal("no `syntax keyword zhexBuiltin` line in editors/vim/syntax/zhex.vim")
	}
	assertSameWords(t, "editors/vim/syntax/zhex.vim", strings.Fields(string(line[1])))
}

// TestVSCodeBuiltinsMatchHostWords pins the tmLanguage builtin pattern to
// hostWords. The pattern is a flat alternation plus `ns.(?:a|b)` namespace
// groups; both spellings decode to the same dotted names.
func TestVSCodeBuiltinsMatchHostWords(t *testing.T) {
	raw, err := os.ReadFile(editorFiles.vscode)
	if err != nil {
		t.Fatal(err)
	}
	var grammar struct {
		Patterns []struct {
			Match string `json:"match"`
			Name  string `json:"name"`
		} `json:"patterns"`
	}
	if err := json.Unmarshal(raw, &grammar); err != nil {
		t.Fatal(err)
	}
	pattern := ""
	for _, p := range grammar.Patterns {
		if p.Name == "support.function.builtin.zhex" {
			pattern = p.Match
		}
	}
	if pattern == "" {
		t.Fatal("no support.function.builtin.zhex pattern in editors/vscode/syntaxes/zhex.tmLanguage.json")
	}
	const prefix, suffix = "(?<![A-Za-z0-9_.-])(?:", ")(?![A-Za-z0-9_.-])"
	if !strings.HasPrefix(pattern, prefix) || !strings.HasSuffix(pattern, suffix) {
		t.Fatalf("unexpected builtin pattern shape: %s", pattern)
	}
	var listed []string
	for _, part := range splitAlternation(pattern[len(prefix) : len(pattern)-len(suffix)]) {
		decoded := strings.ReplaceAll(part, `\.`, ".")
		if ns, inner, ok := strings.Cut(decoded, ".(?:"); ok && strings.HasSuffix(inner, ")") {
			for _, word := range strings.Split(inner[:len(inner)-1], "|") {
				listed = append(listed, ns+"."+word)
			}
			continue
		}
		listed = append(listed, decoded)
	}
	assertSameWords(t, "editors/vscode/syntaxes/zhex.tmLanguage.json", listed)
}

// TestVSCodeBuiltinsPrecedeCallPattern pins the grammar's pattern order: a
// TextMate grammar takes the first pattern that matches at a position, so the
// builtin words must come before the generic call pattern or `print(` scopes
// as an ordinary call.
func TestVSCodeBuiltinsPrecedeCallPattern(t *testing.T) {
	content, err := os.ReadFile(editorFiles.vscode)
	if err != nil {
		t.Fatal(err)
	}
	var grammar struct {
		Patterns []struct {
			Name string `json:"name"`
		} `json:"patterns"`
	}
	if err := json.Unmarshal(content, &grammar); err != nil {
		t.Fatal(err)
	}
	builtin, call := -1, -1
	for i, pattern := range grammar.Patterns {
		switch pattern.Name {
		case "support.function.builtin.zhex":
			builtin = i
		case "entity.name.function.call.zhex":
			call = i
		}
	}
	if builtin < 0 || call < 0 || builtin > call {
		t.Fatalf("builtin pattern at %d must precede the call pattern at %d", builtin, call)
	}
}

// splitAlternation splits a regex alternation on top-level `|`, honoring
// parentheses and backslash escapes.
func splitAlternation(pattern string) []string {
	var parts []string
	depth, start := 0, 0
	for i := 0; i < len(pattern); i++ {
		switch pattern[i] {
		case '\\':
			i++
		case '(':
			depth++
		case ')':
			depth--
		case '|':
			if depth == 0 {
				parts = append(parts, pattern[start:i])
				start = i + 1
			}
		}
	}
	return append(parts, pattern[start:])
}

// TestHighlightQueriesBuiltinLiteralsAreHostWords covers the tree-sitter and
// Zed queries: they highlight calls structurally, so their only builtin-word
// literals are the words the grammar itself names. Each such literal must
// still be a registered host word, and the two query files must stay
// identical (CI compares them byte for byte).
func TestHighlightQueriesBuiltinLiteralsAreHostWords(t *testing.T) {
	treeSitter, err := os.ReadFile(editorFiles.treeSitterHighlights)
	if err != nil {
		t.Fatal(err)
	}
	zed, err := os.ReadFile(editorFiles.zedHighlights)
	if err != nil {
		t.Fatal(err)
	}
	if string(treeSitter) != string(zed) {
		t.Error("editors/tree-sitter-zhex/queries/highlights.scm and editors/zed/languages/zhex/highlights.scm differ")
	}
	host := hostWordSet(t)
	literal := regexp.MustCompile(`"([A-Za-z0-9_.-]+)"`)
	for _, line := range strings.Split(string(treeSitter), "\n") {
		if !strings.HasSuffix(line, "@function") {
			continue
		}
		for _, word := range literal.FindAllStringSubmatch(line, -1) {
			if !host[word[1]] {
				t.Errorf("highlights.scm marks %q @function but it is not a host word", word[1])
			}
		}
	}
}

// zedConfigPatterns reads the increase/decrease indent patterns out of the
// Zed extension's TOML. The values are TOML basic strings, whose escape set
// matches Go's for these patterns, so strconv.Unquote decodes them.
func zedConfigPatterns(t *testing.T) (increase, decrease string) {
	t.Helper()
	source, err := os.ReadFile(editorFiles.zedConfig)
	if err != nil {
		t.Fatal(err)
	}
	pattern := func(name string) string {
		t.Helper()
		match := regexp.MustCompile(`(?m)^` + name + ` = "((?:[^"\\\\]|\\\\.)*)"$`).FindSubmatch(source)
		if match == nil {
			t.Fatalf("no %s entry in editors/zed/languages/zhex/config.toml", name)
		}
		value, err := strconv.Unquote(`"` + string(match[1]) + `"`)
		if err != nil {
			t.Fatalf("%s in editors/zed/languages/zhex/config.toml is not a valid string: %v", name, err)
		}
		return value
	}
	return pattern("increase_indent_pattern"), pattern("decrease_indent_pattern")
}

// vscodeIndentationRules reads the VS Code extension's indentation rules.
func vscodeIndentationRules(t *testing.T) (increase, decrease string) {
	t.Helper()
	raw, err := os.ReadFile(editorFiles.vscodeConfig)
	if err != nil {
		t.Fatal(err)
	}
	var configuration struct {
		IndentationRules struct {
			IncreaseIndentPattern string `json:"increaseIndentPattern"`
			DecreaseIndentPattern string `json:"decreaseIndentPattern"`
		} `json:"indentationRules"`
	}
	if err := json.Unmarshal(raw, &configuration); err != nil {
		t.Fatal(err)
	}
	rules := configuration.IndentationRules
	if rules.IncreaseIndentPattern == "" || rules.DecreaseIndentPattern == "" {
		t.Fatal("missing indentationRules in editors/vscode/language-configuration.json")
	}
	return rules.IncreaseIndentPattern, rules.DecreaseIndentPattern
}

// indentRuleCases are representative line shapes and whether each editor's
// auto-indent patterns should fire on them. A line can match both rules (an
// `else` header outdents itself and indents its body).
var indentRuleCases = []struct {
	line               string
	increase, decrease bool
}{
	// Block headers indent their bodies, at line start and under leading
	// indentation (headers nest inside word bodies), or as the whole
	// right-hand side of a binding.
	{"word square(n: Int) -> Int", true, false},
	{"if ready", true, false},
	{"    if ready", true, false},
	{"elif score > 50", true, true},
	{"    elif score > 50", true, true},
	{"else", true, true},
	{"    else", true, true},
	{"match status", true, false},
	{"    match status", true, false},
	{"case Status.Ready", true, true},
	{"    case Status.Ready", true, true},
	{"while steps < 2", true, false},
	{"    while steps < 2", true, false},
	{"for item in range(0, 2)", true, false},
	{"    for item in list", true, false},
	{"flow 4", true, false},
	// A one-line flow is complete on its line; it opens no block.
	{"4 |> square", false, false},
	{"\"zhex\" |> text.upper |> print", false, false},
	{"let n = [4] |> list.append 4 |> list.length", false, false},
	// A `|>` step line inside a flow block — a leading pipe or pipes between
	// steps, every segment an ordinary step — is a complete line too: it
	// opens no block and is no closer, at top level or under indentation.
	{"|> double", false, false},
	{"    |> text.length", false, false},
	{"    double |> print", false, false},
	{"with text", true, false},
	{"    with text", true, false},
	{"let result = if score > 90", true, false},
	{"let result = match status", true, false},
	{"let shout = flow \"zhex\"", true, false},
	{"collect", true, false},
	{"    collect", true, false},
	{"let xs = collect", true, false},
	{"    let xs = collect", true, false},
	{"type Customer = record", true, false},
	{"type Status = choice", true, false},
	{"type Opt<T> = choice", true, false},
	// A postfix catch ending the line (with or without its error binding, at
	// any indentation) opens the indented block handler; the one-line
	// fallback ends in the value and does not.
	{"text.to-int(s) catch", true, false},
	{"    text.to-int(s) catch", true, false},
	{"let n = text.to-int(s) catch problem", true, false},
	{"    let n = text.to-int(s) catch problem", true, false},
	{"text.to-int(\"x\") catch 0", false, false},
	{"print(text.length(s)) catch", true, false},
	// A `catch` inside a comment is not a postfix catch: the catch
	// alternative cannot cross a `#`, so comment text never indents.
	{"print(value) # catch", false, false},
	{"    print(value) # catch", false, false},
	{"# catch", false, false},
	{"# catch problem", false, false},
	// Lines ending with an open delimiter continue inside it, trailing
	// comment included, at any indentation.
	{"let settings = json.decode(", true, false},
	{"let grid = [", true, false},
	{"    let grid = [", true, false},
	{"let scores: Map<String, Int> = {", true, false},
	{"let grid = [ # comment", true, false},
	// Statements, calls, keyword-prefixed names, and aliases must not match.
	{"print(value)", false, false},
	{"    print(value)", false, false},
	{"let value = text.reverse(s)", false, false},
	{"scores[\"Grace\"] = 11", false, false},
	{"if-ready()", false, false},
	{"match-x()", false, false},
	{"case-x()", false, false},
	{"    case-x()", false, false},
	{"type Names = List<String>", false, false},
	{"", false, false},
	// Closers of multiline delimiters outdent, trailing comment included.
	{"]", false, true},
	{"    )", false, true},
	{"} # end of map", false, true},
}

// TestIndentationRulesMirrorZedAndVSCode pins the Zed extension's config.toml
// patterns to the VS Code extension's language-configuration.json: the two
// files must carry the same patterns, and those patterns must agree with the
// language's real line shapes (docs/editors.md claims the rules mirror each
// other). Go's regexp compiles the shared RE2 subset the JavaScript and Rust
// engines behind both editors accept for these patterns, and every case is
// evaluated line by line, as both editors evaluate them.
func TestIndentationRulesMirrorZedAndVSCode(t *testing.T) {
	zedIncrease, zedDecrease := zedConfigPatterns(t)
	vscodeIncrease, vscodeDecrease := vscodeIndentationRules(t)
	if zedIncrease != vscodeIncrease {
		t.Errorf("Zed increase_indent_pattern and VS Code increaseIndentPattern differ:\nZed:   %s\nVS Code: %s", zedIncrease, vscodeIncrease)
	}
	if zedDecrease != vscodeDecrease {
		t.Errorf("Zed decrease_indent_pattern and VS Code decreaseIndentPattern differ:\nZed:   %s\nVS Code: %s", zedDecrease, vscodeDecrease)
	}
	increase, err := regexp.Compile(vscodeIncrease)
	if err != nil {
		t.Fatalf("increaseIndentPattern does not compile: %v", err)
	}
	decrease, err := regexp.Compile(vscodeDecrease)
	if err != nil {
		t.Fatalf("decreaseIndentPattern does not compile: %v", err)
	}
	for _, test := range indentRuleCases {
		if got := increase.MatchString(test.line); got != test.increase {
			t.Errorf("increase rule on %q: want %v, got %v", test.line, test.increase, got)
		}
		if got := decrease.MatchString(test.line); got != test.decrease {
			t.Errorf("decrease rule on %q: want %v, got %v", test.line, test.decrease, got)
		}
	}
}

// checkerTypeNames is every built-in type a program can write: the parser's
// predeclared names and the unparameterized types the checker resolves.
func checkerTypeNames() []string {
	var names []string
	for name := range builtinTypeNames {
		names = append(names, name)
	}
	for _, typ := range builtinScalarTypes {
		if !builtinTypeNames[string(typ)] {
			names = append(names, string(typ))
		}
	}
	sort.Strings(names)
	return names
}

// TestPlanCountsTheBuiltInWords fails when the inventory's number is not the
// number of words there are.
func TestPlanCountsTheBuiltInWords(t *testing.T) {
	path := filepath.Join("..", "..", "docs", "standard-library-plan.md")
	source, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if want := "registers **" + strconv.Itoa(len(hostWords)) + " names**"; !strings.Contains(string(source), want) {
		t.Errorf("%s does not say that hostWords %s", path, want)
	}
}

// TestDocumentLinksLeadSomewhere fails when a repository document links to a
// file that is gone.
func TestDocumentLinksLeadSomewhere(t *testing.T) {
	root := filepath.Join("..", "..")
	paths, err := filepath.Glob(filepath.Join(root, "docs", "*.md"))
	if err != nil || len(paths) == 0 {
		t.Fatalf("no documents: %v", err)
	}
	for _, name := range []string{"README.md", "AGENTS.md", "CONTRIBUTING.md", "ROADMAP.md"} {
		paths = append(paths, filepath.Join(root, name))
	}
	link := regexp.MustCompile(`\]\(([A-Za-z0-9_./-]+/[A-Za-z0-9_./-]+|[A-Za-z0-9_-]+\.md)(#[^)]*)?\)`)
	for _, path := range paths {
		source, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		for _, found := range link.FindAllStringSubmatch(string(source), -1) {
			if _, err := os.Stat(filepath.Join(filepath.Dir(path), found[1])); err != nil {
				t.Errorf("%s links to %s, which is not there", path, found[1])
			}
		}
	}
}

// TestEditorTypesCoverCheckerTypes fails when an editor's built-in type list
// misses a type. The tree-sitter and Zed queries highlight types by syntax
// node, so they carry no list to compare.
func TestEditorTypesCoverCheckerTypes(t *testing.T) {
	for _, surface := range []struct{ path, pattern string }{
		{editorFiles.vim, `(?m)^syntax keyword zhexType (.*)$`},
		{editorFiles.vscode, `"match": "\(\?<!\[A-Za-z0-9_\.-\]\)\(\?:(Int\|[A-Za-z|]+)\)`},
	} {
		source, err := os.ReadFile(surface.path)
		if err != nil {
			t.Fatal(err)
		}
		list := regexp.MustCompile(surface.pattern).FindSubmatch(source)
		if list == nil {
			t.Fatalf("no built-in type list in %s", surface.path)
		}
		listed := strings.FieldsFunc(string(list[1]), func(r rune) bool { return r == ' ' || r == '|' })
		for _, name := range checkerTypeNames() {
			if !slices.Contains(listed, name) {
				t.Errorf("%s: built-in type %s is missing", surface.path, name)
			}
		}
	}
}
