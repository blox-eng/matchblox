package mark

import (
	"image"
	"math"
	"strconv"
)

// rgba is a premultiplied colour, each channel 0..1.
type rgba [4]float64

func (c rgba) over(dst rgba) rgba {
	k := 1 - c[3]
	return rgba{c[0] + dst[0]*k, c[1] + dst[1]*k, c[2] + dst[2]*k, c[3] + dst[3]*k}
}

func hex(s string) [3]float64 {
	v, _ := strconv.ParseUint(s[1:], 16, 32)
	return [3]float64{float64(v>>16&0xff) / 255, float64(v>>8&0xff) / 255, float64(v&0xff) / 255}
}

func toLinear(v float64) float64 {
	if v <= 0.04045 {
		return v / 12.92
	}
	return math.Pow((v+0.055)/1.055, 2.4)
}

// srgbTable samples toSRGB, for the many pixels of a bloom.
var srgbTable = func() []float64 {
	t := make([]float64, 4097)
	for i := range t {
		t[i] = exactSRGB(float64(i) / 4096)
	}
	return t
}()

func toSRGB(v float64) float64 {
	v = math.Max(0, math.Min(1, v)) * 4096
	i := int(v)
	if i >= 4096 {
		return srgbTable[4096]
	}
	f := v - float64(i)
	return srgbTable[i] + (srgbTable[i+1]-srgbTable[i])*f
}

func exactSRGB(v float64) float64 {
	if v <= 0.0031308 {
		return v * 12.92
	}
	return 1.055*math.Pow(v, 1/2.4) - 0.055
}

// gradient is the head's colour at (x, y) in mark units, for a head centred
// on (cx, cy): the SVG radial gradient cx=50% cy=42% r=58% of the head's box.
func gradient(stops [3][3]float64, cx, cy, x, y float64) [3]float64 {
	box := 2 * radius
	gx, gy, gr := cx, cy-radius+0.42*box, 0.58*box
	t := math.Min(math.Hypot(x-gx, y-gy)/gr, 1)
	a, b, f := stops[0], stops[1], t/0.55
	if t > 0.55 {
		a, b, f = stops[1], stops[2], (t-0.55)/0.45
	}
	return [3]float64{a[0] + (b[0]-a[0])*f, a[1] + (b[1]-a[1])*f, a[2] + (b[2]-a[2])*f}
}

// canvas holds premultiplied sRGB pixels.
type canvas struct {
	size int
	px   []rgba
}

func (c *canvas) paint(x, y int, p rgba) {
	if x < 0 || y < 0 || x >= c.size || y >= c.size || p[3] == 0 {
		return
	}
	i := y*c.size + x
	c.px[i] = p.over(c.px[i])
}

// Render draws set s on ground g, size × size pixels. With icon the ground
// is painted, as an app icon needs; without it the mark stands on nothing.
func Render(s Set, g Ground, size int, icon bool) *image.NRGBA {
	return paintSet(s, g, size).image(g, icon)
}

func paintSet(s Set, g Ground, size int) *canvas {
	c := &canvas{size: size, px: make([]rgba, size*size)}
	for i, name := range s.Heads {
		c.head(heads[name], g, centres[i][0], centres[i][1])
	}
	return c
}

// image is the canvas as pixels, over ground g when icon is set.
func (c *canvas) image(g Ground, icon bool) *image.NRGBA {
	bg := hex(groundColor[g])
	img := image.NewNRGBA(image.Rect(0, 0, c.size, c.size))
	for i, p := range c.px {
		if icon {
			p = p.over(rgba{bg[0], bg[1], bg[2], 1})
		}
		if p[3] == 0 {
			continue
		}
		img.Pix[4*i+0] = byte8(p[0] / p[3])
		img.Pix[4*i+1] = byte8(p[1] / p[3])
		img.Pix[4*i+2] = byte8(p[2] / p[3])
		img.Pix[4*i+3] = byte8(p[3])
	}
	return img
}

func byte8(v float64) uint8 {
	return uint8(math.Round(math.Max(0, math.Min(1, v)) * 255))
}

// The subsamples a pixel's edge coverage counts on each axis.
const sub = 4

// head paints one head: its bloom if it is lit, its face, then its ring.
func (c *canvas) head(h Head, g Ground, cx, cy float64) {
	k := float64(c.size) / 40
	pcx, pcy, r := cx*k, cy*k, radius*k
	half := 0.5 * k // half the ring's 1 unit
	x0, x1 := int(math.Floor(pcx-r-half-1)), int(math.Ceil(pcx+r+half+1))
	y0, y1 := int(math.Floor(pcy-r-half-1)), int(math.Ceil(pcy+r+half+1))

	ringHex := ring(h, g)
	stops := [3][3]float64{hex(h.Stops[0]), hex(h.Stops[1]), hex(h.Stops[2])}
	inner, outer := (r-half)*(r-half), (r+half)*(r+half)
	w := x1 - x0
	face := make([]rgba, w*(y1-y0))
	edge := make([]float64, len(face))
	for y := y0; y < y1; y++ {
		for x := x0; x < x1; x++ {
			in, on := 0, 0
			for sy := 0; sy < sub; sy++ {
				for sx := 0; sx < sub; sx++ {
					dx, dy := float64(x)+(float64(sx)+0.5)/sub-pcx, float64(y)+(float64(sy)+0.5)/sub-pcy
					d := dx*dx + dy*dy
					if d <= r*r {
						in++
					}
					if d >= inner && d <= outer {
						on++
					}
				}
			}
			i := (y-y0)*w + x - x0
			if in > 0 {
				cov := float64(in) / (sub * sub)
				col := gradient(stops, cx, cy, (float64(x)+0.5)/k, (float64(y)+0.5)/k)
				face[i] = rgba{col[0] * cov, col[1] * cov, col[2] * cov, cov}
			}
			if ringHex != "" {
				edge[i] = float64(on) / (sub * sub)
			}
		}
	}

	if h.Lit {
		c.bloom(face, x0, y0, w, y1-y0, bloomSigma*k)
	}
	for i, p := range face {
		c.paint(x0+i%w, y0+i/w, p)
	}
	if ringHex != "" {
		rc := hex(ringHex)
		for i, a := range edge {
			c.paint(x0+i%w, y0+i/w, rgba{rc[0] * a, rc[1] * a, rc[2] * a, a})
		}
	}
}

// bloom paints the face blurred, as feGaussianBlur does it: in linear light,
// with three box blurs when sigma is 2 pixels or more and the exact Gaussian
// below that.
func (c *canvas) bloom(face []rgba, x0, y0, w, h int, sigma float64) {
	m := int(math.Ceil(3*sigma)) + 2
	bw, bh := w+2*m, h+2*m
	buf := make([]rgba, bw*bh)
	for i, p := range face {
		if p[3] == 0 {
			continue
		}
		x, y := i%w+m, i/w+m
		buf[y*bw+x] = rgba{toLinear(p[0]/p[3]) * p[3], toLinear(p[1]/p[3]) * p[3], toLinear(p[2]/p[3]) * p[3], p[3]}
	}
	blur(buf, bw, bh, sigma)
	for i, p := range buf {
		if p[3] <= 0 {
			continue
		}
		a := math.Min(p[3], 1)
		q := rgba{toSRGB(p[0]/p[3]) * a, toSRGB(p[1]/p[3]) * a, toSRGB(p[2]/p[3]) * a, a}
		c.paint(x0-m+i%bw, y0-m+i/bw, q)
	}
}

func blur(buf []rgba, w, h int, sigma float64) {
	line := make([]rgba, max(w, h))
	tmp := make([]rgba, max(w, h))
	pass := func(get func(int) rgba, set func(int, rgba), n int) {
		for i := 0; i < n; i++ {
			line[i] = get(i)
		}
		if sigma < 2 {
			gauss(line[:n], tmp[:n], sigma)
		} else {
			boxes(line[:n], tmp[:n], sigma)
		}
		for i := 0; i < n; i++ {
			set(i, line[i])
		}
	}
	for y := 0; y < h; y++ {
		pass(func(i int) rgba { return buf[y*w+i] }, func(i int, p rgba) { buf[y*w+i] = p }, w)
	}
	for x := 0; x < w; x++ {
		pass(func(i int) rgba { return buf[i*w+x] }, func(i int, p rgba) { buf[i*w+x] = p }, h)
	}
}

// boxes is the SVG filter spec's three-box approximation of a Gaussian.
func boxes(line, tmp []rgba, sigma float64) {
	d := int(math.Floor(sigma*3*math.Sqrt(2*math.Pi)/4 + 0.5))
	if d%2 == 1 {
		box(line, tmp, d/2, d/2)
		box(line, tmp, d/2, d/2)
		box(line, tmp, d/2, d/2)
		return
	}
	box(line, tmp, d/2, d/2-1)
	box(line, tmp, d/2-1, d/2)
	box(line, tmp, d/2, d/2)
}

// box averages each sample over the lo samples before it and the hi after it.
func box(line, tmp []rgba, lo, hi int) {
	n := len(line)
	span := float64(lo + hi + 1)
	var sum rgba
	add := func(i int, sign float64) {
		if i >= 0 && i < n {
			for ch := range sum {
				sum[ch] += sign * line[i][ch]
			}
		}
	}
	for i := -lo; i <= hi; i++ {
		add(i, 1)
	}
	for i := 0; i < n; i++ {
		for ch := range sum {
			tmp[i][ch] = sum[ch] / span
		}
		add(i-lo, -1)
		add(i+hi+1, 1)
	}
	copy(line, tmp)
}

func gauss(line, tmp []rgba, sigma float64) {
	r := int(math.Ceil(3 * sigma))
	kernel := make([]float64, 2*r+1)
	total := 0.0
	for i := range kernel {
		x := float64(i - r)
		kernel[i] = math.Exp(-x * x / (2 * sigma * sigma))
		total += kernel[i]
	}
	for i := range tmp {
		var s rgba
		for j, kv := range kernel {
			if p := i + j - r; p >= 0 && p < len(line) {
				for ch := range s {
					s[ch] += kv / total * line[p][ch]
				}
			}
		}
		tmp[i] = s
	}
	copy(line, tmp)
}
