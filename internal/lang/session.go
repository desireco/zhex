package lang

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"
	"time"

	"zhex/internal/zhexrt"
)

// IsIncomplete reports a missing block, a still-open delimiter, or an
// unterminated text block.
func IsIncomplete(err error) bool {
	d, ok := err.(*diagnostic)
	return ok && (d.code == CodeExpectedIndent || d.code == CodeUnclosedDelimiter || d.code == CodeUnterminatedTextBlock)
}

// DelimiterIndent reports the editable continuation indentation for an open
// delimiter or an unterminated text block: the opening line's indentation,
// one level deeper for a delimiter (its body indents) and unchanged for a
// text block (whose lines carry their own).
func DelimiterIndent(source string, err error) (int, bool) {
	d, ok := err.(*diagnostic)
	if !ok {
		return 0, false
	}
	if d.code == CodeUnterminatedTextBlock {
		lines := strings.Split(source, "\n")
		if d.pos.line < 1 || d.pos.line > len(lines) {
			return 0, false
		}
		line := lines[d.pos.line-1]
		return len(line) - len(strings.TrimLeft(line, " ")), true
	}
	if d.code != CodeUnclosedDelimiter {
		return 0, false
	}
	lines := strings.Split(source, "\n")
	if d.pos.line < 1 || d.pos.line > len(lines) {
		return 0, false
	}
	line := lines[d.pos.line-1]
	return len(line) - len(strings.TrimLeft(line, " ")) + 4, true
}

// LastStatementIndent reports the leading indentation of the last logical
// statement, ignoring physical line breaks inside delimiters.
func LastStatementIndent(source string) (int, bool) {
	tokens, err := lex("", source)
	if err != nil {
		return 0, false
	}
	first, last := 0, 0
	for _, token := range tokens {
		switch token.kind {
		case "indent", "dedent", "eof":
		case "newline":
			if first != 0 {
				last = first
				first = 0
			}
		default:
			if first == 0 {
				first = token.pos.line
			}
		}
	}
	lines := strings.Split(source, "\n")
	if last < 1 || last > len(lines) {
		return 0, false
	}
	line := lines[last-1]
	return len(line) - len(strings.TrimLeft(line, " ")), true
}

// Session is a REPL: an interactive run whose word definitions, top-level
// names, values, and adopted modules survive from one entry to the next.
// One Session is driven from one goroutine at a time: its state is shared
// without locking, so a driver that works across goroutines serializes the
// calls itself.
type Session struct {
	input       *bufio.Reader
	output      io.Writer
	diagnostics io.Writer
	trace       io.Writer // nil disables the JSONL step-event stream
	scope       *scope
	records     map[string]*recordType
	consts      map[string]*constDecl
	words       map[string]*word   // own words plus adopted words under qualified names
	modules     map[string]*module // adopted modules, keyed by use name
	uses        []use              // the use directives named directly; a module's own imports do not count
	sources     map[string]string  // every adopted module's text, for annotated errors
	frame       map[*binding]value

	resolve      func(name string) (ModuleSource, bool)
	active       []*scope       // scopes of in-flight entries: a driver entry keeps its bindings framed across nested Enters
	seam         bool           // RegisterReplSeam ran: the repl vocabulary is live and reserved against shadowing
	cancel       *zhexrt.Cancel // cooperative cancellation installed by the CLI around entries
	syncInput    bool           // program read-line stays synchronous with no line pump (SetSynchronousInput); waits like duration.sleep still see cancel
	inputIsStdin bool           // the session's reader wraps the process's standard input
	rawInput     *bufio.Reader  // optional raw byte reader for terminal.read-key when input wraps an editor
	pump         *pumpSlot      // shared single-reader pump; nil until an interruptible read-line runs
	recordOrder  []string       // session-declared type names in adoption order, for Export
	constOrder   []string       // session-declared const names in adoption order, for Export
	wordOrder    []string       // own word names in adoption order, for Export
}

// NewSession shares input's buffer when it is already buffered, mirroring
// Program.RunWithTrace, so prompts and entries read one stream in order.
// resolve supplies each use entry's module, following the sibling
// <name>.zhex convention against the REPL's working directory; nil rejects
// every use with use-missing.
func NewSession(input io.Reader, output, trace io.Writer, resolve func(name string) (ModuleSource, bool)) *Session {
	reader, ok := input.(*bufio.Reader)
	if !ok {
		reader = bufio.NewReader(input)
	}
	return &Session{
		input:        reader,
		inputIsStdin: input == os.Stdin,
		output:       output,
		diagnostics:  io.Discard,
		trace:        trace,
		scope:        newScope(nil),
		records:      make(map[string]*recordType),
		consts:       make(map[string]*constDecl),
		words:        make(map[string]*word),
		modules:      make(map[string]*module),
		sources:      make(map[string]string),
		frame:        make(map[*binding]value),
		resolve:      resolve,
	}
}

// SetDiagnostics routes console.fail output; nil discards it.
func (s *Session) SetDiagnostics(output io.Writer) {
	if output == nil {
		output = io.Discard
	}
	s.diagnostics = output
}

// SetCancel installs the session's cooperative cancellation state. Passing
// nil disables cancellation for later entries, but once a line pump exists it
// stays the sole reader and later reads continue through it without
// cancellation, so no abandoned read can race a direct reader.
func (s *Session) SetCancel(cancel *zhexrt.Cancel) {
	s.cancel = cancel
}

// SetSynchronousInput keeps program read-line synchronous on the session's
// reader instead of spawning a LinePump when cancellation is installed, for
// hosts whose own editor owns the terminal reader (the interactive REPL, so
// an abandoned pumped read can never race it). Cancellation applies to the
// read as in any session — a pending signal is consumed before the prompt and
// a raw-mode Ctrl-C during the read reports cancelled — and a cancel installed
// with SetCancel also interrupts waits that never touch the terminal, such as
// duration.sleep. It must be set before the first entry and stays for the
// session's life.
func (s *Session) SetSynchronousInput() {
	s.syncInput = true
}

// SynchronousInput reports whether program reads stay synchronous.
func (s *Session) SynchronousInput() bool {
	return s.syncInput
}

// SetRawInput records the raw byte reader backing the session (used by
// terminal.read-key when the session's program input wraps a line editor) and
// whether that stream is the process's standard input.
func (s *Session) SetRawInput(reader *bufio.Reader, isStdin bool) {
	s.rawInput = reader
	s.inputIsStdin = isStdin
}

// Close releases the session's line-pump worker, if one was created.
func (s *Session) Close() {
	if s.pump != nil && s.pump.pump != nil {
		s.pump.pump.Close()
	}
}

// ReadLine reads one prompt line through the session's shared line pump when
// it exists, so a piped REPL prompt never races an abandoned program read. It
// does not consume cancellation.
func (s *Session) ReadLine() (string, error) {
	if s.pump != nil && s.pump.pump != nil {
		line, err, _ := s.pump.pump.ReadLine(nil)
		return line, err
	}
	return s.input.ReadString('\n')
}

// usedDirectly reports whether a use directive with the same import origin
// already named this module: use std/math and use math bind the same local
// name, so only a matching origin makes a repeat use a no-op.
func (s *Session) usedDirectly(u use) bool {
	for _, known := range s.uses {
		if known.key() == u.key() && known.name == u.name {
			return true
		}
	}
	return false
}

// Enter checks and runs one source entry against the session state. A check
// error adopts nothing; a runtime error stops the entry but keeps effects
// already performed. On success the entry's words, modules, and names are
// adopted and the entry's last value is echoed (empty for Unit).
func (s *Session) Enter(source string) (string, error) {
	// A nested repl.enter/repl.load runs inside this entry's runtime, which
	// starts at depth 0, so the engine's word-call depth limit cannot see the
	// recursion — cap concurrent entries instead of exhausting the Go stack.
	if len(s.active) >= 64 {
		return "", annotate(withHint(
			errorAt(position{file: "repl", line: 1, column: 1}, CodeDepthLimit, "repl entry nesting limit of 64 exceeded"),
			"rewrite the nested repl.enter calls as a while loop — loops have no entry nesting limit"), source)
	}
	p, err := parse("repl", source)
	if err != nil {
		return "", annotate(err, source)
	}
	if p.needs != nil {
		return "", annotate(withHint(errorAt(p.needs.pos, CodeNeedsLocation, "a needs line belongs to a file, and the REPL has none"),
			"leave it out; words shows what each word needs"), source)
	}
	if err := s.seamReject(p); err != nil {
		return "", annotate(err, source)
	}
	sources := make(map[string]string, len(s.sources)+1)
	for path, text := range s.sources {
		sources[path] = text
	}
	sources["repl"] = source
	// A shallow copy keeps a failed entry from defining words; dropping the
	// names this entry redefines lets a redefinition replace the old word.
	words := make(map[string]*word, len(s.words)+len(p.words))
	for name, w := range s.words {
		words[name] = w
	}
	var redefined []string
	// Only this entry's new direct uses adopt; a repeat use is a no-op, and a
	// module another module imported stays invisible until named directly.
	var fresh []use
	seen := make(map[string]bool)
	for _, u := range p.uses {
		for _, known := range s.uses {
			if known.name == u.name && known.key() != u.key() {
				return "", annotate(duplicateModuleError(u, known.key()), source)
			}
		}
		if !s.usedDirectly(u) && !seen[u.name+"\x00"+u.key()] {
			fresh = append(fresh, u)
			seen[u.name+"\x00"+u.key()] = true
		}
	}
	modules, err := s.adopt(fresh, words, &redefined, sources, p)
	if err != nil {
		return "", err
	}
	for _, w := range p.words {
		if words[w.name] != nil {
			delete(words, w.name)
			redefined = append(redefined, w.name)
		}
	}
	// The words made of `_.name` belong to their entry: they are called
	// through what the entry keeps and never by name, so they do not join.
	allUses := make([]use, 0, len(s.uses)+len(fresh))
	allUses = append(allUses, s.uses...)
	allUses = append(allUses, fresh...)
	uses := useNames(allUses)
	records := make(map[string]*recordType, len(s.records)+len(p.records))
	for name, record := range s.records {
		records[name] = record
	}
	for _, u := range allUses {
		if m := modules[u.key()]; m != nil {
			for _, record := range m.recordOrder {
				if !strings.HasPrefix(record.name, "_") {
					records[u.name+"."+record.name] = record
					records[record.id()] = record
				}
			}
		}
	}
	all := collectRecords(modules)
	for _, record := range s.records {
		all[record.id()] = record
	}
	consts := make(map[string]*constDecl, len(s.consts)+len(p.consts))
	for name, cd := range s.consts {
		consts[name] = cd
	}
	c := checker{words: words, consts: consts, types: namedTypeRegistry{visible: records, all: all}, modules: modules, moduleScope: moduleScope(modules, allUses), uses: uses}
	env := newScope(s.scope)
	s.active = append(s.active, env)
	// pop leaves the active stack before this entry's own prune, so a failed
	// entry's dead bindings drop while outer in-flight entries stay framed.
	pop := func() { s.active = s.active[:len(s.active)-1] }
	typ, err := c.checkProgram(p, env)
	if err != nil {
		pop()
		return "", annotate(err, source)
	}
	// Existing compiled callers retain word pointers. Reject incompatible
	// redefinitions before executing or adopting anything in this entry.
	for _, w := range p.words {
		if previous := s.words[w.name]; previous != nil {
			same := previous.result == w.result && len(previous.params) == len(w.params)
			if same {
				for i := range w.params {
					if previous.params[i].typ != w.params[i].typ {
						same = false
						break
					}
				}
			}
			if !same {
				pop()
				return "", annotate(errorAt(w.pos, CodeWordResult, "cannot redefine %q with a different signature in the REPL", w.name), source)
			}
		}
	}
	// A runtime per entry resets the recursion depth but keeps the session frame.
	if s.cancel != nil && !s.syncInput && s.pump == nil {
		s.pump = &pumpSlot{}
	}
	r := runtime{input: s.input, output: s.output, diagnostics: s.diagnostics, trace: s.trace, records: c.types.all, cancel: s.cancel, syncInput: s.syncInput, pump: s.pump, inputIsStdin: s.inputIsStdin, rawInput: s.rawInput}
	if r.trace != nil {
		r.traceStart = time.Now()
	}
	// A raw-mode entry restores cooked mode at its end, normal or error, so
	// the next prompt starts from the same terminal state.
	defer zhexrt.RestoreTerminalBestEffort()
	sessionFrame := frame{extras: s.frame}
	v, err := r.block(p.body, &sessionFrame)
	// A top-level defer runs at the end of its entry, normal or error, and
	// never leaks into the next entry (#348).
	err = r.drainDefers(0, err)
	if err != nil {
		err = unwrapPropagation(err)
		pop()
		s.pruneFrame()
		return "", annotateSource(err, sources)
	}
	pop()
	// Merge this entry's adoptions into the current state rather than
	// replacing it: a nested Enter (the repl seam) may have adopted words,
	// modules, or names while this entry ran, and the entry's own definitions
	// win on collision. The order slices record this entry's additions.
	s.words = s.mergeWords(p, fresh, modules)
	s.consts = s.mergeConsts(p)
	s.records = s.mergeRecords(p, fresh, modules)
	s.modules = s.mergeModules(modules)
	s.uses = s.mergeUses(fresh)
	s.sources = s.mergeSources(sources, source)
	s.adoptScope(env)
	for _, cd := range p.consts {
		if !containsName(s.constOrder, cd.name) {
			s.constOrder = append(s.constOrder, cd.name)
		}
	}
	for _, w := range p.words {
		if w.field == "" && !containsName(s.wordOrder, w.name) {
			s.wordOrder = append(s.wordOrder, w.name)
		}
	}
	for _, record := range p.records {
		if !containsName(s.recordOrder, record.name) {
			s.recordOrder = append(s.recordOrder, record.name)
		}
	}
	s.pruneFrame()
	for _, name := range redefined {
		fmt.Fprintf(s.output, "redefined %s\n", name)
	}
	return traceValue(v, typ), nil
}

// mergeWords layers this entry's own words and fresh module adoptions over
// the current session words, keeping anything a nested Enter adopted.
func (s *Session) mergeWords(p *Program, fresh []use, modules map[string]*module) map[string]*word {
	merged := make(map[string]*word, len(s.words)+len(p.words))
	for name, w := range s.words {
		merged[name] = w
	}
	for _, w := range p.words {
		if w.field == "" {
			merged[w.name] = w
		}
	}
	for _, u := range fresh {
		if m := modules[u.key()]; m != nil {
			for _, w := range m.order {
				if !strings.HasPrefix(w.name, "_") {
					merged[u.name+"."+w.name] = w
				}
			}
		}
	}
	return merged
}

// mergeConsts layers this entry's declared constants over the current session constants.
func (s *Session) mergeConsts(p *Program) map[string]*constDecl {
	merged := make(map[string]*constDecl, len(s.consts)+len(p.consts))
	for name, cd := range s.consts {
		merged[name] = cd
	}
	for _, cd := range p.consts {
		merged[cd.name] = cd
	}
	return merged
}

// mergeRecords layers this entry's declared types and fresh modules' public
// types over the current session records.
func (s *Session) mergeRecords(p *Program, fresh []use, modules map[string]*module) map[string]*recordType {
	merged := make(map[string]*recordType, len(s.records)+len(p.records))
	for id, record := range s.records {
		merged[id] = record
	}
	for _, record := range p.records {
		merged[record.id()] = record
	}
	for _, u := range fresh {
		if m := modules[u.key()]; m != nil {
			for _, record := range m.recordOrder {
				if !strings.HasPrefix(record.name, "_") {
					merged[u.name+"."+record.name] = record
					merged[record.id()] = record
				}
			}
		}
	}
	return merged
}

// mergeModules keeps every loaded module, including ones a nested Enter loaded.
func (s *Session) mergeModules(modules map[string]*module) map[string]*module {
	merged := make(map[string]*module, len(s.modules)+len(modules))
	for name, m := range s.modules {
		merged[name] = m
	}
	for name, m := range modules {
		merged[name] = m
	}
	return merged
}

// mergeUses appends this entry's fresh direct uses without duplicating an
// import origin a nested Enter already adopted.
func (s *Session) mergeUses(fresh []use) []use {
	uses := append([]use{}, s.uses...)
	for _, u := range fresh {
		dup := false
		for _, known := range uses {
			if known.key() == u.key() && known.name == u.name {
				dup = true
				break
			}
		}
		if !dup {
			uses = append(uses, u)
		}
	}
	return uses
}

// mergeSources keeps every adopted file's text, current entries first.
func (s *Session) mergeSources(sources map[string]string, source string) map[string]string {
	merged := make(map[string]string, len(s.sources)+1)
	for path, text := range s.sources {
		merged[path] = text
	}
	for path, text := range sources {
		if merged[path] == "" {
			merged[path] = text
		}
	}
	merged["repl"] = source
	return merged
}

func containsName(names []string, name string) bool {
	for _, candidate := range names {
		if candidate == name {
			return true
		}
	}
	return false
}

// adoptScope flattens the entry's scope into the session state. The entry's
// bindings shadow the previous ones, and bindings a nested Enter adopted
// while this entry was running stay adopted: the merge walks the current
// state, not the parent chain the entry captured at check time.
func (s *Session) adoptScope(env *scope) {
	bindings := map[string]*binding{}
	collect := func(head *scope) {
		for current := head; current != nil; current = current.parent {
			for name, binding := range current.bindings {
				if bindings[name] == nil {
					bindings[name] = binding
				}
			}
		}
	}
	collect(env)
	collect(s.scope)
	s.scope = &scope{bindings: bindings}
}

// pruneFrame drops values for bindings no longer visible to future entries.
// Existing binding values and shared-object mutations survive runtime failures.
// In-flight entries' scopes stay framed (a driver entry looping over nested
// Enters would otherwise lose its state) without joining the adopted scope, so
// later entries still cannot name a driver's bindings.
func (s *Session) pruneFrame() {
	bindings := map[string]*binding{}
	visible := map[*binding]bool{}
	for current := s.scope; current != nil; current = current.parent {
		for name, binding := range current.bindings {
			if bindings[name] == nil {
				bindings[name] = binding
				visible[binding] = true
			}
		}
	}
	for _, entry := range s.active {
		for current := entry; current != nil; current = current.parent {
			for _, binding := range current.bindings {
				visible[binding] = true
			}
		}
	}
	for binding := range s.frame {
		if !visible[binding] {
			delete(s.frame, binding)
		}
	}
	// Flattening also prevents empty and shadowed entry scopes from retaining
	// old bindings indefinitely. Binding identities remain stable.
	s.scope = &scope{bindings: bindings}
}

// adopt loads the entry's fresh use directives through the session's
// resolver and checks each newly loaded module's bodies, then merges the
// named modules' importable words, qualified, into words. The merge walks
// the modules map, not the freshly loaded set — a module first loaded
// transitively is already in the map when a later use names it directly. A
// qualified name that replaces an existing session word is noted in
// redefined — the REPL replaces instead of rejecting.
func (s *Session) adopt(fresh []use, words map[string]*word, redefined *[]string, sources map[string]string, p *Program) (map[string]*module, error) {
	known := make(map[string]*module, len(s.modules))
	for name, m := range s.modules {
		known[name] = m
	}
	modules, order, err := loadModules(fresh, known, "", s.resolve, missingInWorkingDirectory, sources)
	if err != nil {
		return nil, annotateSource(err, sources)
	}
	uses := make([]string, 0, len(s.uses)+len(fresh))
	for _, u := range s.uses {
		uses = append(uses, u.name)
	}
	for _, u := range fresh {
		uses = append(uses, u.name)
	}
	allUses := make([]use, 0, len(s.uses)+len(fresh))
	allUses = append(allUses, s.uses...)
	allUses = append(allUses, fresh...)
	context := &inferenceSession{words: words, consts: s.consts, records: s.records, scope: s.scope, uses: uses, moduleScope: moduleScope(modules, allUses)}
	if err := inferModuleParameters(p, modules, order, context); err != nil {
		return nil, annotateSource(err, sources)
	}
	allRecords := collectRecords(modules)
	for _, record := range s.records {
		allRecords[record.id()] = record
	}
	for _, record := range p.records {
		allRecords[record.id()] = record
	}
	c := &checker{modules: modules, types: namedTypeRegistry{all: allRecords}}
	for _, m := range order {
		c.module, c.words, c.consts, c.uses = m.key(), m.words, make(map[string]*constDecl), useNames(m.uses)
		c.moduleScope = moduleScope(modules, m.uses)
		c.types.visible = c.importedRecords(c.uses)
		if err := c.registerRecords(m.recordOrder); err != nil {
			return nil, annotateSource(err, sources)
		}
		if err := c.registerConsts(m.constOrder); err != nil {
			return nil, annotateSource(err, sources)
		}
		if err := c.checkWordNames(m.order); err != nil {
			return nil, annotateSource(err, sources)
		}
		if err := c.checkConsts(m.constOrder); err != nil {
			return nil, annotateSource(err, sources)
		}
		c.keepMade = func(made []*word) { m.order = append(m.order, made...) }
		if err := c.checkWords(m.order); err != nil {
			return nil, annotateSource(err, sources)
		}
		if err := checkConstWords(m.constOrder); err != nil {
			return nil, annotateSource(err, sources)
		}
		if err := c.checkRecordDefaults(m.recordOrder); err != nil {
			return nil, annotateSource(err, sources)
		}
		if err := checkNeeds(m.needs, m.fileNodes()); err != nil {
			return nil, annotateSource(err, sources)
		}
		if err := checkUseNeeds(m.pkg, m.external, m.uses, modules); err != nil {
			return nil, annotateSource(err, sources)
		}
	}
	if err := c.unusedValueError(); err != nil {
		return nil, annotateSource(err, sources)
	}
	if err := checkUseNeeds("", false, fresh, modules); err != nil {
		return nil, annotateSource(err, sources)
	}
	for _, u := range fresh {
		m := modules[u.key()]
		for _, w := range m.order {
			if strings.HasPrefix(w.name, "_") {
				continue
			}
			name := u.name + "." + w.name
			if words[name] != nil {
				*redefined = append(*redefined, name)
			}
			words[name] = w
		}
	}
	return modules, nil
}

// missingInWorkingDirectory is the REPL's use-missing: its resolver reads
// <name>.zhex from the working directory; std/ misses report the shipped list.
func missingInWorkingDirectory(u use, _ string) error {
	if u.std {
		return missingStdModule(u)
	}
	return withSpanRange(withHint(errorAt(u.pos, CodeUseMissing, "module %q not found; searched %s", u.name, u.name+".zhex"),
		missingModuleHint(u.name, fmt.Sprintf("create %s in the working directory, or fix the module name", u.name+".zhex"))), u.pos, u.end)
}

// Words lists the session's word signatures, sorted by name; a module's
// word carries its module prefix, and what a word needs from outside and its
// ## doc lines stand indented beneath the signature. Per-run host words stay
// unlisted.
func (s *Session) Words() []string {
	sigs := make([]string, 0, len(s.words))
	for key, w := range s.words {
		if w.host != nil {
			continue
		}
		name := key
		params := make([]string, len(w.params))
		for i, param := range w.params {
			params[i] = fmt.Sprintf("%s: %s", param.name, param.typ)
			if param.defaultExpr != nil {
				params[i] += " = ..."
			}
		}
		sig := fmt.Sprintf("%s(%s) -> %s", name, strings.Join(params, ", "), w.result)
		if line := needsLine(needsOf(wordNodes(w)...)); line != "" {
			sig += "\n    " + line
		}
		if w.doc != "" {
			// A doc prints indented four spaces under its signature; a blank
			// doc line stays blank rather than carrying trailing spaces.
			for _, line := range strings.Split(w.doc, "\n") {
				if line != "" {
					line = "    " + line
				}
				sig += "\n" + line
			}
		}
		sigs = append(sigs, sig)
	}
	sort.Strings(sigs)
	return sigs
}
