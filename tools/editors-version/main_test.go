package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBumpUpdatesAllFiveMetadataFiles(t *testing.T) {
	root := t.TempDir()
	files := map[string]string{
		"editors/vscode/package.json": `{
  "name": "zhex",
  "version": "0.0.1",
  "license": "MIT"
}
`,
		"editors/vscode/package-lock.json": `{
  "name": "zhex",
  "version": "0.0.1",
  "lockfileVersion": 3,
  "packages": {
    "": {
      "name": "zhex",
      "version": "0.0.1",
      "license": "MIT"
    },
    "node_modules/example": {
      "version": "9.9.9"
    }
  }
}
`,
		"editors/zed/extension.toml": `id = "zhex"
name = "Zhex"
version = "0.0.1"
schema_version = 1

[grammars.zhex]
path = "editors/tree-sitter-zhex"
`,
		"editors/tree-sitter-zhex/package.json": `{
  "name": "tree-sitter-zhex",
  "version": "0.0.1"
}
`,
		"editors/tree-sitter-zhex/tree-sitter.json": `{
  "metadata": {
    "version": "0.0.1",
    "license": "UNLICENSED"
  }
}
`,
	}
	for rel, content := range files {
		path := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0644); err != nil {
			t.Fatal(err)
		}
	}

	if err := bump(root, "1.2.3"); err != nil {
		t.Fatal(err)
	}

	read := func(rel string) string {
		data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel)))
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	for _, rel := range []string{
		"editors/vscode/package.json",
		"editors/vscode/package-lock.json",
		"editors/zed/extension.toml",
		"editors/tree-sitter-zhex/package.json",
		"editors/tree-sitter-zhex/tree-sitter.json",
	} {
		if !strings.Contains(read(rel), `"1.2.3"`) && !strings.Contains(read(rel), `version = "1.2.3"`) {
			t.Errorf("%s does not contain version 1.2.3:\n%s", rel, read(rel))
		}
	}

	var lock struct {
		Version  string `json:"version"`
		Packages map[string]struct {
			Version string `json:"version"`
		} `json:"packages"`
	}
	if err := json.Unmarshal([]byte(read("editors/vscode/package-lock.json")), &lock); err != nil {
		t.Fatal(err)
	}
	if lock.Version != "1.2.3" || lock.Packages[""].Version != "1.2.3" {
		t.Errorf("lock root versions = %q / %q, want 1.2.3", lock.Version, lock.Packages[""].Version)
	}
	if lock.Packages["node_modules/example"].Version != "9.9.9" {
		t.Errorf("dependency version changed to %q", lock.Packages["node_modules/example"].Version)
	}
}

func TestBumpRejectsInvalidVersion(t *testing.T) {
	if err := bump(t.TempDir(), "v1.2.3"); err == nil {
		t.Fatal("bump accepted non-semver version")
	}
}
