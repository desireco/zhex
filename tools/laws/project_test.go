package main

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const projectEntry = `{"name":"clamp","source":"src/count-law.zhex","word":"counts.clamp-count","requires":"clamp-requires","expects":"clamp-expects","proof":"proofs/CountProof.lean"}`

func TestProjectManifestValidatesBeforeRunningLaws(t *testing.T) {
	project := t.TempDir()
	manifest := setupProjectFixture(t, project)
	for _, tc := range []struct{ name, manifest, want string }{
		{"empty", `{"laws":[]}`, `must be a non-empty array`},
		{"null", `{"laws":null}`, `must be a non-empty array`},
		{"unknown project field", `{"laws":[` + projectEntry + `],"word":"ignored"}`, `unknown manifest field "word"`},
		{"unknown law field", `{"laws":[` + strings.Replace(projectEntry, `"word":`, `"ignored":true,"word":`, 1) + `]}`, `unknown law field "ignored"`},
		{"wrong case", `{"laws":[` + strings.Replace(projectEntry, `"proof":`, `"Proof":`, 1) + `]}`, `unknown law field "Proof"`},
		{"duplicate name", `{"laws":[` + projectEntry + `,` + projectEntry + `]}`, `law 2: duplicate law name "clamp"`},
		{"duplicate field", `{"laws":[` + strings.Replace(projectEntry, `"word":`, `"word":"ignored","word":`, 1) + `]}`, `duplicate field "word"`},
		{"trailing value", `{"laws":[` + projectEntry + `]} {}`, `unexpected data after JSON object`},
		{"invalid encoding", `{"laws":[` + strings.Replace(projectEntry, `"clamp"`, "\"\xff\"", 1) + `]}`, `manifest must be UTF-8`},
		{"wrong proof extension", `{"laws":[` + strings.Replace(projectEntry, `CountProof.lean`, `CountProof.zhex`, 1) + `]}`, `expected a relative .lean file`},
		{"missing second proof", `{"laws":[` + projectEntry + `,` + strings.NewReplacer(`"clamp"`, `"missing"`, `CountProof.lean`, `Missing.lean`).Replace(projectEntry) + `]}`, `law 2: proof for "missing"`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			writeLawFixture(t, project, "laws.json", tc.manifest)
			var stdout, stderr bytes.Buffer
			err := run([]string{"-project", manifest}, &stdout, &stderr)
			if err == nil || !strings.Contains(err.Error(), tc.want) || stdout.Len() > 0 || stderr.Len() > 0 {
				t.Fatalf("want %q and no executed laws; err=%v, stdout=%q, stderr=%q", tc.want, err, &stdout, &stderr)
			}
		})
	}
}

func TestProjectRejectsMixedSingleLawArguments(t *testing.T) {
	for _, args := range [][]string{
		{"-project", "laws.json", "source.zhex"},
		{"-project", "laws.json", "-word", "word"},
		{"-requires", "", "-project", "laws.json"},
		{"-project", "laws.json", "-proof", "proof.lean"},
		{"-expects", "result", "-project", "laws.json"},
	} {
		err := run(args, io.Discard, io.Discard)
		if err == nil || !strings.Contains(err.Error(), "-project cannot be combined") {
			t.Errorf("run(%v) = %v; wanted a mixed-mode error", args, err)
		}
	}
}

func TestLeanProject(t *testing.T) {
	if os.Getenv("ZHEX_TEST_LAWS") != "1" {
		t.Skip("opt in with ZHEX_TEST_LAWS=1")
	}
	t.Setenv("TMPDIR", t.TempDir())
	library, err := filepath.Abs("../../laws")
	if err != nil {
		t.Fatal(err)
	}
	example := filepath.Join(library, "examples", "laws.json")
	t.Run("documented manifest", func(t *testing.T) {
		guide := readLawFixture(t, "../../site/src/content/docs/laws.md")
		if fixture := readLawFixture(t, example); !strings.Contains(guide, "```json\n"+fixture+"```") {
			t.Fatal("website guide does not show the checked example manifest")
		}
		var stdout, stderr bytes.Buffer
		if err := run([]string{"-project", example, "-library", library}, &stdout, &stderr); err != nil ||
			!strings.Contains(stdout.String(), `Law "clamp-count": Verified counts.clamp-count`) ||
			!strings.HasSuffix(stdout.String(), "Verified 1 project law\n") {
			t.Fatalf("documented manifest: %v\n%s\n%s", err, &stderr, &stdout)
		}
	})
	project := t.TempDir()
	manifest := setupProjectFixture(t, project)
	writeLawFixture(t, filepath.Join(project, "src"), "counts.zhex", readLawFixture(t, filepath.Join(library, "examples", "counts.zhex")))
	writeLawFixture(t, filepath.Join(project, "src"), "count-law.zhex", readLawFixture(t, filepath.Join(library, "examples", "count-law.zhex")))
	writeLawFixture(t, filepath.Join(project, "proofs"), "CountProof.lean", readLawFixture(t, filepath.Join(library, "examples", "CountProof.lean")))
	writeLawFixture(t, filepath.Join(project, "proofs"), "Bad.lean", "import LawModel\ntheorem ZhexLawProof.proof : ZhexLaw.Goal := by sorry\n")
	args := []string{"-project", manifest, "-library", library}
	bad := strings.NewReplacer(`"clamp"`, `"bad"`, `CountProof.lean`, `Bad.lean`).Replace(projectEntry)
	for _, tc := range []struct {
		name, first string
		wantFailure bool
	}{
		{"all pass", strings.Replace(projectEntry, `"clamp"`, `"first"`, 1), false},
		{"report failures and keep checking", bad, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			writeLawFixture(t, project, "laws.json", `{"laws":[`+tc.first+`,`+projectEntry+`]}`)
			var stdout, stderr bytes.Buffer
			err := run(args, &stdout, &stderr)
			if tc.wantFailure {
				if err == nil || !strings.Contains(err.Error(), `law "bad"`) || strings.Contains(stdout.String(), "Verified 2 project laws") || !strings.Contains(stdout.String(), `Law "clamp": Verified counts.clamp-count`) || strings.Contains(stdout.String(), `Law "bad"`) {
					t.Fatalf("unexpected failed-project result: err=%v, stdout=%q, stderr=%q", err, &stdout, &stderr)
				}
			} else if err != nil || !strings.Contains(stdout.String(), "Verified 2 project laws") || !strings.Contains(stdout.String(), `Law "first": Verified counts.clamp-count`) || !strings.Contains(stdout.String(), `Law "clamp": Verified counts.clamp-count`) {
				t.Fatalf("unexpected successful-project result: err=%v, stdout=%q, stderr=%q", err, &stdout, &stderr)
			}
			first := `Checking law "first"`
			if tc.wantFailure {
				first = `Checking law "bad"`
			}
			before := strings.Index(stderr.String(), first)
			after := strings.Index(stderr.String(), `Checking law "clamp"`)
			if before < 0 || after <= before {
				t.Fatalf("unexpected law order in %q", &stderr)
			}
		})
	}
}

func setupProjectFixture(t *testing.T, project string) string {
	t.Helper()
	for _, dir := range []string{"src", "proofs"} {
		if err := os.Mkdir(filepath.Join(project, dir), 0700); err != nil {
			t.Fatal(err)
		}
	}
	writeLawFixture(t, filepath.Join(project, "src"), "count-law.zhex", "")
	writeLawFixture(t, filepath.Join(project, "proofs"), "CountProof.lean", "")
	return filepath.Join(project, "laws.json")
}

func TestProjectRejectsParentTraversal(t *testing.T) {
	parent := t.TempDir()
	writeLawFixture(t, parent, "outside.zhex", "")
	sub := filepath.Join(parent, "sub")
	if err := os.Mkdir(sub, 0700); err != nil {
		t.Fatal(err)
	}
	writeLawFixture(t, sub, "Proof.lean", "")
	manifest := filepath.Join(sub, "laws.json")
	writeLawFixture(t, sub, "laws.json", `{"laws":[{"name":"escape","source":"../outside.zhex","word":"w","requires":"r","expects":"e","proof":"Proof.lean"}]}`)
	if _, err := readProject(manifest); err == nil || !strings.Contains(err.Error(), "escapes the project directory") {
		t.Fatalf("expected parent traversal error, got %v", err)
	}
}
