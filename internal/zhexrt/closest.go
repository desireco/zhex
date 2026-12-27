package zhexrt

import "slices"

// ClosestName returns the closest candidate within a length-aware edit
// distance, using the thresholds Ruby's did_you_mean popularized: one edit
// for short names, two otherwise. Candidates arrive in Go map iteration
// order, so they are sorted first — an exact tie goes to the
// lexicographically first candidate, keeping the hint stable across runs.
func ClosestName(name string, candidates []string) (string, bool) {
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
		// An edit distance is at least the difference of the two lengths,
		// so a candidate beyond the limit by length cannot win and the
		// dynamic program is skipped for it.
		if lengthGap := len(candidate) - len(name); lengthGap > limit || lengthGap < -limit {
			continue
		}
		if d := EditDistance(name, candidate); d < bestDistance {
			best, bestDistance = candidate, d
		}
	}
	return best, best != ""
}

// EditDistance is the Levenshtein distance between two ASCII names.
func EditDistance(a, b string) int {
	prev := make([]int, len(b)+1)
	curr := make([]int, len(b)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(a); i++ {
		curr[0] = i
		for j := 1; j <= len(b); j++ {
			cost := 1
			if a[i-1] == b[j-1] {
				cost = 0
			}
			curr[j] = min(prev[j]+1, curr[j-1]+1, prev[j-1]+cost)
		}
		prev, curr = curr, prev
	}
	return prev[len(b)]
}
