package lang

import "fmt"

// namedTarget describes the parameters a call with named arguments places
// its arguments into.
type namedTarget struct {
	kind    string // "word", "record", "builtin"
	text    string
	names   []string
	min     int
	max     int
	word    *word
	record  *recordType
	builtin bool
}

func (t *namedTarget) optional(index int) bool {
	if t.kind == "word" {
		return t.word.params[index].defaultExpr != nil
	}
	if t.kind == "record" {
		return t.record.fields[index].defaultExpr != nil
	}
	return index >= t.min
}

func (t *namedTarget) defaultExpr(index int) *expression {
	if t.kind == "word" {
		return t.word.params[index].defaultExpr
	}
	if t.kind == "record" {
		return t.record.fields[index].defaultExpr
	}
	return nil
}

func (t *namedTarget) builtinDefault(index int) (value, valueType, bool) {
	d, ok := builtinTrailingDefaults[t.text]
	if !ok || len(d.values) == 0 {
		return value{}, "", false
	}
	first := d.arity - len(d.values)
	if index < first || index >= d.arity {
		return value{}, "", false
	}
	return d.values[index-first], d.kind, true
}

func (t *namedTarget) parameterType(index int) valueType {
	if t.kind == "word" {
		if index < len(t.word.params) {
			return t.word.params[index].typ
		}
	} else if t.kind == "record" {
		if index < len(t.record.fields) {
			return t.record.fields[index].typ
		}
	} else if _, typ, ok := t.builtinDefault(index); ok {
		return typ
	}
	return ""
}

// builtinCallArity returns the minimum and maximum argument counts of a
// built-in call, from the same tables the checker and inference use.
func builtinCallArity(name string) (int, int) {
	max := len(builtinParams[name])
	min := max
	if bounds, ok := inferenceArities[name]; ok {
		min, max = bounds[0], bounds[1]
	}
	if signature, ok := inferenceBuiltins[name]; ok {
		min, max = len(signature.params), len(signature.params)
	}
	if d, ok := builtinTrailingDefaults[name]; ok && len(d.values) > 0 {
		min = d.arity - len(d.values)
		if max < d.arity {
			max = d.arity
		}
	}
	switch name {
	case "range":
		min, max = 2, 3
	case "file.stream":
		min, max = 1, 1
	case "console.lines":
		min, max = 0, 0
	}
	if len(builtinParams[name]) < max {
		max = len(builtinParams[name])
		if min > max {
			min = max
		}
	}
	return min, max
}

func (c *checker) namedCallTarget(x *expression) (*namedTarget, error) {
	if choice, module := c.privateVariant(x.text); choice != nil {
		return nil, errorAt(x.pos, CodePrivateUse, "%q is private to module %q", choice.name, module.name)
	}
	if record, module := c.privateRecord(x.text); record != nil {
		return nil, withHint(errorAt(x.pos, CodePrivateUse, "%q is private to module %q", record.name, module.name), fmt.Sprintf("remove the leading underscore in %s to export it", module.path))
	}
	if choice, _ := c.resolveVariant(x.text); choice != nil {
		pos := firstNamedArgPos(x)
		return nil, withHint(errorAt(pos, CodeArgumentType, "choice constructors take positional arguments"),
			fmt.Sprintf("pass the payload values of %s in order", x.text))
	}
	if record := c.types.visible[x.text]; record != nil {
		if record.alias {
			return nil, errorAt(x.pos, CodeArgumentType, "type alias %s is not a constructor", x.text)
		}
		if record.choice {
			return nil, errorAt(x.pos, CodeArgumentType, "construct a variant of %s", x.text)
		}
		names := make([]string, len(record.fields))
		required := 0
		for i, field := range record.fields {
			names[i] = field.name
			if field.defaultExpr == nil {
				required++
			}
		}
		return &namedTarget{kind: "record", text: x.text, names: names, min: required, max: len(names), record: record}, nil
	}
	if w, m := c.resolveWord(x.text); w != nil {
		if m != nil {
			return nil, withHint(withSpan(errorAt(x.pos, CodePrivateUse, "%q is private to module %q", w.name, m.name), x),
				fmt.Sprintf("remove the leading underscore in %s to export it", m.path))
		}
		names := make([]string, len(w.params))
		required := 0
		for i, param := range w.params {
			names[i] = param.name
			if param.defaultExpr == nil {
				required++
			}
		}
		return &namedTarget{kind: "word", text: x.text, names: names, min: required, max: len(names), word: w}, nil
	}
	if HostWord(x.text) {
		names := append([]string(nil), builtinParams[x.text]...)
		min, max := builtinCallArity(x.text)
		return &namedTarget{kind: "builtin", text: x.text, names: names, min: min, max: max, builtin: true}, nil
	}
	return nil, nil
}

func firstNamedArgPos(x *expression) position {
	for i, name := range x.argNames {
		if name != "" {
			if i < len(x.argNamePos) && x.argNamePos[i].line > 0 {
				return x.argNamePos[i]
			}
			if i < len(x.args) {
				return x.args[i].pos
			}
		}
	}
	return x.pos
}

func argNamePosAt(x *expression, i int) position {
	if i < len(x.argNamePos) && x.argNamePos[i].line > 0 {
		return x.argNamePos[i]
	}
	if i < len(x.args) {
		return x.args[i].pos
	}
	return x.pos
}

func defaultPlaceholder(target *namedTarget, index int, call position) *expression {
	def := target.defaultExpr(index)
	if def != nil {
		return &expression{kind: "default", pos: def.pos, end: def.end, left: def, typ: target.parameterType(index)}
	}
	_, typ, ok := target.builtinDefault(index)
	if !ok {
		return nil
	}
	return &expression{kind: "default", pos: call, end: call, text: target.text, defaultIndex: index, typ: typ}
}

// normalizeCall places a call's named and positional arguments into parameter
// order, inserting default placeholders for omitted defaulted parameters. It
// records the supplied arguments in source order so evaluation and code
// generation can still work them out in the order written.
func (c *checker) normalizeCall(x *expression, callableBinding func(string) bool) error {
	if x == nil || x.kind != "call" || x.normalized {
		return nil
	}
	if len(x.argNames) == 0 {
		return nil
	}
	if callableBinding != nil && callableBinding(x.text) {
		pos := firstNamedArgPos(x)
		return withHint(errorAt(pos, CodeArgumentType, "%s is a function value, whose type has no parameter names", x.text),
			"call it with positional arguments only")
	}
	target, err := c.namedCallTarget(x)
	if err != nil {
		return err
	}
	if target == nil {
		// Leave an unknown word to its own diagnostic, but keep the source
		// metadata for hover and clear the named marker so later passes treat
		// the call as a plain positional shape.
		x.sourceArgs = append([]*expression(nil), x.args...)
		x.sourceParams = make([]int, len(x.args))
		for i := range x.args {
			x.sourceParams[i] = i
		}
		x.sourceNames = append([]string(nil), x.argNames...)
		x.sourceNamePos = append([]position(nil), x.argNamePos...)
		x.argNames, x.argNamePos = nil, nil
		x.normalized = true
		return nil
	}
	return normalizeNamedCallTo(x, target, 0, nil)
}

func (c *checker) normalizeFlowStep(step *expression, callableBinding func(string) bool) error {
	if step == nil || step.kind != "call" || step.normalized || len(step.argNames) == 0 {
		return nil
	}
	if callableBinding != nil && callableBinding(step.text) {
		pos := firstNamedArgPos(step)
		return withHint(errorAt(pos, CodeArgumentType, "%s is a function value, whose type has no parameter names", step.text),
			"call it with positional arguments only")
	}
	target, err := c.namedCallTarget(step)
	if err != nil {
		return err
	}
	if target == nil {
		return withHint(errorAt(step.pos, CodeUnknownWord, "unknown word %q", step.text), c.unknownWordHint(step.text, func(string) bool { return false }))
	}
	if target.max == 0 {
		return argumentCountError(step, 0, 0, 1, false)
	}
	flow := &expression{kind: "flow-value", pos: step.pos, end: step.end}
	return normalizeNamedCallTo(step, target, 1, flow)
}

func normalizeNamedCallTo(x *expression, target *namedTarget, offset int, implicit *expression) error {
	placed := make([]*expression, target.max)
	if implicit != nil {
		if target.max == 0 {
			return argumentCountError(x, 0, 0, 1, false)
		}
		placed[0] = implicit
	}
	var sourceArgs []*expression
	var sourceParams []int
	var sourceNames []string
	var sourceNamePos []position
	if implicit != nil {
		sourceArgs = append(sourceArgs, implicit)
		sourceParams = append(sourceParams, 0)
		sourceNames = append(sourceNames, "")
		sourceNamePos = append(sourceNamePos, implicit.pos)
	}
	namedSeen := false
	positional := offset
	tooMany := false
	for i, arg := range x.args {
		name := ""
		if i < len(x.argNames) {
			name = x.argNames[i]
		}
		namePos := argNamePosAt(x, i)
		index := -1
		if name == "" {
			if namedSeen {
				return withHint(errorAt(arg.pos, CodeArgumentType, "positional argument cannot follow a named argument"),
					"write positional arguments before named ones")
			}
			index = positional
			positional++
			if index >= target.max {
				tooMany = true
			}
		} else {
			namedSeen = true
			for j, candidate := range target.names {
				if candidate == name {
					index = j
					break
				}
			}
			if index < 0 {
				msg := fmt.Sprintf("%s has no parameter %q", x.text, name)
				if target.kind == "record" {
					msg = fmt.Sprintf("record %s has no field %q", x.text, name)
				}
				err := errorAt(namePos, CodeUnknownName, "%s", msg)
				if hint := suggestHint(name, target.names); hint != "" {
					err = withHint(err, hint)
				} else if len(target.names) == 0 {
					err = withHint(err, fmt.Sprintf("%s takes no arguments", x.text))
				} else if target.kind == "record" {
					err = withHint(err, fmt.Sprintf("record %s has fields: %s", x.text, joinNames(target.names)))
				} else {
					err = withHint(err, fmt.Sprintf("%s has parameters: %s", x.text, joinNames(target.names)))
				}
				return err
			}
		}
		if tooMany {
			return argumentCountError(x, target.min, target.max, len(x.args)+offset, false)
		}
		if placed[index] != nil {
			label := "parameter"
			if target.kind == "record" {
				label = "field"
			}
			return withHint(errorAt(namePos, CodeDuplicateName, "%s %q is supplied more than once", label, target.names[index]),
				fmt.Sprintf("keep one value for %q and remove the other", target.names[index]))
		}
		placed[index] = arg
		sourceArgs = append(sourceArgs, arg)
		sourceParams = append(sourceParams, index)
		sourceNames = append(sourceNames, name)
		sourceNamePos = append(sourceNamePos, namePos)
	}
	for i := 0; i < target.max; i++ {
		if placed[i] != nil {
			continue
		}
		if !target.optional(i) {
			label := "parameter"
			prefix := x.text
			if target.kind == "record" {
				label = "field"
				prefix = "record " + x.text
			}
			name := target.names[i]
			err := errorAt(x.pos, CodeArgumentCount, "%s requires %s %q", prefix, label, name)
			return withHint(err, fmt.Sprintf("pass a value for %s, as in %s(%s: value)", name, x.text, name))
		}
		if p := defaultPlaceholder(target, i, x.pos); p != nil {
			placed[i] = p
		} else {
			// Optional trailing parameters without a constant default (slice's
			// end) stay omitted, as they do in the positional form.
			for j := i + 1; j < target.max; j++ {
				if placed[j] != nil {
					label := "parameter"
					prefix := x.text
					if target.kind == "record" {
						label = "field"
						prefix = "record " + x.text
					}
					err := errorAt(x.pos, CodeArgumentCount, "%s requires %s %q", prefix, label, target.names[i])
					return withHint(err, fmt.Sprintf("pass a value for %s, as in %s(%s: value)", target.names[i], x.text, target.names[i]))
				}
			}
		}
	}
	for len(placed) > 0 && placed[len(placed)-1] == nil {
		placed = placed[:len(placed)-1]
	}
	x.args = placed
	x.sourceArgs = sourceArgs
	x.sourceParams = sourceParams
	x.sourceNames = sourceNames
	x.sourceNamePos = sourceNamePos
	x.argNames, x.argNamePos = nil, nil
	x.normalized = true
	return nil
}

// namedOutOfOrder reports the first argument written before one whose
// parameter comes earlier. A proof works arguments out in the parameters'
// order, which would tell of the wrong failure when two of them fail; names
// and literals cannot fail and do not count.
func (x *expression) namedOutOfOrder() (position, bool) {
	last := -1
	for k, arg := range x.sourceArgs {
		if arg.kind == "name" || arg.kind == "int" || arg.kind == "string" || arg.kind == "bool" || arg.kind == "flow-value" {
			continue
		}
		if x.sourceParams[k] < last {
			return arg.pos, true
		}
		last = x.sourceParams[k]
	}
	return position{}, false
}

// argumentLabel says which argument a message is about: by its name where the
// call gives one, by its place otherwise.
func argumentLabel(x *expression, index int) string {
	for k, name := range x.sourceNames {
		if name != "" && k < len(x.sourceParams) && x.sourceParams[k] == index {
			return fmt.Sprintf("argument %q", name)
		}
	}
	return fmt.Sprintf("argument %d", index+1)
}

func joinNames(names []string) string {
	out := ""
	for i, name := range names {
		if i > 0 {
			out += ", "
		}
		out += name
	}
	return out
}

func builtinParamType(name string, index int) valueType {
	if signature, ok := inferenceBuiltins[name]; ok && index < len(signature.params) {
		return signature.params[index]
	}
	if d, ok := builtinTrailingDefaults[name]; ok && len(d.values) > 0 {
		first := d.arity - len(d.values)
		if index >= first && index < d.arity {
			return d.kind
		}
	}
	return ""
}

// callParameters returns the named parameters of a call's target for editor
// hover and completion.
func callParameters(x *expression) []parameter {
	if x == nil || x.kind != "call" {
		return nil
	}
	if x.word != nil {
		return append([]parameter(nil), x.word.params...)
	}
	if x.record != nil && !x.record.choice && !x.record.alias {
		return append([]parameter(nil), x.record.fields...)
	}
	if HostWord(x.text) {
		names := builtinParams[x.text]
		params := make([]parameter, len(names))
		for i, name := range names {
			params[i] = parameter{name: name, typ: builtinParamType(x.text, i)}
		}
		return params
	}
	return nil
}
