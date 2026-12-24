package lang

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// TestEditorTreeSitterLineBreaks compares the tree-sitter grammar with the
// parser. It breaks every tracked Zhex file between all the tokens inside
// brackets, with blank lines, with comment lines, and with CRLF and no final
// newline, and requires the
// grammar to read every variant the parser accepts. It needs the tree-sitter CLI
// and a C compiler; ZHEX_TREE_SITTER names another command for the CLI.
func TestEditorTreeSitterLineBreaks(t *testing.T) {
	cli := strings.Fields(os.Getenv("ZHEX_TREE_SITTER"))
	if len(cli) == 0 {
		path, err := exec.LookPath("tree-sitter")
		if err != nil {
			t.Skip("tree-sitter is not on PATH")
		}
		cli = []string{path}
	}
	root := filepath.Join("..", "..")
	listed, err := exec.Command("git", "-C", root, "ls-files", "*.zhex").Output()
	if err != nil {
		t.Skipf("git ls-files: %v", err)
	}
	dir := t.TempDir()
	var variants []string
	for _, name := range strings.Fields(string(listed)) {
		source, err := os.ReadFile(filepath.Join(root, name))
		if err != nil {
			t.Fatal(err)
		}
		blank, _ := breakInsideBrackets(name, string(source), "\n\n")
		commented, _ := breakInsideBrackets(name, string(source), " # c\n# c\n")
		crlf := strings.ReplaceAll(strings.TrimRight(blank, "\r\n"), "\n", "\r\n")
		for _, broken := range []string{blank, commented, crlf} {
			if broken == "" {
				continue
			}
			if _, err := parse(name, broken); err != nil {
				continue
			}
			path := filepath.Join(dir, strconv.Itoa(len(variants))+"-"+filepath.Base(name))
			if err := os.WriteFile(path, []byte(broken), 0o644); err != nil {
				t.Fatal(err)
			}
			variants = append(variants, path)
		}
	}
	if len(variants) == 0 {
		t.Fatal("no variant to compare")
	}
	run := func(args ...string) {
		t.Helper()
		args = append(slices.Clone(cli[1:]), args...)
		if out, err := exec.Command(cli[0], args...).CombinedOutput(); err != nil {
			t.Fatalf("tree-sitter %s: %v\n%s", args[0], err, out)
		}
	}
	library := filepath.Join(dir, "zhex.so")
	grammar, err := filepath.Abs(filepath.Join(root, "editors", "tree-sitter-zhex"))
	if err != nil {
		t.Fatal(err)
	}
	run("build", "-o", library, grammar)
	paths := filepath.Join(dir, "paths")
	if err := os.WriteFile(paths, []byte(strings.Join(variants, "\n")), 0o644); err != nil {
		t.Fatal(err)
	}
	// A parse with an ERROR or MISSING node exits nonzero and names the file.
	run("parse", "--lib-path", library, "--lang-name", "zhex", "--quiet", "--paths", paths)
	t.Logf("%d variants parsed", len(variants))
}

// breakInsideBrackets puts breaks before every token that has a bracket open
// around it. It reports false, and no text, for a file that does not lex or has
// no such token.
func breakInsideBrackets(name, source, breaks string) (string, bool) {
	tokens, err := lex(name, source)
	if err != nil {
		return "", false
	}
	lines := strings.Split(source, "\n")
	var at []position
	depth := 0
	for _, tok := range tokens {
		if depth > 0 {
			at = append(at, tok.pos)
		}
		switch tok.kind {
		case "(", "[", "{":
			depth++
		case ")", "]", "}":
			depth--
		}
	}
	// Last first, so that the earlier columns still hold.
	for _, pos := range slices.Backward(at) {
		line := []rune(lines[pos.line-1])
		lines[pos.line-1] = string(line[:pos.column-1]) + breaks + string(line[pos.column-1:])
	}
	if len(at) == 0 {
		return "", false
	}
	return strings.Join(lines, "\n"), true
}
