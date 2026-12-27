package lang

import (
	"fmt"
	"strings"
)

// constList and constMap build the list or map of a constant (#545).
func (e *watEmitter) constList(pos position, items []value, typ valueType) {
	_, inner, _ := collectionInner(typ)
	e.listOf(len(items), inner, func(i int) { e.emitConstValue(pos, items[i], inner) })
}

func (e *watEmitter) constMap(pos position, m *mapValue, typ valueType) {
	keyType, inner, _ := mapTypes(typ)
	k, v := mapKeySpec(keyType), watSpecOf(inner)
	out := e.temp("map"+e.nextID(), nullableRef("(ref "+watMapType(k, v)+")"))
	e.line("call " + watMapNew(k, v))
	e.line("local.set " + out)
	for _, row := range m.rows() {
		e.line("local.get " + out)
		e.line("ref.as_non_null")
		e.emitConstValue(pos, m.keyValue(row.key), keyType)
		e.emitConstValue(pos, row.value, inner)
		e.line("call " + watMapPut(k, v))
		e.line("local.set " + out)
	}
	e.line("local.get " + out)
	e.line("ref.as_non_null")
}

// sharedConst reads the global that keeps a constant whose list or map this
// use only reads. The first use builds it.
func (e *watEmitter) sharedConst(x *expression) {
	name := e.sharedConsts[x.constDecl]
	if name == "" {
		if e.sharedConsts == nil {
			e.sharedConsts = map[*constDecl]string{}
		}
		name = fmt.Sprintf("$zhex_const%d", len(e.sharedConsts)+1)
		e.sharedConsts[x.constDecl] = name
		typ := e.watLocalType(x.constDecl.typ)
		e.sharedDecls = append(e.sharedDecls, fmt.Sprintf("(global %s (mut %s) (ref.null %s))", name, typ, strings.TrimSuffix(strings.TrimPrefix(typ, "(ref null "), ")")))
	}
	e.line("global.get " + name)
	e.line("ref.is_null")
	e.line("if")
	e.depth++
	e.emitConstValue(x.pos, x.constDecl.val, x.constDecl.typ)
	e.line("global.set " + name)
	e.depth--
	e.line("end")
	e.line("global.get " + name)
	e.line("ref.as_non_null")
}
