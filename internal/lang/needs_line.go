package lang

import (
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"
)

// The needs line of a file (#554): `needs file, clock` at its top says which
// services its code may reach, `needs nothing` that it may reach none. It is
// checked once the file itself is, over what needsOf knows. `needs` is no
// reserved word: only this line at this place reads as one.

type needsLimit struct {
	pos, end position
	services []namedService // none in `needs nothing`
	line     string         // how the limit is written
}

type namedService struct {
	name string
	pos  position
}

// needsAhead reports a line of the shape `needs name` or `needs name, ...`.
func (p *parser) needsAhead() bool {
	if !p.at("needs") || p.depth != 0 || p.tokens[p.index+1].kind != "name" {
		return false
	}
	switch p.tokens[p.index+2].kind {
	case "newline", "eof", ",":
		return true
	}
	return false
}

// lateNeeds reports a needs line below the top of its file. A program may
// have a word named needs, so only real services count here.
func (p *parser) lateNeeds() bool {
	name := p.tokens[min(p.index+1, len(p.tokens)-1)].text
	return p.needsAhead() && p.startsLine(p.index) && (name == "nothing" || slices.Contains(services, name))
}

func needsLocation(pos position) error {
	return withHint(errorAt(pos, CodeNeedsLocation, "the needs line stands at the top of a file, before its words, types, constants and statements"),
		"move it up beside the use lines")
}

func (p *parser) parseNeeds() *needsLimit {
	pos := p.take().pos
	limit := p.parseNeedsServices(pos)
	if !p.at("eof") {
		p.require("newline")
	}
	return limit
}

// parseNeedsServices reads `nothing` or a comma-separated service list after
// `needs`, shared by top-level `needs ...` and `use <mod> needs ...`.
func (p *parser) parseNeedsServices(pos position) *needsLimit {
	limit := &needsLimit{pos: pos}
	nothing := false
	for {
		t := p.require("name")
		service := namedService{t.text, t.pos}
		switch {
		case t.text == "nothing":
			nothing = true
		case !slices.Contains(services, t.text):
			hint := suggestHint(t.text, services)
			if hint == "" {
				hint = "the services are " + strings.Join(services, ", ") + ", or write needs nothing"
			}
			panic(withSpanRange(withHint(errorAt(t.pos, CodeNeedsService, "%s is no service", t.text), hint), t.pos, t.end))
		case slices.ContainsFunc(limit.services, func(s namedService) bool { return s.name == t.text }):
			panic(withSpanRange(withHint(errorAt(t.pos, CodeNeedsService, "%s stands twice in the needs line", t.text), "take one of them out"), t.pos, t.end))
		default:
			limit.services = append(limit.services, service)
		}
		if !p.accept(",") {
			break
		}
	}
	limit.end = p.lastEnd()
	if nothing && len(limit.services) > 0 {
		panic(withSpanRange(withHint(errorAt(limit.pos, CodeNeedsService, "needs nothing stands alone"), "take nothing out, or the services"), limit.pos, limit.end))
	}
	limit.line = limitLine(limit.names())
	return limit
}

func (l *needsLimit) names() []string {
	names := make([]string, len(l.services))
	for i, service := range l.services {
		names[i] = service.name
	}
	return names
}

func limitLine(needs []string) string {
	if len(needs) == 0 {
		return "needs nothing"
	}
	return needsLine(needs)
}

// excess is a place of a file that reaches a service its limit leaves out.
type excess struct {
	way     []needUse // from the place in the file to the host word
	service string
}

// firstExcess looks for such a place, the first in the file. The way does not
// lead through other code of the file, which has places of its own.
func firstExcess(nodes []needNode, allowed []string) *excess {
	// done holds the code of the file itself and everything that is known to
	// stay within the limit, so that nothing is walked twice.
	done := map[needNode]bool{}
	for _, node := range nodes {
		done[node] = true
	}
	var first *excess
	for _, node := range nodes {
		var walk needsWalk
		walk.node(node)
		for _, use := range walk.uses {
			if first != nil && !before(use.pos, first.way[0].pos) {
				continue
			}
			if found := excessBehind(use, allowed, done); found != nil {
				first = found
			}
		}
	}
	return first
}

func before(a, b position) bool {
	return a.line < b.line || a.line == b.line && a.column < b.column
}

// excessBehind follows one use, breadth first, so that the way is a short
// one. When all behind it stays within the limit, that is added to done.
func excessBehind(use needUse, allowed []string, done map[needNode]bool) *excess {
	seen := map[needNode]bool{}
	queue := [][]needUse{{use}}
	for len(queue) > 0 {
		way := queue[0]
		queue = queue[1:]
		last := way[len(way)-1]
		if last.to == nil {
			for _, service := range hostServices[last.name] {
				if !slices.Contains(allowed, service) {
					return &excess{way, service}
				}
			}
			continue
		}
		if seen[last.to] || done[last.to] {
			continue
		}
		seen[last.to] = true
		var walk needsWalk
		walk.node(last.to)
		for _, next := range walk.uses {
			queue = append(queue, append(slices.Clone(way), next))
		}
	}
	for node := range seen {
		done[node] = true
	}
	return nil
}

// checkLimit refuses the first place that reaches past the allowed services.
// limit says who allows them, and fix how to write the services that are
// needed.
func checkLimit(nodes []needNode, allowed []string, limit string, fix func(needs []string) string) error {
	found := firstExcess(nodes, allowed)
	if found == nil {
		return nil
	}
	first := found.way[0]
	names := make([]string, len(found.way))
	for i, use := range found.way {
		names[i] = use.name
	}
	way := ""
	if len(names) > 1 {
		way = " (" + strings.Join(names, " → ") + ")"
	}
	var needs []string
	has := needsOf(nodes...)
	for _, service := range services {
		if slices.Contains(allowed, service) || slices.Contains(has, service) {
			needs = append(needs, service)
		}
	}
	end := first.pos
	end.column += utf8.RuneCountInString(first.name)
	return withSpanRange(withHint(errorAt(first.pos, CodeNeedsLimit, "%s needs %s%s, and %s", first.name, found.service, way, limit), fix(needs)), first.pos, end)
}

// checkNeeds holds a checked file to its needs line.
func checkNeeds(limit *needsLimit, nodes []needNode) error {
	if limit == nil {
		return nil
	}
	return checkLimit(nodes, limit.names(), "this file says "+limit.line, func(needs []string) string {
		return fmt.Sprintf("take this out of the file, or write %s at its top", limitLine(needs))
	})
}

// checkUseNeeds enforces per-import capability limits (`use pkg needs ...`).
// External packages (installed from zhex.mod) default to `needs nothing` when
// imported across a package boundary, so a package — or anything it brings in —
// cannot reach the outside until the importing file allows it explicitly (#202).
func checkUseNeeds(importerPkg string, importerExternal bool, uses []use, modules map[string]*module) error {
	for _, u := range uses {
		m := modules[u.key()]
		if m == nil {
			continue
		}
		sameExternalPkg := importerExternal && m.external && importerPkg != "" && importerPkg == m.pkg
		var allowed []string
		var limitDesc string
		switch {
		case u.needs != nil:
			allowed = u.needs.names()
			limitDesc = fmt.Sprintf("use %s says %s", u.target(), u.needs.line)
		case m.external && !sameExternalPkg:
			allowed = []string{}
			limitDesc = fmt.Sprintf("package %s allows nothing by default", u.target())
		default:
			continue
		}
		if err := checkLimit(m.fileNodes(), allowed, limitDesc, func(needs []string) string {
			extra := ""
			if slices.Contains(needs, "proc") {
				extra = " (note: proc lets a package run any external program)"
			}
			return fmt.Sprintf("write use %s %s if you trust it, or remove the call%s", u.target(), limitLine(needs), extra)
		}); err != nil {
			return err
		}
	}
	return nil
}

// ParseServices reads the limit of `--needs=file,clock` and `--needs=nothing`.
func ParseServices(text string) ([]string, error) {
	if text == "nothing" {
		return []string{}, nil
	}
	names := strings.Split(text, ",")
	for _, name := range names {
		if !slices.Contains(services, name) {
			return nil, fmt.Errorf("--needs takes services with commas between them, and %q is none; the services are %s, or write --needs=nothing", name, strings.Join(services, ", "))
		}
	}
	return names, nil
}

// WithinNeeds holds a checked program to a limit given from outside.
func WithinNeeds(p *Program, allowed []string) error {
	err := checkLimit(p.fileNodes(), allowed, "this run allows "+strings.TrimPrefix(limitLine(allowed), "needs "), func(needs []string) string {
		return "take this out of the program, or allow it with --needs=" + strings.Join(needs, ",")
	})
	if err != nil {
		return annotateSource(err, p.sources)
	}
	return nil
}

// ProgramNeeds compiles a file and returns the sorted list of host services
// (file, net, proc, env, console, terminal, clock, random) reachable from it.
func ProgramNeeds(entryPath, entrySource string, resolve func(string) (ModuleSource, bool)) ([]string, error) {
	p, err := CompileModules(entryPath, entrySource, resolve)
	if err != nil {
		return nil, err
	}
	return needsOf(p.fileNodes()...), nil
}

// unneeded warns of each service in the line that nothing in the file needs.
func (u *unreadFile) unneeded(limit *needsLimit, nodes []needNode) []*diagnostic {
	if limit == nil {
		return nil
	}
	var out []*diagnostic
	needs := needsOf(nodes...)
	for _, service := range limit.services {
		if slices.Contains(needs, service.name) {
			continue
		}
		end := service.pos
		end.column += utf8.RuneCountInString(service.name)
		d := u.warningSpan(service.pos, service.pos, end, service.name, "write "+limitLine(needs))
		d.code = CodeUnneededService
		d.message = fmt.Sprintf("nothing in this file needs %s", service.name)
		out = append(out, d)
	}
	return out
}
