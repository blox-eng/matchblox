package mark

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"image/png"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// Sizes are the square PNGs of the mark, in pixels.
var Sizes = []int{16, 32, 48, 64, 128, 180, 192, 256, 512, 1024}

// iconSizes are the app icons on the dark ground: 180 for Apple's touch icon,
// 192 and 512 for Android, 1024 for the stores.
var iconSizes = []int{180, 192, 512, 1024}

var icoSizes = []int{16, 32, 48}

const (
	assets  = "www/assets/mark/"
	catalog = "ios/Matchblox/Assets.xcassets/"
	swift   = "ios/MatchbloxKit/Sources/MatchbloxKit/AppIconChoice+Sets.swift"
)

// generatedDirs are the folders that hold only generated files.
func generatedDirs() []string {
	dirs := []string{assets}
	for _, s := range Sets {
		dirs = append(dirs, catalog+appIconSet(s), catalog+"icon-"+s.Slug+".imageset")
	}
	return dirs
}

// appIconSet is the set's app icon in the asset catalog: the default is the
// app's own icon, the others are its alternates.
func appIconSet(s Set) string {
	if s.Slug == Sets[0].Slug {
		return "AppIcon.appiconset"
	}
	return "AppIcon-" + s.Slug + ".appiconset"
}

// asset is one generated file: bytes, an image to write as PNG, or images
// to pack in an .ico.
type asset struct {
	data []byte
	img  image.Image
	ico  []image.Image
}

// build makes every generated file, by its path from the repository's root.
func build() map[string]asset {
	each := make([]map[string]asset, len(Sets))
	var wg sync.WaitGroup
	for i, s := range Sets {
		wg.Go(func() { each[i] = setFiles(s) })
	}
	wg.Wait()
	out := map[string]asset{}
	for _, files := range each {
		maps.Copy(out, files)
	}
	d := assets + Sets[0].Slug + "/"
	out["www/assets/matchblox-mark.svg"] = out[d+"mark.svg"]
	out["www/assets/matchblox-mark-dark.svg"] = out[d+"mark-dark.svg"]
	out["www/assets/matchblox-mark-light.svg"] = out[d+"mark-light.svg"]
	out["www/favicon.ico"] = out[d+"favicon.ico"]
	out[swift] = asset{data: swiftSets()}
	return out
}

// setFiles are the files of one colour set.
func setFiles(s Set) map[string]asset {
	out := map[string]asset{}
	dir := assets + s.Slug + "/"
	out[dir+"mark.svg"] = asset{data: AutoSVG(s)}
	out[dir+"mark-dark.svg"] = asset{data: SVG(s, Dark)}
	out[dir+"mark-light.svg"] = asset{data: SVG(s, Light)}
	for _, g := range []Ground{Dark, Light} {
		for _, n := range Sizes {
			out[fmt.Sprintf("%smark-%s-%d.png", dir, groundName(g), n)] = asset{img: Render(s, g, n, false)}
		}
	}
	for _, n := range iconSizes {
		out[fmt.Sprintf("%sicon-%d.png", dir, n)] = asset{img: Render(s, Dark, n, true)}
	}
	// A browser tab is light more often than dark; the light rings show on both.
	var ico []image.Image
	for _, n := range icoSizes {
		ico = append(ico, out[fmt.Sprintf("%smark-light-%d.png", dir, n)].img)
	}
	out[dir+"favicon.ico"] = asset{ico: ico}

	appicon := catalog + appIconSet(s) + "/"
	out[appicon+"AppIcon.png"] = out[dir+"icon-1024.png"]
	out[appicon+"Contents.json"] = asset{data: []byte(appIconContents)}
	preview := catalog + "icon-" + s.Slug + ".imageset/"
	out[preview+"icon.png"] = out[dir+"icon-180.png"]
	out[preview+"Contents.json"] = asset{data: []byte(imageContents)}
	return out
}

func (a asset) bytes() ([]byte, error) {
	switch {
	case a.img != nil:
		return pngOf(a.img)
	case a.ico != nil:
		var images [][]byte
		for _, img := range a.ico {
			b, err := pngOf(img)
			if err != nil {
				return nil, err
			}
			images = append(images, b)
		}
		return icoFile(icoSizes, images), nil
	}
	return a.data, nil
}

func pngOf(img image.Image) ([]byte, error) {
	var b bytes.Buffer
	err := (&png.Encoder{CompressionLevel: png.BestCompression}).Encode(&b, img)
	return b.Bytes(), err
}

// Write writes every generated file under root, and removes the files in
// the generated folders that it no longer makes.
func Write(root string) error {
	files := build()
	for _, dir := range generatedDirs() {
		if err := os.RemoveAll(filepath.Join(root, dir)); err != nil {
			return err
		}
	}
	var (
		wg   sync.WaitGroup
		mu   sync.Mutex
		errs []error
	)
	for rel, a := range files {
		wg.Go(func() {
			if err := writeFile(filepath.Join(root, rel), a); err != nil {
				mu.Lock()
				errs = append(errs, err)
				mu.Unlock()
			}
		})
	}
	wg.Wait()
	return errors.Join(errs...)
}

func writeFile(path string, a asset) error {
	b, err := a.bytes()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, b, 0o644)
}

func groundName(g Ground) string {
	if g == Light {
		return "light"
	}
	return "dark"
}

// icoFile packs PNG images into one .ico.
func icoFile(sizes []int, images [][]byte) []byte {
	var b bytes.Buffer
	le := func(v any) { _ = binary.Write(&b, binary.LittleEndian, v) }
	le(uint16(0))
	le(uint16(1))
	le(uint16(len(images)))
	offset := 6 + 16*len(images)
	for i, img := range images {
		b.WriteByte(byte(sizes[i]))
		b.WriteByte(byte(sizes[i]))
		b.WriteByte(0)
		b.WriteByte(0)
		le(uint16(1))
		le(uint16(32))
		le(uint32(len(img)))
		le(uint32(offset))
		offset += len(img)
	}
	for _, img := range images {
		b.Write(img)
	}
	return b.Bytes()
}

const appIconContents = `{
  "images" : [
    {
      "filename" : "AppIcon.png",
      "idiom" : "universal",
      "platform" : "ios",
      "size" : "1024x1024"
    }
  ],
  "info" : {
    "author" : "xcode",
    "version" : 1
  }
}
`

const imageContents = `{
  "images" : [
    {
      "filename" : "icon.png",
      "idiom" : "universal"
    }
  ],
  "info" : {
    "author" : "xcode",
    "version" : 1
  }
}
`

func swiftSets() []byte {
	var b strings.Builder
	b.WriteString("// Code generated by go generate ./internal/mark. DO NOT EDIT.\n\n")
	b.WriteString("extension AppIconChoice {\n")
	b.WriteString("    /// Every colour set of the mark; the first is the app's own icon.\n")
	b.WriteString("    public static let all: [AppIconChoice] = [\n")
	for _, s := range Sets {
		fmt.Fprintf(&b, "        AppIconChoice(slug: %q, name: %q),\n", s.Slug, s.Name)
	}
	b.WriteString("    ]\n}\n")
	return []byte(b.String())
}
