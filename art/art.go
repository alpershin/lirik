// Package art reads a cover: its dominant colour, and a copy scaled to fit
// a square as a JPEG.
package art

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	_ "image/gif"
	"image/jpeg"
	_ "image/png"

	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
)

var ErrNotImage = errors.New("not an image")

// Scale decodes a GIF, JPEG, PNG or WebP and returns it as a JPEG no wider
// and no taller than size, on white; a smaller picture keeps its size.
func Scale(data []byte, size int) ([]byte, error) {
	src, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, ErrNotImage
	}
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	if w == 0 || h == 0 {
		return nil, ErrNotImage
	}
	if w > size || h > size {
		if w >= h {
			w, h = size, max(1, h*size/w)
		} else {
			w, h = max(1, w*size/h), size
		}
	}
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(dst, dst.Bounds(), image.White, image.Point{}, draw.Src)
	draw.CatmullRom.Scale(dst, dst.Bounds(), src, b, draw.Over, nil)
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, dst, &jpeg.Options{Quality: 80}); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// Dominant is the colour that stands for a picture, as "#rrggbb": the
// pixels of a small copy grouped by coarse colour, each group weighed by its
// size and how vivid it is, so a cover mostly black around a red figure is
// red; a picture with no colour to speak of gets its largest group that is
// neither near black nor near white (a letterbox is not the picture), else
// its largest.
func Dominant(data []byte) (string, error) {
	src, _, err := image.Decode(bytes.NewReader(data))
	if err != nil || src.Bounds().Empty() {
		return "", ErrNotImage
	}
	const n = 24
	dst := image.NewRGBA(image.Rect(0, 0, n, n))
	draw.Draw(dst, dst.Bounds(), image.White, image.Point{}, draw.Src)
	draw.ApproxBiLinear.Scale(dst, dst.Bounds(), src, src.Bounds(), draw.Over, nil)
	var groups [512]struct{ r, g, b, count int }
	for i := 0; i < len(dst.Pix); i += 4 {
		r, g, b := int(dst.Pix[i]), int(dst.Pix[i+1]), int(dst.Pix[i+2])
		c := &groups[r>>5<<6|g>>5<<3|b>>5]
		c.r, c.g, c.b, c.count = c.r+r, c.g+g, c.b+b, c.count+1
	}
	largest, plain, vivid, best := 0, -1, -1, 0.0
	for k, c := range groups {
		if c.count == 0 {
			continue
		}
		if c.count > groups[largest].count {
			largest = k
		}
		r, g, b := c.r/c.count, c.g/c.count, c.b/c.count
		hi, lo := max(r, g, b), min(r, g, b)
		if hi < 40 || lo > 230 {
			continue
		}
		if plain < 0 || c.count > groups[plain].count {
			plain = k
		}
		if hi-lo < 32 || c.count*60 < n*n {
			continue
		}
		if w := float64(c.count) * float64(hi-lo) / 255; w > best {
			vivid, best = k, w
		}
	}
	top := largest
	switch {
	case vivid >= 0:
		top = vivid
	case plain >= 0 && groups[plain].count*20 >= n*n:
		top = plain
	}
	c := groups[top]
	return fmt.Sprintf("#%02x%02x%02x", c.r/c.count, c.g/c.count, c.b/c.count), nil
}
