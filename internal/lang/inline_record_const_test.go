package lang

import (
	"strings"
	"testing"
)

func TestInlineRecordConstFoldsAndFieldReads(t *testing.T) {
	src := `const size: (cols: Int, rows: Int) = (rows: 24, cols: 80)
const area: Int = size.cols * size.rows
const nested: (inner: (x: Int, y: Int), n: Int) = (n: 3, inner: (y: 2, x: 1))
const x: Int = nested.inner.x
const label: (a: String, b: Bool) = (b: true, a: "ok")
`
	p, err := Compile("test.zhex", src)
	if err != nil {
		t.Fatal(err)
	}
	byName := map[string]*constDecl{}
	for _, cd := range p.consts {
		byName[cd.name] = cd
	}
	size := byName["size"]
	if got := string(size.typ); got != "(cols: Int, rows: Int)" {
		t.Fatalf("size type = %q", got)
	}
	if size.val.record == nil || len(size.val.record.fields) != 2 {
		t.Fatalf("size value = %#v", size.val)
	}
	if size.val.record.fields[0].number.String() != "80" || size.val.record.fields[1].number.String() != "24" {
		t.Fatalf("size fields not canonical: %v, %v", size.val.record.fields[0].number, size.val.record.fields[1].number)
	}
	if byName["area"].val.number.String() != "1920" {
		t.Fatalf("area = %s", byName["area"].val.number)
	}
	if byName["x"].val.number.String() != "1" {
		t.Fatalf("x = %s", byName["x"].val.number)
	}
	if byName["label"].val.record.fields[0].text != "ok" || !byName["label"].val.record.fields[1].boolean {
		t.Fatalf("label = %#v", byName["label"].val.record.fields)
	}
}

func TestInlineRecordConstRejectsMutableFieldTypesAndResult(t *testing.T) {
	for _, src := range []string{
		"const s: (xs: List<Int>, n: Int) = (xs: [1], n: 2)\nprint(1)\n",
		"const s: (m: Map<String, Int>, n: Int) = (m: {\"a\": 1}, n: 2)\nprint(1)\n",
		"const s: (a: Array<Int>, n: Int) = (a: array.new([1], 2), n: 2)\nprint(1)\n",
		"const s: (a: Set<Int>, n: Int) = (a: set.new(), n: 2)\nprint(1)\n",
		"const s: (a: Buffer, n: Int) = (a: buffer.new(), n: 2)\nprint(1)\n",
		"const s: (a: File, n: Int) = (a: file.open(\"x\") try, n: 2)\nprint(1)\n",
		"const s: (a: Unit, n: Int) = (a: print(1), n: 2)\nprint(1)\n",
		"const s: (a: Error, n: Int) = (a: error.new(\"x\", \"y\"), n: 2)\nprint(1)\n",
		"const s: (a: (Int) -> Int, n: Int) = (a: int.to-string(_), n: 2)\nprint(1)\n",
	} {
		code, msg := compileErr(t, src)
		if code != "const-type" || !strings.Contains(msg, "inline named records") {
			t.Errorf("%q: code=%s msg=%s", src, code, msg)
		}
	}
	for _, src := range []string{
		"const s: (a: Result<Int, Error>, n: Int) = (a: ok(1), n: 2)\nprint(1)\n",
		"const s = (a: ok(1), n: 2)\nprint(1)\n",
	} {
		code, msg := compileErr(t, src)
		if code != "unhandled-result" || !strings.Contains(msg, "a Result cannot be stored in an inline record") {
			t.Errorf("%q: code=%s msg=%s", src, code, msg)
		}
	}
}

func TestInlineRecordConstModuleImportAndFieldRead(t *testing.T) {
	files := map[string]string{
		"m.zhex": "const size: (cols: Int, rows: Int) = (cols: 80, rows: 24)\n",
	}
	p, err := CompileModules("main.zhex", "use m\nconst total: Int = m.size.cols + m.size.rows\nprint(total)\n", mapResolver(files))
	if err != nil {
		t.Fatal(err)
	}
	if got := p.consts[0].val.number.String(); got != "104" {
		t.Fatalf("total = %s", got)
	}
}
