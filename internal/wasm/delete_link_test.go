package wasm

import (
	"os"
	"path/filepath"
	"testing"

	"zhex/internal/lang"
)

// The WASI build removes a link rather than what it points to (#319). The
// in-memory browser host has no links.
func TestWASIDeleteTreeNeverFollowsLinks(t *testing.T) {
	t.Parallel()
	requireTool(t, "wasm-tools")
	root := t.TempDir()
	at := func(name string) string { return filepath.Join(root, filepath.FromSlash(name)) }
	for _, dir := range []string{"target", "tree"} {
		if err := os.Mkdir(at(dir), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"target/keep.txt", "plain.txt"} {
		if err := os.WriteFile(at(name), []byte("x\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for link, target := range map[string]string{"link": "target", "other": "target", "tree/inside": "../target"} {
		if err := os.Symlink(target, at(link)); err != nil {
			t.Skipf("symbolic links are not available: %v", err)
		}
	}
	out, stderr, code := runWasmtime(t, compileFixture(t, "delete-link", lang.WatSkinWASI), root, "", nil)
	if code != 0 || stderr != "" || out != "true\ntrue\ntrue\n" {
		t.Fatalf("delete-tree: code=%d stdout=%q stderr=%q", code, out, stderr)
	}
	for _, name := range []string{"link", "other", "tree", "plain.txt"} {
		if _, err := os.Lstat(at(name)); !os.IsNotExist(err) {
			t.Errorf("%s is still there: %v", name, err)
		}
	}
	if _, err := os.Stat(at("target/keep.txt")); err != nil {
		t.Fatalf("the link's target lost its contents: %v", err)
	}
}
