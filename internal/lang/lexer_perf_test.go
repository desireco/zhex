package lang

import (
	"fmt"
	"strings"
	"testing"
)

func testPos(line, col int) position {
	return position{file: "t.zhex", line: line, column: col}
}

func TestLexerUTF8ColumnsAndPositions(t *testing.T) {
	p := testPos
	cases := []struct {
		name   string
		source string
		want   []token
	}{
		{
			name:   "empty",
			source: "",
			want: []token{
				{kind: "eof", pos: p(1, 1)},
			},
		},
		{
			name:   "trailing-newline",
			source: "let x = 1\n",
			want: []token{
				{kind: "name", text: "let", pos: p(1, 1), end: p(1, 4)},
				{kind: "name", text: "x", pos: p(1, 5), end: p(1, 6)},
				{kind: "=", text: "=", pos: p(1, 7), end: p(1, 8)},
				{kind: "number", text: "1", pos: p(1, 9), end: p(1, 10)},
				{kind: "newline", pos: p(1, 10)},
				{kind: "eof", pos: p(2, 1)},
			},
		},
		{
			name:   "utf8-string-and-comment-columns",
			source: "let s = \"café\" + \"π\" # naïve 日本語\n",
			want: []token{
				{kind: "name", text: "let", pos: p(1, 1), end: p(1, 4)},
				{kind: "name", text: "s", pos: p(1, 5), end: p(1, 6)},
				{kind: "=", text: "=", pos: p(1, 7), end: p(1, 8)},
				{kind: "string", text: "café", pos: p(1, 9), end: p(1, 15)},
				{kind: "+", text: "+", pos: p(1, 16), end: p(1, 17)},
				{kind: "string", text: "π", pos: p(1, 18), end: p(1, 21)},
				{kind: "newline", pos: p(1, 33)},
				{kind: "eof", pos: p(2, 1)},
			},
		},
		{
			name:   "escaped-string-and-crlf",
			source: "let a = \"hi\\n\\t\\\"é\\\"\"\r\nlet b = \"plain\ttab\"\r\n",
			want: []token{
				{kind: "name", text: "let", pos: p(1, 1), end: p(1, 4)},
				{kind: "name", text: "a", pos: p(1, 5), end: p(1, 6)},
				{kind: "=", text: "=", pos: p(1, 7), end: p(1, 8)},
				{kind: "string", text: "hi\n\t\"é\"", pos: p(1, 9), end: p(1, 22)},
				{kind: "newline", pos: p(1, 22)},
				{kind: "name", text: "let", pos: p(2, 1), end: p(2, 4)},
				{kind: "name", text: "b", pos: p(2, 5), end: p(2, 6)},
				{kind: "=", text: "=", pos: p(2, 7), end: p(2, 8)},
				{kind: "string", text: "plain\ttab", pos: p(2, 9), end: p(2, 20)},
				{kind: "newline", pos: p(2, 20)},
				{kind: "eof", pos: p(3, 1)},
			},
		},
		{
			name:   "operators-and-fields-and-spread",
			source: "a.b-c(x[0].y, ...xs) |> f += 1 -= 2 -> == != <= >=",
			want: []token{
				{kind: "name", text: "a.b-c", pos: p(1, 1), end: p(1, 6)},
				{kind: "(", text: "(", pos: p(1, 6), end: p(1, 7)},
				{kind: "name", text: "x", pos: p(1, 7), end: p(1, 8)},
				{kind: "[", text: "[", pos: p(1, 8), end: p(1, 9)},
				{kind: "number", text: "0", pos: p(1, 9), end: p(1, 10)},
				{kind: "]", text: "]", pos: p(1, 10), end: p(1, 11)},
				{kind: "field", text: "y", pos: p(1, 11), end: p(1, 13)},
				{kind: ",", text: ",", pos: p(1, 13), end: p(1, 14)},
				{kind: "...", text: "...", pos: p(1, 15), end: p(1, 18)},
				{kind: "name", text: "xs", pos: p(1, 18), end: p(1, 20)},
				{kind: ")", text: ")", pos: p(1, 20), end: p(1, 21)},
				{kind: "|>", text: "|>", pos: p(1, 22), end: p(1, 24)},
				{kind: "name", text: "f", pos: p(1, 25), end: p(1, 26)},
				{kind: "+=", text: "+=", pos: p(1, 27), end: p(1, 29)},
				{kind: "number", text: "1", pos: p(1, 30), end: p(1, 31)},
				{kind: "-=", text: "-=", pos: p(1, 32), end: p(1, 34)},
				{kind: "number", text: "2", pos: p(1, 35), end: p(1, 36)},
				{kind: "->", text: "->", pos: p(1, 37), end: p(1, 39)},
				{kind: "==", text: "==", pos: p(1, 40), end: p(1, 42)},
				{kind: "!=", text: "!=", pos: p(1, 43), end: p(1, 45)},
				{kind: "<=", text: "<=", pos: p(1, 46), end: p(1, 48)},
				{kind: ">=", text: ">=", pos: p(1, 49), end: p(1, 51)},
				{kind: "newline", pos: p(1, 51)},
				{kind: "eof", pos: p(1, 1)},
			},
		},
		{
			name:   "dollar-text-utf8-columns",
			source: "let s = $\"café {{x}} {name} π\" + \"!\"",
			want: []token{
				{kind: "name", text: "let", pos: p(1, 1), end: p(1, 4)},
				{kind: "name", text: "s", pos: p(1, 5), end: p(1, 6)},
				{kind: "=", text: "=", pos: p(1, 7), end: p(1, 8)},
				{kind: "$open", text: `$"`, pos: p(1, 9), end: p(1, 11)},
				{kind: "string", text: "café {x} ", pos: p(1, 11), end: p(1, 22)},
				{kind: "$value", text: "{", pos: p(1, 22), end: p(1, 23)},
				{kind: "name", text: "name", pos: p(1, 23), end: p(1, 27)},
				{kind: "$end", text: "}", pos: p(1, 27), end: p(1, 28)},
				{kind: "string", text: " π", pos: p(1, 28), end: p(1, 30)},
				{kind: "$close", text: `"`, pos: p(1, 30), end: p(1, 31)},
				{kind: "+", text: "+", pos: p(1, 32), end: p(1, 33)},
				{kind: "string", text: "!", pos: p(1, 34), end: p(1, 37)},
				{kind: "newline", pos: p(1, 37)},
				{kind: "eof", pos: p(1, 1)},
			},
		},
		{
			name:   "text-block-and-tail",
			source: "let s = \"\"\"\n    café\n\n    π\n    \"\"\" + \"!\"",
			want: []token{
				{kind: "name", text: "let", pos: p(1, 1), end: p(1, 4)},
				{kind: "name", text: "s", pos: p(1, 5), end: p(1, 6)},
				{kind: "=", text: "=", pos: p(1, 7), end: p(1, 8)},
				{kind: "string", text: "café\n\nπ", pos: p(1, 9), end: p(5, 8)},
				{kind: "+", text: "+", pos: p(5, 9), end: p(5, 10)},
				{kind: "string", text: "!", pos: p(5, 11), end: p(5, 14)},
				{kind: "newline", pos: p(5, 14)},
				{kind: "eof", pos: p(5, 1)},
			},
		},
		{
			name:   "dollar-text-block-joined",
			source: "let s = $\"\"\">\n    café\n    {n}\n\n    π\n    \"\"\"",
			want: []token{
				{kind: "name", text: "let", pos: p(1, 1), end: p(1, 4)},
				{kind: "name", text: "s", pos: p(1, 5), end: p(1, 6)},
				{kind: "=", text: "=", pos: p(1, 7), end: p(1, 8)},
				{kind: "$open", text: `$"""`, pos: p(1, 9), end: p(1, 13)},
				{kind: "string", text: "café", pos: p(2, 5), end: p(2, 9)},
				{kind: "string", text: " ", pos: p(3, 1), end: p(3, 1)},
				{kind: "$value", text: "{", pos: p(3, 5), end: p(3, 6)},
				{kind: "name", text: "n", pos: p(3, 6), end: p(3, 7)},
				{kind: "$end", text: "}", pos: p(3, 7), end: p(3, 8)},
				{kind: "string", text: "\n", pos: p(4, 1), end: p(4, 1)},
				{kind: "string", text: "\n", pos: p(5, 1), end: p(5, 1)},
				{kind: "string", text: "π", pos: p(5, 5), end: p(5, 6)},
				{kind: "$close", text: `"""`, pos: p(6, 5), end: p(6, 8)},
				{kind: "newline", pos: p(6, 8)},
				{kind: "eof", pos: p(6, 1)},
			},
		},
		{
			name:   "nested-dollar-text-with-utf8",
			source: "let s = $\"α {$\"β {1 + 2}\" + \"γ\"} δ\"",
			want: []token{
				{kind: "name", text: "let", pos: p(1, 1), end: p(1, 4)},
				{kind: "name", text: "s", pos: p(1, 5), end: p(1, 6)},
				{kind: "=", text: "=", pos: p(1, 7), end: p(1, 8)},
				{kind: "$open", text: `$"`, pos: p(1, 9), end: p(1, 11)},
				{kind: "string", text: "α ", pos: p(1, 11), end: p(1, 13)},
				{kind: "$value", text: "{", pos: p(1, 13), end: p(1, 14)},
				{kind: "$open", text: `$"`, pos: p(1, 14), end: p(1, 16)},
				{kind: "string", text: "β ", pos: p(1, 16), end: p(1, 18)},
				{kind: "$value", text: "{", pos: p(1, 18), end: p(1, 19)},
				{kind: "number", text: "1", pos: p(1, 19), end: p(1, 20)},
				{kind: "+", text: "+", pos: p(1, 21), end: p(1, 22)},
				{kind: "number", text: "2", pos: p(1, 23), end: p(1, 24)},
				{kind: "$end", text: "}", pos: p(1, 24), end: p(1, 25)},
				{kind: "$close", text: `"`, pos: p(1, 25), end: p(1, 26)},
				{kind: "+", text: "+", pos: p(1, 27), end: p(1, 28)},
				{kind: "string", text: "γ", pos: p(1, 29), end: p(1, 32)},
				{kind: "$end", text: "}", pos: p(1, 32), end: p(1, 33)},
				{kind: "string", text: " δ", pos: p(1, 33), end: p(1, 35)},
				{kind: "$close", text: `"`, pos: p(1, 35), end: p(1, 36)},
				{kind: "newline", pos: p(1, 36)},
				{kind: "eof", pos: p(1, 1)},
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := lex("t.zhex", tc.source)
			if err != nil {
				t.Fatalf("lex failed: %v", err)
			}
			if len(got) != len(tc.want) {
				t.Fatalf("token count = %d, want %d\ngot:  %+v\nwant: %+v", len(got), len(tc.want), got, tc.want)
			}
			for i := range tc.want {
				if got[i] != tc.want[i] {
					t.Errorf("token[%d] = %+v, want %+v", i, got[i], tc.want[i])
				}
			}
		})
	}
}

func TestLexerDiagnosticsAndEdgeCases(t *testing.T) {
	errCases := []struct {
		name   string
		source string
		code   Code
		line   int
		col    int
	}{
		{"invalid-utf8-line2", "let x = 1\nlet y = \xff\n", CodeSourceUTF8, 2, 1},
		{"invalid-utf8-in-block", "let s = \"\"\"\n    \xff\n    \"\"\"\n", CodeSourceUTF8, 2, 1},
		{"tab-after-utf8-string", "let s = \"café\"\t+ \"a\"", CodeTabCharacter, 1, 15},
		{"unexpected-utf8-rune", "let x = €", CodeUnexpectedCharacter, 1, 9},
		{"escaped-utf8-invalid", "let s = \"\\é\"", CodeStringEscape, 1, 9},
		{"unterminated-trailing-backslash", "let s = \"abc\\", CodeUnterminatedString, 1, 9},
		{"unterminated-escaped-quote", "let s = \"abc\\\"", CodeUnterminatedString, 1, 9},
		{"block-underindented-utf8", "let s = \"\"\"\n  é\n    \"\"\"\n", CodeTextBlock, 2, 1},
		{"block-tab-in-indent", "let s = \"\"\"\n  \thi\n    \"\"\"\n", CodeTabCharacter, 2, 3},
		{"dollar-utf8-error-col", "let s = $\"café {1 + €}\"", CodeUnexpectedCharacter, 1, 21},
		{"dollar-escaped-utf8-invalid", "let s = $\"café \\é\"", CodeStringEscape, 1, 11},
		{"int-invalid-digit", "let n = 0o8", CodeIntegerLiteral, 1, 11},
		{"int-empty-prefix", "let n = 0x", CodeIntegerLiteral, 1, 9},
		{"int-leading-sep", "let n = 0x_1", CodeIntegerLiteral, 1, 9},
		{"int-double-sep", "let n = 1__0", CodeIntegerLiteral, 1, 9},
		{"int-trailing-sep", "let n = 1_", CodeIntegerLiteral, 1, 9},
	}
	for _, tc := range errCases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := lex("t.zhex", tc.source)
			if err == nil {
				t.Fatalf("expected error %s", tc.code)
			}
			info, ok := UnwrapDiagnostic(err)
			if !ok {
				t.Fatalf("expected diagnostic, got %T: %v", err, err)
			}
			if Code(info.Code) != tc.code || info.Line != tc.line || info.Column != tc.col {
				t.Fatalf("got (%s %d:%d %q), want (%s %d:%d)", info.Code, info.Line, info.Column, info.Message, tc.code, tc.line, tc.col)
			}
		})
	}
}

func TestJoinPiecesManyInterpolations(t *testing.T) {
	var b strings.Builder
	b.WriteString("let n = 1\nlet s = $\"")
	for i := 0; i < 400; i++ {
		fmt.Fprintf(&b, "{n}-")
	}
	b.WriteString("\"\nprint(text.length(s))\n")
	var out strings.Builder
	if err := Run("t.zhex", b.String(), strings.NewReader(""), &out); err != nil {
		t.Fatalf("long dollar text failed: %v", err)
	}
	if out.String() != "800\n" {
		t.Fatalf("got %q, want 800\\n", out.String())
	}
}
