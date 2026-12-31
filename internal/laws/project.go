package laws

import (
	"bytes"
	"context"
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

// ProjectLaw describes one entry in a laws.json manifest. Expect is "" for
// the default, or "holds"/"rejected" as validated by ReadProject. Example is
// the optional input object a held law is replayed on.
type ProjectLaw struct {
	Name, Source, Proof string
	Expect              string
	Example             json.RawMessage
	Selected            lang.Law
}

// ProjectReport summarizes verification across a laws.json manifest. Verified
// and Rejected count laws that reached those verdicts, Failed counts laws the
// tool could not run to a verdict, and Mismatched counts laws whose outcome
// differed from their expectation.
type ProjectReport struct {
	Laws       []LawReport `json:"laws"`
	Verified   int         `json:"verified"`
	Rejected   int         `json:"rejected,omitempty"`
	Failed     int         `json:"failed"`
	Mismatched int         `json:"mismatched,omitempty"`
}

// RunProject checks every law listed in a laws.json manifest against its
// expectation: a proof that should hold must hold, and one marked "rejected"
// must be rejected. Green means the whole suite still replays.
func RunProject(path, library string, opts VerifyOptions, output, diagnostics io.Writer) error {
	laws, err := ReadProject(path)
	if err != nil {
		return fmt.Errorf("laws: project %q: %w", path, err)
	}
	// Every example is checked against its law's parameter types before any
	// law runs: a malformed one is a manifest error.
	witnesses, err := readWitnesses(laws)
	if err != nil {
		return fmt.Errorf("laws: project %q: %w", path, err)
	}
	var failures []error
	summary := ProjectReport{Laws: make([]LawReport, 0, len(laws))}
	innerOpts := opts
	innerOpts.Report = "text"
	for _, law := range laws {
		fmt.Fprintf(diagnostics, "Checking law %q\n", law.Name)
		var result bytes.Buffer
		witness := witnesses[law.Name]
		var rep LawReport
		var err error
		if failure := witness.replay(law); failure != nil {
			// The law is already wrong for this input, so its proof is not run.
			rep = LawReport{Target: law.Selected.Word, Status: "failed", Example: "failed", Error: failure.Error()}
			err = failure
			if opts.Report != "json" {
				fmt.Fprintf(output, "FAIL %s: %v\n", law.Name, failure)
			}
		} else if witness.prepareErr != nil {
			rep = LawReport{Target: law.Selected.Word, Status: "failed", Error: witness.prepareErr.Error()}
			err = witness.prepareErr
		} else if witness.model != "" {
			rep, err = runExportedLaw(witness.model, law.Selected.Word, library, law.Proof, innerOpts, &result, diagnostics)
			if witness.example != nil {
				rep.Example = "passed"
			}
		} else {
			rep, err = RunLaw(law.Source, law.Selected, library, law.Proof, innerOpts, &result, diagnostics)
			if witness.example != nil {
				rep.Example = "passed"
			}
		}
		if witness.unwitnessed {
			rep.Note = fmt.Sprintf(`law %q has no "example", so nothing shows that %q is ever true`, law.Name, law.Selected.Requires)
		}
		rep.Name = law.Name
		rep.Expect = law.Expect
		if rep.Expect == "" {
			rep.Expect = "holds"
		}
		rep.Mismatch = !metExpectation(rep.Status, rep.Expect)
		if rep.Mismatch {
			summary.Mismatched++
		}
		switch rep.Status {
		case "verified":
			summary.Verified++
		case "rejected":
			summary.Rejected++
			if !rep.Mismatch {
				err = nil // the manifest asked for this rejection; the reason stays in the report
			}
		}
		summary.Laws = append(summary.Laws, rep)
		if opts.Report != "json" {
			if rep.Mismatch && (rep.Status == "verified" || rep.Status == "rejected") {
				fmt.Fprintf(output, "FAIL %s: expected %s, got %s\n", law.Name, rep.Expect, outcomeWord(rep.Status))
			}
			if result.Len() > 0 {
				if _, err := fmt.Fprintf(output, "Law %q: %s", law.Name, result.String()); err != nil {
					return err
				}
			} else if !rep.Mismatch && rep.Status == "rejected" {
				if _, err := fmt.Fprintf(output, "Law %q: rejected as expected\n", law.Name); err != nil {
					return err
				}
			}
			if rep.Note != "" {
				if _, err := fmt.Fprintf(output, "note: %s\n", rep.Note); err != nil {
					return err
				}
			}
		}
		if err != nil {
			if rep.Status != "rejected" {
				summary.Failed++
				failures = append(failures, fmt.Errorf("law %q: %w", law.Name, err))
				continue
			}
			// A rejected proof is a verdict, not a tool failure: when the
			// expectation did not ask for it, the mismatch names the gap, and
			// the checker's reason stays in the diagnostics.
			err = nil
		}
		if rep.Mismatch {
			failures = append(failures, fmt.Errorf("law %q: expected %s, got %s", law.Name, rep.Expect, outcomeWord(rep.Status)))
		}
	}
	if opts.Report == "json" {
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
		fmt.Fprintf(output, "%d of %d project laws not as expected:\n", summary.Mismatched, len(laws))
		for _, rep := range summary.Laws {
			if rep.Mismatch {
				fmt.Fprintf(output, "  %s\n", rep.Name)
			}
		}
		return errors.Join(failures...)
	}
	if summary.Rejected > 0 {
		_, err = fmt.Fprintf(output, "%d of %d project laws as expected\n", len(laws), len(laws))
		return err
	}
	if len(laws) == 1 {
		_, err = fmt.Fprintln(output, "Verified 1 project law")
		return err
	}
	_, err = fmt.Fprintf(output, "Verified %d project laws\n", len(laws))
	return err
}

// witness holds the compiled/exported law and what a manifest entry can show
// about its precondition before the proof runs.
type witness struct {
	program     *lang.Program
	model       string
	prepareErr  error
	example     *lang.LawExample
	unwitnessed bool // a held law with a precondition and no example
}

// readWitnesses compiles each unique law source once, exports each law once,
// and decodes every example. A law whose source does not check or export
// saves its error for RunProject to report (keeping going through the suite);
// only a law that exports is ever replayed, so a replay has no host effects.
func readWitnesses(laws []ProjectLaw) (map[string]witness, error) {
	witnesses := make(map[string]witness, len(laws))
	type compiled struct {
		program *lang.Program
		err     error
	}
	programs := make(map[string]compiled, len(laws))
	for _, law := range laws {
		if law.Expect == "rejected" {
			continue
		}
		entry, ok := programs[law.Source]
		if !ok {
			p, err := compileLaw(law.Source)
			entry = compiled{program: p, err: err}
			programs[law.Source] = entry
		}
		if entry.err != nil {
			witnesses[law.Name] = witness{prepareErr: entry.err}
			continue
		}
		model, err := entry.program.ExportLeanLaw(law.Selected)
		if err != nil {
			witnesses[law.Name] = witness{prepareErr: err}
			continue
		}
		if law.Example == nil {
			witnesses[law.Name] = witness{
				program:     entry.program,
				model:       model,
				unwitnessed: entry.program.LawRestrictsInput(law.Selected),
			}
			continue
		}
		example, err := entry.program.DecodeLawExample(law.Selected, law.Example)
		if err != nil {
			return nil, fmt.Errorf("law %q: example: %w", law.Name, err)
		}
		witnesses[law.Name] = witness{program: entry.program, model: model, example: example}
	}
	return witnesses, nil
}

// replay runs the example, if any, within the time one Lean run may take.
func (w witness) replay(law ProjectLaw) (failure error) {
	if w.example == nil {
		return nil
	}
	var input bytes.Buffer
	if err := json.Compact(&input, law.Example); err != nil {
		return err
	}
	defer func() {
		if crash := recover(); crash != nil {
			failure = fmt.Errorf("example %s: interpreter crashed: %v", &input, crash)
		}
	}()
	ctx, cancel := context.WithTimeout(context.Background(), leanTimeout)
	defer cancel()
	if err := w.program.ReplayLawExample(ctx, w.example); err != nil {
		return fmt.Errorf("example %s: %w", &input, err)
	}
	return nil
}

// outcomeWord names a verdict the way the manifest's expectation does.
func outcomeWord(status string) string {
	if status == "verified" {
		return "holds"
	}
	if status == "rejected" {
		return "rejected"
	}
	return "failed"
}

// ReadProject parses and validates a laws.json manifest.
func ReadProject(path string) ([]ProjectLaw, error) {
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
	laws := make([]ProjectLaw, 0, len(entries))
	names := make(map[string]struct{}, len(entries))
	directory := filepath.Dir(path)
	for i, entry := range entries {
		law, err := readProjectLaw(entry, directory)
		if err != nil {
			return nil, fmt.Errorf("law %d: %w", i+1, err)
		}
		if _, exists := names[law.Name]; exists {
			return nil, fmt.Errorf("law %d: duplicate law name %q", i+1, law.Name)
		}
		names[law.Name] = struct{}{}
		laws = append(laws, law)
	}
	return laws, nil
}

func readProjectLaw(data []byte, directory string) (ProjectLaw, error) {
	var law ProjectLaw
	object, err := manifestObject(data, "law", "name", "source", "word", "requires", "expects", "proof", "expect", "example")
	if err != nil {
		return law, err
	}
	fields := []struct {
		name  string
		value *string
	}{
		{"name", &law.Name},
		{"source", &law.Source},
		{"word", &law.Selected.Word},
		{"requires", &law.Selected.Requires},
		{"expects", &law.Selected.Expects},
		{"proof", &law.Proof},
	}
	for _, field := range fields {
		if err := json.Unmarshal(object[field.name], field.value); err != nil || strings.TrimSpace(*field.value) == "" {
			return law, fmt.Errorf("field %q must be a non-empty string", field.name)
		}
	}
	if raw, ok := object["expect"]; ok {
		var expect string
		trimmed := ""
		if err := json.Unmarshal(raw, &expect); err == nil {
			trimmed = strings.TrimSpace(expect)
		}
		if trimmed != "holds" && trimmed != "rejected" {
			return law, fmt.Errorf(`field "expect" must be "holds" or "rejected"`)
		}
		law.Expect = trimmed
	}
	if raw, ok := object["example"]; ok {
		if !bytes.HasPrefix(bytes.TrimSpace(raw), []byte("{")) {
			return law, fmt.Errorf(`field "example" must be an object of parameter names and values`)
		}
		if law.Expect == "rejected" {
			return law, fmt.Errorf(`field "example" is only allowed on a law with expect "holds"`)
		}
		law.Example = raw
	}
	if strings.TrimSpace(law.Name) != law.Name || strings.ContainsFunc(law.Name, unicode.IsControl) {
		return law, fmt.Errorf("law name %q must have no surrounding space or control characters", law.Name)
	}
	law.Source, err = projectFile(directory, law.Source, ".zhex")
	if err != nil {
		return law, fmt.Errorf("source for %q: %w", law.Name, err)
	}
	law.Proof, err = projectFile(directory, law.Proof, ".lean")
	if err != nil {
		return law, fmt.Errorf("proof for %q: %w", law.Name, err)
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
