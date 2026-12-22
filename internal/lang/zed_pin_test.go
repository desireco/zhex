package lang

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// zedGrammarPaths are what Zed takes from the pinned commit: the grammar and
// the highlight query it keeps a copy of.
var zedGrammarPaths = []string{"editors/tree-sitter-zhex", "editors/zed/languages/zhex/highlights.scm"}

// The Zed manifest pins the commit Zed fetches the grammar from. When the
// grammar changes and the pin stays behind, Zed keeps highlighting with the
// old parser — which is what happened when one-line flows landed — so the
// pinned commit must contain the grammar as it stands in this tree. A
// commit cannot contain its own hash, so a grammar change is followed by a
// commit that moves the pin onto it.
func TestZedGrammarPinContainsTheGrammar(t *testing.T) {
	git, err := exec.LookPath("git")
	if err != nil {
		t.Skip("git is not on PATH")
	}
	root := filepath.Join("..", "..")
	manifest, err := os.ReadFile(filepath.Join(root, "editors", "zed", "extension.toml"))
	if err != nil {
		t.Fatal(err)
	}
	pin := regexp.MustCompile(`(?m)^rev = "([0-9a-f]+)"$`).FindSubmatch(manifest)
	if pin == nil {
		t.Fatalf("editors/zed/extension.toml has no rev pin:\n%s", manifest)
	}
	run := func(args ...string) (string, error) {
		out, err := exec.Command(git, append([]string{"-C", root}, args...)...).CombinedOutput()
		return strings.TrimSpace(string(out)), err
	}
	rev := string(pin[1])
	if out, err := run("cat-file", "-e", rev+"^{commit}"); err != nil {
		if shallow, serr := run("rev-parse", "--is-shallow-repository"); serr == nil && shallow == "true" {
			t.Skipf("commit %s is not in this shallow clone: %s", rev, out)
		}
		t.Fatalf("Zed's grammar pin %s is not in this repository: %s", rev, out)
	}
	if _, err := run("merge-base", "--is-ancestor", rev, "HEAD"); err != nil {
		t.Fatalf("Zed's grammar pin %s is not an ancestor of HEAD; pin a commit on the current branch history (docs/editors.md)", rev)
	}
	changed, err := run(append([]string{"diff", "--name-only", rev, "--"}, zedGrammarPaths...)...)
	if err != nil {
		t.Fatalf("git diff %s: %s", rev, changed)
	}
	if changed != "" {
		t.Fatalf("Zed's grammar pin %s predates the grammar; set rev in editors/zed/extension.toml to a commit containing the current grammar (docs/editors.md):\n%s", rev, changed)
	}
}
