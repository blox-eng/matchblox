package mark

import (
	"bytes"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const root = "../.."

func TestTheMarkIsFourRed(t *testing.T) {
	if len(Sets) != 16 {
		t.Fatalf("%d sets, want 16", len(Sets))
	}
	d := Sets[0]
	if d.Slug != "four-red" || d.Name != "Four red" || d.Heads != [4]string{"red", "red", "red", "red"} {
		t.Errorf("first set is %+v, want four red heads", d)
	}
	if o := oneDark(t); o.Heads != [4]string{"red", "red", "red", "black"} {
		t.Errorf("one-dark heads %v, want the dark head bottom-right", o.Heads)
	}
	seen := map[string]bool{}
	for _, s := range Sets {
		if seen[s.Slug] {
			t.Errorf("slug %q twice", s.Slug)
		}
		seen[s.Slug] = true
		for _, h := range s.Heads {
			if _, ok := heads[h]; !ok {
				t.Errorf("%s: no head colour %q", s.Slug, h)
			}
		}
	}
}

func TestRingsAndBloom(t *testing.T) {
	dark := string(SVG(oneDark(t), Dark))
	light := string(SVG(oneDark(t), Light))
	if !strings.Contains(dark, `stroke="#4a443b"`) || !strings.Contains(light, `stroke="#cbbfa9"`) {
		t.Errorf("the black head's ring is wrong:\n%s\n%s", dark, light)
	}
	if strings.Count(dark, `filter="url(#mb-bloom)"`) != 3 {
		t.Errorf("want three lit heads with bloom:\n%s", dark)
	}
	mono := Sets[len(Sets)-2]
	if mono.Slug != "monochrome" {
		t.Fatalf("set %q, want monochrome", mono.Slug)
	}
	if s := string(SVG(mono, Dark)); strings.Contains(s, "stroke") || strings.Contains(s, "filter") {
		t.Errorf("white heads on a dark ground take no ring and no bloom:\n%s", s)
	}
	if s := string(SVG(mono, Light)); strings.Count(s, `stroke="#cbbfa9"`) != 4 {
		t.Errorf("white heads on a light ground take the light ring:\n%s", s)
	}
}

// The lit head glows past its edge; the dark one does not.
func TestRenderBlooms(t *testing.T) {
	img := Render(oneDark(t), Dark, 400, false)
	// 7.5 units right of the top-left centre (13,13): past the head, inside the bloom.
	if a := img.NRGBAAt(205, 130).A; a == 0 {
		t.Error("no bloom beside a lit head")
	}
	// The same distance below the dark head (27,27) and away from the others.
	if a := img.NRGBAAt(270, 345).A; a != 0 {
		t.Errorf("the dark head glows: alpha %d", a)
	}
	icon := Render(Sets[0], Dark, 64, true)
	if c := icon.NRGBAAt(0, 0); c.A != 255 || c.R != 0x0f {
		t.Errorf("icon corner %v, want the dark ground", c)
	}
}

func oneDark(t *testing.T) Set {
	t.Helper()
	for _, s := range Sets {
		if s.Slug == "one-dark" {
			return s
		}
	}
	t.Fatal("no one-dark set")
	return Set{}
}

// Every generated file is in the repository as the generator writes it now.
// Run `go generate ./internal/mark` after a change to the mark. One set's
// images at a time: all 16 at once peak near 2 GB.
func TestAssetsAreUpToDate(t *testing.T) {
	made := map[string]bool{}
	_ = eachFile(imageLimit, func(files map[string]asset) error {
		for rel, want := range files {
			made[rel] = true
			got, err := os.ReadFile(filepath.Join(root, rel))
			if err != nil {
				t.Errorf("%s: %v (run go generate ./internal/mark)", rel, err)
				continue
			}
			if !want.matches(got) {
				t.Errorf("%s is stale (run go generate ./internal/mark)", rel)
			}
		}
		return nil
	})
	for _, dir := range generatedDirs(root) {
		_ = filepath.WalkDir(filepath.Join(root, dir), func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			rel, _ := filepath.Rel(root, path)
			if imageLimit < math.MaxInt && strings.HasSuffix(rel, ".png") {
				return nil
			}
			if !made[filepath.ToSlash(rel)] {
				t.Errorf("%s is not made by the generator: remove it", rel)
			}
			return nil
		})
	}
}

// The site's pages draw the mark inline, so it follows the page's theme.
func TestPagesDrawTheMark(t *testing.T) {
	want := InlineSVG(Sets[0])
	for _, page := range []string{"www/index.html", "www/404.html"} {
		b, err := os.ReadFile(filepath.Join(root, page))
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(b), want) {
			t.Errorf("%s does not draw the mark as InlineSVG(Sets[0]) writes it:\n%s", page, want)
		}
	}
}

// The Mac app draws the mark from the generator's own file, not a copy: the
// owner, 2026-12-07, "the four dots design and mark ... baked into the mac app".
func TestTheMacAppGetsTheMark(t *testing.T) {
	var svg, contents []byte
	_ = eachFile(16, func(files map[string]asset) error {
		if a, ok := files[macCatalog+"mark.imageset/mark.svg"]; ok {
			svg = a.data
		}
		if a, ok := files[macCatalog+"mark.imageset/Contents.json"]; ok {
			contents = a.data
		}
		return nil
	})
	if !bytes.Equal(svg, SVG(Sets[0], Dark)) {
		t.Errorf("the Mac's mark.svg is not the four-red mark on the dark ground")
	}
	if !strings.Contains(string(contents), `"preserves-vector-representation" : true`) {
		t.Errorf("the Mac's mark.imageset does not keep the vector: %s", contents)
	}
}
