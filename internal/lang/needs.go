package lang

import "strings"

// What a word needs from outside the program (#553). A service is a group of
// host words that reach the same thing outside; a word needs a service when
// its body, or anything its body names, calls such a host word. Nothing is
// written in the program: the tools ask here, on the checked tree, so that a
// check that nobody asks costs nothing.

// services lists the services in the order they are shown.
var services = []string{"file", "net", "proc", "env", "console", "terminal", "clock", "random"}

// hostServices gives the services of each host word that reaches outside.
// A host word stands either here or in pureHostWords.
var hostServices = map[string][]string{
	"file.read": {"file"}, "file.read-bytes": {"file"}, "file.read-lossy": {"file"}, "file.open": {"file"}, "file.open-bytes": {"file"},
	"file.read-line": {"file"}, "file.read-chunk": {"file"}, "file.close": {"file"}, "file.write": {"file"}, "file.write-bytes": {"file"},
	"file.stream": {"file"}, "file.list": {"file"}, "file.exists": {"file"}, "file.size": {"file"}, "file.modified": {"file"}, "file.free-space": {"file"},
	"file.make-folder": {"file"}, "file.make-temp-folder": {"file"}, "file.delete": {"file"}, "file.delete-tree": {"file"}, "file.move": {"file"}, "file.sync": {"file"},
	"file.set-mode": {"file"}, "file.write-private": {"file"}, "file.make-folder-private": {"file"}, "file.lock": {"file"}, "file.unlock": {"file"},

	"net.fetch": {"net"}, "net.read-line": {"net"}, "net.read-chunk": {"net"}, "net.close": {"net"}, "net.close-response": {"net"},
	"net.listen": {"net"}, "net.accept": {"net"}, "net.respond": {"net"}, "net.respond-stream": {"net"}, "net.write-chunk": {"net"}, "net.finish-response": {"net"},
	"net.close-request": {"net"}, "net.close-listener": {"net"},

	"proc.run": {"proc"}, "proc.open-url": {"proc"}, "proc.spawn": {"proc"}, "proc.write-line": {"proc"}, "proc.write-bytes": {"proc"}, "proc.close-stdin": {"proc"},
	"proc.read-line": {"proc"}, "proc.wait": {"proc"}, "proc.ended": {"proc"}, "proc.kill": {"proc"},

	// env.load reads a file and puts what it finds into the environment.
	"env.get": {"env"}, "env.all": {"env"}, "env.load": {"file", "env"},

	"print": {"console"}, "read-line": {"console"}, "console.arg": {"console"}, "console.args": {"console"}, "console.args-count": {"console"},
	"console.lines": {"console"}, "console.read-all": {"console"}, "console.exit": {"console"}, "console.fail": {"console"},
	"console.err": {"console"}, "console.write": {"console"}, "console.err-write": {"console"},

	"terminal.stdin-is-tty": {"terminal"}, "terminal.stdout-is-tty": {"terminal"}, "terminal.stderr-is-tty": {"terminal"},
	"terminal.enter-raw": {"terminal"}, "terminal.leave-raw": {"terminal"}, "terminal.read-key": {"terminal"}, "terminal.size": {"terminal"},

	"instant.now": {"clock"}, "date.today": {"clock"}, "duration.sleep": {"clock"}, "timezone.system": {"clock"},

	"random.secure-bytes": {"random"}, "random.secure-int": {"random"}, "random.uuid": {"random"},
}

// pureNamespaces are the namespaces whose words only work on the values they
// are given; pureHostWords are such words of the other namespaces.
var pureNamespaces = []string{"json", "xml", "map", "set", "list", "array", "error", "int", "text", "buffer", "bytes", "encoding", "hash", "check", "value", "zoned", "time"}

var pureHostWords = []string{
	"ok", "err", "fail", "range",
	"date.new", "date.parse", "date.to-string", "date.add-days",
	"duration.new", "duration.parse", "duration.to-string", "duration.between", "duration.to-milliseconds", "duration.from-milliseconds",
	"instant.parse", "instant.to-string", "instant.add-duration", "timezone.load", "timezone.name",
	"file.join", "file.base", "file.extension", "file.directory-of",
	"console.options", "console.usage",
	// These read what a response, a request, a stream or a listener holds.
	"net.status", "net.status-text", "net.url", "net.headers", "net.response-stream", "net.used", "net.port",
	"net.method", "net.request-url", "net.request-headers", "net.request-stream",
}

// needNode is something whose code can need a service: the body of a *word,
// the *expression of one default, a *constDecl, or the *topLevel of a file.
// A default stands by itself because only a call that leaves it out runs it.
type needNode any

type topLevel struct{ body []*statement }

// needUse is one place that names something: a host word that reaches
// outside, or another node.
type needUse struct {
	pos  position
	name string
	to   needNode // nil for a host word
}

// needsWalk collects the uses in the code of one node, in source order.
type needsWalk struct{ uses []needUse }

func (n *needsWalk) node(node needNode) {
	switch node := node.(type) {
	case *word:
		n.block(node.body)
	case *expression:
		n.expr(node)
	case *constDecl:
		n.expr(node.expr)
	case *topLevel:
		n.block(node.body)
	}
}

func (n *needsWalk) block(body []*statement) {
	for _, s := range body {
		if s == nil {
			continue
		}
		if s.kind == "for-lines" {
			n.host(s.pos, "file.stream")
		}
		for _, x := range []*expression{s.expr, s.end, s.step, s.source} {
			n.expr(x)
		}
		for _, step := range s.steps {
			n.expr(step)
		}
		n.block(s.body)
		n.block(s.otherwise)
	}
}

func (n *needsWalk) host(pos position, name string) {
	if hostServices[name] != nil {
		n.uses = append(n.uses, needUse{pos: pos, name: name})
	}
}

// leftOut adds the defaults that a call, a partial or a bare name leaves to
// be worked out.
func (n *needsWalk) leftOut(x *expression, name string, params []parameter) {
	for i := range params {
		if def := params[i].defaultExpr; def != nil && (i >= len(x.args) || x.args[i].kind == "default") {
			n.uses = append(n.uses, needUse{pos: x.pos, name: name, to: def})
		}
	}
}

func (n *needsWalk) expr(x *expression) {
	// The place of a default that is left out holds the default itself, which
	// belongs to another place, often in another file: leftOut has counted it.
	if x == nil || x.kind == "default" {
		return
	}
	switch {
	case x.word != nil:
		name := qualified(x.word.module, x.word.shown())
		n.uses = append(n.uses, needUse{pos: x.pos, name: name, to: x.word})
		n.leftOut(x, name, x.word.params)
	case x.constDecl != nil:
		n.uses = append(n.uses, needUse{pos: x.pos, name: qualified(x.constDecl.module, x.constDecl.name), to: x.constDecl})
	case x.kind == "call" && x.record != nil:
		n.leftOut(x, x.text, madeFields(x.record, x.variant))
	case x.kind == "call" && x.binding == nil:
		n.host(x.pos, x.text)
		if x.jsonSchema != nil && x.text != "json.encode" {
			n.schemaDefaults(x.pos, x.text, x.jsonSchema, map[*jsonSchema]bool{})
		}
	}
	n.expr(x.left)
	n.expr(x.right)
	for _, arg := range x.args {
		n.expr(arg)
	}
	for i := range x.arms {
		n.block(x.arms[i].body)
	}
	n.block(x.handler)
	if x.statement != nil {
		n.block([]*statement{x.statement})
	}
	n.entries(x.entries)
}

func (n *needsWalk) schemaDefaults(pos position, name string, s *jsonSchema, seen map[*jsonSchema]bool) {
	if s == nil || seen[s] {
		return
	}
	seen[s] = true
	if s.element != nil {
		n.schemaDefaults(pos, name, s.element, seen)
	}
	for _, f := range s.fields {
		if f.defExpr != nil {
			n.uses = append(n.uses, needUse{pos: pos, name: name, to: f.defExpr})
		}
		n.schemaDefaults(pos, name, f.schema, seen)
	}
}

// madeFields are the fields that making a record or a variant fills.
func madeFields(r *recordType, variant int) []parameter {
	if !r.choice {
		return r.fields
	}
	if variant >= len(r.variants) {
		return nil
	}
	return r.variants[variant].fields
}

// wordNodes are a word's body and its defaults: what the tools show as the
// needs of the word.
func wordNodes(w *word) []needNode {
	return append([]needNode{w}, defaultNodes(w.params)...)
}

func defaultNodes(params []parameter) []needNode {
	var nodes []needNode
	for i := range params {
		if def := params[i].defaultExpr; def != nil {
			nodes = append(nodes, def)
		}
	}
	return nodes
}

func qualified(module, name string) string {
	if module == "" {
		return name
	}
	return module + "." + name
}

func (n *needsWalk) entries(entries []*collectEntry) {
	for _, e := range entries {
		if e == nil {
			continue
		}
		n.expr(e.expr)
		n.expr(e.rangeEnd)
		n.expr(e.rangeStep)
		n.entries(e.body)
		n.entries(e.otherwise)
	}
}

// needsOf gives the services that the nodes need together, in the order of
// services. Everything they reach counts once, so recursion ends by itself.
func needsOf(nodes ...needNode) []string {
	found := map[string]bool{}
	seen := map[needNode]bool{}
	for _, node := range nodes {
		seen[node] = true
	}
	queue := append([]needNode(nil), nodes...)
	for len(queue) > 0 {
		var walk needsWalk
		walk.node(queue[0])
		queue = queue[1:]
		for _, use := range walk.uses {
			if use.to == nil {
				for _, service := range hostServices[use.name] {
					found[service] = true
				}
			} else if !seen[use.to] {
				seen[use.to] = true
				queue = append(queue, use.to)
			}
		}
	}
	out := []string{}
	for _, service := range services {
		if found[service] {
			out = append(out, service)
		}
	}
	return out
}

// fileNodes are all the nodes of a program's own file.
func (p *Program) fileNodes() []needNode {
	return append(declaredNodes(p.words, p.consts, p.records), &topLevel{p.body})
}

func (m *module) fileNodes() []needNode {
	return declaredNodes(m.order, m.constOrder, m.recordOrder)
}

func declaredNodes(words []*word, consts []*constDecl, records []*recordType) []needNode {
	var nodes []needNode
	for _, w := range words {
		nodes = append(nodes, wordNodes(w)...)
	}
	for _, c := range consts {
		nodes = append(nodes, c)
	}
	for _, r := range records {
		if r.builtin || r.alias {
			continue
		}
		for i := range max(1, len(r.variants)) {
			nodes = append(nodes, defaultNodes(madeFields(r, i))...)
		}
	}
	return nodes
}

// needsLine is how the tools show needs, "" when there are none.
func needsLine(needs []string) string {
	if len(needs) == 0 {
		return ""
	}
	return "needs " + strings.Join(needs, ", ")
}
