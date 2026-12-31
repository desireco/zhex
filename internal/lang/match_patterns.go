package lang

import (
	"strings"
)

// Pattern checking for `match` cases (#531): one pattern is a wildcard, a
// binding name, a text, number, or Bool literal, or a variant with a pattern
// per payload field. The checker resolves variants, defines the names, and
// tracks which forms the whole match covers, so it can refuse duplicates,
// unreachable cases, and an uncovered form.

// checkPattern resolves one case pattern against its subject type and defines
// the names it binds. shared says the pattern shares its case with others,
// where only patterns without a value may stand.
func (c *checker) checkPattern(p *matchPattern, subject valueType, typeArgs []valueType, scope *scope, shared bool, arm *matchArm) error {
	switch subject {
	case stringType:
		switch p.kind {
		case "text":
			return nil
		case "variant":
			return withHint(errorAt(p.pos, CodeArgumentType, "case %s is not a String literal", p.name), "write the text in double quotes: case \""+p.name+"\"")
		}
		return errorAt(p.pos, CodeArgumentType, "case patterns on String must be literals")
	case intType:
		if p.kind != "number" {
			return errorAt(p.pos, CodeArgumentType, "case patterns on Int must be whole numbers")
		}
		return nil
	case boolType:
		if p.kind != "bool" {
			return errorAt(p.pos, CodeArgumentType, "case patterns on Bool must be true or false")
		}
		return nil
	}
	if p.kind != "variant" {
		return errorAt(p.pos, CodeArgumentType, "case %s is not a variant of %s", p.spelling(), subject)
	}
	base, args, applied := typeApplication(subject)
	lookup := string(subject)
	if applied {
		lookup = base
	}
	choice := c.types.all[lookup]
	candidate, index := c.resolveVariant(p.name)
	if choice == nil || !choice.choice || candidate != choice || index < 0 {
		return errorAt(p.pos, CodeArgumentType, "case %s is not a variant of %s", p.spelling(), subject)
	}
	if shared && len(choice.variants[index].fields) > 0 && len(p.fields) == 0 {
		return withHint(errorAt(p.pos, CodeArgumentType, "case %q carries a value and stands alone in its case", p.name),
			"give it a case of its own that names the value, or _ for one that is not needed")
	}
	p.variant = index
	fields := append([]parameter(nil), choice.variants[index].fields...)
	if choice.typeParam != "" && len(args) == 1 {
		for i := range fields {
			fields[i].typ = substituteType(fields[i].typ, choice.typeParam, args[0])
		}
	}
	if len(p.fields) != len(fields) {
		word := "patterns"
		if len(fields) == 1 {
			word = "pattern"
		}
		return errorAt(p.pos, CodeArgumentCount, "case %s requires %d payload %s", p.name, len(fields), word)
	}
	p.types = make([]valueType, len(fields))
	for n := range p.fields {
		field := &p.fields[n]
		p.types[n] = fields[n].typ
		switch field.kind {
		case "bind":
			if strings.Contains(field.name, ".") {
				return errorAt(field.pos, CodeExpectedName, "case binding must be a simple name")
			}
			b, err := c.define(scope, field.pos, field.pos, field.name, fields[n].typ, false)
			if err != nil {
				return err
			}
			field.binding = b
			arm.bindings = append(arm.bindings, b)
		case "wildcard":
		default:
			if err := c.checkPattern(field, fields[n].typ, nil, scope, false, arm); err != nil {
				return err
			}
		}
	}
	return nil
}

// boundValue is one name a matched pattern binds.
type boundValue struct {
	b *binding
	v value
}

// patternMatches reports whether the value matches the pattern, collecting
// the names it binds along the way; the caller applies them when an arm wins.
func (r *runtime) patternMatches(p *matchPattern, v value, pairs *[]boundValue) bool {
	switch p.kind {
	case "wildcard":
		return true
	case "bind":
		*pairs = append(*pairs, boundValue{p.binding, v})
		return true
	case "text":
		return v.text == p.literal
	case "number":
		return v.number == p.number
	case "bool":
		return v.boolean == p.boolean
	case "variant":
		if v.asChoice() == nil || v.asChoice().variant != p.variant {
			return false
		}
		for i := range p.fields {
			if !r.patternMatches(&p.fields[i], v.asChoice().fields[i], pairs) {
				return false
			}
		}
		return true
	}
	return false
}

// subsumingPattern finds a pattern the match has already seen that matches
// every value p matches; nil when p adds a form.
func subsumingPattern(p *matchPattern, covered []matchPattern) *matchPattern {
	for i := range covered {
		if subsumes(&covered[i], p) {
			return &covered[i]
		}
	}
	return nil
}

// subsumes reports whether q matches every value p matches.
func subsumes(q, p *matchPattern) bool {
	if q.kind == "wildcard" || q.kind == "bind" {
		return true
	}
	if q.kind != p.kind {
		return false
	}
	switch p.kind {
	case "text":
		return q.literal == p.literal
	case "number":
		return q.number == p.number
	case "bool":
		return q.boolean == p.boolean
	case "variant":
		if q.variant != p.variant || len(q.fields) != len(p.fields) {
			return false
		}
		for i := range p.fields {
			if !subsumes(&q.fields[i], &p.fields[i]) {
				return false
			}
		}
		return true
	}
	return false
}

// Whether cases cover a type is asked of whole rows of patterns, not of each
// field by itself: Both(true, true) and Both(false, false) have both values in
// both places, and still miss Both(true, false). This is the matrix method of
// Maranget, "Warnings for pattern matching" (2007).

// patternShape is one way a value of a finite type can be built.
type patternShape struct {
	name   string // as a case writes it, without its fields
	fields []valueType
}

// patternShapes gives the shapes of a type, or nil when there are too many to
// list: numbers, texts, and types that a pattern can only name.
func (c *checker) patternShapes(typ valueType) []patternShape {
	if typ == boolType {
		return []patternShape{{name: "false"}, {name: "true"}}
	}
	base, args, applied := typeApplication(typ)
	if !applied {
		base = string(typ)
	}
	choice := c.types.all[base]
	if choice == nil || !choice.choice {
		return nil
	}
	shapes := make([]patternShape, len(choice.variants))
	for i, variant := range choice.variants {
		shapes[i].name = choice.name + "." + variant.name
		for _, field := range variant.fields {
			ft := field.typ
			if choice.typeParam != "" && len(args) == 1 {
				ft = substituteType(ft, choice.typeParam, args[0])
			}
			shapes[i].fields = append(shapes[i].fields, ft)
		}
	}
	return shapes
}

// takesAll reports a pattern that takes every value.
func (p *matchPattern) takesAll() bool { return p.kind == "wildcard" || p.kind == "bind" }

// shape is the index of the shape a pattern of a finite type asks for.
func (p *matchPattern) shape() int {
	if p.kind == "bool" {
		if p.boolean {
			return 1
		}
		return 0
	}
	return p.variant
}

// rowsOfShape keeps the rows whose first pattern takes the shape, with the
// patterns of its fields in place of it.
func rowsOfShape(rows [][]matchPattern, shape, fields int) [][]matchPattern {
	var out [][]matchPattern
	for _, row := range rows {
		head := &row[0]
		var opened []matchPattern
		switch {
		case head.takesAll():
			opened = make([]matchPattern, fields, fields+len(row)-1)
			for i := range opened {
				opened[i].kind = "wildcard"
			}
		case head.shape() == shape:
			opened = append(opened, head.fields...)
		default:
			continue
		}
		out = append(out, append(opened, row[1:]...))
	}
	return out
}

// restRows keeps the rows whose first pattern takes every value, without it.
func restRows(rows [][]matchPattern) [][]matchPattern {
	var out [][]matchPattern
	for _, row := range rows {
		if row[0].takesAll() {
			out = append(out, row[1:])
		}
	}
	return out
}

// uncovered finds one form of the types that no row matches, one text for
// each type. It answers false when the rows match everything.
func (c *checker) uncovered(types []valueType, rows [][]matchPattern) ([]string, bool) {
	if len(types) == 0 {
		return nil, len(rows) == 0
	}
	shapes := c.patternShapes(types[0])
	asked := make([]bool, len(shapes))
	missing := len(shapes)
	for _, row := range rows {
		if len(shapes) > 0 && !row[0].takesAll() && !asked[row[0].shape()] {
			asked[row[0].shape()] = true
			missing--
		}
	}
	if missing > 0 || len(shapes) == 0 {
		// Some shape is asked for nowhere, so only rows that take everything
		// can match it.
		rest, ok := c.uncovered(types[1:], restRows(rows))
		if !ok {
			return nil, false
		}
		form := "_"
		if missing > 0 && missing < len(shapes) || len(rows) == 0 && len(shapes) > 0 {
			for i, shape := range shapes {
				if !asked[i] {
					form = shape.text(nil)
					break
				}
			}
		}
		return append([]string{form}, rest...), true
	}
	for i, shape := range shapes {
		inner := append(append([]valueType(nil), shape.fields...), types[1:]...)
		if form, ok := c.uncovered(inner, rowsOfShape(rows, i, len(shape.fields))); ok {
			n := len(shape.fields)
			return append([]string{shape.text(form[:n])}, form[n:]...), true
		}
	}
	return nil, false
}

// text writes a shape as a case would, with _ for fields that are not given.
func (s patternShape) text(fields []string) string {
	if len(s.fields) == 0 {
		return s.name
	}
	if fields == nil {
		fields = make([]string, len(s.fields))
		for i := range fields {
			fields[i] = "_"
		}
	}
	return s.name + "(" + strings.Join(fields, ", ") + ")"
}

// adds reports whether the patterns match a value that no row matches.
func (c *checker) adds(types []valueType, rows [][]matchPattern, patterns []matchPattern) bool {
	if len(patterns) == 0 {
		return len(rows) == 0
	}
	head, shapes := &patterns[0], c.patternShapes(types[0])
	open := func(i int, from [][]matchPattern) bool {
		n := len(shapes[i].fields)
		inner := append(append([]valueType(nil), shapes[i].fields...), types[1:]...)
		return c.adds(inner, rowsOfShape(from, i, n), rowsOfShape([][]matchPattern{patterns}, i, n)[0])
	}
	if !head.takesAll() {
		if len(shapes) > 0 {
			return open(head.shape(), rows)
		}
		var same [][]matchPattern
		for _, row := range rows {
			if row[0].takesAll() || subsumes(&row[0], head) {
				same = append(same, row[1:])
			}
		}
		return c.adds(types[1:], same, patterns[1:])
	}
	asked := map[int]bool{}
	for _, row := range rows {
		if len(shapes) > 0 && !row[0].takesAll() {
			asked[row[0].shape()] = true
		}
	}
	if len(shapes) == 0 || len(asked) < len(shapes) {
		return c.adds(types[1:], restRows(rows), patterns[1:])
	}
	for i := range shapes {
		if open(i, rows) {
			return true
		}
	}
	return false
}

// coveredRows makes one row of each pattern of a whole match.
func coveredRows(covered []matchPattern) [][]matchPattern {
	rows := make([][]matchPattern, len(covered))
	for i := range covered {
		rows[i] = covered[i : i+1]
	}
	return rows
}

// missingForm names one form of the subject that no case matches, as in
// Option.Some(Shape.Circle), and answers false when all are matched.
func (c *checker) missingForm(subject valueType, covered []matchPattern) (string, bool) {
	form, ok := c.uncovered([]valueType{subject}, coveredRows(covered))
	if !ok {
		return "", false
	}
	return form[0], true
}
