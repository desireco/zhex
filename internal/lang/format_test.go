package lang

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFormatUnit(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want string
	}{
		{
			name: "empty and whitespace only",
			in:   "   \r\n  \n\n",
			want: "",
		},
		{
			name: "binary operators and spacing",
			in:   "let x=1+2*3-4/2%2\nlet ok=x<10 and x>=1 or x==0 and x!=5\n",
			want: "let x = 1 + 2 * 3 - 4 / 2 % 2\nlet ok = x < 10 and x >= 1 or x == 0 and x != 5\n",
		},
		{
			name: "unary minus in all positions",
			in: strings.Join([]string{
				"let a = - 1",
				"let b = - offset",
				"let c = a+- b",
				"let d = a - - b",
				"let e = ( - x )",
				"let f = [ - 1 , - 2 ]",
				"let g = xs[ - 2 : ]",
				"let h = xs[ : - 1 ]",
				"let i = foo( - 1 , - 2 )",
				"let j = Point( x : - 1 , y : - 2 )",
				"let k = - a - 1",
				"word neg() -> Int",
				"    return - 1",
				"let flag = not  x",
				"let n = text.to-int(\"5\") try-1",
				"",
			}, "\n"),
			want: strings.Join([]string{
				"let a = -1",
				"let b = -offset",
				"let c = a + -b",
				"let d = a - -b",
				"let e = (-x)",
				"let f = [-1, -2]",
				"let g = xs[-2:]",
				"let h = xs[:-1]",
				"let i = foo(-1, -2)",
				"let j = Point(x: -1, y: -2)",
				"let k = -a - 1",
				"word neg() -> Int",
				"    return -1",
				"let flag = not x",
				"let n = text.to-int(\"5\") try - 1",
				"",
			}, "\n"),
		},
		{
			name: "slice colons tight vs map and record colons spaced",
			in: strings.Join([]string{
				"let a = xs[ 1 : 4 ]",
				"let b = xs[ : 3 ]",
				"let c = xs[ - 3 : ]",
				"let d = xs[ : ]",
				"let e = xs[ a+1 : b-1 ]",
				"let m: Map<String, Int> = { \"a\" : 1 , \"b\" : 2 }",
				"let list-of-maps = [ { \"k\" : 1 } , Person( name : \"Ada\" , age : 36 ) ]",
				"",
			}, "\n"),
			want: strings.Join([]string{
				"let a = xs[1:4]",
				"let b = xs[:3]",
				"let c = xs[-3:]",
				"let d = xs[:]",
				"let e = xs[a + 1:b - 1]",
				"let m: Map<String, Int> = {\"a\": 1, \"b\": 2}",
				"let list-of-maps = [{\"k\": 1}, Person(name: \"Ada\", age: 36)]",
				"",
			}, "\n"),
		},
		{
			name: "type annotations generics and comparisons",
			in: strings.Join([]string{
				"type Box < T > = choice",
				"    Full( value : T )",
				"    Empty",
				"type Names = List < String >",
				"word process( m : Map < String , List < Int > > , cb : ( List < Int > ) -> Option < Int > ) -> Result < Int , Error >",
				"    if a < b and c > d",
				"        if ( a < b ) and ( c > d )",
				"            return ok( 1 )",
				"    ok( 0 )",
				"",
			}, "\n"),
			want: strings.Join([]string{
				"type Box<T> = choice",
				"    Full(value: T)",
				"    Empty",
				"type Names = List<String>",
				"word process(m: Map<String, List<Int>>, cb: (List<Int>) -> Option<Int>) -> Result<Int, Error>",
				"    if a < b and c > d",
				"        if (a < b) and (c > d)",
				"            return ok(1)",
				"    ok(0)",
				"",
			}, "\n"),
		},
		{
			name: "const word flow pipe with keywords",
			in: strings.Join([]string{
				"const _n=6",
				"word add( a : Int , b : Int = 1 ) -> Int",
				"    a+b",
				"let xs = [ 4 ]|>list.append  4|>list.length",
				"let ys = flow [ 1 , 2 ]",
				"    list.append  3",
				"let zs = [ 1 , 2 ]",
				"with list",
				"    append  3",
				"if ( x == 1 )",
				"    print( \"ok\" )",
				"elif ( x == 2 )",
				"    print( \"two\" )",
				"while ( x < 3 )",
				"    x = x+1",
				"",
			}, "\n"),
			want: strings.Join([]string{
				"const _n = 6",
				"word add(a: Int, b: Int = 1) -> Int",
				"    a + b",
				"let xs = [4] |> list.append 4 |> list.length",
				"let ys = flow [1, 2]",
				"    list.append 3",
				"let zs = [1, 2]",
				"with list",
				"    append 3",
				"if (x == 1)",
				"    print(\"ok\")",
				"elif (x == 2)",
				"    print(\"two\")",
				"while (x < 3)",
				"    x = x + 1",
				"",
			}, "\n"),
		},
		{
			name: "comments doc comments crlf blank lines and trailing spaces",
			in: "##   Adds two numbers.   \r\n" +
				"## > add(1,   2)\r\n" +
				"word add(a:Int,b:Int)->Int   \r\n" +
				"    # inline   indentation preserved   \r\n" +
				"    a+b    # sum them   \r\n" +
				"\r\n\r\n\r\n" +
				"let s = \"a  +  b # not a comment\"\r\n\r\n",
			want: "##   Adds two numbers.\n" +
				"## > add(1,   2)\n" +
				"word add(a: Int, b: Int) -> Int\n" +
				"    # inline   indentation preserved\n" +
				"    a + b # sum them\n" +
				"\n" +
				"let s = \"a  +  b # not a comment\"\n",
		},
		{
			name: "collect entries and splices",
			in: strings.Join([]string{
				"let xs=collect",
				"    0",
				"    ... left",
				"    if flag",
				"        1",
				"    elif other",
				"        2",
				"    else",
				"        3",
				"    for n in nums",
				"        n*2",
				"let empty: List<Int> = collect",
				"",
			}, "\n"),
			want: strings.Join([]string{
				"let xs = collect",
				"    0",
				"    ...left",
				"    if flag",
				"        1",
				"    elif other",
				"        2",
				"    else",
				"        3",
				"    for n in nums",
				"        n * 2",
				"let empty: List<Int> = collect",
				"",
			}, "\n"),
		},
		{
			name: "comprehensions and splices",
			in: strings.Join([]string{
				"let doubled=[ x*2 for x in xs if x>0 ]",
				"let flat=[ ...row for row in rows ]",
				"let pairs=[ x+y for x in xs for y in ys if x>0 if y>0 ]",
				"let grid=[",
				"    [ n for n in row ]",
				"    for row in rows",
				"]",
				"",
			}, "\n"),
			want: strings.Join([]string{
				"let doubled = [x * 2 for x in xs if x > 0]",
				"let flat = [...row for row in rows]",
				"let pairs = [x + y for x in xs for y in ys if x > 0 if y > 0]",
				"let grid = [",
				"    [n for n in row]",
				"    for row in rows",
				"]",
				"",
			}, "\n"),
		},
		{
			name: "postfix field access",
			in:   "let x = bytes[ 0 ].x\nlet y = get-point( 1 ).y\n",
			want: "let x = bytes[0].x\nlet y = get-point(1).y\n",
		},
		{
			name: "multiline delimited expressions",
			in: strings.Join([]string{
				"let xs = [",
				"    - 1,",
				"    - 2",
				"]",
				"let total = (",
				"    a",
				"    - b",
				")",
				"",
			}, "\n"),
			want: strings.Join([]string{
				"let xs = [",
				"    -1,",
				"    -2",
				"]",
				"let total = (",
				"    a",
				"    - b",
				")",
				"",
			}, "\n"),
		},
		{
			name: "generic type spanning lines",
			in: strings.Join([]string{
				"word process(m: Map < String,",
				"    List < Int > >, n: Int) -> Int",
				"    1",
				"",
			}, "\n"),
			want: strings.Join([]string{
				"word process(m: Map<String,",
				"    List<Int>>, n: Int) -> Int",
				"    1",
				"",
			}, "\n"),
		},
		{
			name: "comparisons spanning lines stay spaced",
			in: strings.Join([]string{
				"word cmp(a: Int, b: Int) -> Bool",
				"    a < b",
				"print(cmp(x <",
				"    y, z > w))",
				"",
			}, "\n"),
			want: strings.Join([]string{
				"word cmp(a: Int, b: Int) -> Bool",
				"    a < b",
				"print(cmp(x <",
				"    y, z > w))",
				"",
			}, "\n"),
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := Format("test.zhex", tc.in)
			if err != nil {
				t.Fatalf("Format failed: %v", err)
			}
			if got != tc.want {
				t.Fatalf("Format mismatch:\ngot:\n%q\nwant:\n%q", got, tc.want)
			}
			// Idempotence check.
			again, err := Format("test.zhex", got)
			if err != nil {
				t.Fatalf("second Format failed: %v", err)
			}
			if again != got {
				t.Fatalf("Format not idempotent:\nfirst:\n%q\nsecond:\n%q", got, again)
			}
		})
	}
}

func TestFormatSyntaxError(t *testing.T) {
	in := "let x = (\n"
	_, err := Format("broken.zhex", in)
	if err == nil {
		t.Fatal("expected syntax error, got nil")
	}
	if !strings.Contains(err.Error(), "broken.zhex:1:") {
		t.Fatalf("expected annotated diagnostic with file:line, got %q", err.Error())
	}
}

func TestFormatCorpusGate(t *testing.T) {
	roots := []string{"../../examples", "../../aoc"}
	count := 0
	for _, root := range roots {
		if _, err := os.Stat(root); err != nil {
			if os.IsNotExist(err) {
				continue
			}
			t.Fatalf("stat %s: %v", root, err)
		}
		err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() || !strings.HasSuffix(path, ".zhex") {
				return nil
			}
			count++
			raw, err := os.ReadFile(path)
			if err != nil {
				t.Fatalf("read %s: %v", path, err)
			}
			formatted, err := Format(path, string(raw))
			if err != nil {
				t.Fatalf("Format(%s) failed: %v", path, err)
			}
			second, err := Format(path, formatted)
			if err != nil {
				t.Fatalf("second Format(%s) failed: %v", path, err)
			}
			if second != formatted {
				t.Fatalf("Format(%s) is not idempotent", path)
			}
			if _, err := parse(path, formatted); err != nil {
				t.Fatalf("parse(Format(%s)) failed: %v", path, err)
			}
			return nil
		})
		if err != nil {
			t.Fatalf("walk %s: %v", root, err)
		}
	}
	if count == 0 {
		t.Fatal("corpus gate found zero .zhex files")
	}
}

// TestFormatDefer pins the defer statement's canonical spacing (#348): one
// call after the keyword, the short bare-call form, and both catch forms.
func TestFormatDefer(t *testing.T) {
	cases := []struct{ name, in, want string }{
		{
			name: "call with spaces",
			in:   "word work(f: File) -> Unit\n    defer file.close( f )\n    print(1)\n",
			want: "word work(f: File) -> Unit\n    defer file.close(f)\n    print(1)\n",
		},
		{
			name: "short bare call form",
			in:   "word work() -> Unit\n    defer print \"bye\"\n    print(1)\n",
			want: "word work() -> Unit\n    defer print \"bye\"\n    print(1)\n",
		},
		{
			name: "catch with block handler",
			in:   "word work() -> Unit\n    defer risky() catch e\n        print( e )\n    print(1)\n",
			want: "word work() -> Unit\n    defer risky() catch e\n        print(e)\n    print(1)\n",
		},
		{
			name: "catch with same-line fallback",
			in:   "word work() -> Unit\n    defer risky() catch  0\n    print(1)\n",
			want: "word work() -> Unit\n    defer risky() catch 0\n    print(1)\n",
		},
		{
			name: "eager arguments keep spacing",
			in:   "word work() -> Unit\n    defer note( n +  1 , \"x\" )\n    print(1)\n",
			want: "word work() -> Unit\n    defer note(n + 1, \"x\")\n    print(1)\n",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := Format("test.zhex", tc.in)
			if err != nil {
				t.Fatalf("Format failed: %v", err)
			}
			if got != tc.want {
				t.Fatalf("Format mismatch:\ngot:\n%q\nwant:\n%q", got, tc.want)
			}
			again, err := Format("test.zhex", got)
			if err != nil {
				t.Fatalf("second Format failed: %v", err)
			}
			if again != got {
				t.Fatalf("Format not idempotent:\nfirst:\n%q\nsecond:\n%q", got, again)
			}
		})
	}
	// A defer with no call is a diagnostic, not a formatting change.
	_, err := Format("test.zhex", "word work() -> Unit\n    defer\n    print(1)\n")
	if err == nil {
		t.Fatal("defer alone must be a diagnostic, not formatted output")
	}
	report, ok := Report(err)
	if !ok || !strings.Contains(report, `"code":"expected-expression"`) {
		t.Fatalf("error %v; want expected-expression", err)
	}
}

func TestFormatIndexedWriteRightSides(t *testing.T) {
	cases := []struct{ name, in, want string }{
		{
			name: "one-line catch",
			in:   "var values = [1]\nvalues[0] = text.to-int( \"bad\" ) catch  0\n",
			want: "var values = [1]\nvalues[0] = text.to-int(\"bad\") catch 0\n",
		},
		{
			name: "catch with block handler",
			in:   "var values = [1]\nvalues[0] = text.to-int(\"x\") catch problem\n    print( error.code( problem ) )\n    -1\n",
			want: "var values = [1]\nvalues[0] = text.to-int(\"x\") catch problem\n    print(error.code(problem))\n    -1\n",
		},
		{
			name: "if block",
			in:   "var values = [1]\nvalues[0] = if ready\n    1\nelse\n    2\n",
			want: "var values = [1]\nvalues[0] = if ready\n    1\nelse\n    2\n",
		},
		{
			name: "one-line flow",
			in:   "var values = [1]\nvalues[0] = \"12\"|>text.length\n",
			want: "var values = [1]\nvalues[0] = \"12\" |> text.length\n",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := Format("test.zhex", tc.in)
			if err != nil {
				t.Fatalf("Format failed: %v", err)
			}
			if got != tc.want {
				t.Fatalf("Format mismatch:\ngot:\n%q\nwant:\n%q", got, tc.want)
			}
			again, err := Format("test.zhex", got)
			if err != nil {
				t.Fatalf("second Format failed: %v", err)
			}
			if again != got {
				t.Fatalf("Format not idempotent:\nfirst:\n%q\nsecond:\n%q", got, again)
			}
		})
	}
}

func TestFormatShortFormGenericParameter(t *testing.T) {
	in := "word count xs: List<Int> -> Int\n    list.length(xs)\n"
	got, err := Format("test.zhex", in)
	if err != nil {
		t.Fatalf("Format failed: %v", err)
	}
	if got != in {
		t.Fatalf("Format mismatch:\ngot:\n%q\nwant:\n%q", got, in)
	}
}

func TestFormatUsePathWithKeywordLikeSegments(t *testing.T) {
	cases := []string{
		"use foo/needs\n",
		"use foo/as\n",
		"use foo/needs as n\n",
		"use foo/as needs file\n",
		"use a/as/b\n",
		"use std/needs\n",
	}
	for _, in := range cases {
		got, err := Format("test.zhex", in)
		if err != nil {
			t.Fatalf("Format(%q) failed: %v", in, err)
		}
		if got != in {
			t.Fatalf("Format(%q) = %q, want %q", in, got, in)
		}
		again, err := Format("test.zhex", got)
		if err != nil {
			t.Fatalf("second Format(%q) failed: %v", got, err)
		}
		if again != got {
			t.Fatalf("Format(%q) not idempotent: %q", in, again)
		}
	}
}
