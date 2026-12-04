// laws exports or checks a single Zhex law, or checks a project of laws.
package main

import (
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"zhex/internal/lang"
)

func main() {
	if err := run(os.Args[1:], os.Stdout, os.Stderr); err != nil {
		if err == flag.ErrHelp {
			return
		}
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(args []string, output, diagnostics io.Writer) error {
	flags := flag.NewFlagSet("laws", flag.ContinueOnError)
	flags.SetOutput(diagnostics)
	var selected lang.Law
	flags.StringVar(&selected.Word, "word", "", "target Zhex word")
	flags.StringVar(&selected.Requires, "requires", "", "precondition word")
	flags.StringVar(&selected.Expects, "expects", "", "postcondition word")
	proof := flags.String("proof", "", "check this Lean proof (omit to export source)")
	library := flags.String("library", "laws", "directory containing Laws.lean and lean-toolchain")
	project := flags.String("project", "", "check all laws in this JSON manifest")
	keepArtifacts := flags.Bool("keep-artifacts", false, "preserve temporary Lean build directories")
	report := flags.String("report", "text", "output format: text or json")
	flags.Usage = func() {
		fmt.Fprintln(diagnostics, "usage: laws -word <target> -requires <word> -expects <word> [-proof <file.lean>] [-keep-artifacts] [-report=text|json] <law.zhex>")
		fmt.Fprintln(diagnostics, "       laws -project <laws.json> [-library <dir>] [-keep-artifacts] [-report=text|json]")
		flags.PrintDefaults()
	}
	if err := flags.Parse(args); err != nil {
		return err
	}
	if *report != "text" && *report != "json" {
		return fmt.Errorf("laws: -report must be text or json, got %q", *report)
	}
	opts := verifyOptions{keepArtifacts: *keepArtifacts, report: *report}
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
		return runProject(*project, *library, opts, output, diagnostics)
	}
	if flags.NArg() != 1 || selected.Word == "" || selected.Requires == "" || selected.Expects == "" {
		flags.Usage()
		return fmt.Errorf("laws: a source file and all three word names are required")
	}
	_, err := runLaw(flags.Arg(0), selected, *library, *proof, opts, output, diagnostics)
	return err
}

func runLaw(path string, selected lang.Law, library, proof string, opts verifyOptions, output, diagnostics io.Writer) (lawReport, error) {
	source, err := os.ReadFile(path)
	if err != nil {
		return lawReport{Target: selected.Word, Status: "failed", Error: err.Error()}, err
	}
	p, err := lang.CompileModules(path, string(source), func(name string) (lang.ModuleSource, bool) {
		modulePath := filepath.Join(filepath.Dir(path), name+".zhex")
		data, err := os.ReadFile(modulePath)
		return lang.ModuleSource{Path: modulePath, Source: string(data)}, err == nil
	})
	if err != nil {
		return lawReport{Target: selected.Word, Status: "failed", Error: err.Error()}, err
	}
	lean, err := p.ExportLeanLaw(selected)
	if err != nil {
		return lawReport{Target: selected.Word, Status: "failed", Error: err.Error()}, err
	}
	if proof != "" {
		return verifyLaw(library, proof, lean, selected.Word, opts, output, diagnostics)
	}
	_, err = io.WriteString(output, lean)
	return lawReport{Target: selected.Word, Status: "exported"}, err
}
