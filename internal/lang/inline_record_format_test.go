package lang

import (
	"strings"
	"testing"
)

func TestFormatInlineRecordTypesAndLiterals(t *testing.T) {
	in := strings.Join([]string{
		"word size( ) -> ( rows : Int , cols : Int )",
		"    ( cols : 80 , rows : 24 )",
		"let s : ( rows : Int , cols : Int ) = ( cols : 80 , rows : 24 )",
		"",
	}, "\n")
	want := strings.Join([]string{
		"word size() -> (rows: Int, cols: Int)",
		"    (cols: 80, rows: 24)",
		"let s: (rows: Int, cols: Int) = (cols: 80, rows: 24)",
		"",
	}, "\n")
	got, err := FormatSource(in)
	if err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestFormatInlineRecordDestructuringAndRenames(t *testing.T) {
	in := strings.Join([]string{
		"let ( cols : w , rows : h ) = size( )",
		"let (cols,rows)=size()",
		"",
	}, "\n")
	want := strings.Join([]string{
		"let (cols: w, rows: h) = size()",
		"let (cols, rows) = size()",
		"",
	}, "\n")
	got, err := FormatSource(in)
	if err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestFormatInlineRecordMultilineGenericsAndTrailingComma(t *testing.T) {
	in := strings.Join([]string{
		"let s: Result < ( cols : Int , rows : Int ) , Error > = ok( ( cols : 80 , rows : 24 ) )",
		"let p = (",
		"    rows: 24,",
		"    cols: 80,",
		")",
		"",
	}, "\n")
	got, err := FormatSource(in)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"let s: Result<(cols: Int, rows: Int), Error> = ok((cols: 80, rows: 24))",
		"    rows: 24,",
		"    cols: 80,",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("formatted output misses %q:\n%s", want, got)
		}
	}
}
