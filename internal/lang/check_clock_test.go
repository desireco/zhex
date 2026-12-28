package lang

import (
	"strings"
	"testing"
	"time"
)

// clockSuite runs every test word of a test file, with one module beside it,
// and gives the failures by name.
func clockSuite(t *testing.T, source string, modules map[string]string) map[string]string {
	t.Helper()
	suite, err := CompileTestFile("notes.test.zhex", source, func(name string) (ModuleSource, bool) {
		text, ok := modules[name]
		return ModuleSource{Path: name + ".zhex", Source: text}, ok
	})
	if err != nil {
		t.Fatalf("test file does not compile: %v", err)
	}
	failures := map[string]string{}
	for _, name := range suite.Names() {
		if res := suite.RunTest(name, strings.NewReader(""), nil); res.Err != nil {
			failures[name] = res.Err.Error()
		}
	}
	return failures
}

const clockModule = `const step = "1h"

type Note = record
    made: Instant = instant.now()

word age(note: Note) -> Duration
    duration.between(note.made, instant.now())

word wait-twice()
    for n in range(0, 2)
        duration.sleep(duration.parse(step) try) try

word day() -> String
    date.to-string(date.today(timezone.load("Asia/Tokyo") try))
`

func TestCheckClock(t *testing.T) {
	source := `use notes

word at(text: String) -> Instant
    instant.parse(text) try

word now() -> String
    instant.to-string(instant.now())

word test-stands-still()
    check.clock(at("2026-01-02T10:00:00Z") try)
    check.equal(now(), "2026-01-02T10:00:00Z")
    check.equal(now(), "2026-01-02T10:00:00Z")

word test-sleep-moves-it()
    check.clock(at("2026-01-02T10:00:00.5Z") try)
    duration.sleep(duration.parse("36h") try) try
    check.equal(now(), "2026-01-03T22:00:00.5Z")

word test-zero-and-negative-sleep-leave-it()
    check.clock(at("2026-01-02T10:00:00Z") try)
    duration.sleep(duration.new(0)) try
    duration.sleep(duration.parse("-5m") try) try
    check.equal(now(), "2026-01-02T10:00:00Z")

word test-can-be-set-again()
    check.clock(at("2026-01-02T10:00:00Z") try)
    check.clock(at("2020-02-29T00:00:00Z") try)
    check.equal(now(), "2020-02-29T00:00:00Z")

word test-other-modules-see-it()
    check.clock(at("2026-01-02T20:00:00Z") try)
    let note = notes.Note()
    notes.wait-twice() try
    check.equal(duration.to-string(notes.age(note)), "2h0m0s")
    check.equal(notes.day() try, "2026-01-03")

word test-words-held-in-a-name-see-it()
    check.clock(at("2026-01-02T10:00:00Z") try)
    let read = instant.now
    let wait = duration.sleep
    wait(duration.parse("1s") try) try
    check.equal(instant.to-string(read()), "2026-01-02T10:00:01Z")

word test-after-the-others-the-real-clock()
    check.true(duration.to-milliseconds(duration.between(at("2026-06-01T00:00:00Z") try, instant.now())) > 0)
`
	start := time.Now()
	for name, failure := range clockSuite(t, source, map[string]string{"notes": clockModule}) {
		t.Errorf("%s: %s", name, failure)
	}
	if spent := time.Since(start); spent > 10*time.Second {
		t.Errorf("sleeping waited for real: %s", spent)
	}
}

func TestCheckClockPastTheLastYear(t *testing.T) {
	source := `word test-too-far()
    check.clock(instant.parse("9999-12-31T23:59:59Z") try)
    duration.sleep(duration.parse("1h") try) try
`
	failure := clockSuite(t, source, nil)["test-too-far"]
	if !strings.Contains(failure, "notes.test.zhex:3:") || !strings.Contains(failure, "outside the supported range") {
		t.Fatalf("got %q", failure)
	}
}

// A script-style test file runs as a program of its own, and has the clock too.
func TestCheckClockInAScriptTest(t *testing.T) {
	source := `check.clock(instant.parse("2026-01-02T10:00:00Z") try)
duration.sleep(duration.parse("1h") try) try
print(instant.to-string(instant.now()))
`
	var out strings.Builder
	if err := Run("old.test.zhex", source, strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	if out.String() != "2026-01-02T11:00:00Z\n" {
		t.Fatalf("got %q", out.String())
	}
}

func TestCheckClockOnlyInTestFiles(t *testing.T) {
	line := `check.clock(instant.parse("2026-01-02T10:00:00Z") try)` + "\n"
	want := func(t *testing.T, err error, place string) {
		t.Helper()
		if err == nil {
			t.Fatal("accepted")
		}
		for _, part := range []string{place, "check.clock stands only in a *.test.zhex file", "hint: ", "zhex test"} {
			if !strings.Contains(err.Error(), part) {
				t.Errorf("%q misses %q", err, part)
			}
		}
	}
	_, err := CompileModules("app.zhex", line, nil)
	want(t, err, "app.zhex:1:1")

	// A module cannot give its importer a wrong time, a test file neither.
	resolve := func(name string) (ModuleSource, bool) {
		return ModuleSource{Path: name + ".zhex", Source: "word fake()\n    " + line}, name == "fake"
	}
	_, err = CompileTestFile("a.test.zhex", "use fake\n\nword test-a()\n    fake.fake() try\n", resolve)
	want(t, err, "fake.zhex:2:5")
}

func TestCheckClockRefusedForms(t *testing.T) {
	for source, want := range map[string]string{
		"check.clock(\"noon\")\n":                     "check.clock",
		"let set = check.clock(_)\n":                  "check.clock cannot be partially applied",
		"let set = check.clock\nset(1)\n":             "check.clock",
		"check.clock()\n":                             "argument",
		"let x = check.clock(date.new(2026, 1, 2))\n": "Instant",
	} {
		_, err := CompileModules("a.test.zhex", source, nil)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: got %v, want %q", source, err, want)
		}
	}
}
