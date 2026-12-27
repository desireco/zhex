package lang

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"zhex/internal/zhexrt"
)

// The candidate lists behind did-you-mean hints come from iterating Go maps
// (wordNames, constNames), so an exact tie between two candidates used to
// pick whichever the map yielded first. The lexicographically first
// candidate must win every run.
func TestClosestNameBreaksTiesLexicographically(t *testing.T) {
	for _, candidates := range [][]string{
		{"aac", "aab"},
		{"aab", "aac"},
		{"aad", "aac", "aab", "aae"},
		{"zz-aab", "aab", "aac"},
	} {
		if best, ok := zhexrt.ClosestName("aaa", candidates); !ok || best != "aab" {
			t.Fatalf("closestName(aaa, %v) = (%q, %v), want (%q, true)", candidates, best, ok, "aab")
		}
	}
}

// TestUnknownWordHintIsStableAcrossCompiles pins the tie through the real
// candidate path: wordNames iterates a map whose order varies per compile,
// so compiling the same program many times in-process must keep printing one
// and the same hint.
func TestUnknownWordHintIsStableAcrossCompiles(t *testing.T) {
	const source = "word aab() -> Int\n    1\nword aac() -> Int\n    2\nprint aaa()\n"
	for i := 0; i < 200; i++ {
		got := runError(t, source)
		if !strings.Contains(got, `did you mean "aab"?`) || strings.Contains(got, `did you mean "aac"?`) {
			t.Fatalf("tie hint changed at compile %d: %q", i, got)
		}
	}
}

// closestNameReference is the reference closestName without the length
// pre-filter: same sorted-candidates tie rule, full edit program against
// every candidate.
func closestNameReference(name string, candidates []string) (string, bool) {
	limit := 2
	if len(name) <= 3 {
		limit = 1
	}
	ordered := append([]string(nil), candidates...)
	slices.Sort(ordered)
	best, bestDistance := "", limit+1
	for _, candidate := range ordered {
		if candidate == name {
			continue
		}
		if d := zhexrt.EditDistance(name, candidate); d < bestDistance {
			best, bestDistance = candidate, d
		}
	}
	return best, best != ""
}

// A Levenshtein distance is at least the difference of the two lengths, so
// skipping candidates whose length differs from the name by more than the
// edit limit cannot change any suggestion — the battery compares the
// filtered closestName against the unfiltered reference.
func TestClosestNameSkipsCandidatesBeyondLengthLimit(t *testing.T) {
	for _, tc := range []struct {
		name       string
		candidates []string
	}{
		{"fibo", []string{"fib", "fibo2", "fibon", "fibonacci", "fi"}},
		{"print", []string{"printx", "prints", "prnt", "printed-value"}},
		{"range", []string{"ranged", "ranges", "r", "range-start"}},
		{"ab", []string{"a", "abc", "abcd", "b"}},
		{"aaaa", []string{"aaab", "aa", "aaaaa", "aaaabb"}},
		{"length", []string{"lenght", "lenth", "lengthy-one", "len"}},
	} {
		got, gotOK := zhexrt.ClosestName(tc.name, tc.candidates)
		want, wantOK := closestNameReference(tc.name, tc.candidates)
		if got != want || gotOK != wantOK {
			t.Fatalf("closestName(%q, %v) = (%q, %v), reference gives (%q, %v)", tc.name, tc.candidates, got, gotOK, want, wantOK)
		}
	}
}

// Diagnosing a very long unknown name must stay constant-time per
// candidate: every candidate is skipped by the length pre-filter before the
// edit program runs.
func TestClosestNameLongNameSkipsBeforeEditProgram(t *testing.T) {
	candidates := make([]string, 300)
	for i := range candidates {
		candidates[i] = fmt.Sprintf("word-%04d", i)
	}
	name := strings.Repeat("x", 5_000_000)
	start := time.Now()
	if best, ok := zhexrt.ClosestName(name, candidates); ok {
		t.Fatalf("no candidate is within the edit limit, got %q", best)
	}
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Fatalf("length-distant candidates must be skipped before the edit program, took %s", elapsed)
	}
}
