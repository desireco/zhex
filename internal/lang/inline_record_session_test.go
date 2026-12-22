package lang

import (
	"bytes"
	"strings"
	"testing"
)

func TestSessionInlineRecordEchoWordsAndExport(t *testing.T) {
	var out bytes.Buffer
	session := NewSession(strings.NewReader(""), &out, nil, nil)
	if _, err := session.Enter("word size() -> (cols: Int, rows: Int)\n    (cols: 80, rows: 24)\n"); err != nil {
		t.Fatal(err)
	}
	echo, err := session.Enter("size()")
	if err != nil || echo != "(cols: 80, rows: 24)" {
		t.Fatalf("call echo = %q, err = %v", echo, err)
	}
	if _, err := session.Enter("let s = (rows: 24, cols: 80)"); err != nil {
		t.Fatal(err)
	}
	echo, err = session.Enter("s")
	if err != nil || echo != "(cols: 80, rows: 24)" {
		t.Fatalf("value echo = %q, err = %v", echo, err)
	}
	words := session.Words()
	if len(words) != 1 || words[0] != "size() -> (cols: Int, rows: Int)" {
		t.Fatalf("words = %q", words)
	}
	exported, err := session.Export()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(exported, "let s: (cols: Int, rows: Int) = (cols: 80, rows: 24)") {
		t.Fatalf("export =\n%s", exported)
	}
	var out2 bytes.Buffer
	restored := NewSession(strings.NewReader(""), &out2, nil, nil)
	if _, err := restored.Enter(exported); err != nil {
		t.Fatalf("restore: %v\n%s", err, exported)
	}
	echo, err = restored.Enter("s")
	if err != nil || echo != "(cols: 80, rows: 24)" {
		t.Fatalf("restored echo = %q, err = %v", echo, err)
	}
}

func TestSessionInlineRecordDestructuringAcrossEntries(t *testing.T) {
	var out bytes.Buffer
	session := NewSession(strings.NewReader(""), &out, nil, nil)
	if _, err := session.Enter("let s = (rows: 24, cols: 80)"); err != nil {
		t.Fatal(err)
	}
	if _, err := session.Enter("let (cols: w, rows: h) = s"); err != nil {
		t.Fatal(err)
	}
	echo, err := session.Enter("w + h")
	if err != nil || echo != "104" {
		t.Fatalf("echo = %q, err = %v", echo, err)
	}
	exported, err := session.Export()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(exported, "let w: Int = 80") || !strings.Contains(exported, "let h: Int = 24") {
		t.Fatalf("export =\n%s", exported)
	}
}

func TestReplInlineRecordIncompleteDelimiter(t *testing.T) {
	for _, tc := range []struct {
		source string
		want   bool
	}{
		{"let x = (cols: 1,\n", true},
		{"let (cols, rows) = size(", true},
		{"let x = (cols: 1, rows: 2)\n", false},
		{"let (cols, rows) = size()\n", false},
	} {
		_, err := Compile("repl", tc.source)
		if IsIncomplete(err) != tc.want {
			t.Errorf("%q: IsIncomplete = %t, want %t (err=%v)", tc.source, IsIncomplete(err), tc.want, err)
		}
	}
}
