package lang

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

const editorRepositoryURL = "https://github.com/desireco/zhex"

func editorRootPath(t *testing.T) string {
	t.Helper()
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	return root
}

func readEditorFile(t *testing.T, root, rel string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel)))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// parseZedManifest parses the simple TOML shapes used by the Zed extension
// manifest: section headers, quoted strings, arrays of quoted strings, and
// integers. It fails on any line it cannot parse so a malformed manifest is
// caught without adding a TOML dependency.
func parseZedManifest(t *testing.T, source []byte) map[string]map[string]string {
	t.Helper()
	sections := map[string]map[string]string{"": {}}
	current := ""
	keyPattern := regexp.MustCompile(`^[A-Za-z0-9_.-]+$`)
	integerPattern := regexp.MustCompile(`^-?\d+$`)
	for i, raw := range strings.Split(string(source), "\n") {
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if strings.HasPrefix(line, "[") {
			if !strings.HasSuffix(line, "]") {
				t.Fatalf("editors/zed/extension.toml:%d: malformed section header %q", i+1, line)
			}
			name := strings.TrimSpace(line[1 : len(line)-1])
			if !keyPattern.MatchString(name) {
				t.Fatalf("editors/zed/extension.toml:%d: invalid section name %q", i+1, name)
			}
			if _, exists := sections[name]; exists {
				t.Fatalf("editors/zed/extension.toml:%d: duplicate section [%s]", i+1, name)
			}
			sections[name] = map[string]string{}
			current = name
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			t.Fatalf("editors/zed/extension.toml:%d: expected key = value, got %q", i+1, line)
		}
		key = strings.TrimSpace(key)
		value = strings.TrimSpace(value)
		if !keyPattern.MatchString(key) {
			t.Fatalf("editors/zed/extension.toml:%d: invalid key %q", i+1, key)
		}
		if _, exists := sections[current][key]; exists {
			t.Fatalf("editors/zed/extension.toml:%d: duplicate key %q in [%s]", i+1, key, current)
		}
		switch {
		case strings.HasPrefix(value, `"`):
			decoded, err := strconv.Unquote(value)
			if err != nil {
				t.Fatalf("editors/zed/extension.toml:%d: invalid string %q: %v", i+1, value, err)
			}
			sections[current][key] = decoded
		case strings.HasPrefix(value, "["):
			var items []string
			if err := json.Unmarshal([]byte(value), &items); err != nil {
				t.Fatalf("editors/zed/extension.toml:%d: invalid string array %q: %v", i+1, value, err)
			}
			sections[current][key] = strings.Join(items, "\n")
		case integerPattern.MatchString(value):
			sections[current][key] = value
		default:
			t.Fatalf("editors/zed/extension.toml:%d: unsupported value %q", i+1, value)
		}
	}
	return sections
}

func TestEditorMetadataCoherence(t *testing.T) {
	root := editorRootPath(t)
	var vscode struct {
		Name       string `json:"name"`
		Publisher  string `json:"publisher"`
		Version    string `json:"version"`
		License    string `json:"license"`
		Repository struct {
			URL       string `json:"url"`
			Directory string `json:"directory"`
		} `json:"repository"`
		Scripts map[string]string `json:"scripts"`
	}
	if err := json.Unmarshal(readEditorFile(t, root, "editors/vscode/package.json"), &vscode); err != nil {
		t.Fatal(err)
	}
	semver := regexp.MustCompile(`^\d+\.\d+\.\d+(?:-[0-9A-Za-z.-]+)?$`)
	if vscode.Name != "zhex" {
		t.Errorf("editors/vscode/package.json name = %q, want zhex", vscode.Name)
	}
	if vscode.Publisher != "desireco" {
		t.Errorf("editors/vscode/package.json publisher = %q, want desireco", vscode.Publisher)
	}
	if !semver.MatchString(vscode.Version) {
		t.Errorf("editors/vscode/package.json version = %q, want semver", vscode.Version)
	}
	if vscode.License != "MIT" {
		t.Errorf("editors/vscode/package.json license = %q, want MIT", vscode.License)
	}
	if strings.TrimSuffix(vscode.Repository.URL, ".git") != editorRepositoryURL {
		t.Errorf("editors/vscode/package.json repository.url = %q, want %s", vscode.Repository.URL, editorRepositoryURL)
	}
	if vscode.Repository.Directory != "editors/vscode" {
		t.Errorf("editors/vscode/package.json repository.directory = %q, want editors/vscode", vscode.Repository.Directory)
	}

	var lock struct {
		Name     string `json:"name"`
		Version  string `json:"version"`
		Packages map[string]struct {
			Name    string `json:"name"`
			Version string `json:"version"`
			License string `json:"license"`
		} `json:"packages"`
	}
	if err := json.Unmarshal(readEditorFile(t, root, "editors/vscode/package-lock.json"), &lock); err != nil {
		t.Fatal(err)
	}
	lockRoot, ok := lock.Packages[""]
	if !ok {
		t.Fatal("editors/vscode/package-lock.json has no root package entry")
	}
	if lock.Name != vscode.Name || lock.Version != vscode.Version || lockRoot.Name != vscode.Name || lockRoot.Version != vscode.Version {
		t.Errorf("VS Code lockfile identity (%q %q / %q %q) differs from package.json (%q %q)",
			lock.Name, lock.Version, lockRoot.Name, lockRoot.Version, vscode.Name, vscode.Version)
	}
	if lockRoot.License != vscode.License {
		t.Errorf("editors/vscode/package-lock.json root license = %q, want %q", lockRoot.License, vscode.License)
	}

	zed := parseZedManifest(t, readEditorFile(t, root, "editors/zed/extension.toml"))
	top := zed[""]
	if top["id"] != "zhex" {
		t.Errorf("editors/zed/extension.toml id = %q, want zhex", top["id"])
	}
	if top["name"] != "Zhex" {
		t.Errorf("editors/zed/extension.toml name = %q, want Zhex", top["name"])
	}
	if top["version"] != vscode.Version {
		t.Errorf("editors/zed/extension.toml version = %q, want VS Code version %q", top["version"], vscode.Version)
	}
	if top["repository"] != editorRepositoryURL {
		t.Errorf("editors/zed/extension.toml repository = %q, want %s", top["repository"], editorRepositoryURL)
	}
	if top["schema_version"] != "1" {
		t.Errorf("editors/zed/extension.toml schema_version = %q, want 1", top["schema_version"])
	}
	if top["authors"] == "" || top["description"] == "" {
		t.Error("editors/zed/extension.toml needs non-empty authors and description")
	}
	grammar, ok := zed["grammars.zhex"]
	if !ok {
		t.Fatal("editors/zed/extension.toml has no [grammars.zhex] section")
	}
	if grammar["repository"] != top["repository"] {
		t.Errorf("Zed grammar repository = %q, want %q", grammar["repository"], top["repository"])
	}
	if grammar["path"] != "editors/tree-sitter-zhex" {
		t.Errorf("Zed grammar path = %q, want editors/tree-sitter-zhex", grammar["path"])
	}
	if !regexp.MustCompile(`^[0-9a-f]{40}$`).MatchString(grammar["rev"]) {
		t.Errorf("Zed grammar rev = %q, want a full 40-character commit hash", grammar["rev"])
	}
	if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(grammar["path"]))); err != nil {
		t.Errorf("Zed grammar path %q: %v", grammar["path"], err)
	}

	var treeSitterPackage struct {
		Name    string `json:"name"`
		Version string `json:"version"`
	}
	if err := json.Unmarshal(readEditorFile(t, root, "editors/tree-sitter-zhex/package.json"), &treeSitterPackage); err != nil {
		t.Fatal(err)
	}
	if treeSitterPackage.Name != "tree-sitter-zhex" || treeSitterPackage.Version != vscode.Version {
		t.Errorf("editors/tree-sitter-zhex/package.json identity = %q %q, want tree-sitter-zhex %q", treeSitterPackage.Name, treeSitterPackage.Version, vscode.Version)
	}
	var treeSitterManifest struct {
		Metadata struct {
			Version string `json:"version"`
		} `json:"metadata"`
	}
	if err := json.Unmarshal(readEditorFile(t, root, "editors/tree-sitter-zhex/tree-sitter.json"), &treeSitterManifest); err != nil {
		t.Fatal(err)
	}
	if treeSitterManifest.Metadata.Version != vscode.Version {
		t.Errorf("editors/tree-sitter-zhex/tree-sitter.json metadata.version = %q, want %q", treeSitterManifest.Metadata.Version, vscode.Version)
	}
}

func TestEditorLicensesMatchRoot(t *testing.T) {
	root := editorRootPath(t)
	license := readEditorFile(t, root, "LICENSE")
	for _, rel := range []string{"editors/vscode/LICENSE", "editors/zed/LICENSE", "editors/vim/LICENSE"} {
		copy := readEditorFile(t, root, rel)
		if !bytes.Equal(copy, license) {
			t.Errorf("%s differs from root LICENSE", rel)
		}
	}
	vscodeIgnore := string(readEditorFile(t, root, "editors/vscode/.vscodeignore"))
	for _, line := range strings.Split(vscodeIgnore, "\n") {
		if strings.TrimSpace(line) == "LICENSE" {
			t.Error("editors/vscode/.vscodeignore excludes LICENSE from the VSIX")
		}
	}
}

func TestVSCodePackageScriptIsVersionIndependent(t *testing.T) {
	root := editorRootPath(t)
	var manifest struct {
		Version string            `json:"version"`
		Scripts map[string]string `json:"scripts"`
	}
	if err := json.Unmarshal(readEditorFile(t, root, "editors/vscode/package.json"), &manifest); err != nil {
		t.Fatal(err)
	}
	script := manifest.Scripts["package"]
	if script == "" {
		t.Fatal("editors/vscode/package.json has no package script")
	}
	if strings.Contains(script, "--skip-license") {
		t.Errorf("VS Code package script skips the license: %s", script)
	}
	if strings.Contains(script, manifest.Version) || regexp.MustCompile(`\b\d+\.\d+\.\d+\b`).MatchString(script) {
		t.Errorf("VS Code package script hardcodes a version: %s", script)
	}
	if !strings.Contains(script, "npm_package_version") {
		t.Errorf("VS Code package script does not derive the VSIX name from npm_package_version: %s", script)
	}
	if !strings.Contains(script, "../../dist/editors/") || !strings.Contains(script, ".vsix") {
		t.Errorf("VS Code package script does not write under dist/editors: %s", script)
	}
	prepackage := manifest.Scripts["prepackage"]
	if !strings.Contains(prepackage, "dist/editors") || !strings.Contains(prepackage, "mkdirSync") {
		t.Errorf("VS Code prepackage script does not create dist/editors: %s", prepackage)
	}
}

func TestVimHelpAndPackagingWiring(t *testing.T) {
	root := editorRootPath(t)
	help := string(readEditorFile(t, root, "editors/vim/doc/zhex.txt"))
	for _, tag := range []string{"*zhex.txt*", "*zhex*", "*zhex-install*", "*zhex-format*"} {
		if !strings.Contains(help, tag) {
			t.Errorf("editors/vim/doc/zhex.txt is missing help tag %s", tag)
		}
	}
	readme := string(readEditorFile(t, root, "editors/vim/README.md"))
	for _, want := range []string{
		"Plug 'desireco/zhex', {'rtp': 'editors/vim'}",
		"just vim-install",
		"dist/editors/zhex-vim.tar.gz",
		"tar -xzf",
	} {
		if !strings.Contains(readme, want) {
			t.Errorf("editors/vim/README.md is missing %q", want)
		}
	}
	justfile := string(readEditorFile(t, root, "justfile"))
	if !strings.Contains(justfile, "\nvim-package:") || !strings.Contains(justfile, "editors/vim/package.sh") {
		t.Error("justfile needs a vim-package recipe invoking editors/vim/package.sh")
	}
	if !strings.Contains(justfile, "\nzed-prepare:") || !strings.Contains(justfile, "\nzed-grammar:") {
		t.Error("justfile lost the existing Zed recipes")
	}
	packager := string(readEditorFile(t, root, "editors/vim/package.sh"))
	for _, want := range []string{"zhex-vim.tar.gz", "dist/editors", "helptags"} {
		if !strings.Contains(packager, want) {
			t.Errorf("editors/vim/package.sh is missing %q", want)
		}
	}

	if _, err := exec.LookPath("vim"); err != nil {
		if _, nvimErr := exec.LookPath("nvim"); nvimErr != nil {
			t.Skip("vim and nvim are not on PATH; skipping archive build and runtime check")
		}
	}

	archiveDir := filepath.Join(t.TempDir(), "archive dir")
	if err := os.MkdirAll(archiveDir, 0755); err != nil {
		t.Fatal(err)
	}
	archivePath := filepath.Join(archiveDir, "zhex-vim.tar.gz")
	cmd := exec.Command("sh", filepath.Join(root, "editors", "vim", "package.sh"), archivePath)
	cmd.Dir = root
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("editors/vim/package.sh: %v: %s", err, out)
	}

	file, err := os.Open(archivePath)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	gzipReader, err := gzip.NewReader(file)
	if err != nil {
		t.Fatal(err)
	}
	tarReader := tar.NewReader(gzipReader)
	entries := map[string][]byte{}
	for {
		header, err := tarReader.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		if strings.HasPrefix(header.Name, "/") || strings.Contains(header.Name, "..") || !strings.HasPrefix(header.Name, "zhex/") {
			t.Errorf("unexpected archive entry %q", header.Name)
		}
		if header.Typeflag == tar.TypeReg {
			data, err := io.ReadAll(tarReader)
			if err != nil {
				t.Fatal(err)
			}
			entries[header.Name] = data
		}
	}
	for _, name := range []string{
		"zhex/doc/zhex.txt",
		"zhex/doc/tags",
		"zhex/LICENSE",
		"zhex/ftdetect/zhex.vim",
		"zhex/ftplugin/zhex.vim",
		"zhex/syntax/zhex.vim",
	} {
		if _, ok := entries[name]; !ok {
			t.Errorf("Vim archive is missing %s", name)
		}
	}
	if !bytes.Equal(entries["zhex/LICENSE"], readEditorFile(t, root, "LICENSE")) {
		t.Error("Vim archive LICENSE differs from root LICENSE")
	}
	tags := string(entries["zhex/doc/tags"])
	if !strings.Contains(tags, "zhex-install\tzhex.txt") || !strings.Contains(tags, "zhex-format\tzhex.txt") {
		t.Errorf("Vim archive help tags do not index doc/zhex.txt:\n%s", tags)
	}

	extractDir := filepath.Join(t.TempDir(), "extracted archive")
	for name, data := range entries {
		destination := filepath.Join(extractDir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(destination), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(destination, data, 0644); err != nil {
			t.Fatal(err)
		}
	}
	pluginDir := filepath.Join(extractDir, "zhex")
	fixture := filepath.Join(root, "editors", "testdata", "highlighting.zhex")
	checkScript := strings.NewReplacer(
		"@PLUGIN@", strconv.Quote(pluginDir),
		"@FIXTURE@", strconv.Quote(fixture),
	).Replace(`set nomore
execute 'set runtimepath^=' . fnameescape(@PLUGIN@)
filetype plugin on
syntax enable
execute 'edit ' . fnameescape(@FIXTURE@)
call assert_equal('zhex', &filetype)
call assert_equal('zhex', get(b:, 'current_syntax', ''))
help zhex
call assert_equal('zhex.txt', expand('%:t'))
if !empty(v:errors)
  echo join(v:errors, "\n")
  cquit
endif
qa!
`)
	checkPath := filepath.Join(t.TempDir(), "check.vim")
	if err := os.WriteFile(checkPath, []byte(checkScript), 0644); err != nil {
		t.Fatal(err)
	}
	for _, editor := range []struct {
		name string
		args []string
	}{
		{"vim", []string{"-Nu", "NONE", "-n", "-es", "-S", checkPath}},
		{"nvim", []string{"--headless", "-u", "NONE", "-n", "-S", checkPath}},
	} {
		path, err := exec.LookPath(editor.name)
		if err != nil {
			continue
		}
		run := exec.Command(path, editor.args...)
		if out, err := run.CombinedOutput(); err != nil {
			t.Errorf("%s could not load extracted Vim archive as runtimepath: %v: %s", editor.name, err, out)
		}
	}
}

func TestEditorDryRunWorkflowWiring(t *testing.T) {
	root := editorRootPath(t)
	workflow := string(readEditorFile(t, root, ".github/workflows/editors.yml"))
	if !strings.Contains(workflow, "\n  dry-run:") {
		t.Fatal(".github/workflows/editors.yml has no dry-run job")
	}
	for _, want := range []string{
		"npm ci --prefix editors/vscode",
		"npm --prefix editors/vscode run package",
		"sh editors/vim/package.sh",
		"go run ./tools/prepare-zed",
		"go test ./internal/lang",
		"dist/editors/zhex-vim.tar.gz",
		".vsix",
	} {
		if !strings.Contains(workflow, want) {
			t.Errorf(".github/workflows/editors.yml dry-run wiring is missing %q", want)
		}
	}
	for _, forbidden := range []string{"secrets.", "vsce publish", "npm publish", "OVSX_PAT", "VSCE_PAT", "NPM_TOKEN"} {
		if strings.Contains(workflow, forbidden) {
			t.Errorf(".github/workflows/editors.yml must stay credential-free; found %q", forbidden)
		}
	}
}

func TestEditorPublishWorkflowWiring(t *testing.T) {
	root := editorRootPath(t)
	workflow := string(readEditorFile(t, root, ".github/workflows/editors-publish.yml"))

	if !strings.Contains(workflow, "\n  workflow_dispatch:") {
		t.Error("editors-publish.yml must trigger on workflow_dispatch")
	}
	for _, forbidden := range []string{"\n  push:", "\n  pull_request:"} {
		if strings.Contains(workflow, forbidden) {
			t.Errorf("editors-publish.yml must be manual-only; found trigger %q", strings.TrimSpace(forbidden))
		}
	}
	for _, want := range []string{
		"- dry-run",
		"- vscode",
		"- openvsx",
		"- all",
		"default: dry-run",
		"refs/heads/main",
		"permissions:\n  contents: read",
		"concurrency:",
		"actions/checkout@d23441a48e516b6c34aea4fa41551a30e30af803",
		"actions/setup-go@b7ad1dad31e06c5925ef5d2fc7ad053ef454303e",
		"actions/setup-node@249970729cb0ef3589644e2896645e5dc5ba9c38",
		"npm ci --prefix editors/vscode",
		"npm --prefix editors/vscode test",
		"npm --prefix editors/vscode run package",
		"dist/editors/zhex-${version}.vsix",
		"unzip -l",
		"extension/LICENSE",
		"if: inputs.target == 'vscode' || inputs.target == 'all'",
		"if: inputs.target == 'openvsx' || inputs.target == 'all'",
		"VSCE_PAT: ${{ secrets.VSCE_PAT }}",
		"OVSX_PAT: ${{ secrets.OVSX_PAT }}",
		`[ -z "${VSCE_PAT}" ]`,
		`[ -z "${OVSX_PAT}" ]`,
		"vsce publish",
		"ovsx@1.5.0",
		"ovsx publish",
		"if: inputs.target == 'dry-run'",
	} {
		if !strings.Contains(workflow, want) {
			t.Errorf("editors-publish.yml is missing %q", want)
		}
	}

	// Secrets may appear only in step-level env bindings, never interpolated
	// directly into a run script or workflow-level env.
	for _, line := range strings.Split(workflow, "\n") {
		if strings.Contains(line, "secrets.") &&
			!strings.Contains(line, "VSCE_PAT: ${{ secrets.VSCE_PAT }}") &&
			!strings.Contains(line, "OVSX_PAT: ${{ secrets.OVSX_PAT }}") {
			t.Errorf("editors-publish.yml exposes a secret outside step env: %q", line)
		}
	}
	if regexp.MustCompile(`ovsx@(latest|\*|\^|~)`).MatchString(workflow) {
		t.Error("editors-publish.yml uses an unpinned ovsx version")
	}
	if !regexp.MustCompile(`ovsx@\d+\.\d+\.\d+`).MatchString(workflow) {
		t.Error("editors-publish.yml must pin an exact ovsx version")
	}
}

func TestEditorVersionBumpHelperWiring(t *testing.T) {
	root := editorRootPath(t)
	justfile := string(readEditorFile(t, root, "justfile"))
	if !strings.Contains(justfile, "\neditors-version version:") || !strings.Contains(justfile, "go run ./tools/editors-version") {
		t.Error("justfile needs an editors-version recipe invoking tools/editors-version")
	}
	helper := string(readEditorFile(t, root, "tools/editors-version/main.go"))
	for _, rel := range []string{
		"editors/vscode/package.json",
		"editors/vscode/package-lock.json",
		"editors/zed/extension.toml",
		"editors/tree-sitter-zhex/package.json",
		"editors/tree-sitter-zhex/tree-sitter.json",
		"TestEditorMetadataCoherence",
	} {
		if !strings.Contains(helper, rel) {
			t.Errorf("tools/editors-version does not reference %q", rel)
		}
	}
	if _, err := os.Stat(filepath.Join(root, "tools", "editors-version", "main_test.go")); err != nil {
		t.Errorf("tools/editors-version behavior test is missing: %v", err)
	}
}
