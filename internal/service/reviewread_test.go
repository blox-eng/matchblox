package service

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/blox-eng/matchblox/internal/proto"
	"github.com/blox-eng/matchblox/internal/review"
)

// commitFiles writes each file of texts and commits them all.
func (w *scanWorld) commitFiles(texts map[string]string) string {
	w.t.Helper()
	for name, text := range texts {
		p := filepath.Join(w.repo, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			w.t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
			w.t.Fatal(err)
		}
	}
	w.git(w.repo, "add", "-A")
	w.git(w.repo, "commit", "-q", "-m", "a large change")
	return w.git(w.repo, "rev-parse", "HEAD")
}

// readTwice reads the review of %0 twice over one phone connection: the
// first answer fits the stream's line, and the stream still answers.
func readTwice(t *testing.T, w *scanWorld) proto.ReviewRead {
	t.Helper()
	c := helloConn(t, w.s, 0, pocketHello)
	var body proto.ReviewRead
	for range 2 {
		go func() { _ = c.Send(proto.KindAct, "x", proto.Act{RecID: proto.ReviewPrefix + "%0"}) }()
		env := next(t, c, proto.KindResult)
		var res proto.Result
		if err := json.Unmarshal(env.Body, &res); err != nil || res.Err != "" {
			t.Fatalf("read: %v %+v", err, res)
		}
		if len(res.Body) > reviewReadMaxBody {
			t.Fatalf("the read is %d bytes: the most is %d", len(res.Body), reviewReadMaxBody)
		}
		if err := json.Unmarshal(res.Body, &body); err != nil {
			t.Fatal(err)
		}
	}
	return body
}

// A review of 80 files of 4000 closing braces is 24 MB as JSON: it goes
// with the files that fit, the rest by their counts, and the stream stays up.
func TestALargeReviewKeepsTheStream(t *testing.T) {
	w, _ := reviewActWorld(t)
	texts := map[string]string{}
	for i := range 80 {
		texts[fmt.Sprintf("big/f%02d.go", i)] = strings.Repeat("    }\n", 4000)
	}
	head := w.commitFiles(texts)
	body := readTwice(t, w)
	r := body.Review
	if r.Head != head || len(r.Files) != 80 {
		t.Fatalf("read %d files at %s", len(r.Files), r.Head)
	}
	whole, large := 0, 0
	for _, f := range r.Files {
		if f.Added != 4000 {
			t.Errorf("%s counts %d added", f.New, f.Added)
		}
		if f.TooLarge {
			large++
			if len(f.Hunks) != 0 {
				t.Errorf("%s is too large but has hunks", f.New)
			}
		} else {
			whole++
		}
	}
	if whole == 0 || large == 0 {
		t.Fatalf("whole %d, too large %d", whole, large)
	}
	if !strings.Contains(r.Note, reviewTooLarge) {
		t.Errorf("note %q", r.Note)
	}
}

// Control bytes are six bytes each as JSON: 2 MB of them still fit.
func TestControlBytesFitTheRead(t *testing.T) {
	w, _ := reviewActWorld(t)
	line := strings.Repeat("\x01\x02\x1b", 333) + "\n"
	w.commitFiles(map[string]string{"ctl.txt": strings.Repeat(line, 2<<20/len(line))})
	body := readTwice(t, w)
	if len(body.Review.Files) != 1 || !body.Review.Files[0].TooLarge {
		t.Fatalf("files %+v", body.Review.Files)
	}
}

// 60k files do not fit even by their counts: the read lists those that
// fit and says the change is too large.
func TestSixtyThousandFilesFitTheRead(t *testing.T) {
	r := review.Review{Head: "abc"}
	for i := range 60000 {
		name := fmt.Sprintf("pkg/sub/file%05d.go", i)
		r.Files = append(r.Files, review.File{Old: name, New: name, Status: "modified", Added: 1, Hunks: []review.Hunk{{OldStart: 1, NewStart: 1, Lines: []review.Line{{Kind: "add", New: 1, Text: "x"}}}}})
	}
	raw, err := fitReviewRead(proto.ReviewRead{Dir: "d", Against: "main", Review: r}, reviewReadMaxBody)
	if err != nil {
		t.Fatal(err)
	}
	if len(raw) > reviewReadMaxBody {
		t.Fatalf("the read is %d bytes", len(raw))
	}
	var body proto.ReviewRead
	if err := json.Unmarshal(raw, &body); err != nil {
		t.Fatal(err)
	}
	if n := len(body.Review.Files); n == 0 || n >= 60000 {
		t.Fatalf("%d files listed", n)
	}
	if !strings.Contains(body.Review.Note, reviewTooLarge) {
		t.Errorf("note %q", body.Review.Note)
	}
}
