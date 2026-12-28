package wasm

import (
	"os"
	"path/filepath"
	"testing"

	"zhex/internal/lang"
)

// A recursive removal of the top of the sandbox is refused before anything
// is removed on both compiled skins: the sandbox's own file survives, and
// the failure carries file-delete, the interpreter's refusal. The
// interpreter side of this call is pinned in internal/lang with the
// operating system swapped out, so no test ever reaches a real root.
func TestCompiledRecursiveRootRemovalIsRefused(t *testing.T) {
	t.Parallel()
	requireTool(t, "wasm-tools")
	root := t.TempDir()
	marker := filepath.Join(root, "marker.txt")
	if err := os.WriteFile(marker, []byte("still here\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		skin lang.WatSkin
	}{
		{"browser", lang.WatSkinBrowser},
		{"wasi", lang.WatSkinWASI},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var out, stderr string
			var code int
			switch tc.skin {
			case lang.WatSkinWASI:
				out, stderr, code = runWasmtime(t, compileFixture(t, "delete-root", tc.skin), root, "", nil)
			default:
				out, stderr, code = runNode(t, compileFixture(t, "delete-root", tc.skin), "--root", root)
			}
			if code != 0 || stderr != "" || out != "refused\ntrue\n" {
				t.Fatalf("root removal: code=%d stdout=%q stderr=%q", code, out, stderr)
			}
			if _, err := os.Stat(marker); err != nil {
				t.Fatalf("the sandbox's file did not survive the root removal: %v", err)
			}
		})
	}
}
