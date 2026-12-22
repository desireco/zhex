package lang

import (
	"bytes"
	"strings"
	"testing"
)

// Numeric literals (#346): 0x/0o/0b base prefixes and _ digit separators are
// pure lexer sugar producing ordinary signed 128-bit Int values.

func runNumericLiterals(t *testing.T, source string) (string, error) {
	t.Helper()
	var out bytes.Buffer
	err := Run("numeric-literals.zhex", source, strings.NewReader(""), &out)
	return out.String(), err
}

func TestNumericLiteralBases(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want string
	}{
		{"hex", "print(0xFF)\n", "255\n"},
		{"hex lowercase digits", "print(0xdead_beef)\n", "3735928559\n"},
		{"hex uppercase prefix", "print(0X1F)\n", "31\n"},
		{"octal", "print(0o600)\n", "384\n"},
		{"octal uppercase prefix", "print(0O17)\n", "15\n"},
		{"binary", "print(0b1010_0101)\n", "165\n"},
		{"binary uppercase prefix", "print(0B11)\n", "3\n"},
		{"decimal separators", "print(10_000_000)\n", "10000000\n"},
		{"zero in every base", "print(0x0)\nprint(0o0)\nprint(0b0)\n", "0\n0\n0\n"},
		{"negative hex", "print(-0xFF)\n", "-255\n"},
		{"negative min in hex", "print(-0x80000000000000000000000000000000)\n", "-170141183460469231731687303715884105728\n"},
		{"max in hex", "print(0x7FFFFFFFFFFFFFFFFFFFFFFFFFFFFFFF)\n", "170141183460469231731687303715884105727\n"},
		{"hex in const folds", "const mask = 0xFF\nprint(mask)\n", "255\n"},
		{"separators in const", "const big = 1_000_000_000_000\nprint(big)\n", "1000000000000\n"},
		{"comparison across bases", "print(0xFF == 255 and 0o600 == 384 and 0b1010 == 10)\n", "true\n"},
		{"prefix arithmetic", "print(0x10 * 2)\n", "32\n"},
	}
	for _, c := range cases {
		got, err := runNumericLiterals(t, c.src)
		if err != nil || got != c.want {
			t.Errorf("%s: output %q, error %v; want %q", c.name, got, err, c.want)
		}
	}
}

func TestNumericLiteralDiagnostics(t *testing.T) {
	for _, src := range []string{
		"print(0o8)\n",                // invalid octal digit
		"print(0o18)\n",               // invalid octal digit after valid digit
		"print(0o7_8)\n",              // invalid octal digit after separator
		"print(0b2)\n",                // invalid binary digit
		"print(0b12)\n",               // invalid binary digit after valid digit
		"print(0b1_2)\n",              // invalid binary digit after separator
		"print(0x)\n",                 // prefix with no digits
		"print(0xG)\n",                // prefix with no digits before a name
		"print(0x1g)\n",               // invalid hex digit after valid digit
		"print(0x1_g)\n",              // invalid hex digit after separator
		"print(0b1 == 0b1and true)\n", // keyword glued onto binary literal
		"print(0z1)\n",                // unknown base prefix
		"print(123abc)\n",             // letters glued onto decimal literal
		"print(1_)\n",                 // trailing separator
		"print(1__0)\n",               // consecutive separators
		"print(0x1_F_)\n",             // trailing separator after prefix digits
		"print(0x_1F)\n",              // separator directly after the prefix
	} {
		got, err := runNumericLiterals(t, src)
		if err == nil {
			t.Errorf("%q: no diagnostic; want an integer-literal diagnostic", src)
			continue
		}
		report, ok := Report(err)
		if !ok || !strings.Contains(report, `"code":"integer-literal"`) {
			t.Errorf("%q: error %v (report %q); want code integer-literal", src, err, report)
		}
		if got != "" {
			t.Errorf("%q: output %q with a diagnostic", src, got)
		}
	}
}

func TestNumericLiteralRangeBeyond128Bits(t *testing.T) {
	// 2^128-1 in hex is past the signed 128-bit range: the range diagnostic,
	// not the malformed-literal one.
	got, err := runNumericLiterals(t, "print(0xFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFF)\n")
	if err == nil || !strings.Contains(err.Error(), "outside the signed 128-bit range") {
		t.Errorf("got %q, error %v; want the integer-literal-range diagnostic", got, err)
	}
	if got != "" {
		t.Errorf("output %q with a diagnostic", got)
	}
}

func TestTextToIntStaysDecimalOnly(t *testing.T) {
	// Base prefixes and separators are source-literal sugar (#346); runtime
	// text parsing keeps its decimal contract.
	for _, text := range []string{"0xFF", "0o600", "0b10", "1_000"} {
		src := "let n = text.to-int(\"" + text + "\") catch 0\nprint(n)\n"
		got, err := runNumericLiterals(t, src)
		if err != nil || got != "0\n" {
			t.Errorf("text.to-int(%q): output %q, error %v; want the decimal fallback 0", text, got, err)
		}
	}
}

func TestNumericLiteralInvalidDigitColumnAndHint(t *testing.T) {
	// 0o7_8 must point at the offending digit '8' (column 11) with a base hint,
	// rather than blaming the preceding separator.
	_, err := runNumericLiterals(t, "print(0o7_8)\n")
	if err == nil {
		t.Fatal("expected integer-literal error for 0o7_8")
	}
	report, ok := Report(err)
	if !ok || !strings.Contains(report, `"code":"integer-literal"`) || !strings.Contains(report, `"column":11`) || !strings.Contains(err.Error(), `invalid digit "8"`) {
		t.Fatalf("got err=%v report=%s; want invalid digit 8 at column 11", err, report)
	}
	if strings.Contains(report, "write separators between digits") {
		t.Fatalf("non-separator error should not carry separator-only hint: %s", report)
	}
}

func TestNumericLiteralWasm64FenceParity(t *testing.T) {
	// A valid 128-bit hex literal past signed 64-bit max (2^63) passes the
	// parser and hits the 64-bit WAT fence (not-available-in-build), matching
	// the decimal spelling.
	src := "print(0x8000000000000000)\n"
	_, err := CompileWat("fence.zhex", src, nil, WatSkinBrowser)
	if err == nil {
		t.Errorf("wide hex literal compiled; want the 64-bit wasm fence")
	} else if report, ok := Report(err); !ok || !strings.Contains(report, `"code":"not-available-in-build"`) || !strings.Contains(err.Error(), "64-bit") {
		t.Errorf("wide hex literal error = %v (report %q); want 64-bit not-available-in-build fence", err, report)
	}
	if _, err := CompileWat("fence.zhex", "print(0x7FFFFFFFFFFFFFFF)\n", nil, WatSkinBrowser); err != nil {
		t.Errorf("in-width hex literal failed the fence: %v", err)
	}
}

func TestFormatPreservesNumericLiterals(t *testing.T) {
	cases := []struct{ name, in, want string }{
		{"hex kept", "let x=0xFF\n", "let x = 0xFF\n"},
		{"octal kept", "let m=0o600\n", "let m = 0o600\n"},
		{"binary kept", "let b=0b1010_0101\n", "let b = 0b1010_0101\n"},
		{"separators kept", "let n=10_000_000\n", "let n = 10_000_000\n"},
		{"uppercase prefix normalized", "let x=0X1F\nlet o=0O17\nlet b=0B1\n", "let x = 0x1F\nlet o = 0o17\nlet b = 0b1\n"},
		{"spacing around operators", "let x=0xFF+1\n", "let x = 0xFF + 1\n"},
	}
	for _, c := range cases {
		got, err := Format("fmt.zhex", c.in)
		if err != nil {
			t.Errorf("%s: Format error %v", c.name, err)
			continue
		}
		if got != c.want {
			t.Errorf("%s: formatted %q, want %q", c.name, got, c.want)
		}
	}
}
