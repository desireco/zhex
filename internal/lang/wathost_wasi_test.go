package lang

import (
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// TestWasiFailTextsMatchRunner pins the two fail-text renderers together:
// the WASI skin's fixed map (watWasiFailTextsMap) and the browser runner's
// failMessages table in internal/wasm/testdata/run.mjs must carry the same
// code → text rows, so one skin cannot drift into printing "unhandled
// failure" for a fixed code the other skin names. Codes 12, 15, 16, 17,
// and 18 stage dynamic messages through $zhex_fail_msg and appear in
// neither table (27 is M8's staged buffer cap message, #342).
func TestWasiFailTextsMatchRunner(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "wasm", "testdata", "run.mjs"))
	if err != nil {
		t.Fatalf("read run.mjs: %v", err)
	}
	js := string(raw)
	start := strings.Index(js, "const failMessages = {")
	if start < 0 {
		t.Fatal("run.mjs no longer declares failMessages")
	}
	end := strings.Index(js[start:], "};")
	if end < 0 {
		t.Fatal("run.mjs failMessages table is not closed")
	}
	fixed := map[int]string{}
	for _, m := range regexp.MustCompile(`(?m)^\s*(\d+):\s*"([^"]*)",?$`).FindAllStringSubmatch(js[start:start+end], -1) {
		code, err := strconv.Atoi(m[1])
		if err != nil {
			t.Fatalf("parse failMessages code %q: %v", m[1], err)
		}
		fixed[code] = m[2]
	}
	if len(fixed) == 0 {
		t.Fatal("no failMessages rows parsed from run.mjs")
	}
	if !reflect.DeepEqual(fixed, watWasiFailTextsMap) {
		t.Errorf("fixed fail texts drifted between the skins:\nwasi (Go):   %v\nrunner (JS): %v", watWasiFailTextsMap, fixed)
	}

	// The staged-message codes must agree too: the runner's set names the
	// codes that bypass the fixed table, and the Go constants are what emit
	// them — a new staged code missing from either side loses its message.
	stagedAt := strings.Index(js, "stagedFailCodes = new Set([")
	if stagedAt < 0 {
		t.Fatal("run.mjs no longer declares stagedFailCodes")
	}
	stagedEnd := strings.Index(js[stagedAt:], "])")
	if stagedEnd < 0 {
		t.Fatal("run.mjs stagedFailCodes set is not closed")
	}
	wantStaged := map[int]bool{
		watFailTextToInt:       true,
		watFailArraySelect:     true,
		watFailUnhandledResult: true,
		watFailStreamFile:      true,
		watFailFileExists:      true,
		watFailBufferLimit:     true,
		watFailBufferLine:      true,
	}
	staged := map[int]bool{}
	for _, m := range regexp.MustCompile(`(\d+)`).FindAllStringSubmatch(js[stagedAt:stagedAt+stagedEnd], -1) {
		code, err := strconv.Atoi(m[1])
		if err != nil {
			t.Fatalf("parse stagedFailCodes %q: %v", m[1], err)
		}
		staged[code] = true
	}
	if !reflect.DeepEqual(staged, wantStaged) {
		t.Errorf("staged fail codes drifted between the skins:\nwasi (Go):   %v\nrunner (JS): %v", wantStaged, staged)
	}
}
