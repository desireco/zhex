package lang

import (
	"bufio"
	"bytes"
	"encoding/json"
	"os"
	"strings"
	"testing"
)

type textMatchCase struct {
	Name   string `json:"name"`
	Source string `json:"source"`
	Stdout string `json:"stdout"`
}

func textMatchCases(t *testing.T) []textMatchCase {
	t.Helper()
	data, err := os.ReadFile("testdata/text-match-cases.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	var cases []textMatchCase
	scanner := bufio.NewScanner(bytes.NewReader(data))
	for scanner.Scan() {
		var c textMatchCase
		if err := json.Unmarshal(scanner.Bytes(), &c); err != nil {
			t.Fatal(err)
		}
		cases = append(cases, c)
	}
	if err := scanner.Err(); err != nil {
		t.Fatal(err)
	}
	return cases
}

func TestTextMatchCases(t *testing.T) {
	for _, tc := range textMatchCases(t) {
		t.Run(tc.Name, func(t *testing.T) {
			var out bytes.Buffer
			if err := Run(tc.Name+".zhex", tc.Source, strings.NewReader(""), &out); err != nil {
				t.Fatal(err)
			}
			if out.String() != tc.Stdout {
				t.Fatalf("stdout %q, want %q", out.String(), tc.Stdout)
			}
		})
	}
}

func TestTextMatchDiagnostics(t *testing.T) {
	cases := []struct{ name, source, code, message string }{
		{"non-string", "match [1]\n    case _\n        pass\n", string(CodeArgumentType), "match requires a choice, String, Int, or Bool value"},
		{"missing-default", "match \"x\"\n    case \"x\"\n        pass\n", string(CodeArgumentType), "match on String must have a default case"},
		{"duplicate", "match \"x\"\n    case \"Ada\"\n        pass\n    case \"Ada\"\n        pass\n    case _\n        pass\n", string(CodeDuplicateName), "duplicate case \"Ada\""},
		{"name-arm", "match \"x\"\n    case Ada\n        pass\n    case _\n        pass\n", string(CodeArgumentType), "case Ada is not a String literal"},
		{"choice-literal", "type Status = choice\n    Ready\nmatch Status.Ready\n    case \"Ada\"\n        pass\n    case _\n        pass\n", string(CodeArgumentType), "case \"Ada\" is not a variant of Status"},
		{"default-middle", "match \"x\"\n    case _\n        pass\n    case \"x\"\n        pass\n", string(CodeArgumentType), "default case must be last and reachable"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := Run("bad.zhex", tc.source, strings.NewReader(""), &bytes.Buffer{})
			if err == nil || !strings.Contains(err.Error(), tc.code) || !strings.Contains(err.Error(), tc.message) {
				t.Fatalf("error %v, want %s %q", err, tc.code, tc.message)
			}
		})
	}
	err := Run("bad.zhex", "match \"x\"\n    case Ada\n        pass\n    case _\n        pass\n", strings.NewReader(""), &bytes.Buffer{})
	if err == nil || !strings.Contains(err.Error(), `hint: write the text in double quotes: case "Ada"`) {
		t.Fatalf("name arm hint error %v", err)
	}
}

func TestTextMatchRepl(t *testing.T) {
	var out bytes.Buffer
	s := NewSession(strings.NewReader(""), &out, nil, nil)
	echo, err := s.Enter("match \"Ada\"\n    case \"Ada\"\n        \"yes\"\n    case _\n        \"no\"")
	if err != nil {
		t.Fatal(err)
	}
	if echo != "yes" {
		t.Fatalf("echo %q", echo)
	}
}
