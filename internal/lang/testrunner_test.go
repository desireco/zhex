package lang

import (
	"bytes"
	"strings"
	"testing"
)

func TestCompileTestFileDiscoversAndIsolatesTests(t *testing.T) {
	source := `word _helper() -> Int
    40

word test-passes()
    print "hidden on pass"
    check.equal(_helper() + 2, 42)

word test-fails()
    print "visible on fail"
    check.equal(1 + 1, 3, "math")

word test-after-failure-still-runs()
    let n = text.to-int("42") try
    check.equal(n, 42)

word test-unhandled-try-fails()
    let n = text.to-int("nope") try
    check.equal(n, 0)
`
	suite, err := CompileTestFile("sample.test.zhex", source, nil)
	if err != nil {
		t.Fatalf("CompileTestFile: %v", err)
	}
	if !suite.Discovered {
		t.Fatal("expected Discovered=true")
	}
	wantNames := []string{"test-passes", "test-fails", "test-after-failure-still-runs", "test-unhandled-try-fails"}
	gotNames := suite.Names()
	if strings.Join(gotNames, ",") != strings.Join(wantNames, ",") {
		t.Fatalf("Names() = %v, want %v", gotNames, wantNames)
	}

	r1 := suite.RunTest("test-passes", strings.NewReader(""), nil)
	if r1.Err != nil {
		t.Fatalf("test-passes failed: %v", r1.Err)
	}
	if r1.Output != "hidden on pass\n" {
		t.Errorf("test-passes output = %q, want %q", r1.Output, "hidden on pass\n")
	}

	r2 := suite.RunTest("test-fails", strings.NewReader(""), nil)
	if r2.Err == nil {
		t.Fatal("test-fails succeeded, want check-equal failure")
	}
	if d, ok := r2.Err.(*diagnostic); !ok || d.code != CodeCheckEqual {
		t.Fatalf("test-fails err = %v, want %s", r2.Err, CodeCheckEqual)
	}
	if r2.Output != "visible on fail\n" {
		t.Errorf("test-fails output = %q, want %q", r2.Output, "visible on fail\n")
	}

	var trace bytes.Buffer
	r3 := suite.RunTest("test-after-failure-still-runs", strings.NewReader(""), &trace)
	if r3.Err != nil {
		t.Fatalf("test-after-failure-still-runs failed: %v", r3.Err)
	}
	if !strings.Contains(trace.String(), `"word":"test-after-failure-still-runs"`) {
		t.Errorf("expected trace events for test-after-failure-still-runs, got %q", trace.String())
	}

	r4 := suite.RunTest("test-unhandled-try-fails", strings.NewReader(""), nil)
	if r4.Err == nil {
		t.Fatal("test-unhandled-try-fails succeeded, want text-to-int failure")
	}
	if d, ok := r4.Err.(*diagnostic); !ok || d.code != CodeTextToInt {
		t.Fatalf("test-unhandled-try-fails err = %v, want %s", r4.Err, CodeTextToInt)
	}
}

func TestCompileTestFileScriptStyleFallback(t *testing.T) {
	source := `check.equal(1 + 1, 2)
print "legacy script"
`
	suite, err := CompileTestFile("legacy.test.zhex", source, nil)
	if err != nil {
		t.Fatalf("CompileTestFile: %v", err)
	}
	if suite.Discovered {
		t.Fatal("expected Discovered=false for script-style test file")
	}
}

func TestCompileTestFileRejectsInvalidTestWords(t *testing.T) {
	cases := []struct {
		name    string
		source  string
		wantSub string
	}{
		{
			name:    "parameterized test word",
			source:  "word test-with-arg(n: Int)\n    check.equal(n, 1)\n",
			wantSub: "cannot take parameters",
		},
		{
			name:    "mixed top-level statements and test word",
			source:  "word test-one()\n    check.equal(1, 1)\ntest-one()\n",
			wantSub: "mixes",
		},
		{
			name:    "non-unit return value",
			source:  "word test-returns-int() -> Int\n    42\n",
			wantSub: "Unit",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := CompileTestFile("bad.test.zhex", tc.source, nil)
			if err == nil {
				t.Fatalf("expected error containing %q, got nil", tc.wantSub)
			}
			if !strings.Contains(err.Error(), tc.wantSub) {
				t.Fatalf("error %q missing %q", err.Error(), tc.wantSub)
			}
		})
	}
}

func TestRunTestReportsInternalPanicAsTestFailure(t *testing.T) {
	source := `word test-boom()
    check.equal(1, 1)

word test-still-runs()
    check.equal(2, 2)
`
	suite, err := CompileTestFile("panic.test.zhex", source, nil)
	if err != nil {
		t.Fatalf("CompileTestFile: %v", err)
	}
	prev := runTestHook
	runTestHook = func(name string) {
		if name == "test-boom" {
			panic("injected interpreter panic")
		}
	}
	t.Cleanup(func() { runTestHook = prev })

	r := suite.RunTest("test-boom", strings.NewReader(""), nil)
	if r.Err == nil {
		t.Fatal("test-boom succeeded, want an internal panic failure")
	}
	d, ok := r.Err.(*diagnostic)
	if !ok || d.code != CodeTestFailed {
		t.Fatalf("test-boom err = %v, want a test-failed diagnostic", r.Err)
	}
	for _, want := range []string{"internal panic", "injected interpreter panic"} {
		if !strings.Contains(r.Err.Error(), want) {
			t.Errorf("panic failure %q misses %q", r.Err.Error(), want)
		}
	}

	// The panic fails only this test; the suite keeps going.
	r2 := suite.RunTest("test-still-runs", strings.NewReader(""), nil)
	if r2.Err != nil {
		t.Fatalf("test-still-runs failed after a previous panic: %v", r2.Err)
	}
}

func TestRunTestCapturesConsoleFailMessage(t *testing.T) {
	source := `word test-deliberate-fail() -> Unit
    console.fail("custom abort message")
`
	suite, err := CompileTestFile("abort.test.zhex", source, nil)
	if err != nil {
		t.Fatalf("CompileTestFile: %v", err)
	}
	res := suite.RunTest("test-deliberate-fail", strings.NewReader(""), nil)
	if res.Err == nil || !strings.Contains(res.Err.Error(), "custom abort message") {
		t.Fatalf("expected captured console.fail message, got %v", res.Err)
	}
}
