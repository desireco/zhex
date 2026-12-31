package laws

import (
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"zhex/internal/lang"
	"zhex/internal/pkgmod"
)

// Run executes the Zhex Laws CLI with the given arguments.
func Run(args []string, output, diagnostics io.Writer) error {
	flags := flag.NewFlagSet("laws", flag.ContinueOnError)
	flags.SetOutput(diagnostics)
	var selected lang.Law
	flags.StringVar(&selected.Word, "word", "", "target Zhex word")
	flags.StringVar(&selected.Requires, "requires", "", "precondition word")
	flags.StringVar(&selected.Expects, "expects", "", "postcondition word")
	proof := flags.String("proof", "", "check this Lean proof (omit to export source)")
	library := flags.String("library", "", "directory containing Laws.lean and lean-toolchain (defaults to embedded)")
	project := flags.String("project", "", "check all laws in this JSON manifest")
	keepArtifacts := flags.Bool("keep-artifacts", false, "preserve temporary Lean build directories")
	report := flags.String("report", "text", "output format: text or json")
	flags.Usage = func() {
		fmt.Fprintln(diagnostics, "usage: zhex laws -word <target> -requires <word> -expects <word> [-proof <file.lean>] [-library <dir>] [-keep-artifacts] [-report=text|json] <law.zhex>")
		fmt.Fprintln(diagnostics, "       zhex laws -project <laws.json> [-library <dir>] [-keep-artifacts] [-report=text|json]")
		fmt.Fprintln(diagnostics, "       zhex laws [-library <dir>] [-keep-artifacts] [-report=text|json]  (uses ./laws.json if present)")
		flags.PrintDefaults()
	}
	if err := flags.Parse(args); err != nil {
		return err
	}
	if *report != "text" && *report != "json" {
		return fmt.Errorf("laws: -report must be text or json, got %q", *report)
	}
	opts := VerifyOptions{KeepArtifacts: *keepArtifacts, Report: *report}
	var projectMode, singleLawFlags bool
	flags.Visit(func(f *flag.Flag) {
		switch f.Name {
		case "project":
			projectMode = true
		case "word", "requires", "expects", "proof":
			singleLawFlags = true
		}
	})
	if projectMode {
		if singleLawFlags || flags.NArg() != 0 {
			return fmt.Errorf("laws: -project cannot be combined with a source argument or single-law flags")
		}
		if *project == "" {
			return fmt.Errorf("laws: -project requires a manifest path")
		}
		return RunProject(*project, *library, opts, output, diagnostics)
	}
	if !singleLawFlags && flags.NArg() == 0 {
		if info, err := os.Stat("laws.json"); err == nil && info.Mode().IsRegular() {
			return RunProject("laws.json", *library, opts, output, diagnostics)
		}
	}
	if flags.NArg() != 1 || selected.Word == "" || selected.Requires == "" || selected.Expects == "" {
		flags.Usage()
		return fmt.Errorf("laws: a source file and all three word names are required")
	}
	_, err := RunLaw(flags.Arg(0), selected, *library, *proof, opts, output, diagnostics)
	return err
}

// RunLaw exports a single law to Lean and optionally verifies it against proof.
func RunLaw(path string, selected lang.Law, library, proof string, opts VerifyOptions, output, diagnostics io.Writer) (LawReport, error) {
	p, err := compileLaw(path)
	if err != nil {
		return LawReport{Target: selected.Word, Status: "failed", Error: err.Error()}, err
	}
	lean, err := p.ExportLeanLaw(selected)
	if err != nil {
		return LawReport{Target: selected.Word, Status: "failed", Error: err.Error()}, err
	}
	return runExportedLaw(lean, selected.Word, library, proof, opts, output, diagnostics)
}

func runExportedLaw(lean, target, library, proof string, opts VerifyOptions, output, diagnostics io.Writer) (LawReport, error) {
	if proof != "" {
		return VerifyLaw(library, proof, lean, target, opts, output, diagnostics)
	}
	_, err := io.WriteString(output, lean)
	return LawReport{Target: target, Status: "exported"}, err
}

// compileLaw checks a law source file, resolving sibling, subfolder, and
// zhex.mod package imports relative to it.
func compileLaw(path string) (*lang.Program, error) {
	source, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return lang.CompileModules(path, string(source), pkgmod.Resolver(filepath.Dir(path)))
}
