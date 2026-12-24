package lang

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"unicode/utf8"
)

// The hand-written agent surfaces (#428). AGENTS.md loads into every agent
// session, so it holds rules and links, not contracts; llms.txt holds the
// whole inventory but in lines a reader and a search tool can use.
const (
	agentGuideMaxBytes = 20_000
	agentLineMaxChars  = 600
)

var agentGuidePath = filepath.Join("..", "..", "AGENTS.md")

func readAgentFile(t *testing.T, path string) string {
	t.Helper()
	source, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(source)
}

func TestAgentGuideStaysSmall(t *testing.T) {
	guide := readAgentFile(t, agentGuidePath)
	const where = "put the detail on the page for that area (site/src/content/docs/, docs/, CONTRIBUTING.md) and keep a short rule and a link here"
	if len(guide) >= agentGuideMaxBytes {
		t.Errorf("AGENTS.md is %d bytes, the limit is under %d: %s", len(guide), agentGuideMaxBytes, where)
	}
	for i, line := range strings.Split(guide, "\n") {
		if n := utf8.RuneCountInString(line); n > agentLineMaxChars {
			t.Errorf("AGENTS.md:%d is %d characters, the limit is %d: %s", i+1, n, agentLineMaxChars, where)
		}
	}
}

// The generated error-codes list is exempt: its lines come from catalog.md.
func TestLLMSHandWrittenLinesStayShort(t *testing.T) {
	generated := false
	for i, line := range strings.Split(readAgentFile(t, llmsFilePath), "\n") {
		switch line {
		case LLMSCodesFenceBegin:
			generated = true
		case LLMSCodesFenceEnd:
			generated = false
		}
		if n := utf8.RuneCountInString(line); !generated && n > agentLineMaxChars {
			t.Errorf("site/llms.txt:%d is %d characters, the limit is %d: split it into a headed section with one short bullet per fact", i+1, n, agentLineMaxChars)
		}
	}
}

func TestAgentGuideLinksExist(t *testing.T) {
	links := regexp.MustCompile(`\]\(([^)\s]+)\)`).FindAllStringSubmatch(readAgentFile(t, agentGuidePath), -1)
	if len(links) == 0 {
		t.Fatal("AGENTS.md has no links to the pages that hold the contracts")
	}
	for _, link := range links {
		target, _, _ := strings.Cut(link[1], "#")
		if target == "" || strings.Contains(target, "://") {
			continue
		}
		if _, err := os.Stat(filepath.Join("..", "..", filepath.FromSlash(target))); err != nil {
			t.Errorf("AGENTS.md links to %q, which does not exist", link[1])
		}
	}
}

// Every Zhex example in the guide passes the checker, so an agent can copy it.
func TestAgentGuideExamplesCheck(t *testing.T) {
	blocks := regexp.MustCompile("(?s)```zhex\n(.*?)```").FindAllStringSubmatch(readAgentFile(t, agentGuidePath), -1)
	if len(blocks) == 0 {
		t.Fatal("AGENTS.md has no Zhex examples")
	}
	for i, block := range blocks {
		if _, err := Compile("agents.zhex", block[1]); err != nil {
			t.Errorf("AGENTS.md Zhex example %d does not check: %v", i+1, err)
		}
	}
}
