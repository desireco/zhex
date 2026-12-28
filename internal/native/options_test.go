package native

import (
	"os"
	"testing"
)

func TestNativeOptions(t *testing.T) {
	t.Parallel()
	source, err := os.ReadFile("testdata/options.zhex")
	if err != nil {
		t.Fatal(err)
	}
	diffCase(t, "options", string(source), "")
}
