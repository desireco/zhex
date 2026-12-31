package lang

import "sort"

// inferWordEffects computes escaping Result families before checking callers.
// Module imports are acyclic and checked in dependency order; the fixed point
// below covers forward and recursive calls within each file.
func (c *checker) inferWordEffects(words []*word) error {
	effects := c.collectWordEffects(words)
	for _, w := range words {
		if isResult(w.result) {
			continue
		}
		families := make([]string, 0, len(effects[w]))
		for family := range effects[w] {
			families = append(families, family)
		}
		sort.Strings(families)
		if len(families) > 1 {
			return errorAt(w.pos, CodeTryInput, "word %q propagates multiple error families %v; handle or convert them explicitly", w.name, families)
		}
		if len(families) == 1 {
			w.success = w.result
			w.result = valueType("Result<" + string(w.success) + ", " + families[0] + ">")
			w.inferred = true
		}
	}
	return nil
}

// collectWordEffects computes the fixed point without modifying word signatures.
func (c *checker) collectWordEffects(words []*word) map[*word]map[string]bool {
	effects := make(map[*word]map[string]bool, len(words))
	for _, w := range words {
		effects[w] = map[string]bool{}
	}
	for changed := true; changed; {
		changed = false
		for _, w := range words {
			found := map[string]bool{}
			c.effectBlock(w.body, map[string]string{}, effects, found)
			for family := range found {
				if !effects[w][family] {
					effects[w][family] = true
					changed = true
				}
			}
		}
	}
	return effects
}

func (c *checker) effectResult(x *expression, env map[string]string, effects map[*word]map[string]bool) []string {
	if x == nil {
		return nil
	}
	switch x.kind {
	case "name":
		if f := env[x.text]; f != "" {
			return []string{f}
		}
	case "index":
		return []string{"Error"}
	case "call":
		switch x.text {
		case "read-line", "console.arg", "console.options", "console.read-all", "duration.sleep":
			return []string{"Error"}
		case "text.to-int", "text.replace-once":
			return []string{"Error"}
		case "file.read", "file.read-bytes", "file.read-lossy", "file.open", "file.open-bytes", "file.read-line", "file.read-chunk", "file.write", "file.write-bytes", "file.list", "file.exists", "file.size", "file.modified", "file.free-space", "file.make-folder", "file.make-temp-folder", "file.delete", "file.delete-tree", "file.move", "file.sync", "file.set-mode", "file.write-private", "file.make-folder-private", "file.lock", "net.listen", "net.accept", "net.respond", "net.respond-stream", "net.write-chunk", "net.finish-response":
			return []string{"Error"}
		case "buffer.to-text":
			return []string{"Error"}
		case "list.append", "list.insert", "list.concat", "list.append-all", "list.remove-at", "list.first", "list.last", "list.try-map", "array.new", "array.resize", "bytes.from-list", "bytes.to-utf8", "bytes.at", "bytes.concat", "buffer.line", "buffer.set-line", "encoding.base64-decode", "encoding.base64url-decode", "encoding.hex-decode", "encoding.url-decode", "encoding.form-decode", "random.secure-bytes", "random.secure-int", "random.uuid", "json.decode", "json.encode", "json.parse", "json.text", "json.int", "json.bool", "json.list", "json.object", "xml.decode", "date.parse", "time.parse", "duration.parse", "instant.parse", "timezone.load", "timezone.system", "env.load", "terminal.enter-raw", "terminal.read-key", "terminal.size", "proc.run", "proc.open-url", "proc.spawn", "proc.write-line", "proc.write-bytes", "proc.read-line", "proc.wait", "net.fetch", "net.read-line", "net.read-chunk":
			return []string{"Error"}
		}
		if w, _ := c.resolveWord(x.text); w != nil {
			if family := resultFamily(w.result); family != "" {
				return []string{family}
			}
			var out []string
			for family := range effects[w] {
				out = append(out, family)
			}
			return out
		}
	}
	return nil
}
func copyEffectsEnv(env map[string]string) map[string]string {
	out := make(map[string]string, len(env))
	for k, v := range env {
		out[k] = v
	}
	return out
}
func (c *checker) effectBlock(body []*statement, env map[string]string, effects map[*word]map[string]bool, found map[string]bool) {
	for _, s := range body {
		c.effectExpr(s.expr, env, effects, found)
		c.effectExpr(s.end, env, effects, found)
		c.effectExpr(s.step, env, effects, found)
		if s.kind == "return" && s.expr != nil && s.expr.kind == "call" && s.expr.text == "err" {
			family := "Error"
			if len(s.expr.args) == 1 && s.expr.args[0].kind == "name" {
				if f, ok := env[s.expr.args[0].text]; ok {
					family = f
				}
			}
			if family != "?" {
				found[family] = true
			}
		}
		if s.kind == "let" || s.kind == "var" {
			fs := c.effectResult(s.expr, env, effects)
			if len(fs) == 1 {
				env[s.name] = fs[0]
			} else {
				delete(env, s.name)
			}
		}
		if s.kind == "let-pattern" {
			for _, entry := range s.pattern {
				delete(env, entry.name)
			}
		}
		if len(s.body) > 0 {
			c.effectBlock(s.body, copyEffectsEnv(env), effects, found)
		}
		if len(s.otherwise) > 0 {
			c.effectBlock(s.otherwise, copyEffectsEnv(env), effects, found)
		}
		for _, step := range s.steps {
			// The step head itself: a fail step leaves the word like a
			// propagating try does, which only its own visit records.
			c.effectExpr(step, env, effects, found)
			for _, arg := range step.args {
				c.effectExpr(arg, env, effects, found)
			}
			if step.propagate {
				for _, family := range c.effectResult(step, env, effects) {
					if family != "?" {
						found[family] = true
					}
				}
			}
		}
	}
}
func (c *checker) effectExpr(x *expression, env map[string]string, effects map[*word]map[string]bool, found map[string]bool) {
	if x == nil {
		return
	}
	if x.statement != nil {
		c.effectBlock([]*statement{x.statement}, copyEffectsEnv(env), effects, found)
	}
	if x.kind == "call" && x.text == "fail" && !expressionHasHole(x) {
		found["Error"] = true
	}
	if x.kind == "try" {
		for _, family := range c.effectResult(x.left, env, effects) {
			if family != "?" {
				found[family] = true
			}
		}
	}
	c.effectExpr(x.left, env, effects, found)
	c.effectExpr(x.right, env, effects, found)
	for _, arg := range x.args {
		c.effectExpr(arg, env, effects, found)
	}
	if len(x.handler) > 0 {
		handlerEnv := copyEffectsEnv(env)
		if x.kind == "catch" && x.text != "" {
			families := c.effectResult(x.left, env, effects)
			handlerEnv[x.text] = "?"
			if len(families) == 1 {
				handlerEnv[x.text] = families[0]
			}
		}
		c.effectBlock(x.handler, handlerEnv, effects, found)
	}
	for _, arm := range x.arms {
		if len(arm.body) > 0 {
			c.effectBlock(arm.body, copyEffectsEnv(env), effects, found)
		}
	}
	if x.kind == "collect" {
		c.effectCollectEntries(x.entries, env, effects, found)
	}
}
func (c *checker) effectCollectEntries(entries []*collectEntry, env map[string]string, effects map[*word]map[string]bool, found map[string]bool) {
	for _, e := range entries {
		switch e.kind {
		case "expression", "splice":
			c.effectExpr(e.expr, env, effects, found)
		case "if":
			c.effectExpr(e.expr, env, effects, found)
			if len(e.body) > 0 {
				c.effectCollectEntries(e.body, copyEffectsEnv(env), effects, found)
			}
			if len(e.otherwise) > 0 {
				c.effectCollectEntries(e.otherwise, copyEffectsEnv(env), effects, found)
			}
		case "for":
			c.effectExpr(e.expr, env, effects, found)
			c.effectExpr(e.rangeEnd, env, effects, found)
			c.effectExpr(e.rangeStep, env, effects, found)
			if len(e.body) > 0 {
				c.effectCollectEntries(e.body, copyEffectsEnv(env), effects, found)
			}
		}
	}
}
