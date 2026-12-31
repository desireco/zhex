package lang

import (
	"regexp"
	"strings"
	"testing"
)

// TestWatErrorSitesNameTheirCode: every built-in failure in the compiled
// runtime is built by a $zhex_errv* constructor naming a catalog code first
// (#378). Only the error runtime builds $zhex_err directly.
func TestWatErrorSitesNameTheirCode(t *testing.T) {
	runtime := watPrelude + watPreludeM2() + watPreludeM3() + watPreludeM4() + watPreludeDefer + watPreludeM7() + watPreludeM8()
	listed := map[string]bool{}
	for _, c := range watErrorCodes {
		listed[watErrorCodeFunc(c)] = true
		if c.DocsURL() == "" {
			t.Errorf("%s is not a catalog code", c)
		}
	}
	used := map[string]bool{}
	for _, call := range regexp.MustCompile(`\(call \$zhex_errv\w*\s+\((\S+)\s+([^\s()]+)`).FindAllStringSubmatch(runtime, -1) {
		switch {
		case call[1] == "call" && listed[call[2]]:
			used[call[2]] = true
		case call[1] == "local.get" && call[2] == "$code":
		default:
			t.Errorf("error built without a code literal: %s", strings.Join(call[1:], " "))
		}
	}
	for _, name := range regexp.MustCompile(`\(call (\$ec_\w+)\)`).FindAllStringSubmatch(runtime, -1) {
		used[name[1]] = true
	}
	for name := range listed {
		if !used[name] {
			t.Errorf("%s is listed but never built", name)
		}
	}
	for name := range used {
		if !listed[name] {
			t.Errorf("%s is built but not listed", name)
		}
	}
	outside := strings.Replace(runtime, watPreludeErrors(), "", 1)
	if strings.Contains(outside, "struct.new $zhex_err ") {
		t.Error("$zhex_err is built outside the error runtime; use a $zhex_errv constructor")
	}
}
