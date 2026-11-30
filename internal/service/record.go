package service

import (
	"fmt"
	"slices"
	"strings"

	"github.com/blox-eng/matchblox/internal/said"
)

type recordSection struct{ name, text string }

// formSections splits a Form 2 record at its `## ` lines outside ``` fences.
// head is the text between the title and the first section. ok is false
// when the first non-empty line after the title is not the Form: 2 line.
func formSections(data string) (head string, sections []recordSection, ok bool) {
	body, found := strings.CutPrefix(data, recordTitle)
	if !found || !strings.HasPrefix(strings.TrimLeft(body, "\n"), formLine+"\n") {
		return "", nil, false
	}
	var cur []string
	flush := func() {
		text := strings.TrimSpace(strings.Join(cur, "\n"))
		if sections == nil {
			head = text
		} else {
			sections[len(sections)-1].text = text
		}
		cur = nil
	}
	fenced := false
	for _, l := range strings.Split(body, "\n") {
		if strings.HasPrefix(strings.TrimLeft(l, " "), "```") {
			fenced = !fenced
		}
		if name, found := strings.CutPrefix(l, "## "); found && !fenced {
			flush()
			sections = append(sections, recordSection{name: name})
			continue
		}
		cur = append(cur, l)
	}
	flush()
	return head, sections, true
}

// checkRecord names the first thing a Form 2 record lacks: a section, then
// an extra one, then room under the word limit. A record of another form
// gives "".
func checkRecord(text string) (flag, fix string) {
	head, sections, ok := formSections(text)
	if !ok {
		return "", ""
	}
	has := func(name string) bool {
		return slices.ContainsFunc(sections, func(x recordSection) bool { return x.name == name })
	}
	for _, name := range recordSections {
		if !has(name) {
			return "record: no " + name, "Add the section `## " + name + "`."
		}
	}
	for _, x := range sections {
		if !slices.Contains(recordSections, x.name) {
			return "record: extra section " + said.Clean(x.name), "Move it under one of the eight sections."
		}
	}
	lines := strings.Split(head, "\n")
	if i := slices.IndexFunc(lines, func(l string) bool { return strings.HasPrefix(l, "Workspace: ") }); i >= 0 {
		lines = lines[i+1:]
	} else {
		lines = lines[1:]
	}
	n := len(strings.Fields(strings.Join(lines, "\n")))
	for _, x := range sections {
		if x.name != "Request" {
			n += len(strings.Fields(x.text))
		}
	}
	if n > recordWordLimit {
		return fmt.Sprintf("record: %d/%d words", n, recordWordLimit), fmt.Sprintf("Merge or remove facts until it is under %d words. Request does not count.", recordWordLimit)
	}
	return "", ""
}

// recordSeen is a session's task record as checked at its last rest, and
// whether its agent heard the fix, or holds it in a delivery.
type recordSeen struct {
	sum        [32]byte
	flag, fix  string
	told, held bool
}
