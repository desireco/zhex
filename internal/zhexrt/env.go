package zhexrt

import (
	"os"
	"sort"
	"strings"
)

// EnvAll is env.all: a fresh insertion-ordered Map snapshot of the current
// process environment, sorted by key so map.keys and iteration are stable
// across targets. Set-but-empty names are present; unset names are absent.
func EnvAll() *Map[string, string] {
	values := map[string]string{}
	for _, entry := range os.Environ() {
		if key, value, ok := strings.Cut(entry, "="); ok {
			values[key] = value
		}
	}
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	m := NewMap[string, string]()
	for _, key := range keys {
		m.put(key, values[key])
	}
	return m
}
