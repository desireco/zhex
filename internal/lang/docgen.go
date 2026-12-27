package lang

import (
	"fmt"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// DocGap is a public word or const with no ## doc block. Gaps are advisory
// report lines for `zhex doc`, never failures.
type DocGap struct {
	Kind string // "word" or "const"
	Name string
}

// DocMarkdown renders a file's public words and consts as Markdown: qualified
// signatures with effective parameter, return, and Result types as words
// reports them, each followed by its ## doc, with ## > doctest examples shown
// as fenced transcripts inside the owning word's section. Private (_-prefixed)
// declarations are omitted. Undocumented public declarations are returned as
// gaps rather than errors.
func DocMarkdown(file, source string, resolve func(string) (ModuleSource, bool)) (string, []DocGap, error) {
	p, err := CompileModules(file, source, resolve)
	if err != nil {
		return "", nil, err
	}
	module := strings.TrimSuffix(filepath.Base(file), ".zhex")
	records := programRecords(p)
	type decl struct {
		line      int
		kind      string
		word      *word
		constDecl *constDecl
	}
	var decls []decl
	for _, w := range p.words {
		if strings.HasPrefix(w.name, "_") {
			continue
		}
		decls = append(decls, decl{line: w.pos.line, kind: "word", word: w})
	}
	for _, c := range p.consts {
		if strings.HasPrefix(c.name, "_") {
			continue
		}
		decls = append(decls, decl{line: c.pos.line, kind: "const", constDecl: c})
	}
	sort.SliceStable(decls, func(i, j int) bool { return decls[i].line < decls[j].line })

	var b strings.Builder
	fmt.Fprintf(&b, "# %s\n", module)
	var gaps []DocGap
	for _, d := range decls {
		switch d.kind {
		case "word":
			w := d.word
			fmt.Fprintf(&b, "\n## `%s`\n", formatDocWordSignature(module, w))
			if w.doc == "" {
				gaps = append(gaps, DocGap{Kind: "word", Name: w.name})
				continue
			}
			if body := renderWordDoc(w.doc); body != "" {
				b.WriteString("\n")
				b.WriteString(body)
			}
		case "const":
			c := d.constDecl
			fmt.Fprintf(&b, "\n## `%s`\n", formatDocConstSignature(module, c, records))
			if c.doc == "" {
				gaps = append(gaps, DocGap{Kind: "const", Name: c.name})
				continue
			}
			if body := strings.Trim(c.doc, "\n"); body != "" {
				b.WriteString("\n")
				b.WriteString(body)
				b.WriteString("\n")
			}
		}
	}
	return b.String(), gaps, nil
}

func formatDocWordSignature(module string, w *word) string {
	name := w.name
	if module != "" {
		name = module + "." + w.name
	}
	params := make([]string, len(w.params))
	for i, param := range w.params {
		params[i] = fmt.Sprintf("%s: %s", param.name, param.typ)
		if param.defaultExpr != nil {
			params[i] += " = ..."
		}
	}
	return fmt.Sprintf("%s(%s) -> %s", name, strings.Join(params, ", "), w.result)
}

func formatDocConstSignature(module string, c *constDecl, records map[string]*recordType) string {
	name := c.name
	if module != "" {
		name = module + "." + c.name
	}
	typ := constDisplayType(c)
	sig := "const " + name
	if typ != "" {
		sig += ": " + string(typ)
		valStr := formatValue(c.val, typ)
		if c.val.record != nil || c.val.choice != nil || isCollectionValue(c.val) {
			valStr = renderCheckValue(c.val, typ, records, checkMaxValueChars)
		} else if typ == stringType {
			valStr = strconv.Quote(valStr)
		}
		if valStr != "" && c.val.function == nil {
			sig += " = " + valStr
		}
	}
	return sig
}

// renderWordDoc renders a word's doc lines as Markdown: prose stays prose,
// and each ## > doctest (its input and expected output lines) becomes a
// fenced text transcript. The fence grows past the longest backtick run in
// the block so expected Markdown output containing fences stays intact.
func renderWordDoc(doc string) string {
	lines := strings.Split(doc, "\n")
	var b strings.Builder
	var prose []string
	flushProse := func() {
		for len(prose) > 0 && prose[0] == "" {
			prose = prose[1:]
		}
		for len(prose) > 0 && prose[len(prose)-1] == "" {
			prose = prose[:len(prose)-1]
		}
		if len(prose) == 0 {
			return
		}
		if b.Len() > 0 {
			b.WriteString("\n")
		}
		b.WriteString(strings.Join(prose, "\n"))
		b.WriteString("\n")
		prose = nil
	}
	for i := 0; i < len(lines); i++ {
		if !strings.HasPrefix(lines[i], doctestPrefix) {
			prose = append(prose, lines[i])
			continue
		}
		flushProse()
		block := []string{lines[i]}
		j := i + 1
		for j < len(lines) && lines[j] != "" && !strings.HasPrefix(lines[j], doctestPrefix) {
			block = append(block, lines[j])
			j++
		}
		fence := strings.Repeat("`", max(3, longestBacktickRun(block)+1))
		if b.Len() > 0 {
			b.WriteString("\n")
		}
		b.WriteString(fence + "text\n")
		for _, line := range block {
			b.WriteString(line + "\n")
		}
		b.WriteString(fence + "\n")
		i = j - 1
	}
	flushProse()
	return b.String()
}

func longestBacktickRun(lines []string) int {
	longest := 0
	for _, line := range lines {
		run := 0
		for _, r := range line {
			if r == '`' {
				run++
				if run > longest {
					longest = run
				}
			} else {
				run = 0
			}
		}
	}
	return longest
}
