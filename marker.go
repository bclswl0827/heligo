//go:build gonum

package heligo

import (
	"io"
	"time"

	"gonum.org/v1/plot"
	"gonum.org/v1/plot/plotter"
	"gonum.org/v1/plot/vg"
	vgdraw "gonum.org/v1/plot/vg/draw"
)

// trace lets the first and last rows overshoot the data area by half a row
// pitch, matching the native renderer. plotter.Line clips at the edge.
type trace struct {
	xy    plotter.XYs
	style vgdraw.LineStyle
}

func (t trace) Plot(c vgdraw.Canvas, p *plot.Plot) {
	trX, trY := p.Transforms(&c)
	pts := make([]vg.Point, len(t.xy))
	for i, v := range t.xy {
		pts[i] = vg.Point{X: trX(v.X), Y: trY(v.Y)}
	}
	half := (c.Max.Y - c.Min.Y) / vg.Length(2*max(1, p.Y.Max-p.Y.Min))
	c.Min.Y -= half
	c.Max.Y += half
	c.StrokeLines(t.style, c.ClipLinesXY(pts)...)
}

type hourTickMarker struct{ hoursTickSpan, minutesTickSpan time.Duration }

// Optional adapter for the other formats registered with Gonum.
func (h *Helicorder) writeExtra(size int, format string, dst io.Writer) error {
	p := plot.New()
	p.Add(plotter.NewGrid())
	p.Title.Text = h.title
	p.Title.TextStyle.Font.Size = 20
	p.Title.TextStyle.YAlign = -1.2
	p.Title.TextStyle.Font.Variant = "Mono"
	p.X.Label.TextStyle.Font.Size = 16
	p.X.Label.TextStyle.YAlign = -0.1
	p.X.Label.Padding = 5
	p.X.Label.TextStyle.Font.Variant = "Mono"
	p.Y.Label.TextStyle.Font.Size = 16
	p.Y.Label.TextStyle.YAlign = -0.2
	p.Y.Label.Padding = -1
	p.Y.Label.TextStyle.Font.Variant = "Mono"
	p.X.Label.Text = "TIME (MINUTES)"
	p.Y.Label.Text = "TIME (UTC)"
	p.Y.Tick.Marker = hourTickMarker{h.hoursTickSpan, h.minutesTickSpan}
	for _, l := range h.lines {
		xy := make(plotter.XYs, len(l.XYs))
		for i, v := range l.XYs {
			xy[i] = plotter.XY{X: v.X, Y: v.Y}
		}
		style := plotter.DefaultLineStyle
		style.Color = l.Color
		style.Width = vg.Length(l.Width)
		p.Add(trace{xy, style})
	}
	p.X.Min, p.X.Max = 0, h.minutesTickSpan.Minutes()
	p.Y.Min, p.Y.Max = 0, float64(h.hoursTickSpan/h.minutesTickSpan)
	w, err := p.WriterTo(vg.Length(size), vg.Length(size), format)
	if err != nil {
		return err
	}
	_, err = w.WriteTo(dst)
	return err
}

func (c hourTickMarker) Ticks(min, max float64) []plot.Tick {
	intMin, intMax := int(min), int(max)
	steps := int(time.Hour.Minutes() / c.minutesTickSpan.Minutes())
	ticks := make([]plot.Tick, (intMax-intMin)/steps+1)

	for tick, idx := intMin, 0; tick <= intMax; tick += steps {
		hourValue := int(c.hoursTickSpan.Hours()) - tick/steps
		timeStr := time.Date(0, 0, 0, hourValue, 0, 0, 0, time.UTC).Format("15:04")
		if tick == intMin {
			timeStr = "0"
		}

		ticks[idx] = plot.Tick{Value: float64(tick), Label: timeStr}
		idx++
	}

	return ticks
}
