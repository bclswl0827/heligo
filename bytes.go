package heligo

import (
	"bytes"
	"context"
	"errors"
	"io"
	"strings"

	"github.com/bclswl0827/heligo/internal/render"
)

func (h *Helicorder) Bytes(size int, format string) ([]byte, error) {
	var buf bytes.Buffer
	if err := h.WriteTo(size, format, &buf); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func (h *Helicorder) WriteTo(size int, format string, dst io.Writer) error {
	if h == nil || h.dataProvider == nil {
		return errUninitialized
	}
	if dst == nil {
		return errors.New("nil output writer")
	}
	if size <= 0 {
		return errors.New("output size must be positive")
	}
	format = strings.ToLower(format)
	switch format {
	case SVG, SVGZ, PNG:
		o := RenderOptions{Width: size, Height: size, Format: format}
		l, err := h.layout(o, h.title)
		if err != nil {
			return err
		}
		ctx := context.Background()
		return draw(ctx, dst, o, l, func(c render.Canvas) error { return render.DrawLines(ctx, c, h.lines) })
	default:
		return h.writeExtra(size, format, dst)
	}
}
