package main

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"zhex/internal/lang"
	"zhex/internal/zhexrt"
)

// errorDoc is one catalog entry in `zhex errors --json` output.
type errorDoc struct {
	Code string `json:"code"`
	Text string `json:"text"`
	URL  string `json:"url"`
}

// errorsCmd implements `zhex errors [code] [--json]`: the repair guide
// shipped inside the binary. It renders no content of its own — the
// entries come from the same go:embed catalog the diagnostics raise
// codes from, so the guide cannot drift from the tool. An unknown code
// exits 1 suggesting the closest catalog code; malformed invocations
// are usage errors.
func errorsCmd(args []string, output, diagnostics io.Writer) int {
	code, asJSON := "", false
	for _, arg := range args {
		switch {
		case arg == "--json":
			asJSON = true
		case strings.HasPrefix(arg, "-"):
			fmt.Fprintln(diagnostics, usage)
			return 2
		case code == "":
			code = arg
		default:
			fmt.Fprintln(diagnostics, usage)
			return 2
		}
	}
	entries := lang.CatalogEntries()
	if asJSON {
		if code != "" {
			fmt.Fprintln(diagnostics, usage)
			return 2
		}
		docs := make([]errorDoc, len(entries))
		for i, entry := range entries {
			docs[i] = errorDoc{Code: entry.Code, Text: entry.Text, URL: lang.Code(entry.Code).DocsURL()}
		}
		out, err := json.Marshal(docs)
		if err != nil {
			fmt.Fprintln(diagnostics, err)
			return 1
		}
		fmt.Fprintln(output, string(out))
		return 0
	}
	if code == "" {
		fmt.Fprintf(output, "%d diagnostic codes — full entry: zhex errors <code> — %s\n", len(entries), zhexrt.DocsBaseURL)
		for _, entry := range entries {
			fmt.Fprintf(output, "%s  %s\n", entry.Code, entry.FirstSentence())
		}
		return 0
	}
	for _, entry := range entries {
		if entry.Code != code {
			continue
		}
		fmt.Fprintln(output, entry.Code)
		fmt.Fprintln(output, entry.Text)
		fmt.Fprintln(output, "learn: "+lang.Code(entry.Code).DocsURL())
		return 0
	}
	fmt.Fprintf(diagnostics, "unknown code %q\n", code)
	if hint := lang.CodeHint(code); hint != "" {
		fmt.Fprintln(diagnostics, "hint: "+hint)
	}
	return 1
}
