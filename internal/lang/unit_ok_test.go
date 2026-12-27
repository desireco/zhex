package lang

import (
	"bytes"
	"strings"
	"testing"
)

// A Unit word that ends in ok() stands on its own: what another file makes
// the checker infer changes nothing (#552).
func TestUnitWordEndingInOkIgnoresOtherFiles(t *testing.T) {
	files := mapResolver(map[string]string{
		"part.zhex": `word check-all(order: String) -> Unit
    for name in text.split(order, ",")
        if name == ""
            return err(error.new("source", "no name"))
        text.to-int(name) try
    ok()

word plain(order: String) -> Unit
    text.to-int(order) try
    ok()

word twice(f: (Int) -> Int) -> Int
    f(f(1))
`,
		"other.zhex": `type P = record
    age: Int

word sorted(all: List<P>) -> List<P>
    list.sort-by(all, _.age)
`,
	})
	for _, uses := range []string{"use other\nuse part\n", "use part\nuse other\n"} {
		source := uses + `
part.check-all("1,2") catch
    print("wrong")
part.check-all("1,") catch problem
    print(error.message(problem))
part.plain("x") catch
    print("no number")
print(list.length(other.sorted([other.P(1)])))
`
		program, err := CompileModules("main.zhex", source, files)
		if err != nil {
			t.Fatalf("%s: %v", uses, err)
		}
		var out bytes.Buffer
		if err := program.Run(strings.NewReader(""), &out); err != nil {
			t.Fatal(err)
		}
		if want := "no name\nno number\n1\n"; out.String() != want {
			t.Fatalf("got %q, want %q", out.String(), want)
		}
	}
}
