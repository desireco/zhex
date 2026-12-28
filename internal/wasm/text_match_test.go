package wasm

import (
	"bufio"
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"zhex/internal/lang"
)

type textMatchFixture struct {
	Name   string `json:"name"`
	Source string `json:"source"`
	Stdout string `json:"stdout"`
}

func TestWasmTextMatchCases(t *testing.T) {
	t.Parallel()
	requireTool(t, "wasm-tools")
	for _, tool := range []string{"node", "wasmtime"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skip(tool + " is not installed; skipping")
		}
	}
	data, err := os.ReadFile("../lang/testdata/text-match-cases.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	scanner := bufio.NewScanner(bytes.NewReader(data))
	for scanner.Scan() {
		var c textMatchFixture
		if err := json.Unmarshal(scanner.Bytes(), &c); err != nil {
			t.Fatal(err)
		}
		t.Run(c.Name, func(t *testing.T) {
			for _, skin := range []lang.WatSkin{lang.WatSkinBrowser, lang.WatSkinWASI} {
				outPath := filepath.Join(t.TempDir(), c.Name+".wasm")
				if err := Compile(c.Name+".zhex", c.Source, outPath, nil, skin); err != nil {
					t.Fatal(err)
				}
				if skin == lang.WatSkinBrowser {
					out, stderr, code := runNode(t, outPath)
					if code != 0 || stderr != "" || out != c.Stdout {
						t.Fatalf("browser code=%d stderr=%q stdout=%q want %q", code, stderr, out, c.Stdout)
					}
				} else {
					out, stderr, code := runWasmtime(t, outPath, ".", "", nil)
					if code != 0 || stderr != "" || out != c.Stdout {
						t.Fatalf("wasi code=%d stderr=%q stdout=%q want %q", code, stderr, out, c.Stdout)
					}
				}
			}
		})
	}
	if err := scanner.Err(); err != nil {
		t.Fatal(err)
	}
}
