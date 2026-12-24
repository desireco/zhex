package lang

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"sync/atomic"
)

// LawExample is one concrete input for a law, checked against the target's
// parameter types.
type LawExample struct {
	target, requires, expects *word
	args                      []value
}

// LawExampleError names the step of a replay that did not go as the law
// says: "requires", "target", or "expects".
type LawExampleError struct {
	Step   string
	Reason string
}

func (e *LawExampleError) Error() string { return e.Step + " " + e.Reason }

// errReplayStopped unwinds a replay that ran past its deadline. It is not a
// Zhex error value, so no catch can handle it.
var errReplayStopped = errors.New("did not finish within the time limit")

func (p *Program) lawWords(law Law) (target, requires, expects *word, err error) {
	var words [3]*word
	for i, name := range []string{law.Word, law.Requires, law.Expects} {
		if words[i] = p.lawWord(name); words[i] == nil {
			return nil, nil, nil, fmt.Errorf("laws: cannot find word %q", name)
		}
	}
	return words[0], words[1], words[2], nil
}

// LawRestrictsInput reports whether the law's requires word can exclude an
// input: every law names one, and a body of just true states no precondition.
func (p *Program) LawRestrictsInput(law Law) bool {
	_, requires, _, err := p.lawWords(law)
	if err != nil || len(requires.body) != 1 || requires.body[0].kind != "expression" {
		return true
	}
	x := requires.body[0].expr
	return x.kind != "bool" || x.text != "true"
}

// DecodeLawExample reads a JSON object holding one value per parameter of
// the law's target. Values follow json.decode's mapping (Int as an integer
// number, records as objects, Option as null or the value); a choice is an
// object with one member, the variant name, holding its fields, and an Error
// is {"code": ..., "message": ...}. The law must already export.
func (p *Program) DecodeLawExample(law Law, raw []byte) (*LawExample, error) {
	target, requires, expects, err := p.lawWords(law)
	if err != nil {
		return nil, err
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	node, err := parseJSON(decoder, string(raw), "", 0)
	if err != nil {
		var failure *jsonFailure
		if errors.As(err, &failure) && failure.path != "" {
			return nil, fmt.Errorf("%s: %w", strings.TrimPrefix(failure.path, "/"), err)
		}
		return nil, err
	}
	if node.kind != "object" {
		return nil, fmt.Errorf("expected an object with one member per parameter")
	}
	members := make(map[string]*jsonNode, len(node.object))
	for _, member := range node.object {
		members[member.key] = member.val
	}
	for _, member := range node.object {
		if !slices.ContainsFunc(target.params, func(param parameter) bool { return param.name == member.key }) {
			return nil, fmt.Errorf("no parameter %q in %s", member.key, law.Word)
		}
	}
	records := programRecords(p)
	example := &LawExample{target: target, requires: requires, expects: expects}
	for _, param := range target.params {
		member, ok := members[param.name]
		if !ok {
			return nil, fmt.Errorf("missing parameter %q of %s", param.name, law.Word)
		}
		v, err := lawValue(member, param.typ, records, param.name, target.pos)
		if err != nil {
			return nil, err
		}
		example.args = append(example.args, v)
	}
	return example, nil
}

func lawValue(n *jsonNode, typ valueType, records map[string]*recordType, path string, pos position) (value, error) {
	wrong := func() (value, error) {
		return value{}, fmt.Errorf("%s: expected %s, got %s", path, typ, n.kind)
	}
	switch typ {
	case intType:
		if n.kind != "number" {
			return wrong()
		}
		number, ok := exactJSONInt(n.text)
		if !ok {
			return value{}, fmt.Errorf("%s: expected an Int in the signed 128-bit range, got %s", path, n.text)
		}
		return value{number: number}, nil
	case boolType:
		if n.kind != "bool" {
			return wrong()
		}
		return value{boolean: n.boolean}, nil
	case stringType:
		if n.kind != "string" {
			return wrong()
		}
		return value{text: n.text}, nil
	case errorType:
		fields, err := lawFields(n, []parameter{{name: "code", typ: stringType}, {name: "message", typ: stringType}}, records, path, pos)
		if err != nil {
			return value{}, err
		}
		return value{fault: errorAt(pos, Code(fields[0].text), "%s", fields[1].text)}, nil
	}
	if item := optionItemType(typ); item != "" {
		if optionItemType(item) != "" {
			return value{}, fmt.Errorf("%s: an example cannot write %s, null would be ambiguous", path, typ)
		}
		if n.kind == "null" {
			return value{choice: &choiceValue{name: "Option.None", variant: 0}}, nil
		}
		v, err := lawValue(n, item, records, path, pos)
		if err != nil {
			return value{}, err
		}
		return value{choice: &choiceValue{name: "Option.Some", variant: 1, fields: []value{v}}}, nil
	}
	if kind, element, ok := collectionInner(typ); ok {
		if n.kind != "array" {
			return wrong()
		}
		if len(n.array) > maxCollectionElements {
			return value{}, fmt.Errorf("%s: %s exceeds element limit", path, kind)
		}
		items := make([]value, len(n.array))
		for i, item := range n.array {
			v, err := lawValue(item, element, records, fmt.Sprintf("%s[%d]", path, i), pos)
			if err != nil {
				return value{}, err
			}
			items[i] = v
		}
		if kind == "Array" {
			return value{array: &arrayValue{shape: []int64{int64(len(items))}, items: items}}, nil
		}
		return value{list: &listValue{items: items}}, nil
	}
	record := records[string(typ)]
	if record == nil {
		return value{}, fmt.Errorf("%s: an example cannot write %s", path, typ)
	}
	if n.kind != "object" {
		return wrong()
	}
	if !record.choice {
		fields, err := lawFields(n, record.fields, records, path, pos)
		if err != nil {
			return value{}, err
		}
		return value{record: &recordValue{name: record.sourceName(), fields: fields}}, nil
	}
	if len(n.object) != 1 {
		return value{}, fmt.Errorf("%s: expected one variant of %s, got %d members", path, typ, len(n.object))
	}
	name, body := n.object[0].key, n.object[0].val
	for i, variant := range record.variants {
		if variant.name != name {
			continue
		}
		if body.kind != "object" {
			return value{}, fmt.Errorf("%s: expected an object of %s's fields, got %s", path, name, body.kind)
		}
		fields, err := lawFields(body, variant.fields, records, path, pos)
		if err != nil {
			return value{}, err
		}
		return value{choice: &choiceValue{name: record.sourceName() + "." + name, variant: i, fields: fields}}, nil
	}
	return value{}, fmt.Errorf("%s: no variant %q in %s", path, name, typ)
}

// lawFields reads an object that names every field exactly once.
func lawFields(n *jsonNode, fields []parameter, records map[string]*recordType, path string, pos position) ([]value, error) {
	if n.kind != "object" {
		return nil, fmt.Errorf("%s: expected an object, got %s", path, n.kind)
	}
	members := make(map[string]*jsonNode, len(n.object))
	for _, member := range n.object {
		members[member.key] = member.val
	}
	values := make([]value, len(fields))
	for i, field := range fields {
		member, ok := members[field.name]
		if !ok {
			return nil, fmt.Errorf("%s.%s: missing field", path, field.name)
		}
		delete(members, field.name)
		v, err := lawValue(member, field.typ, records, path+"."+field.name, pos)
		if err != nil {
			return nil, err
		}
		values[i] = v
	}
	for _, member := range n.object {
		if _, extra := members[member.key]; extra {
			return nil, fmt.Errorf("%s: no field %q", path, member.key)
		}
	}
	return values, nil
}

// ReplayLawExample runs the law on its example in the interpreter, step by
// step as the generated theorem states it: requires returns true, the target
// returns, and expects returns true. It stops when ctx is done. Only a law
// that exports may be replayed: the export subset has no host effects.
func (p *Program) ReplayLawExample(ctx context.Context, example *LawExample) error {
	stop := new(atomic.Bool)
	defer context.AfterFunc(ctx, func() { stop.Store(true) })()
	r := runtime{
		input:       bufio.NewReader(strings.NewReader("")),
		output:      io.Discard,
		diagnostics: io.Discard,
		records:     programRecords(p),
		stop:        stop,
	}
	call := func(step string, w *word, args []value) (value, error) {
		// call may append defaults to its argument slice.
		args = append([]value(nil), args...)
		v, err := r.call(&expression{kind: "call", text: w.name, word: w, pos: w.pos}, args)
		if err != nil {
			// The first line is the finding; the rest is the learn address.
			reason, _, _ := strings.Cut(unwrapPropagation(err).Error(), "\n")
			return value{}, &LawExampleError{step, "failed: " + reason}
		}
		return v, nil
	}
	predicate := func(step string, w *word, args []value) error {
		v, err := call(step, w, args)
		if err == nil && !v.boolean {
			return &LawExampleError{step, "returned false"}
		}
		return err
	}
	if err := predicate("requires", example.requires, example.args); err != nil {
		return err
	}
	result, err := call("target", example.target, example.args)
	if err != nil {
		return err
	}
	if inner, ok := resultInner(example.target.result); ok {
		last := example.expects.params[len(example.expects.params)-1].typ
		failure := result.result.err
		switch {
		case last == inner:
			if failure != nil {
				return &LawExampleError{"target", "returned an error: " + failure.Error()}
			}
			result = result.result.value
		case failure != nil:
			result = value{choice: &choiceValue{name: "Option.None", variant: 0}}
		default:
			result = value{choice: &choiceValue{name: "Option.Some", variant: 1, fields: []value{result.result.value}}}
		}
	}
	return predicate("expects", example.expects, append(append([]value(nil), example.args...), result))
}
