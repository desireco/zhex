package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"zhex/internal/lang"
)

type projectLaw struct {
	name, source, proof string
	selected            lang.Law
}

type projectReport struct {
	Laws     []lawReport `json:"laws"`
	Verified int         `json:"verified"`
	Failed   int         `json:"failed"`
}

func runProject(path, library string, opts verifyOptions, output, diagnostics io.Writer) error {
	laws, err := readProject(path)
	if err != nil {
		return fmt.Errorf("laws: project %q: %w", path, err)
	}
	var failures []error
	summary := projectReport{Laws: make([]lawReport, 0, len(laws))}
	innerOpts := opts
	innerOpts.report = "text"
	for _, law := range laws {
		fmt.Fprintf(diagnostics, "Checking law %q\n", law.name)
		var result bytes.Buffer
		rep, err := runLaw(law.source, law.selected, library, law.proof, innerOpts, &result, diagnostics)
		rep.Name = law.name
		summary.Laws = append(summary.Laws, rep)
		if err != nil {
			summary.Failed++
			failures = append(failures, fmt.Errorf("law %q: %w", law.name, err))
			continue
		}
		summary.Verified++
		if opts.report != "json" {
			if _, err := fmt.Fprintf(output, "Law %q: %s", law.name, result.String()); err != nil {
				return err
			}
		}
	}
	if opts.report == "json" {
		data, _ := json.Marshal(summary)
		if _, err := fmt.Fprintln(output, string(data)); err != nil {
			return err
		}
		if len(failures) > 0 {
			return errors.Join(failures...)
		}
		return nil
	}
	if len(failures) > 0 {
		return errors.Join(failures...)
	}
	if len(laws) == 1 {
		_, err = fmt.Fprintln(output, "Verified 1 project law")
		return err
	}
	_, err = fmt.Fprintf(output, "Verified %d project laws\n", len(laws))
	return err
}

func readProject(path string) ([]projectLaw, error) {
	path, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if !utf8.Valid(data) {
		return nil, fmt.Errorf("manifest must be UTF-8")
	}
	manifest, err := manifestObject(data, "manifest", "laws")
	if err != nil {
		return nil, err
	}
	var entries []json.RawMessage
	if err := json.Unmarshal(manifest["laws"], &entries); err != nil || len(entries) == 0 {
		return nil, fmt.Errorf("manifest field %q must be a non-empty array", "laws")
	}
	laws := make([]projectLaw, 0, len(entries))
	names := make(map[string]struct{}, len(entries))
	directory := filepath.Dir(path)
	for i, entry := range entries {
		law, err := readProjectLaw(entry, directory)
		if err != nil {
			return nil, fmt.Errorf("law %d: %w", i+1, err)
		}
		if _, exists := names[law.name]; exists {
			return nil, fmt.Errorf("law %d: duplicate law name %q", i+1, law.name)
		}
		names[law.name] = struct{}{}
		laws = append(laws, law)
	}
	return laws, nil
}

func readProjectLaw(data []byte, directory string) (projectLaw, error) {
	var law projectLaw
	object, err := manifestObject(data, "law", "name", "source", "word", "requires", "expects", "proof")
	if err != nil {
		return law, err
	}
	fields := []struct {
		name  string
		value *string
	}{
		{"name", &law.name},
		{"source", &law.source},
		{"word", &law.selected.Word},
		{"requires", &law.selected.Requires},
		{"expects", &law.selected.Expects},
		{"proof", &law.proof},
	}
	for _, field := range fields {
		if err := json.Unmarshal(object[field.name], field.value); err != nil || strings.TrimSpace(*field.value) == "" {
			return law, fmt.Errorf("field %q must be a non-empty string", field.name)
		}
	}
	if strings.TrimSpace(law.name) != law.name || strings.ContainsFunc(law.name, unicode.IsControl) {
		return law, fmt.Errorf("law name %q must have no surrounding space or control characters", law.name)
	}
	law.source, err = projectFile(directory, law.source, ".zhex")
	if err != nil {
		return law, fmt.Errorf("source for %q: %w", law.name, err)
	}
	law.proof, err = projectFile(directory, law.proof, ".lean")
	if err != nil {
		return law, fmt.Errorf("proof for %q: %w", law.name, err)
	}
	return law, nil
}

func projectFile(directory, name, extension string) (string, error) {
	if filepath.IsAbs(name) || filepath.VolumeName(name) != "" || filepath.Ext(name) != extension {
		return "", fmt.Errorf("expected a relative %s file, got %q", extension, name)
	}
	path := filepath.Join(directory, name)
	rel, err := filepath.Rel(directory, path)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("path %q escapes the project directory", name)
	}
	info, err := os.Stat(path)
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("%q is not a regular file", path)
	}
	return path, nil
}

// Read object keys explicitly so misspellings and repeated keys cannot
// silently change which words get proved.
func manifestObject(data []byte, context string, allowed ...string) (map[string]json.RawMessage, error) {
	decoder := json.NewDecoder(bytes.NewReader(data))
	start, err := decoder.Token()
	if err != nil {
		return nil, err
	}
	if start != json.Delim('{') {
		return nil, fmt.Errorf("expected a JSON object")
	}
	fields := make(map[string]json.RawMessage)
	for decoder.More() {
		token, err := decoder.Token()
		if err != nil {
			return nil, err
		}
		key := token.(string)
		if !slices.Contains(allowed, key) {
			return nil, fmt.Errorf("unknown %s field %q", context, key)
		}
		if _, exists := fields[key]; exists {
			return nil, fmt.Errorf("duplicate field %q", key)
		}
		var value json.RawMessage
		if err := decoder.Decode(&value); err != nil {
			return nil, err
		}
		fields[key] = value
	}
	if _, err := decoder.Token(); err != nil {
		return nil, err
	}
	var extra json.RawMessage
	if err := decoder.Decode(&extra); err != io.EOF {
		return nil, fmt.Errorf("unexpected data after JSON object")
	}
	return fields, nil
}
