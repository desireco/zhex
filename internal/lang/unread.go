package lang

import (
	"fmt"
	"sort"
	"strings"
	"unicode/utf8"
)

// unreadWarnings reports the names nothing reads: one warning per `let` or
// `var`, parameter, pattern, loop, or catch binding, private word, type, or
// constant, and per `use` directive whose module no line of its own file
// reads. It runs on a program that checked without errors, after the
// checker: every read the checker resolved (x.binding, x.word, x.constDecl,
// x.record) marks its target used, so no name is ever compared as text.
// The pass never reports a standard module, a public declaration another
// file may use, a `test-*` word, or `main`; a word reachable only from
// itself — alone or in a mutual pair — counts as not used.
func unreadWarnings(p *Program) []*diagnostic {
	var out []*diagnostic
	for _, m := range p.modules {
		if m.std || m.external {
			// Standard and external package modules never warn a user.
			continue
		}
		u := newUnreadFile(p.sources, p.modules)
		u.file(m.order, m.constOrder, m.recordOrder, m.uses, nil)
		out = append(out, u.warnings()...)
		out = append(out, u.unneeded(m.needs, m.fileNodes())...)
	}
	u := newUnreadFile(p.sources, p.modules)
	u.file(p.words, p.consts, p.records, p.uses, p.body)
	out = append(out, u.warnings()...)
	out = append(out, u.unneeded(p.needs, p.fileNodes())...)
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i].pos, out[j].pos
		if a.file != b.file {
			return a.file < b.file
		}
		if a.line != b.line {
			return a.line < b.line
		}
		return a.column < b.column
	})
	return out
}

// UnreadWarnings is unreadWarnings for tools outside the package: the
// language server, and the commands that show warnings.
func UnreadWarnings(p *Program) []error {
	warnings := unreadWarnings(p)
	out := make([]error, len(warnings))
	for i, w := range warnings {
		out[i] = w
	}
	return out
}

// unreadNameHint is the hint a binding warning carries.
const unreadNameHint = "remove it, or begin its name with _ to keep it"

// unreadFile holds one file's declared names, their reads, and the word
// call graph, in source order where order matters.
type unreadFile struct {
	sources map[string]string

	bindingDefs map[*binding]bool
	shorthand   map[*binding]bool // names that are a record's field names too
	wordDefs    []*word
	constDefs   []*constDecl
	recordDefs  []*recordType
	recordById  map[string]*recordType
	uses        []use

	// Doctests are plain text, so the pass answers their parsed names
	// against the file's own private declarations and its uses.
	doctestWords   map[string]*word
	doctestConsts  map[string]*constDecl
	doctestRecords map[string]*recordType
	doctestUses    map[string]use
	moduleByName   map[string]*module

	bindingReads map[*binding]bool
	constReads   map[*constDecl]bool
	recordReads  map[*recordType]bool
	moduleReads  map[string]bool // use.key() origins read in this file

	wordEdges map[*word][]*word // words each word's body reads
	wordQueue []*word           // words whose edges still need reading
	wordUsed  map[*word]bool

	names map[string]map[string]int // each file's written names, counted
}

func newUnreadFile(sources map[string]string, modules map[string]*module) *unreadFile {
	return &unreadFile{
		sources:        sources,
		moduleByName:   modules,
		doctestWords:   map[string]*word{},
		doctestConsts:  map[string]*constDecl{},
		doctestRecords: map[string]*recordType{},
		doctestUses:    map[string]use{},
		bindingDefs:    map[*binding]bool{},
		shorthand:      map[*binding]bool{},
		bindingReads:   map[*binding]bool{},
		constReads:     map[*constDecl]bool{},
		recordReads:    map[*recordType]bool{},
		moduleReads:    map[string]bool{},
		wordEdges:      map[*word][]*word{},
		wordUsed:       map[*word]bool{},
		names:          map[string]map[string]int{},
	}
}

// file collects one file's candidates, walks its tree, and resolves word
// reachability. body is non-nil for the entry file only.
func (u *unreadFile) file(words []*word, consts []*constDecl, records []*recordType, uses []use, body []*statement) {
	u.uses = uses
	for _, use := range uses {
		u.doctestUses[use.name] = use
	}
	u.recordById = map[string]*recordType{}
	for _, r := range records {
		if !strings.HasPrefix(r.name, "_") {
			continue
		}
		u.recordDefs = append(u.recordDefs, r)
		u.recordById[r.id()] = r
		u.doctestRecords[r.name] = r
	}
	for _, cd := range consts {
		if strings.HasPrefix(cd.name, "_") {
			u.constDefs = append(u.constDefs, cd)
			u.doctestConsts[cd.name] = cd
		}
	}
	for _, w := range words {
		if u.wordIsRoot(w) {
			u.useWord(w)
		} else {
			u.wordDefs = append(u.wordDefs, w)
			u.doctestWords[w.name] = w
		}
	}
	for _, w := range words {
		for i := range w.params {
			u.param(&w.params[i], w)
		}
		u.typeTokens(w.result, nil)
		u.walkStmts(w.body, w)
		u.walkDoctests(w)
	}
	for _, cd := range consts {
		u.typeTokens(cd.annotation, nil)
		u.walkExpr(cd.expr, nil)
	}
	for _, r := range records {
		u.recordTypes(r)
		for i := range r.fields {
			u.walkExpr(r.fields[i].defaultExpr, nil)
		}
		for i := range r.variants {
			for j := range r.variants[i].fields {
				u.walkExpr(r.variants[i].fields[j].defaultExpr, nil)
			}
		}
	}
	u.walkStmts(body, nil)
	u.spreadWordUses()
}

// wordIsRoot reports whether a word's body counts as a place that reads:
// public words another file may call, test words the runner invokes, and
// the entry point.
func (u *unreadFile) wordIsRoot(w *word) bool {
	return w.field != "" || !strings.HasPrefix(w.name, "_") || strings.HasPrefix(w.name, "test-") || w.name == "main"
}

func (u *unreadFile) param(p *parameter, w *word) {
	if p.binding != nil {
		u.bindingDefs[p.binding] = true
	}
	u.typeTokens(p.typ, nil)
	u.walkExpr(p.defaultExpr, w)
}

// recordTypes scans a type's written positions: a private type is read when
// another type names it, even without a constructor in sight. A record's
// own fields do not count as reads of itself.
func (u *unreadFile) recordTypes(r *recordType) {
	for i := range r.fields {
		u.typeTokens(r.fields[i].typ, r)
	}
	for i := range r.variants {
		for j := range r.variants[i].fields {
			u.typeTokens(r.variants[i].fields[j].typ, r)
		}
	}
	u.typeTokens(r.aliasTarget, r)
	u.typeTokens(r.aliasSource, r)
}

// typeTokens marks every declared type whose canonical id appears in typ as
// read. owner (the record the type belongs to) never counts from its own
// body. Annotations keep canonical ids after checking, so tokens — never
// source texts — answer.
func (u *unreadFile) typeTokens(typ valueType, owner *recordType) {
	if typ == "" {
		return
	}
	for _, token := range strings.FieldsFunc(string(typ), func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_' || r == '.' || r == '/')
	}) {
		record := u.recordById[token]
		if record == nil || record == owner {
			continue
		}
		u.readRecord(record)
	}
}

func (u *unreadFile) readRecord(r *recordType) {
	u.recordReads[r] = true
	if r.module != "" {
		u.moduleReads[r.origin()] = true
	}
}

// walkStmts walks one block. ctx is the word whose body the block belongs
// to, or nil at the top level and in the places a word's body cannot reach.
func (u *unreadFile) walkStmts(stmts []*statement, ctx *word) {
	for _, s := range stmts {
		if s == nil {
			continue
		}
		switch s.kind {
		case "let", "var":
			if s.binding != nil {
				u.bindingDefs[s.binding] = true
			}
		case "let-pattern":
			for i := range s.pattern {
				if s.pattern[i].binding != nil {
					u.bindingDefs[s.pattern[i].binding] = true
					if s.pattern[i].field == s.pattern[i].binding.name {
						u.shorthand[s.pattern[i].binding] = true
					}
				}
			}
		case "for", "for-collection", "for-lines", "for-console":
			if s.binding != nil {
				u.bindingDefs[s.binding] = true
			}
			if s.secondBinding != nil {
				u.bindingDefs[s.secondBinding] = true
			}
		}
		u.typeTokens(s.annotation, nil)
		u.walkExpr(s.expr, ctx)
		u.walkExpr(s.end, ctx)
		u.walkExpr(s.step, ctx)
		u.walkExpr(s.source, ctx)
		for _, step := range s.steps {
			u.walkExpr(step, ctx)
		}
		u.walkStmts(s.body, ctx)
		u.walkStmts(s.otherwise, ctx)
	}
}

// walkExpr walks one expression. A catch expression's own binding is a
// definition; every other resolved binding is a read.
func (u *unreadFile) walkExpr(x *expression, ctx *word) {
	if x == nil {
		return
	}
	if x.kind == "catch" && x.text != "" {
		if x.binding != nil {
			u.bindingDefs[x.binding] = true
		}
	} else if x.binding != nil {
		u.bindingReads[x.binding] = true
	}
	if x.word != nil {
		if x.word.module != "" {
			u.moduleReads[x.word.origin()] = true
		}
		if ctx == nil {
			u.useWord(x.word)
		} else {
			u.wordEdges[ctx] = append(u.wordEdges[ctx], x.word)
		}
	}
	if x.constDecl != nil {
		u.constReads[x.constDecl] = true
		if x.constDecl.module != "" {
			u.moduleReads[x.constDecl.origin()] = true
		}
	}
	if x.record != nil {
		u.readRecord(x.record)
	}
	u.walkExpr(x.left, ctx)
	u.walkExpr(x.right, ctx)
	for _, arg := range x.args {
		u.walkExpr(arg, ctx)
	}
	for i := range x.arms {
		arm := &x.arms[i]
		for pi := range arm.patterns {
			u.walkPattern(&arm.patterns[pi])
		}
		u.walkStmts(arm.body, ctx)
	}
	u.walkStmts(x.handler, ctx)
	if x.statement != nil {
		u.walkStmts([]*statement{x.statement}, ctx)
	}
	u.walkEntries(x.entries, ctx)
}

func (u *unreadFile) walkPattern(p *matchPattern) {
	if p == nil {
		return
	}
	if p.binding != nil {
		u.bindingDefs[p.binding] = true
	}
	for i := range p.fields {
		u.walkPattern(&p.fields[i])
	}
}

func (u *unreadFile) walkEntries(entries []*collectEntry, ctx *word) {
	for _, e := range entries {
		if e == nil {
			continue
		}
		if e.binding != nil {
			u.bindingDefs[e.binding] = true
		}
		if e.secondBinding != nil {
			u.bindingDefs[e.secondBinding] = true
		}
		u.walkExpr(e.expr, ctx)
		u.walkExpr(e.rangeEnd, ctx)
		u.walkExpr(e.rangeStep, ctx)
		u.walkEntries(e.body, ctx)
		u.walkEntries(e.otherwise, ctx)
	}
}

// walkDoctests counts the reads a word's doctests perform: a doctest runs
// the file's words, so a private helper a doctest exercises is used.
func (u *unreadFile) walkDoctests(w *word) {
	for _, t := range doctests(w) {
		prog, err := parse(w.pos.file, t.input+"\n")
		if err != nil || prog == nil {
			continue
		}
		u.readDoctestNames(prog)
	}
}

// readDoctestNames counts the names one parsed doctest writes: a doctest is
// plain text with no scope tree, so its parsed names answer against the
// file's own private declarations and its uses.
func (u *unreadFile) readDoctestNames(prog *Program) {
	var walkStmts func([]*statement)
	var walkEntries func([]*collectEntry)
	var walkExpr func(*expression)
	walkStmts = func(stmts []*statement) {
		for _, s := range stmts {
			if s == nil {
				continue
			}
			walkExpr(s.expr)
			walkExpr(s.end)
			walkExpr(s.step)
			for _, step := range s.steps {
				walkExpr(step)
			}
			for i := range s.pattern {
				u.readDoctestName(s.pattern[i].name)
			}
			walkStmts(s.body)
			walkStmts(s.otherwise)
		}
	}
	walkEntries = func(entries []*collectEntry) {
		for _, e := range entries {
			if e == nil {
				continue
			}
			walkExpr(e.expr)
			walkExpr(e.rangeEnd)
			walkExpr(e.rangeStep)
			walkEntries(e.body)
			walkEntries(e.otherwise)
		}
	}
	walkExpr = func(x *expression) {
		if x == nil {
			return
		}
		switch x.kind {
		case "name", "call", "variant":
			u.readDoctestName(x.text)
		}
		walkExpr(x.left)
		walkExpr(x.right)
		for _, arg := range x.args {
			walkExpr(arg)
		}
		for i := range x.arms {
			arm := &x.arms[i]
			for pi := range arm.patterns {
				u.readDoctestPattern(&arm.patterns[pi])
			}
			walkStmts(arm.body)
		}
		walkStmts(x.handler)
		if x.statement != nil {
			walkStmts([]*statement{x.statement})
		}
		walkEntries(x.entries)
	}
	walkStmts(prog.body)
}

func (u *unreadFile) readDoctestPattern(p *matchPattern) {
	if p == nil {
		return
	}
	if p.kind == "bind" || p.kind == "variant" {
		u.readDoctestName(p.name)
	}
	for i := range p.fields {
		u.readDoctestPattern(&p.fields[i])
	}
}

// readDoctestName counts one name a doctest writes: a declaration of this
// file, a variant or constructor of one, or a used module's qualified
// member.
func (u *unreadFile) readDoctestName(name string) {
	if name == "" {
		return
	}
	if w := u.doctestWords[name]; w != nil {
		u.useWord(w)
	}
	if cd := u.doctestConsts[name]; cd != nil {
		u.constReads[cd] = true
	}
	if record := u.doctestRecords[name]; record != nil {
		u.readRecord(record)
	}
	owner, rest, qualified := strings.Cut(name, ".")
	if !qualified {
		return
	}
	if use, ok := u.doctestUses[owner]; ok {
		u.moduleReads[use.key()] = true
		if m := u.moduleByName[use.key()]; m != nil {
			if w := m.words[rest]; w != nil {
				u.useWord(w)
			}
			if cd := m.consts[rest]; cd != nil {
				u.constReads[cd] = true
			}
		}
	}
	if record := u.doctestRecords[owner]; record != nil {
		u.readRecord(record)
	}
}

// useWord marks a word read at the top level — from statements, defaults,
// and constants — where its own body's reads count from the roots.
func (u *unreadFile) useWord(w *word) {
	if u.wordUsed[w] {
		return
	}
	u.wordUsed[w] = true
	u.wordQueue = append(u.wordQueue, w)
}

// spreadWordUses runs reachability over the call graph: a word is used when
// a root — the top level, or a public, test, or main word — reaches it,
// maybe through other words. Only self-reach, alone or in a cycle, fails to
// count.
func (u *unreadFile) spreadWordUses() {
	for i := 0; i < len(u.wordQueue); i++ {
		w := u.wordQueue[i]
		for _, callee := range u.wordEdges[w] {
			u.useWord(callee)
		}
	}
}

// warnings reports every candidate nothing reads, in source order.
func (u *unreadFile) warnings() []*diagnostic {
	var out []*diagnostic
	for b := range u.bindingDefs {
		if strings.HasPrefix(b.name, "_") {
			continue
		}
		if u.bindingReads[b] {
			continue
		}
		hint := unreadNameHint
		if u.shorthand[b] {
			// Every field has to stand in the pattern, under its own name.
			hint = fmt.Sprintf("write %s: _%s to keep the field and say that nothing reads it", b.name, b.name)
		}
		out = append(out, u.warning(b.pos, b.namePos, b.name, hint))
	}
	for _, w := range u.wordDefs {
		if u.wordUsed[w] {
			continue
		}
		out = append(out, u.warning(w.pos, w.pos, w.name, "remove it, or call it from somewhere that runs"))
	}
	for _, cd := range u.constDefs {
		if u.constReads[cd] {
			continue
		}
		out = append(out, u.warning(cd.pos, cd.pos, cd.name, "remove it, or read it from somewhere that runs"))
	}
	for _, r := range u.recordDefs {
		if u.recordReads[r] || u.written(r.pos.file, r.name) > 1 {
			continue
		}
		out = append(out, u.warning(r.pos, r.pos, r.name, "remove it, or construct it somewhere that runs"))
	}
	for _, use := range u.uses {
		if strings.HasPrefix(use.name, "_") || u.moduleReads[use.key()] || u.written(use.pos.file, use.name) > 1 {
			continue
		}
		out = append(out, u.warningSpan(use.pos, use.pos, use.end, use.name, "remove the use, or call one of its words"))
	}
	return out
}

// written counts how often a file's program text writes a name, alone or
// before a dot. The checker replaces an alias by its type and a type of
// another file by its own name, so a type annotation keeps no trace of the
// name that stands there: a type or a module that is written a second time
// counts as read. It misses an unread one now and then, and never tells
// anybody to remove one that is needed.
func (u *unreadFile) written(file, name string) int {
	if u.names[file] == nil {
		counts := map[string]int{}
		tokens, err := lex(file, u.sources[file])
		if err == nil {
			for _, t := range tokens {
				if t.kind == "name" {
					first, _, _ := strings.Cut(t.text, ".")
					counts[first]++
				}
			}
		}
		u.names[file] = counts
	}
	return u.names[file][name]
}

// warning builds one unread-name diagnostic at the name, which starts at
// namePos.
func (u *unreadFile) warning(pos, namePos position, name, hint string) *diagnostic {
	if namePos.line == 0 {
		return u.warningSpan(pos, pos, pos, name, hint)
	}
	spanEnd := namePos
	spanEnd.column += utf8.RuneCountInString(name)
	return u.warningSpan(namePos, namePos, spanEnd, name, hint)
}

func (u *unreadFile) warningSpan(pos, spanStart, spanEnd position, name, hint string) *diagnostic {
	d := &diagnostic{
		pos:       pos,
		code:      CodeUnreadName,
		severity:  "warning",
		message:   fmt.Sprintf("%s is never read", name),
		hint:      hint,
		spanStart: spanStart,
		spanEnd:   spanEnd,
	}
	if source, ok := u.sources[pos.file]; ok {
		annotate(d, source)
	}
	return d
}
