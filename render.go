package heligo

import (
	"context"
	"errors"
	"io"
	"strings"
	"time"

	"github.com/bclswl0827/heligo/internal/render"
)

type contextWriter struct {
	context.Context
	io.Writer
}

func (w contextWriter) Write(b []byte) (int, error) {
	if err := w.Err(); err != nil {
		return 0, err
	}
	n, err := w.Writer.Write(b)
	if n != len(b) && err == nil {
		err = io.ErrShortWrite
	}
	return n, err
}

func (h *Helicorder) layout(o RenderOptions, title string) (render.Layout, error) {
	return render.NewLayout(o.Width, o.Height, int(h.hoursTickSpan/h.minutesTickSpan), int(h.minutesTickSpan/time.Minute), title, o.Transparent)
}

func draw(ctx context.Context, dst io.Writer, o RenderOptions, l render.Layout, rows func(render.Canvas) error) error {
	if dst == nil {
		return errors.New("nil output writer")
	}
	w := contextWriter{ctx, dst}
	var c render.Canvas
	var err error
	switch strings.ToLower(o.Format) {
	case SVG, SVGZ:
		c, err = render.NewSVG(w, l, strings.EqualFold(o.Format, SVGZ))
	case PNG:
		c, err = render.NewPNG(w, l, o.PNGCompression)
	default:
		return errors.New("Render supports svg, svgz and png")
	}
	if err != nil {
		return err
	}
	if err = l.Draw(c); err != nil {
		return err
	}
	if err = rows(c); err != nil {
		return err
	}
	if err = l.DrawTitle(c); err != nil {
		return err
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	if err = c.Close(); err != nil {
		return err
	}
	return ctx.Err()
}

// Render consumes the provider once without changing the cached plot.
// SVG and SVGZ stream rows to dst. On error dst may contain partial output.
// PNG retains one RGBA image and encodes it after the last row.
func (h *Helicorder) Render(ctx context.Context, date time.Time, o RenderOptions, dst io.Writer) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if h == nil || h.dataProvider == nil {
		return errUninitialized
	}
	l, err := h.layout(o, h.plotTitle(date))
	if err != nil {
		return err
	}
	if o.Workers == 0 {
		o.Workers = 1
	}
	if o.LineWidth == 0 {
		o.LineWidth = 1
	}
	if o.MaxSamples == 0 {
		n := 2
		if o.Sampling == M4 {
			n = 4
		}
		o.MaxSamples = max(100, n*(l.Right-l.Left))
	}
	opts := PlotOptions{Workers: o.Workers, MaxSamples: o.MaxSamples, ScaleFactor: o.ScaleFactor, LineWidth: o.LineWidth, ColorScheme: o.ColorScheme, Sampling: o.Sampling}
	if err = opts.validate(); err != nil {
		return err
	}
	return draw(ctx, dst, o, l, func(c render.Canvas) error {
		return h.rows(ctx, date, opts, func(s *rowSampler) error { return render.DrawLines(ctx, c, s.output) })
	})
}
