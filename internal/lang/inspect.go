package lang

import (
	"errors"
	"fmt"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"
)

// DiagnosticInfo is the structured diagnostic metadata surfaced to IDE and
// tooling integrations (such as zhex lsp).
type DiagnosticInfo struct {
	Code            string
	Severity        string
	File            string
	Line            int
	Column          int
	SpanStartColumn int
	SpanEndColumn   int
	Message         string
	Hint            string
	URL             string
}

// UnwrapDiagnostic extracts structured diagnostic metadata from an error
// returned by this package. ok is false when err is not a language diagnostic.
func UnwrapDiagnostic(err error) (DiagnosticInfo, bool) {
	var d *diagnostic
	if !errors.As(err, &d) {
		return DiagnosticInfo{}, false
	}
	spanStart, spanEnd := 0, 0
	if d.spanStart.line == d.spanEnd.line && d.spanEnd.column > d.spanStart.column {
		spanStart, spanEnd = d.spanStart.column, d.spanEnd.column
	}
	return DiagnosticInfo{
		Code:            string(d.code),
		Severity:        d.severity,
		File:            d.pos.file,
		Line:            d.pos.line,
		Column:          d.pos.column,
		SpanStartColumn: spanStart,
		SpanEndColumn:   spanEnd,
		Message:         d.message,
		Hint:            d.hint,
		URL:             d.code.DocsURL(),
	}, true
}

// Warnings returns the file's own unread-name warnings as structured
// diagnostics: empty when the file did not check, and never carrying a
// module's warnings — a module is warned when it is checked itself.
func (f *FileInfo) Warnings() []DiagnosticInfo {
	if f == nil || !f.checked || f.program == nil {
		return nil
	}
	var out []DiagnosticInfo
	for _, warning := range UnreadWarnings(f.program) {
		info, ok := UnwrapDiagnostic(warning)
		if !ok {
			continue
		}
		if info.File != "" && filepath.Clean(info.File) != filepath.Clean(f.entryPath) {
			continue
		}
		out = append(out, info)
	}
	return out
}

// HostWords returns a sorted copy of all built-in host word names.
func HostWords() []string {
	out := append([]string(nil), hostWords...)
	sort.Strings(out)
	return out
}

var reservedKeywords = []string{
	"and", "break", "case", "catch", "choice", "collect", "const", "continue", "defer", "elif", "else", "false",
	"flow", "for", "if", "in", "let", "match", "not", "or", "pass",
	"record", "return", "then", "true", "try", "type", "use", "var", "while",
	"with", "word",
}

// Keywords returns a sorted list of all reserved Zhex keywords.
func Keywords() []string {
	out := append([]string(nil), reservedKeywords...)
	sort.Strings(out)
	return out
}

// SymbolInfo describes a top-level declaration (or member child) in a file.
// All line and column coordinates are 1-based.
type SymbolInfo struct {
	Name          string
	Kind          string // "function", "constant", "struct", "enum", "type", "field", "enum-member"
	Detail        string
	Doc           string
	StartLine     int
	StartColumn   int
	EndLine       int
	EndColumn     int
	SelectionLine int
	SelectionCol  int
	SelectionEnd  int
	Children      []SymbolInfo
}

// LocationInfo identifies a declaration site with 1-based line and column.
type LocationInfo struct {
	File   string
	Line   int
	Column int
	EndCol int
}

// HoverInfo holds markdown hover documentation and an optional 1-based span.
type HoverInfo struct {
	Contents    string
	StartLine   int
	StartColumn int
	EndLine     int
	EndColumn   int
}

// CompletionItemInfo describes one completion candidate.
type CompletionItemInfo struct {
	Label  string
	Kind   string // "function", "constant", "struct", "enum", "type", "module", "keyword", "variable", "field"
	Detail string
	Doc    string
}

// FileInfo holds the checked (or fallback parsed) view of a single Zhex entry
// file for editor queries: symbols, hover, go-to-definition, and completions.
type FileInfo struct {
	entryPath   string
	entrySource string
	lines       []string
	program     *Program
	checked     bool
	resolve     func(string) (ModuleSource, bool)
}

// Inspect compiles entryPath/entrySource with resolve to produce a FileInfo.
// When compilation fails (for example due to a type error), Inspect still
// returns a non-nil FileInfo populated from parse(entryPath, entrySource) if
// parsing succeeds — or a source-only FileInfo if parsing also fails — alongside
// the compile error, so document symbols and completions remain usable.
func Inspect(entryPath, entrySource string, resolve func(string) (ModuleSource, bool)) (*FileInfo, error) {
	lines := splitSourceLines(entrySource)
	parsed, parseErr := parse(entryPath, entrySource)
	if parseErr != nil {
		return &FileInfo{
			entryPath:   entryPath,
			entrySource: entrySource,
			lines:       lines,
			program:     nil,
			checked:     false,
			resolve:     resolve,
		}, annotateSource(parseErr, map[string]string{entryPath: entrySource})
	}
	prog, err := compileParsed(entryPath, entrySource, parsed, resolve)
	if err == nil {
		return &FileInfo{
			entryPath:   entryPath,
			entrySource: entrySource,
			lines:       lines,
			program:     prog,
			checked:     true,
			resolve:     resolve,
		}, nil
	}
	return &FileInfo{
		entryPath:   entryPath,
		entrySource: entrySource,
		lines:       lines,
		program:     parsed,
		checked:     false,
		resolve:     resolve,
	}, err
}

func splitSourceLines(source string) []string {
	raw := strings.Split(source, "\n")
	for i, line := range raw {
		raw[i] = strings.TrimSuffix(line, "\r")
	}
	return raw
}

func (f *FileInfo) lineEndCol(line int) int {
	if line < 1 || line > len(f.lines) {
		return 1
	}
	return utf8.RuneCountInString(f.lines[line-1]) + 1
}

// Symbols returns top-level word, const, and type declarations in entryPath.
func (f *FileInfo) Symbols() []SymbolInfo {
	if f == nil || f.program == nil {
		return nil
	}
	var out []SymbolInfo
	for _, w := range f.program.words {
		if w.field != "" {
			continue
		}
		endLine := f.declEndLine(w.pos.line, w.doc, w.source)
		nameEnd := w.pos.column + utf8.RuneCountInString(w.name)
		out = append(out, SymbolInfo{
			Name:          w.name,
			Kind:          "function",
			Detail:        formatWordDetail(w),
			Doc:           w.doc,
			StartLine:     w.pos.line,
			StartColumn:   1,
			EndLine:       endLine,
			EndColumn:     f.lineEndCol(endLine),
			SelectionLine: w.pos.line,
			SelectionCol:  w.pos.column,
			SelectionEnd:  nameEnd,
		})
	}
	for _, c := range f.program.consts {
		endLine := c.end.line
		endCol := c.end.column
		if endLine < c.pos.line {
			endLine = c.pos.line
			endCol = f.lineEndCol(endLine)
		}
		nameEnd := c.pos.column + utf8.RuneCountInString(c.name)
		out = append(out, SymbolInfo{
			Name:          c.name,
			Kind:          "constant",
			Detail:        string(constDisplayType(c)),
			Doc:           c.doc,
			StartLine:     c.pos.line,
			StartColumn:   1,
			EndLine:       endLine,
			EndColumn:     endCol,
			SelectionLine: c.pos.line,
			SelectionCol:  c.pos.column,
			SelectionEnd:  nameEnd,
		})
	}
	for _, r := range f.program.records {
		if r.builtin {
			continue
		}
		endLine := f.declEndLine(r.pos.line, "", r.source)
		nameEnd := r.pos.column + utf8.RuneCountInString(r.name)
		sym := SymbolInfo{
			Name:          r.name,
			StartLine:     r.pos.line,
			StartColumn:   1,
			EndLine:       endLine,
			EndColumn:     f.lineEndCol(endLine),
			SelectionLine: r.pos.line,
			SelectionCol:  r.pos.column,
			SelectionEnd:  nameEnd,
		}
		switch {
		case r.alias:
			sym.Kind = "type"
			target := r.aliasSource
			if target == "" {
				target = r.aliasTarget
			}
			sym.Detail = "alias " + string(target)
		case r.choice:
			sym.Kind = "enum"
			if r.typeParam != "" {
				sym.Detail = fmt.Sprintf("choice<%s>", r.typeParam)
			} else {
				sym.Detail = "choice"
			}
			for _, v := range r.variants {
				vEnd := v.pos.column + utf8.RuneCountInString(v.name)
				sym.Children = append(sym.Children, SymbolInfo{
					Name:          v.name,
					Kind:          "enum-member",
					Detail:        formatVariantFields(v.fields),
					StartLine:     v.pos.line,
					StartColumn:   v.pos.column,
					EndLine:       v.pos.line,
					EndColumn:     f.lineEndCol(v.pos.line),
					SelectionLine: v.pos.line,
					SelectionCol:  v.pos.column,
					SelectionEnd:  vEnd,
				})
			}
		default:
			sym.Kind = "struct"
			sym.Detail = "record"
			for _, field := range r.fields {
				fEnd := field.pos.column + utf8.RuneCountInString(field.name)
				sym.Children = append(sym.Children, SymbolInfo{
					Name:          field.name,
					Kind:          "field",
					Detail:        string(field.typ),
					StartLine:     field.pos.line,
					StartColumn:   field.pos.column,
					EndLine:       field.pos.line,
					EndColumn:     f.lineEndCol(field.pos.line),
					SelectionLine: field.pos.line,
					SelectionCol:  field.pos.column,
					SelectionEnd:  fEnd,
				})
			}
		}
		out = append(out, sym)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].StartLine != out[j].StartLine {
			return out[i].StartLine < out[j].StartLine
		}
		return out[i].StartColumn < out[j].StartColumn
	})
	return out
}

func (f *FileInfo) declEndLine(declLine int, doc, source string) int {
	if source == "" {
		return declLine
	}
	docLines := 0
	if doc != "" {
		docLines = strings.Count(doc, "\n") + 1
	}
	sliceStart := declLine - docLines
	if sliceStart < 1 {
		sliceStart = declLine
	}
	trimmed := strings.TrimSuffix(source, "\n")
	totalLines := strings.Count(trimmed, "\n") + 1
	endLine := sliceStart + totalLines - 1
	if endLine < declLine {
		return declLine
	}
	if endLine > len(f.lines) {
		return len(f.lines)
	}
	return endLine
}

// HoverAt resolves the symbol, binding, or expression at 1-based (line, col)
// and returns markdown hover documentation.
func (f *FileInfo) HoverAt(line, col int) (HoverInfo, bool) {
	if f == nil || line < 1 || col < 1 {
		return HoverInfo{}, false
	}
	if f.program != nil {
		// 1. Check declarations directly.
		for _, u := range f.program.uses {
			if u.pos.line == line && col >= u.pos.column && col < u.end.column {
				content := fmt.Sprintf("```zhex\nuse %s\n```", u.key())
				if path, ok := f.modulePath(u); ok && path != "" {
					content += "\n\nModule file: `" + path + "`"
				}
				return HoverInfo{
					Contents:    content,
					StartLine:   u.pos.line,
					StartColumn: u.pos.column,
					EndLine:     u.end.line,
					EndColumn:   u.end.column,
				}, true
			}
		}
		for _, w := range f.program.words {
			if w.field != "" {
				if hitName(w.pos, w.field, line, col) && len(w.params) == 1 {
					return HoverInfo{
						Contents:    fmt.Sprintf("```zhex\n%s: %s\n```", w.field, functionType([]valueType{w.params[0].typ}, w.result)),
						StartLine:   w.pos.line,
						StartColumn: w.pos.column,
						EndLine:     w.pos.line,
						EndColumn:   w.pos.column + utf8.RuneCountInString(w.field),
					}, true
				}
				continue
			}
			if hitName(w.pos, w.name, line, col) {
				return HoverInfo{
					Contents:    f.wordHover(w),
					StartLine:   w.pos.line,
					StartColumn: w.pos.column,
					EndLine:     w.pos.line,
					EndColumn:   w.pos.column + utf8.RuneCountInString(w.name),
				}, true
			}
			for _, p := range w.params {
				if hitName(p.pos, p.name, line, col) {
					typ := p.typ
					if typ == "" {
						typ = "unknown"
					}
					return HoverInfo{
						Contents:    fmt.Sprintf("```zhex\n%s: %s\n```", p.name, typ),
						StartLine:   p.pos.line,
						StartColumn: p.pos.column,
						EndLine:     p.pos.line,
						EndColumn:   p.pos.column + utf8.RuneCountInString(p.name),
					}, true
				}
				if p.defaultExpr != nil {
					if info, ok := f.hoverInExpr(p.defaultExpr, line, col); ok {
						return info, true
					}
				}
			}
			if info, ok := f.hoverInStmts(w.body, line, col); ok {
				return info, true
			}
		}
		for _, c := range f.program.consts {
			if hitName(c.pos, c.name, line, col) {
				return HoverInfo{
					Contents:    formatConstHover(c, f.checked, f.constHoverRecords()),
					StartLine:   c.pos.line,
					StartColumn: c.pos.column,
					EndLine:     c.pos.line,
					EndColumn:   c.pos.column + utf8.RuneCountInString(c.name),
				}, true
			}
			if c.expr != nil {
				if info, ok := f.hoverInExpr(c.expr, line, col); ok {
					return info, true
				}
			}
		}
		for _, r := range f.program.records {
			if r.builtin {
				continue
			}
			if hitName(r.pos, r.name, line, col) {
				return HoverInfo{
					Contents:    formatRecordHover(r),
					StartLine:   r.pos.line,
					StartColumn: r.pos.column,
					EndLine:     r.pos.line,
					EndColumn:   r.pos.column + utf8.RuneCountInString(r.name),
				}, true
			}
			for _, field := range r.fields {
				if hitName(field.pos, field.name, line, col) {
					return HoverInfo{
						Contents:    fmt.Sprintf("```zhex\n%s: %s\n```", field.name, field.typ),
						StartLine:   field.pos.line,
						StartColumn: field.pos.column,
						EndLine:     field.pos.line,
						EndColumn:   field.pos.column + utf8.RuneCountInString(field.name),
					}, true
				}
				if field.defaultExpr != nil {
					if info, ok := f.hoverInExpr(field.defaultExpr, line, col); ok {
						return info, true
					}
				}
			}
			for _, v := range r.variants {
				if hitName(v.pos, v.name, line, col) {
					sig := v.name
					if len(v.fields) > 0 {
						sig += "(" + formatVariantFields(v.fields) + ")"
					}
					return HoverInfo{
						Contents:    fmt.Sprintf("```zhex\n%s.%s\n```", r.name, sig),
						StartLine:   v.pos.line,
						StartColumn: v.pos.column,
						EndLine:     v.pos.line,
						EndColumn:   v.pos.column + utf8.RuneCountInString(v.name),
					}, true
				}
			}
		}
		if info, ok := f.hoverInStmts(f.program.body, line, col); ok {
			return info, true
		}
	}

	// Fallback: resolve identifier under cursor (covers type annotations and unchecked files).
	ident, startCol, endCol := f.identAt(line, col)
	if ident == "" {
		return HoverInfo{}, false
	}
	if content, ok := f.hoverByIdent(ident); ok {
		return HoverInfo{
			Contents:    content,
			StartLine:   line,
			StartColumn: startCol,
			EndLine:     line,
			EndColumn:   endCol,
		}, true
	}
	return HoverInfo{}, false
}

func (f *FileInfo) hoverInStmts(stmts []*statement, line, col int) (HoverInfo, bool) {
	for _, s := range stmts {
		if info, ok := f.hoverInStmt(s, line, col); ok {
			return info, true
		}
	}
	return HoverInfo{}, false
}

func (f *FileInfo) hoverInStmt(s *statement, line, col int) (HoverInfo, bool) {
	if s == nil {
		return HoverInfo{}, false
	}
	if s.kind == "let-pattern" {
		for i := range s.pattern {
			entry := &s.pattern[i]
			if entry.binding == nil {
				continue
			}
			if entry.bindingPos.line == line {
				if start, end, ok := f.findNameOnLine(line, entry.bindingPos.column, entry.name); ok && col >= start && col < end {
					return HoverInfo{
						Contents:    formatBindingHover(entry.binding),
						StartLine:   line,
						StartColumn: start,
						EndLine:     line,
						EndColumn:   end,
					}, true
				}
			}
			if entry.fieldPos.line == line && entry.name != entry.field {
				if start, end, ok := f.findNameOnLine(line, entry.fieldPos.column, entry.field); ok && col >= start && col < end {
					return HoverInfo{
						Contents:    fmt.Sprintf("```zhex\n%s: %s\n```", entry.field, entry.binding.typ),
						StartLine:   line,
						StartColumn: start,
						EndLine:     line,
						EndColumn:   end,
					}, true
				}
			}
		}
	}
	// Check binding name on let/var/assign/for statements.
	if s.binding != nil && s.pos.line == line && s.name != "" {
		if start, end, ok := f.findNameOnLine(line, s.pos.column, s.name); ok && col >= start && col < end {
			return HoverInfo{
				Contents:    formatBindingHover(s.binding),
				StartLine:   line,
				StartColumn: start,
				EndLine:     line,
				EndColumn:   end,
			}, true
		}
	}
	if s.secondBinding != nil && s.pos.line == line && s.secondName != "" {
		if start, end, ok := f.findNameOnLine(line, s.pos.column, s.secondName); ok && col >= start && col < end {
			return HoverInfo{
				Contents:    formatBindingHover(s.secondBinding),
				StartLine:   line,
				StartColumn: start,
				EndLine:     line,
				EndColumn:   end,
			}, true
		}
	}
	if s.expr != nil {
		if info, ok := f.hoverInExpr(s.expr, line, col); ok {
			return info, true
		}
	}
	if s.end != nil {
		if info, ok := f.hoverInExpr(s.end, line, col); ok {
			return info, true
		}
	}
	if s.step != nil {
		if info, ok := f.hoverInExpr(s.step, line, col); ok {
			return info, true
		}
	}
	for _, step := range s.steps {
		if info, ok := f.hoverInExpr(step, line, col); ok {
			return info, true
		}
	}
	if info, ok := f.hoverInStmts(s.body, line, col); ok {
		return info, true
	}
	if info, ok := f.hoverInStmts(s.otherwise, line, col); ok {
		return info, true
	}
	return HoverInfo{}, false
}

func (f *FileInfo) hoverNamedArg(x *expression, line, col int) (HoverInfo, bool) {
	if x == nil || x.kind != "call" {
		return HoverInfo{}, false
	}
	for k, name := range x.sourceNames {
		if name == "" || k >= len(x.sourceNamePos) {
			continue
		}
		p := x.sourceNamePos[k]
		end := p.column + utf8.RuneCountInString(name)
		if p.line == line && col >= p.column && col < end {
			typ := valueType("")
			for _, param := range callParameters(x) {
				if param.name == name {
					typ = param.typ
					break
				}
			}
			if typ == "" {
				typ = "unknown"
			}
			return HoverInfo{
				Contents:    fmt.Sprintf("```zhex\n%s: %s\n```", name, typ),
				StartLine:   line,
				StartColumn: p.column,
				EndLine:     line,
				EndColumn:   end,
			}, true
		}
	}
	return HoverInfo{}, false
}

func (f *FileInfo) hoverInExpr(x *expression, line, col int) (HoverInfo, bool) {
	if x == nil {
		return HoverInfo{}, false
	}
	if info, ok := f.hoverNamedArg(x, line, col); ok {
		return info, true
	}
	if x.statement != nil {
		if info, ok := f.hoverInStmt(x.statement, line, col); ok {
			return info, true
		}
	}
	for _, arg := range x.args {
		if info, ok := f.hoverInExpr(arg, line, col); ok {
			return info, true
		}
	}
	if x.left != nil {
		if info, ok := f.hoverInExpr(x.left, line, col); ok {
			return info, true
		}
	}
	if x.right != nil {
		if info, ok := f.hoverInExpr(x.right, line, col); ok {
			return info, true
		}
	}
	for _, arm := range x.arms {
		for _, b := range arm.bindings {
			if b != nil && arm.pos.line == line {
				if start, end, ok := f.findNameOnLine(line, arm.pos.column, b.name); ok && col >= start && col < end {
					return HoverInfo{
						Contents:    formatBindingHover(b),
						StartLine:   line,
						StartColumn: start,
						EndLine:     line,
						EndColumn:   end,
					}, true
				}
			}
		}
		if info, ok := f.hoverInStmts(arm.body, line, col); ok {
			return info, true
		}
	}
	if len(x.handler) > 0 {
		if info, ok := f.hoverInStmts(x.handler, line, col); ok {
			return info, true
		}
	}
	if info, ok := f.hoverInCollectEntries(x.entries, line, col); ok {
		return info, true
	}

	switch x.kind {
	case "call":
		nameEnd := x.pos.column + utf8.RuneCountInString(x.text)
		// Under a with block, x.text may have been qualified (e.g. "list.append") while source had "append".
		if x.end.line == x.pos.line && x.end.column > x.pos.column && x.end.column < nameEnd {
			nameEnd = x.end.column
		}
		if x.pos.line == line && col >= x.pos.column && col < nameEnd {
			if content, ok := f.hoverForExpr(x); ok {
				return HoverInfo{
					Contents:    content,
					StartLine:   x.pos.line,
					StartColumn: x.pos.column,
					EndLine:     x.pos.line,
					EndColumn:   nameEnd,
				}, true
			}
		}
	case "inline-record":
		if posContains(x.pos, x.end, line, col) && x.typ != "" {
			return HoverInfo{
				Contents:    fmt.Sprintf("```zhex\n%s\n```", x.typ),
				StartLine:   x.pos.line,
				StartColumn: x.pos.column,
				EndLine:     x.end.line,
				EndColumn:   x.end.column,
			}, true
		}
	case "name":
		if posContains(x.pos, x.end, line, col) {
			if len(x.fields) > 0 && x.typ != "" {
				return HoverInfo{
					Contents:    fmt.Sprintf("```zhex\n%s: %s\n```", x.text, x.typ),
					StartLine:   x.pos.line,
					StartColumn: x.pos.column,
					EndLine:     x.end.line,
					EndColumn:   x.end.column,
				}, true
			}
			if content, ok := f.hoverForExpr(x); ok {
				return HoverInfo{
					Contents:    content,
					StartLine:   x.pos.line,
					StartColumn: x.pos.column,
					EndLine:     x.end.line,
					EndColumn:   x.end.column,
				}, true
			}
		}
	case "field":
		if posContains(x.pos, x.end, line, col) && x.typ != "" {
			return HoverInfo{
				Contents:    fmt.Sprintf("```zhex\n%s: %s\n```", x.text, x.typ),
				StartLine:   x.pos.line,
				StartColumn: x.pos.column,
				EndLine:     x.end.line,
				EndColumn:   x.end.column,
			}, true
		}
	}
	return HoverInfo{}, false
}

func (f *FileInfo) hoverForExpr(x *expression) (string, bool) {
	if x.word != nil && x.word.field != "" {
		params := make([]valueType, len(x.word.params))
		for i, param := range x.word.params {
			params[i] = param.typ
		}
		return fmt.Sprintf("```zhex\n%s: %s\n```", x.word.field, functionType(params, x.word.result)), true
	}
	if x.word != nil {
		return f.wordHover(x.word), true
	}
	if x.constDecl != nil {
		return formatConstHover(x.constDecl, f.checked, f.constHoverRecords()), true
	}
	// Reserved constructors (Option.None, Json.Text) hover like host words,
	// with the payload each variant declares.
	if x.record != nil && (x.record.builtin || x.record == builtinOption) {
		return formatBuiltinVariantHover(x), true
	}
	if x.record != nil && !x.record.builtin {
		return formatRecordHover(x.record), true
	}
	if x.binding != nil {
		return formatBindingHover(x.binding), true
	}
	if HostWord(x.text) {
		if x.typ != "" {
			return fmt.Sprintf("```zhex\n(built-in) %s -> %s\n```", x.text, x.typ), true
		}
		return fmt.Sprintf("```zhex\n(built-in) %s\n```", x.text), true
	}
	return "", false
}

func (f *FileInfo) hoverByIdent(ident string) (string, bool) {
	if modName, member, hasDot := strings.Cut(ident, "."); hasDot {
		if f.program != nil {
			if m := f.program.moduleNamed(modName); m != nil {
				if w := m.words[member]; w != nil {
					return f.wordHover(w), true
				}
				if c := m.consts[member]; c != nil {
					return formatConstHover(c, f.checked, f.constHoverRecords()), true
				}
				for _, r := range m.recordOrder {
					if r.name == member {
						return formatRecordHover(r), true
					}
				}
			}
		}
		// Fallback for unchecked files: parse the used module directly.
		if f.usesModule(modName) {
			if parsedMod := f.parseModule(modName); parsedMod != nil {
				for _, w := range parsedMod.words {
					if w.name == member {
						return formatWordHoverNamed(w, modName, ""), true
					}
				}
				for _, c := range parsedMod.consts {
					if c.name == member {
						previous := c.module
						c.module = modName
						content := formatConstHover(c, f.checked, f.constHoverRecords())
						c.module = previous
						return content, true
					}
				}
				for _, r := range parsedMod.records {
					if !r.builtin && r.name == member {
						return formatRecordHover(r), true
					}
				}
			}
		}
		return "", false
	}
	if f.program != nil {
		for _, w := range f.program.words {
			if w.name == ident {
				return f.wordHover(w), true
			}
		}
		for _, c := range f.program.consts {
			if c.name == ident {
				return formatConstHover(c, f.checked, f.constHoverRecords()), true
			}
		}
		for _, r := range f.program.records {
			if !r.builtin && r.name == ident {
				return formatRecordHover(r), true
			}
		}
	}
	if HostWord(ident) {
		return fmt.Sprintf("```zhex\n(built-in) %s\n```", ident), true
	}
	return "", false
}

// DefinitionAt resolves the declaration location of the identifier at 1-based
// (line, col).
func (f *FileInfo) DefinitionAt(line, col int) (LocationInfo, bool) {
	if f == nil || line < 1 || col < 1 {
		return LocationInfo{}, false
	}
	if f.program != nil {
		// 1. use <mod> -> sibling module file line 1, col 1.
		for _, u := range f.program.uses {
			if u.pos.line == line && col >= u.pos.column && col < u.end.column {
				if path, ok := f.modulePath(u); ok && path != "" {
					return LocationInfo{File: path, Line: 1, Column: 1}, true
				}
				return LocationInfo{}, false
			}
		}
		// 2. Walk declarations and bodies.
		for _, w := range f.program.words {
			if w.field == "" && hitName(w.pos, w.name, line, col) {
				return locOf(w.pos, w.name), true
			}
			for _, p := range w.params {
				if hitName(p.pos, p.name, line, col) {
					return locOf(p.pos, p.name), true
				}
				if p.defaultExpr != nil {
					if loc, ok := f.defInExpr(p.defaultExpr, line, col); ok {
						return loc, true
					}
				}
			}
			if loc, ok := f.defInStmts(w.body, line, col); ok {
				return loc, true
			}
		}
		for _, c := range f.program.consts {
			if hitName(c.pos, c.name, line, col) {
				return locOf(c.pos, c.name), true
			}
			if c.expr != nil {
				if loc, ok := f.defInExpr(c.expr, line, col); ok {
					return loc, true
				}
			}
		}
		for _, r := range f.program.records {
			if r.builtin {
				continue
			}
			if hitName(r.pos, r.name, line, col) {
				return locOf(r.pos, r.name), true
			}
			for _, field := range r.fields {
				if field.defaultExpr != nil {
					if loc, ok := f.defInExpr(field.defaultExpr, line, col); ok {
						return loc, true
					}
				}
			}
		}
		if loc, ok := f.defInStmts(f.program.body, line, col); ok {
			return loc, true
		}
	}

	// 3. Fallback by identifier (covers type annotations and parse-only fallback).
	ident, _, _ := f.identAt(line, col)
	if ident == "" {
		return LocationInfo{}, false
	}
	return f.defByIdent(ident)
}

func (f *FileInfo) hoverInCollectEntries(entries []*collectEntry, line, col int) (HoverInfo, bool) {
	for _, e := range entries {
		if e.binding != nil && e.pos.line == line && e.name != "" {
			if start, end, ok := f.findNameOnLine(line, e.pos.column, e.name); ok && col >= start && col < end {
				return HoverInfo{
					Contents:    formatBindingHover(e.binding),
					StartLine:   line,
					StartColumn: start,
					EndLine:     line,
					EndColumn:   end,
				}, true
			}
		}
		if e.secondBinding != nil && e.pos.line == line && e.secondName != "" {
			if start, end, ok := f.findNameOnLine(line, e.pos.column, e.secondName); ok && col >= start && col < end {
				return HoverInfo{
					Contents:    formatBindingHover(e.secondBinding),
					StartLine:   line,
					StartColumn: start,
					EndLine:     line,
					EndColumn:   end,
				}, true
			}
		}
		if info, ok := f.hoverInExpr(e.expr, line, col); ok {
			return info, true
		}
		if info, ok := f.hoverInExpr(e.rangeEnd, line, col); ok {
			return info, true
		}
		if info, ok := f.hoverInExpr(e.rangeStep, line, col); ok {
			return info, true
		}
		if info, ok := f.hoverInCollectEntries(e.body, line, col); ok {
			return info, true
		}
		if info, ok := f.hoverInCollectEntries(e.otherwise, line, col); ok {
			return info, true
		}
	}
	return HoverInfo{}, false
}

func (f *FileInfo) defInStmts(stmts []*statement, line, col int) (LocationInfo, bool) {
	for _, s := range stmts {
		if loc, ok := f.defInStmt(s, line, col); ok {
			return loc, true
		}
	}
	return LocationInfo{}, false
}

func (f *FileInfo) defInStmt(s *statement, line, col int) (LocationInfo, bool) {
	if s == nil {
		return LocationInfo{}, false
	}
	if s.kind == "assign" && s.binding != nil && s.binding.pos.line > 0 && s.pos.line == line {
		if start, end, ok := f.findNameOnLine(line, s.pos.column, s.name); ok && col >= start && col < end {
			return locOf(s.binding.pos, s.binding.name), true
		}
	}
	if s.kind == "let-pattern" {
		for i := range s.pattern {
			entry := &s.pattern[i]
			if entry.binding != nil && entry.bindingPos.line == line {
				if start, end, ok := f.findNameOnLine(line, entry.bindingPos.column, entry.name); ok && col >= start && col < end {
					return locOf(entry.bindingPos, entry.name), true
				}
			}
		}
	}
	if s.expr != nil {
		if loc, ok := f.defInExpr(s.expr, line, col); ok {
			return loc, true
		}
	}
	if s.end != nil {
		if loc, ok := f.defInExpr(s.end, line, col); ok {
			return loc, true
		}
	}
	if s.step != nil {
		if loc, ok := f.defInExpr(s.step, line, col); ok {
			return loc, true
		}
	}
	for _, step := range s.steps {
		if loc, ok := f.defInExpr(step, line, col); ok {
			return loc, true
		}
	}
	if loc, ok := f.defInStmts(s.body, line, col); ok {
		return loc, true
	}
	if loc, ok := f.defInStmts(s.otherwise, line, col); ok {
		return loc, true
	}
	return LocationInfo{}, false
}

func (f *FileInfo) defInExpr(x *expression, line, col int) (LocationInfo, bool) {
	if x == nil {
		return LocationInfo{}, false
	}
	if x.statement != nil {
		if loc, ok := f.defInStmt(x.statement, line, col); ok {
			return loc, true
		}
	}
	for _, arg := range x.args {
		if loc, ok := f.defInExpr(arg, line, col); ok {
			return loc, true
		}
	}
	if x.left != nil {
		if loc, ok := f.defInExpr(x.left, line, col); ok {
			return loc, true
		}
	}
	if x.right != nil {
		if loc, ok := f.defInExpr(x.right, line, col); ok {
			return loc, true
		}
	}
	for _, arm := range x.arms {
		if loc, ok := f.defInStmts(arm.body, line, col); ok {
			return loc, true
		}
	}
	if len(x.handler) > 0 {
		if loc, ok := f.defInStmts(x.handler, line, col); ok {
			return loc, true
		}
	}
	if loc, ok := f.defInCollectEntries(x.entries, line, col); ok {
		return loc, true
	}

	switch x.kind {
	case "call":
		nameEnd := x.pos.column + utf8.RuneCountInString(x.text)
		if x.end.line == x.pos.line && x.end.column > x.pos.column && x.end.column < nameEnd {
			nameEnd = x.end.column
		}
		if x.pos.line == line && col >= x.pos.column && col < nameEnd {
			return f.defForExpr(x)
		}
	case "name":
		if posContains(x.pos, x.end, line, col) {
			return f.defForExpr(x)
		}
	}
	return LocationInfo{}, false
}

func (f *FileInfo) defInCollectEntries(entries []*collectEntry, line, col int) (LocationInfo, bool) {
	for _, e := range entries {
		if e.binding != nil && e.pos.line == line && e.name != "" {
			if start, end, ok := f.findNameOnLine(line, e.pos.column, e.name); ok && col >= start && col < end {
				return locOf(e.binding.pos, e.binding.name), true
			}
		}
		if e.secondBinding != nil && e.pos.line == line && e.secondName != "" {
			if start, end, ok := f.findNameOnLine(line, e.pos.column, e.secondName); ok && col >= start && col < end {
				return locOf(e.secondBinding.pos, e.secondBinding.name), true
			}
		}
		if loc, ok := f.defInExpr(e.expr, line, col); ok {
			return loc, true
		}
		if loc, ok := f.defInExpr(e.rangeEnd, line, col); ok {
			return loc, true
		}
		if loc, ok := f.defInExpr(e.rangeStep, line, col); ok {
			return loc, true
		}
		if loc, ok := f.defInCollectEntries(e.body, line, col); ok {
			return loc, true
		}
		if loc, ok := f.defInCollectEntries(e.otherwise, line, col); ok {
			return loc, true
		}
	}
	return LocationInfo{}, false
}

func (f *FileInfo) defForExpr(x *expression) (LocationInfo, bool) {
	if x.word != nil && x.word.host == nil && x.word.pos.line > 0 {
		return locOf(x.word.pos, x.word.name), true
	}
	if x.constDecl != nil && x.constDecl.pos.line > 0 {
		return locOf(x.constDecl.pos, x.constDecl.name), true
	}
	if x.record != nil && !x.record.builtin && x.record.pos.line > 0 {
		return locOf(x.record.pos, x.record.name), true
	}
	if x.binding != nil && x.binding.pos.line > 0 {
		return locOf(x.binding.pos, x.binding.name), true
	}
	return LocationInfo{}, false
}

func (f *FileInfo) defByIdent(ident string) (LocationInfo, bool) {
	if modName, member, hasDot := strings.Cut(ident, "."); hasDot {
		if f.program != nil {
			if m := f.program.moduleNamed(modName); m != nil {
				if w := m.words[member]; w != nil {
					return locOf(w.pos, w.name), true
				}
				if c := m.consts[member]; c != nil {
					return locOf(c.pos, c.name), true
				}
				for _, r := range m.recordOrder {
					if r.name == member {
						return locOf(r.pos, r.name), true
					}
				}
			}
		}
		// Fallback for unchecked files: parse the sibling module directly if used.
		if f.usesModule(modName) {
			if parsedMod := f.parseModule(modName); parsedMod != nil {
				for _, w := range parsedMod.words {
					if w.name == member {
						return locOf(w.pos, w.name), true
					}
				}
				for _, c := range parsedMod.consts {
					if c.name == member {
						return locOf(c.pos, c.name), true
					}
				}
				for _, r := range parsedMod.records {
					if !r.builtin && r.name == member {
						return locOf(r.pos, r.name), true
					}
				}
			}
		}
		return LocationInfo{}, false
	}
	if f.program != nil {
		for _, w := range f.program.words {
			if w.name == ident {
				return locOf(w.pos, w.name), true
			}
		}
		for _, c := range f.program.consts {
			if c.name == ident {
				return locOf(c.pos, c.name), true
			}
		}
		for _, r := range f.program.records {
			if !r.builtin && r.name == ident {
				return locOf(r.pos, r.name), true
			}
		}
	}
	return LocationInfo{}, false
}

func insideCallArgs(x *expression, line, col int) bool {
	if x == nil || x.kind != "call" || !posContains(x.pos, x.end, line, col) {
		return false
	}
	nameEnd := x.pos.column + utf8.RuneCountInString(x.text)
	if line == x.pos.line && col <= nameEnd {
		return false
	}
	return true
}

func (f *FileInfo) callAt(line, col int) *expression {
	if f == nil || f.program == nil {
		return nil
	}
	for _, w := range f.program.words {
		if w.field != "" {
			continue
		}
		for _, p := range w.params {
			if p.defaultExpr != nil {
				if c := callInExpr(p.defaultExpr, line, col); c != nil {
					return c
				}
			}
		}
		if c := callInStmts(w.body, line, col); c != nil {
			return c
		}
	}
	for _, cd := range f.program.consts {
		if cd.expr != nil {
			if c := callInExpr(cd.expr, line, col); c != nil {
				return c
			}
		}
	}
	for _, r := range f.program.records {
		for _, field := range r.fields {
			if field.defaultExpr != nil {
				if c := callInExpr(field.defaultExpr, line, col); c != nil {
					return c
				}
			}
		}
	}
	return callInStmts(f.program.body, line, col)
}

func callInStmts(stmts []*statement, line, col int) *expression {
	for _, s := range stmts {
		if s == nil {
			continue
		}
		for _, expr := range []*expression{s.expr, s.end, s.step} {
			if c := callInExpr(expr, line, col); c != nil {
				return c
			}
		}
		for _, step := range s.steps {
			if c := callInExpr(step, line, col); c != nil {
				return c
			}
		}
		if c := callInStmts(s.body, line, col); c != nil {
			return c
		}
		if c := callInStmts(s.otherwise, line, col); c != nil {
			return c
		}
	}
	return nil
}

func callInExpr(x *expression, line, col int) *expression {
	if x == nil {
		return nil
	}
	if x.statement != nil {
		if c := callInStmts([]*statement{x.statement}, line, col); c != nil {
			return c
		}
	}
	for _, arg := range x.args {
		if c := callInExpr(arg, line, col); c != nil {
			return c
		}
	}
	if c := callInExpr(x.left, line, col); c != nil {
		return c
	}
	if c := callInExpr(x.right, line, col); c != nil {
		return c
	}
	for i := range x.arms {
		if c := callInStmts(x.arms[i].body, line, col); c != nil {
			return c
		}
	}
	if c := callInStmts(x.handler, line, col); c != nil {
		return c
	}
	if c := callInEntries(x.entries, line, col); c != nil {
		return c
	}
	if x.kind == "call" && !x.passed && posContains(x.pos, x.end, line, col) {
		return x
	}
	return nil
}

func callInEntries(entries []*collectEntry, line, col int) *expression {
	for _, e := range entries {
		for _, expr := range []*expression{e.expr, e.rangeEnd, e.rangeStep} {
			if c := callInExpr(expr, line, col); c != nil {
				return c
			}
		}
		if c := callInEntries(e.body, line, col); c != nil {
			return c
		}
		if c := callInEntries(e.otherwise, line, col); c != nil {
			return c
		}
	}
	return nil
}

// CompletionsAt returns completion candidates at 1-based (line, col) for prefix.
func (f *FileInfo) CompletionsAt(line, col int, prefix string) []CompletionItemInfo {
	if f == nil {
		return nil
	}
	if strings.HasPrefix(prefix, "std/") || (prefix == "std" && f.isUseLine(line)) {
		return f.stdCompletions(prefix)
	}
	if line >= 1 && line <= len(f.lines) && strings.HasPrefix(f.lines[line-1], "needs ") {
		var items []CompletionItemInfo
		for _, service := range append([]string{"nothing"}, services...) {
			if strings.HasPrefix(service, prefix) {
				items = append(items, CompletionItemInfo{Label: service, Kind: "keyword", Detail: "service"})
			}
		}
		return items
	}
	if dot := strings.LastIndexByte(prefix, '.'); dot >= 0 {
		return f.dotCompletions(prefix[:dot], prefix[dot+1:], line)
	}
	seen := make(map[string]bool)
	var items []CompletionItemInfo
	add := func(item CompletionItemInfo) {
		if !strings.HasPrefix(item.Label, prefix) || seen[item.Label] {
			return
		}
		seen[item.Label] = true
		items = append(items, item)
	}

	// Inside a call its parameter names stand beside everything else that may
	// be written there.
	if call := f.callAt(line, col); call != nil && insideCallArgs(call, line, col) {
		for _, param := range callParameters(call) {
			detail := param.name
			if param.typ != "" {
				detail += ": " + string(param.typ)
			}
			add(CompletionItemInfo{Label: param.name, Kind: "field", Detail: detail})
		}
	}
	if f.program != nil {
		for _, w := range f.program.words {
			if w.field != "" {
				continue
			}
			add(CompletionItemInfo{
				Label:  w.name,
				Kind:   "function",
				Detail: formatWordDetail(w),
				Doc:    w.doc,
			})
		}
		for _, c := range f.program.consts {
			add(CompletionItemInfo{
				Label:  c.name,
				Kind:   "constant",
				Detail: string(constDisplayType(c)),
				Doc:    c.doc,
			})
		}
		for _, r := range f.program.records {
			if r.builtin {
				continue
			}
			add(CompletionItemInfo{
				Label:  r.name,
				Kind:   recordKind(r),
				Detail: recordDetail(r),
			})
		}
		for _, u := range f.program.uses {
			add(CompletionItemInfo{
				Label:  u.name,
				Kind:   "module",
				Detail: "module",
			})
		}
		// Local bindings in scope around line.
		for _, b := range f.localBindingsAt(line) {
			add(CompletionItemInfo{
				Label:  b.name,
				Kind:   "variable",
				Detail: string(b.typ),
			})
		}
	} else {
		for _, u := range f.scannedUses() {
			add(CompletionItemInfo{
				Label:  u.name,
				Kind:   "module",
				Detail: "module",
			})
		}
	}

	for _, hw := range hostWords {
		add(CompletionItemInfo{
			Label:  hw,
			Kind:   "function",
			Detail: "built-in",
		})
	}
	for _, kw := range reservedKeywords {
		add(CompletionItemInfo{
			Label:  kw,
			Kind:   "keyword",
			Detail: "keyword",
		})
	}

	sort.Slice(items, func(i, j int) bool {
		return items[i].Label < items[j].Label
	})
	return items
}

// isUseLine reports whether 1-based line is a use directive line.
func (f *FileInfo) isUseLine(line int) bool {
	if line < 1 || line > len(f.lines) {
		return false
	}
	trimmed := strings.TrimSpace(f.lines[line-1])
	return trimmed == "use" || strings.HasPrefix(trimmed, "use ") || strings.HasPrefix(trimmed, "use\t")
}

// stdCompletions lists the shipped standard modules for a use std/ prefix.
func (f *FileInfo) stdCompletions(prefix string) []CompletionItemInfo {
	var items []CompletionItemInfo
	for _, name := range StdModuleNames() {
		label := "std/" + name
		if strings.HasPrefix(label, prefix) {
			items = append(items, CompletionItemInfo{
				Label:  label,
				Kind:   "module",
				Detail: "standard module",
			})
		}
	}
	sort.Slice(items, func(i, j int) bool {
		return items[i].Label < items[j].Label
	})
	return items
}

func (f *FileInfo) dotCompletions(ns, part string, line int) []CompletionItemInfo {
	seen := make(map[string]bool)
	var items []CompletionItemInfo
	add := func(item CompletionItemInfo) {
		if strings.HasPrefix(item.Label, "_") || !strings.HasPrefix(item.Label, part) || seen[item.Label] {
			return
		}
		seen[item.Label] = true
		items = append(items, item)
	}
	addField := func(item CompletionItemInfo) {
		if !strings.HasPrefix(item.Label, part) || seen[item.Label] {
			return
		}
		seen[item.Label] = true
		items = append(items, item)
	}

	// 1. Imported module members.
	if f.program != nil && f.program.modules != nil {
		if m := f.program.moduleNamed(ns); m != nil {
			for _, w := range m.order {
				add(CompletionItemInfo{
					Label:  w.name,
					Kind:   "function",
					Detail: formatWordDetail(w),
					Doc:    w.doc,
				})
			}
			for _, c := range m.constOrder {
				add(CompletionItemInfo{
					Label:  c.name,
					Kind:   "constant",
					Detail: string(constDisplayType(c)),
					Doc:    c.doc,
				})
			}
			for _, r := range m.recordOrder {
				if r.builtin {
					continue
				}
				add(CompletionItemInfo{
					Label:  r.name,
					Kind:   recordKind(r),
					Detail: recordDetail(r),
				})
			}
		}
	} else if f.usesModule(ns) {
		if parsedMod := f.parseModule(ns); parsedMod != nil {
			for _, w := range parsedMod.words {
				add(CompletionItemInfo{
					Label:  w.name,
					Kind:   "function",
					Detail: formatWordDetail(w),
					Doc:    w.doc,
				})
			}
			for _, c := range parsedMod.consts {
				add(CompletionItemInfo{
					Label:  c.name,
					Kind:   "constant",
					Detail: string(constDisplayType(c)),
					Doc:    c.doc,
				})
			}
			for _, r := range parsedMod.records {
				if r.builtin {
					continue
				}
				add(CompletionItemInfo{
					Label:  r.name,
					Kind:   recordKind(r),
					Detail: recordDetail(r),
				})
			}
		}
	}

	// 2. Host namespace members (e.g., list., text., file., etc.).
	dotPrefix := ns + "."
	for _, hw := range hostWords {
		if !strings.HasPrefix(hw, dotPrefix) {
			continue
		}
		member := strings.TrimPrefix(hw, dotPrefix)
		add(CompletionItemInfo{
			Label:  member,
			Kind:   "function",
			Detail: hw,
		})
	}

	// 3. Fields of a local binding or const receiver (inline named record or
	// nominal record), including nested paths like outer.inner.
	if fields, ok := f.receiverFieldsAt(ns, line); ok {
		for _, field := range fields {
			addField(CompletionItemInfo{
				Label:  field.name,
				Kind:   "field",
				Detail: string(field.typ),
			})
		}
	}

	sort.Slice(items, func(i, j int) bool {
		return items[i].Label < items[j].Label
	})
	return items
}

// receiverFieldsAt resolves a dotted receiver expression rooted at a local
// binding or constant in scope at line to the record fields it exposes.
func (f *FileInfo) receiverFieldsAt(ns string, line int) ([]parameter, bool) {
	parts := strings.Split(ns, ".")
	if len(parts) == 0 {
		return nil, false
	}
	var typ valueType
	found := false
	start := 1
	for _, b := range f.localBindingsAt(line) {
		if b.name == parts[0] && b.typ != "" {
			typ, found = b.typ, true
			break
		}
	}
	if !found && f.program != nil {
		for _, c := range f.program.consts {
			if c.name == parts[0] && c.typ != "" {
				typ, found = c.typ, true
				break
			}
		}
	}
	if !found && f.program != nil && f.program.modules != nil && len(parts) >= 2 {
		if m := f.program.moduleNamed(parts[0]); m != nil {
			if c := m.consts[parts[1]]; c != nil && !strings.HasPrefix(c.name, "_") && c.typ != "" {
				typ, found = c.typ, true
				start = 2
			}
		}
	}
	if !found {
		return nil, false
	}
	for _, part := range parts[start:] {
		fields, ok := f.recordFieldsForType(typ)
		if !ok {
			return nil, false
		}
		next := valueType("")
		for _, field := range fields {
			if field.name == part {
				next = field.typ
				break
			}
		}
		if next == "" {
			return nil, false
		}
		typ = next
	}
	return f.recordFieldsForType(typ)
}

func (f *FileInfo) recordFieldsForType(typ valueType) ([]parameter, bool) {
	if fields, ok := inlineRecordFields(typ); ok {
		return fields, true
	}
	if f.program == nil {
		return nil, false
	}
	records := programRecords(f.program)
	lookup := string(typ)
	var typeArgs []valueType
	if base, args, ok := typeApplication(typ); ok {
		lookup = base
		typeArgs = args
	}
	rec := records[lookup]
	if rec == nil || rec.choice || rec.alias {
		return nil, false
	}
	if rec.typeParam != "" && len(typeArgs) == 1 {
		fields := make([]parameter, len(rec.fields))
		for i, field := range rec.fields {
			fields[i] = field
			fields[i].typ = substituteType(field.typ, rec.typeParam, typeArgs[0])
		}
		return fields, true
	}
	return rec.fields, true
}

func (f *FileInfo) localBindingsAt(line int) []*binding {
	if f.program == nil || line < 1 {
		return nil
	}
	var out []*binding
	for _, w := range f.program.words {
		if w.field != "" {
			continue
		}
		endLine := f.declEndLine(w.pos.line, w.doc, w.source)
		if line >= w.pos.line && line <= endLine {
			for _, p := range w.params {
				if p.binding != nil {
					out = append(out, p.binding)
				} else {
					out = append(out, &binding{name: p.name, typ: p.typ, pos: p.pos})
				}
			}
			f.collectStmtBindings(w.body, line, &out)
			return out
		}
	}
	f.collectStmtBindings(f.program.body, line, &out)
	return out
}

// collectStmtBindings gathers the bindings stmts declares plus the ones their
// nested blocks contribute at line. Statements carry no end position, so
// indentation delimits a block (lineInsideBlock) and the next sibling
// statement's line ends it; an else/elif arm ends the body above it, and a
// for statement's bindings live inside its body, so they follow the same
// inside test.
func isForStatement(kind string) bool {
	return kind == "for" || kind == "for-collection" || kind == "for-lines" || kind == "for-console"
}

func (f *FileInfo) collectStmtBindings(stmts []*statement, line int, out *[]*binding) {
	for i, s := range stmts {
		if s == nil || s.pos.line > line {
			continue
		}
		inside := f.lineInsideBlock(line, s.pos)
		if s.binding != nil && (!isForStatement(s.kind) || inside) {
			*out = append(*out, s.binding)
		} else if (s.kind == "let" || s.kind == "var") && s.name != "" {
			*out = append(*out, &binding{name: s.name, typ: s.annotation, pos: s.pos})
		} else if s.kind == "let-pattern" {
			for i := range s.pattern {
				entry := &s.pattern[i]
				if entry.binding != nil {
					*out = append(*out, entry.binding)
				} else {
					*out = append(*out, &binding{name: entry.name, pos: entry.bindingPos})
				}
			}
		}
		if s.secondBinding != nil && (!isForStatement(s.kind) || inside) {
			*out = append(*out, s.secondBinding)
		}
		if !inside {
			if s.pos.line == line {
				f.collectExprBindings(s.expr, s.pos, line, out)
				f.collectExprBindings(s.end, s.pos, line, out)
				f.collectExprBindings(s.step, s.pos, line, out)
				for _, step := range s.steps {
					f.collectExprBindings(step, s.pos, line, out)
				}
			}
			continue
		}
		if next := i + 1; next < len(stmts) && stmts[next] != nil && line >= stmts[next].pos.line {
			continue
		}
		f.collectStmtBlocks(s, s.pos, line, out)
	}
}

// collectStmtBlocks recurses into the nested blocks s owns. gate is the
// position whose column delimits them: the statement itself, or the owning
// statement when a block expression wraps s mid-line.
func (f *FileInfo) collectStmtBlocks(s *statement, gate position, line int, out *[]*binding) {
	if len(s.otherwise) == 0 || line < s.otherwise[0].pos.line {
		f.collectStmtBindings(s.body, line, out)
	}
	f.collectStmtBindings(s.otherwise, line, out)
	f.collectExprBindings(s.expr, gate, line, out)
	f.collectExprBindings(s.end, gate, line, out)
	f.collectExprBindings(s.step, gate, line, out)
	for _, step := range s.steps {
		f.collectExprBindings(step, gate, line, out)
	}
}

// collectExprBindings gathers bindings from the blocks an expression owns:
// match arm bodies, catch handlers, and block expressions. Handlers hang off
// the owning statement's line, so gate is that statement's position.
func (f *FileInfo) collectExprBindings(x *expression, gate position, line int, out *[]*binding) {
	if x == nil {
		return
	}
	if x.statement != nil && f.lineInsideBlock(line, gate) {
		f.collectStmtBlocks(x.statement, gate, line, out)
	}
	for _, arm := range x.arms {
		if x.kind == "is" && (line == arm.pos.line || f.lineInsideBlock(line, gate)) {
			*out = append(*out, arm.bindings...)
		}
		if f.lineInsideBlock(line, arm.pos) {
			f.collectStmtBindings(arm.body, line, out)
		}
	}
	if len(x.handler) > 0 && f.lineInsideBlock(line, gate) {
		f.collectStmtBindings(x.handler, line, out)
	}
	f.collectExprBindings(x.left, gate, line, out)
	f.collectExprBindings(x.right, gate, line, out)
	for _, arg := range x.args {
		f.collectExprBindings(arg, gate, line, out)
	}
	f.collectCollectEntryBindings(x.entries, line, out, x.comprehension)
}

func (f *FileInfo) collectCollectEntryBindings(entries []*collectEntry, line int, out *[]*binding, comprehension bool) {
	for _, e := range entries {
		f.collectExprBindings(e.expr, e.pos, line, out)
		f.collectExprBindings(e.rangeEnd, e.pos, line, out)
		f.collectExprBindings(e.rangeStep, e.pos, line, out)
		if e.kind != "if" && e.kind != "for" {
			continue
		}
		if !comprehension && !f.lineInsideBlock(line, e.pos) {
			continue
		}
		if e.binding != nil {
			*out = append(*out, e.binding)
		}
		if e.secondBinding != nil {
			*out = append(*out, e.secondBinding)
		}
		f.collectCollectEntryBindings(e.body, line, out, comprehension)
		f.collectCollectEntryBindings(e.otherwise, line, out, comprehension)
	}
}

// lineInsideBlock reports whether line sits inside the block opened at gate.
// Statements carry no end position, so indentation delimits the extent: a
// line indented past gate's column belongs to its body, a line at or left of
// it has left the block, and a blank line has no indentation to read and
// counts as outside. Tabs never start a line outside strings, so counting
// leading spaces is exact.
func (f *FileInfo) lineInsideBlock(line int, gate position) bool {
	if line <= gate.line || line > len(f.lines) {
		return false
	}
	text := f.lines[line-1]
	if strings.TrimSpace(text) == "" {
		return false
	}
	return len(text)-len(strings.TrimLeft(text, " ")) >= gate.column
}

func (f *FileInfo) modulePath(u use) (string, bool) {
	if f.program != nil && f.program.modules != nil {
		if m := f.program.modules[u.key()]; m != nil && m.path != "" && m.std == u.std {
			return m.path, true
		}
	}
	if ms, ok := resolveUse(u, f.resolve); ok && ms.Path != "" {
		return ms.Path, true
	}
	return "", false
}

func (f *FileInfo) usesModule(modName string) bool {
	if f.program != nil {
		for _, u := range f.program.uses {
			if u.name == modName {
				return true
			}
		}
		return false
	}
	_, ok := f.scannedUse(modName)
	return ok
}

func (f *FileInfo) scannedUse(modName string) (use, bool) {
	for _, u := range f.scannedUses() {
		if u.name == modName {
			return u, true
		}
	}
	return use{}, false
}

// scannedUses reads use directives from source text for error-tolerant
// fallbacks when compilation failed before producing a program.
func (f *FileInfo) scannedUses() []use {
	var out []use
	for _, line := range f.lines {
		trimmed := strings.TrimSpace(line)
		if !strings.HasPrefix(trimmed, "use ") && !strings.HasPrefix(trimmed, "use\t") {
			continue
		}
		rest := strings.TrimSpace(trimmed[3:])
		if idx := strings.IndexByte(rest, '#'); idx >= 0 {
			rest = strings.TrimSpace(rest[:idx])
		}
		rest = strings.NewReplacer(" / ", "/", " /", "/", "/ ", "/").Replace(rest)
		fields := strings.Fields(rest)
		if len(fields) == 0 {
			continue
		}
		target := fields[0]
		alias := ""
		if len(fields) >= 3 && fields[1] == "as" {
			alias = fields[2]
		}
		if name, ok := strings.CutPrefix(target, "std/"); ok {
			if name == "" || strings.Contains(name, "/") {
				continue
			}
			u := use{name: name, std: true}
			if alias != "" {
				u.name = alias
				u.importPath = target
			}
			out = append(out, u)
			continue
		}
		parts := strings.Split(target, "/")
		base := parts[len(parts)-1]
		if base == "" {
			continue
		}
		u := use{name: base}
		if len(parts) > 1 {
			u.importPath = target
		}
		if alias != "" {
			u.name = alias
			u.importPath = target
		}
		out = append(out, u)
	}
	return out
}

func (f *FileInfo) parseModule(modName string) *Program {
	var u use
	found := false
	if f.program != nil {
		for _, cand := range f.program.uses {
			if cand.name == modName {
				u, found = cand, true
				break
			}
		}
	}
	if !found {
		if cand, ok := f.scannedUse(modName); ok {
			u, found = cand, true
		}
	}
	if !found {
		return nil
	}
	ms, ok := resolveUse(u, f.resolve)
	if !ok {
		return nil
	}
	parsed, err := parse(ms.Path, ms.Source)
	if err != nil {
		return nil
	}
	return parsed
}

// identAt extracts the Zhex identifier (including hyphens and dots, matching
// lexer name rules) covering 1-based (line, col), returning the identifier and
// its 1-based [startCol, endCol) range.
func (f *FileInfo) identAt(line, col int) (string, int, int) {
	if line < 1 || line > len(f.lines) || col < 1 {
		return "", 0, 0
	}
	runes := []rune(f.lines[line-1])
	idx := col - 1
	if idx >= len(runes) {
		return "", 0, 0
	}
	isIdentRune := func(r rune) bool {
		return namePart(r) || r == '-' || r == '.'
	}
	if !isIdentRune(runes[idx]) {
		return "", 0, 0
	}
	start := idx
	for start > 0 && isIdentRune(runes[start-1]) {
		start--
	}
	end := idx + 1
	for end < len(runes) && isIdentRune(runes[end]) {
		end++
	}
	// Trim any leading/trailing dots or hyphens.
	for start < end && (runes[start] == '.' || runes[start] == '-') {
		start++
	}
	for end > start && (runes[end-1] == '.' || runes[end-1] == '-') {
		end--
	}
	if start >= end {
		return "", 0, 0
	}
	return string(runes[start:end]), start + 1, end + 1
}

// findNameOnLine finds the 1-based [start, end) column span of name on line
// starting at or after fromCol.
func (f *FileInfo) findNameOnLine(line, fromCol int, name string) (int, int, bool) {
	if line < 1 || line > len(f.lines) || name == "" {
		return 0, 0, false
	}
	runes := []rune(f.lines[line-1])
	nameRunes := []rune(name)
	startIdx := fromCol - 1
	if startIdx < 0 {
		startIdx = 0
	}
	for i := startIdx; i+len(nameRunes) <= len(runes); i++ {
		match := true
		for j := range nameRunes {
			if runes[i+j] != nameRunes[j] {
				match = false
				break
			}
		}
		if !match {
			continue
		}
		beforeOK := i == 0 || (!namePart(runes[i-1]) && runes[i-1] != '-' && runes[i-1] != '.')
		afterIdx := i + len(nameRunes)
		afterOK := afterIdx == len(runes) || (!namePart(runes[afterIdx]) && runes[afterIdx] != '-' && runes[afterIdx] != '.')
		if beforeOK && afterOK {
			return i + 1, afterIdx + 1, true
		}
	}
	return 0, 0, false
}

func hitName(pos position, name string, line, col int) bool {
	if pos.line != line {
		return false
	}
	return col >= pos.column && col < pos.column+utf8.RuneCountInString(name)
}

func posContains(start, end position, line, col int) bool {
	if start.line == 0 || end.line == 0 {
		return false
	}
	if line < start.line || line > end.line {
		return false
	}
	if line == start.line && col < start.column {
		return false
	}
	if line == end.line && col >= end.column {
		return false
	}
	return true
}

func locOf(pos position, name string) LocationInfo {
	endCol := 0
	if name != "" {
		endCol = pos.column + utf8.RuneCountInString(name)
	}
	return LocationInfo{
		File:   pos.file,
		Line:   pos.line,
		Column: pos.column,
		EndCol: endCol,
	}
}

func formatWordDetail(w *word) string {
	params := make([]string, len(w.params))
	for i, p := range w.params {
		if p.typ != "" {
			params[i] = fmt.Sprintf("%s: %s", p.name, p.typ)
		} else {
			params[i] = p.name
		}
		if p.defaultExpr != nil {
			params[i] += " = ..."
		}
	}
	sig := fmt.Sprintf("(%s)", strings.Join(params, ", "))
	if w.result != "" {
		sig += " -> " + string(w.result)
	}
	return sig
}

// wordHover shows a word; what it needs is known once the program is checked.
func (f *FileInfo) wordHover(w *word) string {
	needs := ""
	if f.checked {
		needs = needsLine(needsOf(wordNodes(w)...))
	}
	return formatWordHoverNamed(w, w.module, needs)
}

func formatWordHoverNamed(w *word, module, needs string) string {
	name := w.name
	if module != "" {
		name = module + "." + w.name
	}
	md := fmt.Sprintf("```zhex\nword %s%s\n```", name, formatWordDetail(w))
	if needs != "" {
		md += "\n\n`" + needs + "`"
	}
	if w.doc != "" {
		md += "\n\n" + w.doc
	}
	return md
}

func constDisplayType(c *constDecl) valueType {
	if c.typ != "" {
		return c.typ
	}
	return c.annotation
}

// constHoverRecords is the record table a const hover renders folded record
// and choice values against: every declared type plus predeclared Option and
// Json, the same table the runtime's structural checks use.
func (f *FileInfo) constHoverRecords() map[string]*recordType {
	if f.program == nil {
		return nil
	}
	return programRecords(f.program)
}

func formatConstHover(c *constDecl, checked bool, records map[string]*recordType) string {
	name := c.name
	if c.module != "" {
		name = c.module + "." + c.name
	}
	typ := constDisplayType(c)
	header := "const " + name
	if typ != "" {
		header += ": " + string(typ)
	}
	if checked && c.typ != "" {
		valStr := formatValue(c.val, c.typ)
		if c.val.asRecord() != nil || c.val.asChoice() != nil || isCollectionValue(c.val) {
			// Records, choices, lists and maps render structurally, like the
			// check.* value diffs: Point(x: 3, y: 4), Shape.Circle(5).
			valStr = renderCheckValue(c.val, c.typ, records, checkMaxValueChars)
		} else if c.typ == stringType {
			valStr = strconv.Quote(valStr)
		}
		if valStr != "" && c.val.asFunction() == nil {
			header += " = " + valStr
		}
	}
	md := fmt.Sprintf("```zhex\n%s\n```", header)
	if c.doc != "" {
		md += "\n\n" + c.doc
	}
	return md
}

// formatBuiltinVariantHover renders a reserved constructor (Option.None,
// Json.Text) in the host-word hover shape: a nullary variant is a value, a
// payload variant carries its declared fields and result type.
func formatBuiltinVariantHover(x *expression) string {
	v := x.record.variants[x.variant]
	sig := x.record.name + "." + v.name
	if len(v.fields) > 0 {
		fields := v.fields
		if x.record.typeParam != "" && x.typeArg != "" {
			fields = make([]parameter, len(v.fields))
			for i, field := range v.fields {
				sub := field
				sub.typ = substituteType(field.typ, x.record.typeParam, x.typeArg)
				fields[i] = sub
			}
		}
		sig += "(" + formatVariantFields(fields) + ")"
		if x.typ != "" {
			sig += " -> " + string(x.typ)
		}
	}
	return fmt.Sprintf("```zhex\n(built-in) %s\n```", sig)
}

func formatRecordHover(r *recordType) string {
	name := r.sourceName()
	if r.alias {
		target := r.aliasSource
		if target == "" {
			target = r.aliasTarget
		}
		return fmt.Sprintf("```zhex\ntype %s = %s\n```", name, target)
	}
	var b strings.Builder
	b.WriteString("```zhex\ntype ")
	b.WriteString(name)
	if r.typeParam != "" {
		b.WriteString("<")
		b.WriteString(r.typeParam)
		b.WriteString(">")
	}
	if r.choice {
		b.WriteString(" = choice\n")
		for _, v := range r.variants {
			b.WriteString("    ")
			b.WriteString(v.name)
			if len(v.fields) > 0 {
				b.WriteString("(")
				b.WriteString(formatVariantFields(v.fields))
				b.WriteString(")")
			}
			b.WriteString("\n")
		}
	} else {
		b.WriteString(" = record\n")
		for _, field := range r.fields {
			b.WriteString("    ")
			b.WriteString(field.name)
			b.WriteString(": ")
			b.WriteString(string(field.typ))
			if field.defaultExpr != nil {
				b.WriteString(" = ...")
			}
			b.WriteString("\n")
		}
	}
	b.WriteString("```")
	return b.String()
}

func formatBindingHover(b *binding) string {
	typ := b.typ
	if typ == "" {
		typ = "unknown"
	}
	return fmt.Sprintf("```zhex\n%s: %s\n```", b.name, typ)
}

func formatVariantFields(fields []parameter) string {
	parts := make([]string, len(fields))
	for i, field := range fields {
		parts[i] = fmt.Sprintf("%s: %s", field.name, field.typ)
	}
	return strings.Join(parts, ", ")
}

func recordKind(r *recordType) string {
	switch {
	case r.alias:
		return "type"
	case r.choice:
		return "enum"
	default:
		return "struct"
	}
}

func recordDetail(r *recordType) string {
	switch {
	case r.alias:
		target := r.aliasSource
		if target == "" {
			target = r.aliasTarget
		}
		return "alias " + string(target)
	case r.choice:
		if r.typeParam != "" {
			return fmt.Sprintf("choice<%s>", r.typeParam)
		}
		return "choice"
	default:
		return "record"
	}
}
