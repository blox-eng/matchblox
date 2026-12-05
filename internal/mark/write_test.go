package mark

import (
	"bytes"
	"image"
	xdraw "image/draw"
	"image/png"
	"os"
	"path/filepath"
	"testing"
)

// A regenerate on another CPU (FMA on arm64) moves pixels by a hair; it
// must not rewrite every PNG in public history. A stray file still goes.
func TestWriteKeepsPixelEqualFiles(t *testing.T) {
	tmp := t.TempDir()
	if err := write(tmp, 48); err != nil {
		t.Fatal(err)
	}
	png16 := filepath.Join(tmp, assets, Sets[0].Slug, "mark-dark-16.png")
	b, err := os.ReadFile(png16)
	if err != nil {
		t.Fatal(err)
	}
	img, err := png.Decode(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	moved := image.NewNRGBA(img.Bounds())
	xdraw.Draw(moved, moved.Bounds(), img, image.Point{}, xdraw.Src)
	if moved.Pix[3] < 255 {
		moved.Pix[3]++ // one level: within what the test calls the same
	} else {
		moved.Pix[3]--
	}
	var hair bytes.Buffer
	if err := png.Encode(&hair, moved); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(png16, hair.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	stray := filepath.Join(tmp, assets, Sets[0].Slug, "old.png")
	if err := os.WriteFile(stray, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := write(tmp, 48); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(png16); !bytes.Equal(got, hair.Bytes()) {
		t.Error("a pixel-equal PNG was rewritten")
	}
	if _, err := os.Stat(stray); !os.IsNotExist(err) {
		t.Errorf("stray file kept: %v", err)
	}
}
