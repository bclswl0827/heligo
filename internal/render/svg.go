package render

import (
	"bufio"
	"compress/gzip"
	"context"
	"encoding/base64"
	"encoding/xml"
	"fmt"
	"image/color"
	"io"
	"strconv"
	"sync"

	"golang.org/x/image/font/gofont/gomono"
)

// Encode once, not once per plot. SVG viewers without web font support
// can still use a locally installed Go Mono or a generic monospace face.
var svgFont = sync.OnceValue(func() string {
	return base64.StdEncoding.EncodeToString(gomono.TTF)
})

type svg struct {
	Layout
	out     *bufio.Writer
	zip     *gzip.Writer
	buf     []byte
	started bool
}

func NewSVG(dst io.Writer, l Layout, compressed bool) (Canvas, error) {
	s := &svg{Layout: l, buf: make([]byte, 0, 8192)}
	if compressed {
		s.zip = gzip.NewWriter(dst)
		dst = s.zip
	}
	s.out = bufio.NewWriterSize(dst, 16384)
	x0, y0, x1, y1 := l.WaveClip()
	_, err := fmt.Fprintf(s.out, `<svg xmlns="http://www.w3.org/2000/svg" width="%d" height="%d" viewBox="0 0 %d %d"><defs><clipPath id="plot"><rect x="%d" y="%d" width="%d" height="%d"/></clipPath></defs>`, l.Width, l.Height, l.Width, l.Height, x0, y0, x1-x0, y1-y0)
	if err == nil {
		_, err = s.out.WriteString(`<style>@font-face{font-family:HeligoMono;src:url(data:font/ttf;base64,`)
	}
	if err == nil {
		_, err = s.out.WriteString(svgFont())
	}
	if err == nil {
		_, err = s.out.WriteString(`) format('truetype')}</style>`)
	}
	if err == nil && !l.Transparent {
		_, err = s.out.WriteString(`<rect width="100%" height="100%" fill="white"/>`)
	}
	return s, err
}

func (s *svg) Grid(x, y, u, v int) error {
	_, err := fmt.Fprintf(s.out, `<path stroke="#d9dce0" d="M%d %dL%d %d"/>`, x, y, u, v)
	return err
}
func (s *svg) Text(x, y, size int, label string, vertical bool) error {
	if s.started { // Text after the rows (the title) must not be clipped.
		if _, err := s.out.WriteString(`</g>`); err != nil {
			return err
		}
		s.started = false
	}
	angle := 0
	if vertical {
		angle = -90
	}
	_, err := fmt.Fprintf(s.out, `<text transform="translate(%d %d) rotate(%d)" text-anchor="middle" dominant-baseline="central" font-family="HeligoMono, 'Go Mono', monospace" font-size="%d">`, x, y, angle, size)
	if err != nil {
		return err
	}
	if err = xml.EscapeText(s.out, []byte(label)); err != nil {
		return err
	}
	_, err = s.out.WriteString(`</text>`)
	return err
}

func (s *svg) Stroke(ctx context.Context, l Line) error {
	if !s.started {
		if _, err := s.out.WriteString(`<g clip-path="url(#plot)" fill="none" stroke-linejoin="round">`); err != nil {
			return err
		}
		s.started = true
	}
	c := color.NRGBAModel.Convert(l.Color).(color.NRGBA)
	if _, err := fmt.Fprintf(s.out, `<path stroke="#%02x%02x%02x" stroke-opacity="%.3f" stroke-width="%g" d="M`, c.R, c.G, c.B, float64(c.A)/255, l.Width); err != nil {
		return err
	}
	b := s.buf[:0]
	var prev Point
	for i, p := range l.XYs {
		if i%1024 == 0 {
			if err := ctx.Err(); err != nil {
				return err
			}
		}
		q := s.Project(p)
		if i > 0 && q == prev {
			continue
		}
		prev = q
		if i > 0 {
			b = append(b, ' ')
		}
		b = strconv.AppendFloat(b, q.X, 'f', 2, 64)
		b = append(b, ' ')
		b = strconv.AppendFloat(b, q.Y, 'f', 2, 64)
		if len(b) > 7168 {
			if _, err := s.out.Write(b); err != nil {
				return err
			}
			b = b[:0]
		}
	}
	b = append(b, `"/>`...)
	_, err := s.out.Write(b)
	return err
}
func (s *svg) Flush() error {
	if err := s.out.Flush(); err != nil {
		return err
	}
	if s.zip != nil {
		return s.zip.Flush()
	}
	return nil
}
func (s *svg) Close() error {
	if s.started {
		if _, err := s.out.WriteString(`</g>`); err != nil {
			return err
		}
	}
	if _, err := s.out.WriteString(`</svg>`); err != nil {
		return err
	}
	if err := s.out.Flush(); err != nil {
		return err
	}
	if s.zip != nil {
		return s.zip.Close()
	}
	return nil
}
