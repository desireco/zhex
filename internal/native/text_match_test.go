package native

import (
	"bufio"
	"bytes"
	"encoding/json"
	"os"
	"testing"
)

type textMatchFixture struct {
	Name   string `json:"name"`
	Source string `json:"source"`
	Stdout string `json:"stdout"`
}

func TestNativeTextMatchCases(t *testing.T) {
	t.Parallel()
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
		t.Run(c.Name, func(t *testing.T) { diffCase(t, c.Name, c.Source, "") })
	}
	if err := scanner.Err(); err != nil {
		t.Fatal(err)
	}
}
