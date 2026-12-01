// Package review holds the change an agent made, as the owner reads it before a push.
package review

import (
	"bytes"
	"strings"

	"github.com/bluekeyes/go-gitdiff/gitdiff"
)

// Review is one branch's change against its base, ready to read.
type Review struct {
	Session  string   `json:"session"`
	Repo     string   `json:"repo"`
	Branch   string   `json:"branch"`
	Base     string   `json:"base"`
	Head     string   `json:"head"`
	Upstream string   `json:"upstream"`
	Note     string   `json:"note"`
	Commits  []Commit `json:"commits"`
	Files    []File   `json:"files"`
}

// Commit is one commit on the reviewed branch.
type Commit struct {
	Hash    string `json:"hash"`
	Subject string `json:"subject"`
}

// File is one file's change. Status is "added", "deleted", "renamed", "copied" or "modified".
type File struct {
	Old      string `json:"old"`
	New      string `json:"new"`
	Status   string `json:"status"`
	Binary   bool   `json:"binary"`
	TooLarge bool   `json:"tooLarge"`
	OldMode  uint32 `json:"oldMode"`
	NewMode  uint32 `json:"newMode"`
	Added    int    `json:"added"`
	Removed  int    `json:"removed"`
	Hunks    []Hunk `json:"hunks"`
}

// Hunk is one @@ section; Func is the text git prints after the second @@.
type Hunk struct {
	OldStart int    `json:"oldStart"`
	NewStart int    `json:"newStart"`
	Func     string `json:"func"`
	Lines    []Line `json:"lines"`
}

// Line is one diff line. Kind is "ctx", "add" or "del"; Old and New are
// 1-based line numbers, zero on the side the line is absent from. Text keeps
// the line's bytes without its newline.
type Line struct {
	Kind  string `json:"kind"`
	Old   int    `json:"old"`
	New   int    `json:"new"`
	Text  string `json:"text"`
	NoEOL bool   `json:"noEOL"`
	Marks []Span `json:"marks"`
}

// Span is a byte range [From, To) in a Line's Text.
type Span struct {
	From int `json:"from"`
	To   int `json:"to"`
}

// Parse reads the output of git diff into files.
func Parse(diff []byte) ([]File, error) {
	parsed, _, err := gitdiff.Parse(bytes.NewReader(diff))
	if err != nil {
		return nil, err
	}
	files := make([]File, 0, len(parsed))
	for _, p := range parsed {
		files = append(files, fileOf(p))
	}
	return files, nil
}

func fileOf(p *gitdiff.File) File {
	f := File{
		Old:     p.OldName,
		New:     p.NewName,
		Status:  statusOf(p),
		Binary:  p.IsBinary,
		OldMode: uint32(p.OldMode),
		NewMode: uint32(p.NewMode),
	}
	for _, frag := range p.TextFragments {
		f.Added += int(frag.LinesAdded)
		f.Removed += int(frag.LinesDeleted)
		f.Hunks = append(f.Hunks, hunkOf(frag))
	}
	return f
}

func statusOf(p *gitdiff.File) string {
	switch {
	case p.IsNew:
		return "added"
	case p.IsDelete:
		return "deleted"
	case p.IsRename:
		return "renamed"
	case p.IsCopy:
		return "copied"
	}
	return "modified"
}

func hunkOf(frag *gitdiff.TextFragment) Hunk {
	h := Hunk{
		OldStart: int(frag.OldPosition),
		NewStart: int(frag.NewPosition),
		Func:     frag.Comment,
		Lines:    make([]Line, 0, len(frag.Lines)),
	}
	oldNo, newNo := h.OldStart, h.NewStart
	for _, l := range frag.Lines {
		line := Line{Text: strings.TrimSuffix(l.Line, "\n"), NoEOL: l.NoEOL()}
		switch l.Op {
		case gitdiff.OpContext:
			line.Kind, line.Old, line.New = "ctx", oldNo, newNo
			oldNo++
			newNo++
		case gitdiff.OpDelete:
			line.Kind, line.Old = "del", oldNo
			oldNo++
		case gitdiff.OpAdd:
			line.Kind, line.New = "add", newNo
			newNo++
		}
		h.Lines = append(h.Lines, line)
	}
	Mark(&h)
	return h
}
