package lang

import (
	"fmt"
	"strings"
)

func leanWordFuelName(w *word) string {
	if w.module == "" {
		return "«word:" + w.name + "#fuel»"
	}
	return "«word:" + w.origin() + "." + w.name + "#fuel»"
}

// lawCallSCCs computes strongly connected components of all user words
// reachable from roots in dependency-first (reverse topological) order.
func lawCallSCCs(roots []*word) ([][]*word, map[*word]map[*word]bool) {
	edges := make(map[*word][]*word)
	edgeSet := make(map[*word]map[*word]bool)

	var collect func(w *word)
	collect = func(w *word) {
		if _, seen := edges[w]; seen {
			return
		}
		edges[w] = nil
		edgeSet[w] = make(map[*word]bool)
		addEdge := func(callee *word) {
			if callee == nil || callee.host != nil {
				return
			}
			if !edgeSet[w][callee] {
				edgeSet[w][callee] = true
				edges[w] = append(edges[w], callee)
			}
		}
		var walkExpr func(x *expression)
		var walkBlock func(stmts []*statement)
		var walkEntries func(entries []*collectEntry)
		walkEntries = func(entries []*collectEntry) {
			for _, entry := range entries {
				walkExpr(entry.expr)
				walkExpr(entry.rangeEnd)
				walkExpr(entry.rangeStep)
				walkEntries(entry.body)
				walkEntries(entry.otherwise)
			}
		}
		walkExpr = func(x *expression) {
			if x == nil {
				return
			}
			if x.word != nil && x.word.host == nil && x.binding == nil && !x.partial {
				addEdge(x.word)
				if len(x.args) < len(x.word.params) {
					for _, p := range x.word.params[len(x.args):] {
						walkExpr(p.defaultExpr)
					}
				}
			}
			if x.record != nil && !x.record.choice {
				for _, f := range x.record.fields {
					walkExpr(f.defaultExpr)
				}
			}
			walkExpr(x.left)
			walkExpr(x.right)
			for _, a := range x.args {
				walkExpr(a)
			}
			for _, arm := range x.arms {
				walkBlock(arm.body)
			}
			walkBlock(x.handler)
			if x.statement != nil {
				walkBlock([]*statement{x.statement})
			}
			walkEntries(x.entries)
		}
		walkBlock = func(stmts []*statement) {
			for _, s := range stmts {
				if s == nil {
					continue
				}
				walkExpr(s.expr)
				walkExpr(s.end)
				walkExpr(s.step)
				walkBlock(s.body)
				walkBlock(s.otherwise)
				for _, step := range s.steps {
					walkExpr(step)
				}
			}
		}
		walkBlock(w.body)
		for _, callee := range edges[w] {
			collect(callee)
		}
	}
	for _, r := range roots {
		collect(r)
	}

	// Tarjan's SCC algorithm: appends each SCC after all its dependencies.
	var (
		index   = 0
		indices = make(map[*word]int)
		lowlink = make(map[*word]int)
		onStack = make(map[*word]bool)
		stack   []*word
		sccs    [][]*word
	)
	var strongConnect func(v *word)
	strongConnect = func(v *word) {
		index++
		indices[v] = index
		lowlink[v] = index
		stack = append(stack, v)
		onStack[v] = true
		for _, w := range edges[v] {
			if indices[w] == 0 {
				strongConnect(w)
				if lowlink[w] < lowlink[v] {
					lowlink[v] = lowlink[w]
				}
			} else if onStack[w] {
				if indices[w] < lowlink[v] {
					lowlink[v] = indices[w]
				}
			}
		}
		if lowlink[v] == indices[v] {
			var scc []*word
			for {
				n := len(stack) - 1
				w := stack[n]
				stack = stack[:n]
				onStack[w] = false
				scc = append(scc, w)
				if w == v {
					break
				}
			}
			sccs = append(sccs, scc)
		}
	}
	for _, r := range roots {
		if indices[r] == 0 {
			strongConnect(r)
		}
	}
	return sccs, edgeSet
}

func (e *leanLawEmitter) emitSCC(scc []*word, edgeSet map[*word]map[*word]bool) error {
	recursive := len(scc) > 1 || (len(scc) == 1 && edgeSet[scc[0]][scc[0]])
	if !recursive {
		return e.emitNonRecursiveWord(scc[0])
	}
	e.currentSCC = make(map[*word]bool, len(scc))
	for _, w := range scc {
		e.currentSCC[w] = true
	}
	defer func() { e.currentSCC = nil }()

	var fuelDefs strings.Builder
	var wrappers strings.Builder
	if len(scc) > 1 {
		fuelDefs.WriteString("mutual\n")
	}
	for _, w := range scc {
		if inline, ok := inlineRecordInType(w.result); ok {
			return lawUnsupported(w.pos, "inline named record type %s in return of %s", inline, w.name)
		}
		result := e.leanType(w.result)
		if result == "" {
			return lawUnsupported(w.pos, "return type %s in %s", w.result, w.name)
		}
		env := make(map[*binding]string, len(w.params))
		var sigTypes, zeroPats, succPats, wrapperParams, wrapperArgs strings.Builder
		for i, param := range w.params {
			if inline, ok := inlineRecordInType(param.typ); ok {
				return lawUnsupported(param.pos, "inline named record type %s in parameter of %s", inline, w.name)
			}
			typ := e.leanType(param.typ)
			if typ == "" {
				return lawUnsupported(param.pos, "parameter type %s in %s", param.typ, w.name)
			}
			name := fmt.Sprintf("_arg%d", i)
			env[param.binding] = name
			fmt.Fprintf(&sigTypes, " → %s", typ)
			zeroPats.WriteString(", _")
			fmt.Fprintf(&succPats, ", %s", name)
			fmt.Fprintf(&wrapperParams, " (%s : %s)", name, typ)
			fmt.Fprintf(&wrapperArgs, " %s", name)
		}
		body, err := e.block(w.body, env, w.pos)
		if err != nil {
			return err
		}
		body = wrapWordResult(w, body)
		fmt.Fprintf(&fuelDefs, "def %s : Nat%s → Laws.Outcome %s\n  | 0%s => .error .depthLimit\n  | _fuel + 1%s =>\n    let _activeDepth := 256 - _fuel\n    %s\n\n",
			leanWordFuelName(w), sigTypes.String(), result, zeroPats.String(), succPats.String(), body)
		fmt.Fprintf(&wrappers, "def %s (depth : Nat)%s : Laws.Outcome %s :=\n  %s (256 - depth)%s\n\n",
			leanWordName(w), wrapperParams.String(), result, leanWordFuelName(w), wrapperArgs.String())
	}
	if len(scc) > 1 {
		fuelDefs.WriteString("end\n\n")
	}
	e.defs.WriteString(fuelDefs.String())
	e.defs.WriteString(wrappers.String())
	return nil
}
