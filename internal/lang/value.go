package lang

import (
	"time"
	"zhex/internal/zhexrt"
)

// value is the interpreter's runtime value representation (56 bytes on 64-bit
// platforms, with its two pointer-bearing fields placed first to minimize GC
// pointer scanning). Int, Bool, Unit, and String stay unboxed directly in the
// struct; all heap, reference, and rare payloads share obj.
type value struct {
	text    string // String (unboxed; 16 B, 1 pointer)
	obj     any    // heap/reference/rare payload (16 B, 2 words)
	number  i128   // Int / Duration (unboxed; 16 B, 0 pointers)
	boolean bool   // Bool (unboxed; 1 B + 7 B pad, 0 pointers)
}

func bytesVal(data []byte) value {
	if len(data) == 0 {
		return value{}
	}
	return value{obj: data}
}

func resultVal(res *inputResult) value {
	if res == nil {
		return value{}
	}
	return value{obj: res}
}

func faultVal(err error) value {
	if err == nil {
		return value{}
	}
	return value{obj: err}
}

func bufferVal(b *bufferValue) value {
	if b == nil {
		return value{}
	}
	return value{obj: b}
}

func fileVal(f *fileValue) value {
	if f == nil {
		return value{}
	}
	return value{obj: f}
}

func lockVal(l *zhexrt.Lock) value {
	if l == nil {
		return value{}
	}
	return value{obj: l}
}

func memLockVal(l *memLock) value {
	if l == nil {
		return value{}
	}
	return value{obj: l}
}

func netVal(n *netValue) value {
	if n == nil {
		return value{}
	}
	return value{obj: n}
}

func procVal(p *zhexrt.Proc) value {
	if p == nil {
		return value{}
	}
	return value{obj: p}
}

func recordVal(r *recordValue) value {
	if r == nil {
		return value{}
	}
	return value{obj: r}
}

func listVal(l *listValue) value {
	if l == nil {
		return value{}
	}
	return value{obj: l}
}

func arrayVal(a *arrayValue) value {
	if a == nil {
		return value{}
	}
	return value{obj: a}
}

func choiceVal(c *choiceValue) value {
	if c == nil {
		return value{}
	}
	return value{obj: c}
}

func mapVal(m *mapValue) value {
	if m == nil {
		return value{}
	}
	return value{obj: m}
}

func setVal(s *setValue) value {
	if s == nil {
		return value{}
	}
	return value{obj: s}
}

func functionVal(f *partialValue) value {
	if f == nil {
		return value{}
	}
	return value{obj: f}
}

func momentVal(t time.Time) value {
	if t.IsZero() {
		return value{}
	}
	return value{obj: t}
}

func zoneVal(z *time.Location) value {
	if z == nil {
		return value{}
	}
	return value{obj: z}
}

func (v value) asBytes() []byte {
	b, _ := v.obj.([]byte)
	return b
}

func (v value) asResult() *inputResult {
	r, _ := v.obj.(*inputResult)
	return r
}

func (v value) asFault() error {
	err, _ := v.obj.(error)
	return err
}

func (v value) asBuffer() *bufferValue {
	b, _ := v.obj.(*bufferValue)
	return b
}

func (v value) asFile() *fileValue {
	f, _ := v.obj.(*fileValue)
	return f
}

func (v value) asLock() *zhexrt.Lock {
	l, _ := v.obj.(*zhexrt.Lock)
	return l
}

func (v value) asMemLock() *memLock {
	l, _ := v.obj.(*memLock)
	return l
}

func (v value) asNet() *netValue {
	n, _ := v.obj.(*netValue)
	return n
}

func (v value) asProc() *zhexrt.Proc {
	p, _ := v.obj.(*zhexrt.Proc)
	return p
}

func (v value) asRecord() *recordValue {
	r, _ := v.obj.(*recordValue)
	return r
}

func (v value) asList() *listValue {
	l, _ := v.obj.(*listValue)
	return l
}

func (v value) asArray() *arrayValue {
	a, _ := v.obj.(*arrayValue)
	return a
}

func (v value) asChoice() *choiceValue {
	c, _ := v.obj.(*choiceValue)
	return c
}

func (v value) asMap() *mapValue {
	m, _ := v.obj.(*mapValue)
	return m
}

func (v value) asSet() *setValue {
	s, _ := v.obj.(*setValue)
	return s
}

func (v value) asFunction() *partialValue {
	f, _ := v.obj.(*partialValue)
	return f
}

func (v value) asMoment() time.Time {
	t, _ := v.obj.(time.Time)
	return t
}

func (v value) asZone() *time.Location {
	z, _ := v.obj.(*time.Location)
	return z
}
