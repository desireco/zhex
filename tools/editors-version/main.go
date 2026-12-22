// Command editors-version bumps the pinned version across every editor
// metadata file and then runs TestEditorMetadataCoherence to verify them.
package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
)

var semverPattern = regexp.MustCompile(`^\d+\.\d+\.\d+(?:-[0-9A-Za-z.-]+)?$`)

var jsonVersionLine = regexp.MustCompile(`(?m)^(\s*"version":\s*")[^"]*(")`)

var zedVersionLine = regexp.MustCompile(`(?m)^version = "[^"]*"$`)

func replaceVersionJSON(source, version string, occurrences int) (string, error) {
	count := 0
	updated := jsonVersionLine.ReplaceAllStringFunc(source, func(match string) string {
		if count >= occurrences {
			return match
		}
		count++
		parts := jsonVersionLine.FindStringSubmatch(match)
		return parts[1] + version + parts[2]
	})
	if count < occurrences {
		return "", fmt.Errorf("found %d version field(s), want at least %d", count, occurrences)
	}
	return updated, nil
}

func updateFile(root, rel string, rewrite func(string) (string, error)) error {
	path := filepath.Join(root, filepath.FromSlash(rel))
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	updated, err := rewrite(string(data))
	if err != nil {
		return fmt.Errorf("%s: %w", rel, err)
	}
	return os.WriteFile(path, []byte(updated), 0644)
}

// bump rewrites the five pinned editor metadata files under root.
func bump(root, version string) error {
	if !semverPattern.MatchString(version) {
		return fmt.Errorf("invalid version %q: want semver like 0.1.0", version)
	}
	if err := updateFile(root, "editors/vscode/package.json", func(source string) (string, error) {
		return replaceVersionJSON(source, version, 1)
	}); err != nil {
		return err
	}
	if err := updateFile(root, "editors/vscode/package-lock.json", func(source string) (string, error) {
		return replaceVersionJSON(source, version, 2)
	}); err != nil {
		return err
	}
	if err := updateFile(root, "editors/zed/extension.toml", func(source string) (string, error) {
		if !zedVersionLine.MatchString(source) {
			return "", fmt.Errorf("no top-level version line")
		}
		return zedVersionLine.ReplaceAllString(source, `version = "`+version+`"`), nil
	}); err != nil {
		return err
	}
	if err := updateFile(root, "editors/tree-sitter-zhex/package.json", func(source string) (string, error) {
		return replaceVersionJSON(source, version, 1)
	}); err != nil {
		return err
	}
	return updateFile(root, "editors/tree-sitter-zhex/tree-sitter.json", func(source string) (string, error) {
		return replaceVersionJSON(source, version, 1)
	})
}

func validate(root string) error {
	cmd := exec.Command("go", "test", "./internal/lang", "-run", "^TestEditorMetadataCoherence$", "-count=1")
	cmd.Dir = root
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("TestEditorMetadataCoherence failed: %w", err)
	}
	return nil
}

func usage() {
	fmt.Fprintln(os.Stderr, "usage: go run ./tools/editors-version <version>")
}

func main() {
	if len(os.Args) != 2 || strings.HasPrefix(os.Args[1], "-") {
		usage()
		os.Exit(2)
	}
	root, err := os.Getwd()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if err := bump(root, os.Args[1]); err != nil {
		fmt.Fprintln(os.Stderr, "editors-version:", err)
		os.Exit(1)
	}
	if err := validate(root); err != nil {
		fmt.Fprintln(os.Stderr, "editors-version:", err)
		os.Exit(1)
	}
	fmt.Printf("editor metadata bumped to %s\n", os.Args[1])
}
