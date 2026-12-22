package render

import (
	"context"
	"errors"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"io"
	"math"
	"sync"

	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/gomono"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
)

var mono = sync.OnceValues(func() (*opentype.Font, error) { return opentype.Parse(gomono.TTF) })

var pngPool sync.Pool

// image/png stores the last writer and image inside EncoderBuffer. Drop
// the heavy references before the buffer becomes visible to another call.
type encodeTarget struct {
	io.Writer
	img *image.RGBA
}

func (*encodeTarget) Get() *png.EncoderBuffer { v, _ := pngPool.Get().(*png.EncoderBuffer); return v }
func (t *encodeTarget) Put(v *png.EncoderBuffer) {
	t.Writer = nil
	t.img.Pix = nil
	t.img = nil
	pngPool.Put(v)
}

type raster struct {
	Layout
	img   *image.RGBA
	dst   io.Writer
	level png.CompressionLevel
	faces map[int]font.Face
}

func NewPNG(dst io.Writer, l Layout, level png.CompressionLevel) (Canvas, error) {
	if int64(l.Width)*int64(l.Height) > 100000000 {
		return nil, errors.New("PNG exceeds 100 megapixels")
	}
	if level > 0 || level < png.BestCompression {
		return nil, errors.New("invalid PNG compression level")
	}
	img := image.NewRGBA(image.Rect(0, 0, l.Width, l.Height))
	if !l.Transparent {
		draw.Draw(img, img.Bounds(), image.White, image.Point{}, draw.Src)
	}
	return &raster{l, img, dst, level, make(map[int]font.Face)}, nil
}

func (r *raster) Grid(x, y, u, v int) error {
	draw.Draw(r.img, image.Rect(x, y, u+1, v+1), image.NewUniform(color.RGBA{217, 220, 224, 255}), image.Point{}, draw.Src)
	return nil
}
func (r *raster) Text(x, y, size int, label string, vertical bool) error {
	face := r.faces[size]
	if face == nil {
		f, err := mono()
		if err != nil {
			return err
		}
		face, err = opentype.NewFace(f, &opentype.FaceOptions{Size: float64(size), DPI: 72, Hinting: font.HintingFull})
		if err != nil {
			return err
		}
		r.faces[size] = face
	}
	width := font.MeasureString(face, label).Ceil()
	m := face.Metrics()
	base := (m.Ascent - m.Descent).Round() / 2
	d := font.Drawer{Dst: r.img, Src: image.Black, Face: face, Dot: fixed.P(x-width/2, y+base)}
	if !vertical {
		d.DrawString(label)
		return nil
	}
	mask := image.NewAlpha(image.Rect(0, 0, width, size*2))
	d.Dst = mask
	d.Src = image.White
	d.Dot = fixed.P(0, size+base)
	d.DrawString(label)
	rotated := image.NewAlpha(image.Rect(0, 0, size*2, width))
	for i, a := range mask.Pix {
		rotated.SetAlpha(i/width, width-1-i%width, color.Alpha{A: a})
	}
	draw.DrawMask(r.img, rotated.Bounds().Add(image.Pt(x-size, y-width/2)), image.Black, image.Point{}, rotated, image.Point{}, draw.Over)
	return nil
}

// Premultiplied source-over with subpixel edge coverage.
func (r *raster) blend(x, y int, c color.RGBA, coverage float64) {
	if coverage <= 0 {
		return
	}
	k := int(min(1, coverage)*255 + .5)
	i := r.img.PixOffset(x, y)
	p := r.img.Pix[i : i+4 : i+4]
	inv := 255 - (int(c.A)*k+127)/255
	p[0] = byte((int(c.R)*k + int(p[0])*inv + 127) / 255)
	p[1] = byte((int(c.G)*k + int(p[1])*inv + 127) / 255)
	p[2] = byte((int(c.B)*k + int(p[2])*inv + 127) / 255)
	p[3] = byte((int(c.A)*k + int(p[3])*inv + 127) / 255)
}

// Scan only the visible major-axis span. Swapping axes makes steep seismic
// traces a sequence of short horizontal runs, even for off-screen peaks.
func (r *raster) segment(a, b Point, width float64, c color.RGBA) {
	lo, bot, hi, top := r.WaveClip() // Inclusive, like the grid lines.
	steep := math.Abs(a.Y-b.Y) > math.Abs(a.X-b.X)
	if steep {
		a.X, a.Y = a.Y, a.X
		b.X, b.Y = b.Y, b.X
		lo, hi, bot, top = bot, top, lo, hi
	}
	if a.X > b.X {
		a, b = b, a
	}
	dx := b.X - a.X
	if dx == 0 || b.X < float64(lo)-.5 || a.X > float64(hi)+.5 {
		return
	}
	slope := (b.Y - a.Y) / dx
	radius := width * .5 * math.Sqrt(1+slope*slope)
	first := int(max(float64(lo), math.Floor(a.X+.5)))
	last := int(min(float64(hi), math.Floor(b.X+.5)))
	for x := first; x <= last; x++ {
		center := a.Y + (float64(x)-a.X)*slope
		low, high := center-radius, center+radius
		if high < float64(bot)-.5 || low > float64(top)+.5 {
			continue
		}
		for y := int(max(float64(bot), math.Floor(low+.5))); y <= int(min(float64(top), math.Floor(high+.5))); y++ {
			coverage := min(high, float64(y)+.5) - max(low, float64(y)-.5)
			if steep {
				r.blend(y, x, c, coverage)
			} else {
				r.blend(x, y, c, coverage)
			}
		}
	}
}

func (r *raster) Stroke(ctx context.Context, l Line) error {
	c := color.RGBAModel.Convert(l.Color).(color.RGBA)
	a := r.Project(l.XYs[0])
	for i, p := range l.XYs[1:] {
		if i%256 == 0 {
			if err := ctx.Err(); err != nil {
				return err
			}
		}
		b := r.Project(p)
		if l.Width == 1 && c.A == 255 && math.Round(a.X) == math.Round(b.X) && math.Abs(a.Y-b.Y) >= 1 {
			// Dense Min-Max envelopes frequently cover a single pixel column.
			x := int(math.Round(a.X))
			left, top, right, bottom := r.WaveClip()
			lo := max(float64(top), math.Round(min(a.Y, b.Y)))
			hi := min(float64(bottom), math.Round(max(a.Y, b.Y)))
			if x >= left && x <= right && lo <= hi {
				for y := int(lo); y <= int(hi); y++ {
					r.img.SetRGBA(x, y, c)
				}
			}
		} else {
			r.segment(a, b, l.Width, c)
		}
		a = b
	}
	return nil
}
func (r *raster) Flush() error { return nil }
func (r *raster) Close() error {
	for _, f := range r.faces {
		f.Close()
	}
	target := &encodeTarget{Writer: r.dst, img: r.img}
	enc := png.Encoder{CompressionLevel: r.level, BufferPool: target}
	return enc.Encode(target, r.img)
}
