package mark

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/png"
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
// Run `go generate ./internal/mark` after a change to the mark.
func TestAssetsAreUpToDate(t *testing.T) {
	files := build(imageLimit)
	for rel, want := range files {
		got, err := os.ReadFile(filepath.Join(root, rel))
		if err != nil {
			t.Errorf("%s: %v (run go generate ./internal/mark)", rel, err)
			continue
		}
		if !same(t, rel, got, want) {
			t.Errorf("%s is stale (run go generate ./internal/mark)", rel)
		}
	}
	for _, dir := range generatedDirs(root) {
		_ = filepath.WalkDir(filepath.Join(root, dir), func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			rel, _ := filepath.Rel(root, path)
			if imageLimit < math.MaxInt && strings.HasSuffix(rel, ".png") {
				return nil
			}
			if _, ok := files[filepath.ToSlash(rel)]; !ok {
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

// same compares images by their pixels, within 2 levels a channel: the PNG
// encoder and floating point may differ by a hair across Go versions and CPUs.
func same(t *testing.T, rel string, got []byte, want asset) bool {
	t.Helper()
	switch {
	case want.img != nil:
		return samePixels(got, want.img)
	case want.ico != nil:
		g := icoImages(got)
		if len(g) != len(want.ico) {
			return false
		}
		for i := range g {
			if !samePixels(g[i], want.ico[i]) {
				return false
			}
		}
		return true
	}
	return bytes.Equal(got, want.data)
}

func samePixels(got []byte, w image.Image) bool {
	g, err := png.Decode(bytes.NewReader(got))
	if err != nil {
		return false
	}
	if g.Bounds() != w.Bounds() {
		return false
	}
	b := g.Bounds()
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			if !near(g, w, x, y) {
				return false
			}
		}
	}
	return true
}

func near(g, w image.Image, x, y int) bool {
	gr, gg, gb, ga := g.At(x, y).RGBA()
	wr, wg, wb, wa := w.At(x, y).RGBA()
	for _, d := range [][2]uint32{{gr, wr}, {gg, wg}, {gb, wb}, {ga, wa}} {
		a, b := d[0]>>8, d[1]>>8
		if a > b+2 || b > a+2 {
			return false
		}
	}
	return true
}

func icoImages(b []byte) [][]byte {
	if len(b) < 6 {
		return nil
	}
	n := int(binary.LittleEndian.Uint16(b[4:]))
	var out [][]byte
	for i := 0; i < n; i++ {
		e := b[6+16*i:]
		size := binary.LittleEndian.Uint32(e[8:])
		off := binary.LittleEndian.Uint32(e[12:])
		if int(off+size) > len(b) {
			return nil
		}
		out = append(out, b[off:off+size])
	}
	return out
}
