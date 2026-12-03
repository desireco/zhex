package lang

import (
	"bytes"
	"strings"
	"testing"
)

func TestTextCodeAtASCIIUnicodeAndBounds(t *testing.T) {
	src := `print(text.code-at("#.#", 0))
print(text.code-at("#.#", 1))
print(text.code-at("#.#", 2))
print(text.code-at("#.#", -1))
print(text.code-at("#.#", 3))
print(text.code-at("café", 3))
print(text.code-at("café", 4))
print(text.code-at("", 0))
`
	var out bytes.Buffer
	if err := Run("code.zhex", src, strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	want := "35\n46\n35\n-1\n-1\n233\n-1\n-1\n"
	if out.String() != want {
		t.Fatalf("got %q, want %q", out.String(), want)
	}
}

func TestConsoleErrWritesStderrWithoutExiting(t *testing.T) {
	src := `console.err("progress: " + 1)
print("answer")
console.err("done")
`
	var out, diag bytes.Buffer
	err := RunWithModulesOptions("err.zhex", src, strings.NewReader(""), &out, RunOptions{
		Diagnostics: &diag,
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if out.String() != "answer\n" {
		t.Fatalf("stdout = %q, want %q", out.String(), "answer\n")
	}
	if diag.String() != "progress: 1\ndone\n" {
		t.Fatalf("stderr = %q, want %q", diag.String(), "progress: 1\ndone\n")
	}
}

func TestDurationBetweenAndToMilliseconds(t *testing.T) {
	src := `let a = instant.parse("2026-12-03T10:00:00Z") try
let b = instant.parse("2026-12-03T10:00:01.25Z") try
let d = duration.between(a, b)
print(duration.to-milliseconds(d))
print(duration.to-milliseconds(duration.between(b, a)))
let t0 = instant.now()
let t1 = instant.now()
print(duration.to-milliseconds(duration.between(t0, t1)) >= 0)
`
	var out bytes.Buffer
	if err := Run("dur.zhex", src, strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	want := "1250\n-1250\ntrue\n"
	if out.String() != want {
		t.Fatalf("got %q, want %q", out.String(), want)
	}
}

func TestIntPopcountAndCountTrailingZeros(t *testing.T) {
	src := `print(int.popcount(0))
print(int.popcount(1))
print(int.popcount(255))
print(int.popcount(-1))
print(int.popcount(int.shift-left(1, 100)))
print(int.count-trailing-zeros(0))
print(int.count-trailing-zeros(1))
print(int.count-trailing-zeros(8))
print(int.count-trailing-zeros(int.shift-left(1, 70)))
`
	var out bytes.Buffer
	if err := Run("bits.zhex", src, strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	want := "0\n1\n8\n128\n1\n128\n0\n3\n70\n"
	if out.String() != want {
		t.Fatalf("got %q, want %q", out.String(), want)
	}
}
