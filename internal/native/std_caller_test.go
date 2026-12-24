package native

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"zhex/internal/lang"
)

// callerProgram runs one failing case, chosen by its first argument, so one
// binary covers every shape (#401). Each case's report must be the
// interpreter's, byte for byte.
func callerAgreement(t *testing.T, uses string, modules map[string]string, cases []string) {
	t.Helper()
	requireGo(t)
	var source strings.Builder
	source.WriteString(uses)
	source.WriteString("\n")
	for i, body := range cases {
		fmt.Fprintf(&source, "word case%d() -> Unit\n    %s\n\n", i, strings.ReplaceAll(body, "\n", "\n    "))
	}
	source.WriteString("let which = console.arg(0) try\n")
	for i, body := range cases {
		call := fmt.Sprintf("case%d()", i)
		if strings.Contains(body, " try") { // a word with a try is fallible
			call += " try"
		}
		fmt.Fprintf(&source, "if which == \"%d\"\n    %s\n", i, call)
	}
	resolve := func(name string) (lang.ModuleSource, bool) {
		text, ok := modules[name]
		return lang.ModuleSource{Path: name + ".zhex", Source: text}, ok
	}
	outDir := filepath.Join(t.TempDir(), "callers")
	if err := Compile("callers.zhex", source.String(), outDir, resolve); err != nil {
		t.Fatalf("compile: %v", err)
	}
	for i, body := range cases {
		arg := fmt.Sprint(i)
		var out bytes.Buffer
		err := lang.RunWithModules("callers.zhex", source.String(), strings.NewReader(""), &out, nil, []string{arg}, resolve)
		if err == nil {
			t.Fatalf("case %d did not fail:\n%s", i, body)
		}
		cmd := exec.Command(filepath.Join(outDir, "callers"), arg)
		var stdout, stderr bytes.Buffer
		cmd.Stdout, cmd.Stderr, cmd.Stdin = &stdout, &stderr, strings.NewReader("")
		if runErr := cmd.Run(); runErr == nil {
			t.Fatalf("case %d: the binary did not fail", i)
		}
		if want := err.Error() + "\n"; stderr.String() != want || stdout.String() != out.String() {
			t.Errorf("case %d:\n%s\ninterpreter:\n%s\nnative:\n%s", i, body, want, stderr.String())
		}
		if os.Getenv("SHOW_CALLERS") != "" {
			t.Logf("case %d:\n%s", i, stderr.String())
		}
	}
}

func TestNativeStandardModuleCallers(t *testing.T) {
	files := fstest.MapFS{}
	for name, text := range map[string]string{
		"boom": `word div(a: Int) -> Int
    1 / a

word make() -> Result<Int, Error>
    err(error.new("boom", "made in the module"))

word explicit(a: Int) -> Result<Int, Error>
    ok(1 / a)

word each(f: (Int) -> Int) -> Int
    f(0)

word deep(n: Int) -> Int
    if n == 0
        1 / n
    else
        deep(n - 1)
`,
		"outer": `use std/boom

word go() -> Int
    boom.div(0)
`,
	} {
		files["std/"+name+".zhex"] = &fstest.MapFile{Data: []byte(text)}
	}
	t.Cleanup(lang.SetStandardModulesForTest(files))
	uses := `use std/boom
use std/outer
use helper

word bad(n: Int) -> Int
    1 / n

word through(n: Int) -> Int
    boom.div(n)
`
	callerAgreement(t, uses, map[string]string{"helper": "use std/boom\n\nword go() -> Int\n    boom.div(0)\n"}, []string{
		"print(boom.div(0))",
		"print(boom.make() try)",
		"let r = boom.make()\nlet n = r try\nprint(n)",
		"print(boom.explicit(0) try)",
		"print(helper.go())",
		"print(outer.go())",
		"print(through(0))",
		"let f = boom.div(_)\nprint(f(0))",
		"let f = boom.explicit(_)\nprint(f(0) try)",
		"let f = boom.div(_)\nlet g = f\nlet xs = list.map([0], g)\nprint(list.length(xs))",
		"print(boom.each(boom.div(_)))",
		"print(boom.each(bad(_)))",
		"print(boom.each(through(_)))",
		"let n = flow 0\n    boom.div\nprint(n)",
		"defer boom.div(0)\nprint(\"body\")",
		"let f = boom.div(_)\ndefer f(0)\nprint(\"body\")",
		"print(boom.deep(5))",
		"let n = boom.make() catch p\n    print(error.line(p))\n    let w = error.wrap(\"app\", \"while loading\", p)\n    let back: List<Error> = [w]\n    print(error.message(back[0]))\n    0\nlet m = boom.make() try\nprint(n + m)",
	})
}

// The shipped modules, on failures that need no network and start nothing.
func TestNativeShippedModuleCallers(t *testing.T) {
	uses := `use std/http
use std/oauth
use std/process
`
	callerAgreement(t, uses, nil, []string{
		"let r = process.run([\"zhex-no-such-command\"]) try\nprint(r.exit-code)",
		"let r = http.fetch(http.Request(\"nowhere\")) try\nprint(r.status)",
		"let claims = oauth.jwt-payload(\"x\")\nlet c = claims try\nprint(json.encode(c) try)",
		"let t = oauth.refresh(oauth.Provider(\"id\", \"nowhere\", \"nowhere\"), \"token\") try\nprint(t.access-token)",
		"let xs = list.try-map([\"file:///x\"], process.open-url(_)) try\nprint(list.length(xs))",
		"process.open-url(\"file:///x\") try",
	})
}
