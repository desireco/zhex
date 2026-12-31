package main

import (
	"fmt"
	"os"
	"strings"
	"unicode"
)

type Roadmap struct {
	Intro    string
	Sections []RoadmapSection
	// DoneGroups renders the Done section for the changelog page: the
	// grouping is mechanical, derived from each bullet's leading prefix.
	DoneGroups []RoadmapGroup
}

// RoadmapItem is one bullet split for scanning: Lead is the leading "Name"
// before the bullet's first ": " (the rule groupDone groups by) and Text is
// the remainder, or the whole bullet when no usable colon exists. Lead and
// Text always recompose to the original words. Facts hold the item's indented
// sub-bullets — one fact per line, rendered under the lead.
type RoadmapItem struct {
	Lead, Text string
	Facts      []string `json:"facts,omitempty"`
}

type RoadmapSection struct {
	Title, Summary string
	Items          []RoadmapItem
}

// RoadmapGroup is one changelog group: every Done bullet whose leading
// "Name:" prefix shares the name, in first-appearance order, with the
// section's own items untouched underneath.
type RoadmapGroup struct {
	Name, Anchor string
	Count        int
	Items        []RoadmapItem
}

// leadPrefix applies the shared lead rule: the prefix before a bullet's first
// ": " titles the row or group only when non-empty and at most 40 bytes, so a
// long sentence never becomes a heading.
func leadPrefix(item string) (string, bool) {
	prefix, _, found := strings.Cut(item, ": ")
	return prefix, found && prefix != "" && len(prefix) <= 40
}

// splitLead cuts a bullet at its first ": " into a scannable lead plus the
// remainder; bullets without a usable colon keep their full text.
func splitLead(item string) RoadmapItem {
	if lead, ok := leadPrefix(item); ok {
		return RoadmapItem{Lead: lead, Text: strings.TrimPrefix(item, lead+": ")}
	}
	return RoadmapItem{Text: item}
}

// The roadmap uses plain paragraphs, level-two headings, single-line bullets,
// and indented sub-bullets (two or more spaces, then "- ") that attach one
// fact each to the bullet above them. Keep this small format explicit rather
// than silently dropping Markdown syntax.
func loadRoadmap(source []byte) (Roadmap, error) {
	var roadmap Roadmap
	lines := strings.Split(strings.TrimSpace(string(source)), "\n")
	if len(lines) == 0 || strings.TrimSpace(lines[0]) != "# Zhex roadmap" {
		return roadmap, fmt.Errorf("ROADMAP.md must start with # Zhex roadmap")
	}
	for _, raw := range lines[1:] {
		line := strings.TrimSpace(raw)
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "## ") {
			roadmap.Sections = append(roadmap.Sections, RoadmapSection{Title: strings.TrimPrefix(line, "## ")})
			continue
		}
		if strings.HasPrefix(line, "#") || (strings.ContainsAny(line, "`*_[]<>") && !strings.HasPrefix(line, "- ")) {
			return roadmap, fmt.Errorf("unsupported roadmap markup: %s", line)
		}
		if len(roadmap.Sections) == 0 {
			if strings.HasPrefix(line, "- ") {
				return roadmap, fmt.Errorf("roadmap bullet outside a section: %s", line)
			}
			roadmap.Intro = strings.TrimSpace(roadmap.Intro + " " + line)
			continue
		}
		section := &roadmap.Sections[len(roadmap.Sections)-1]
		if strings.HasPrefix(raw, "  ") && strings.HasPrefix(line, "- ") {
			if len(section.Items) == 0 {
				return roadmap, fmt.Errorf("roadmap sub-bullet without a bullet above it: %s", line)
			}
			last := &section.Items[len(section.Items)-1]
			last.Facts = append(last.Facts, strings.TrimPrefix(line, "- "))
			continue
		}
		if strings.HasPrefix(line, "- ") {
			section.Items = append(section.Items, splitLead(strings.TrimPrefix(line, "- ")))
		} else if len(section.Items) == 0 {
			section.Summary = strings.TrimSpace(section.Summary + " " + line)
		} else {
			return roadmap, fmt.Errorf("roadmap bullets must each occupy one line: %s", line)
		}
	}
	for i, title := range []string{"Done", "Next", "Future"} {
		if len(roadmap.Sections) != 3 || roadmap.Sections[i].Title != title || len(roadmap.Sections[i].Items) == 0 {
			return roadmap, fmt.Errorf("ROADMAP.md needs Done, Next, and Future sections with bullets")
		}
	}
	roadmap.DoneGroups = groupDone(roadmap.Sections[0].Items)
	return roadmap, nil
}

// groupDone derives the changelog grouping from data, not curation: a
// bullet's lead names its group, groups keep first-appearance order, and
// lead-less bullets fall under "More".
func groupDone(items []RoadmapItem) []RoadmapGroup {
	index := map[string]int{}
	var groups []RoadmapGroup
	for _, item := range items {
		name := "More"
		if item.Lead != "" {
			name = item.Lead
		}
		i, ok := index[name]
		if !ok {
			i = len(groups)
			index[name] = i
			groups = append(groups, RoadmapGroup{Name: name, Anchor: anchorSlug(name)})
		}
		groups[i].Items = append(groups[i].Items, item)
		groups[i].Count = len(groups[i].Items)
	}
	return groups
}

// anchorSlug turns a group name into the changelog page's stable anchor id.
func anchorSlug(name string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(name) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		} else if b.Len() > 0 && !strings.HasSuffix(b.String(), "-") {
			b.WriteRune('-')
		}
	}
	return "done-" + strings.Trim(b.String(), "-")
}

func readRoadmap(path string) (Roadmap, error) {
	source, err := os.ReadFile(path)
	if err != nil {
		return Roadmap{}, err
	}
	return loadRoadmap(source)
}
