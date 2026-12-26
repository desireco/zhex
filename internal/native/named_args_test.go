package native

import (
	"os"
	"testing"
)

func TestNativeNamedArguments(t *testing.T) {
	for _, name := range []string{"named-args", "named-args-order", "named-args-defaults", "named-args-flows"} {
		t.Run(name, func(t *testing.T) {
			source, err := os.ReadFile("../wasm/testdata/" + name + ".zhex")
			if err != nil {
				t.Fatal(err)
			}
			diffCase(t, name, string(source), "")
		})
	}
}
