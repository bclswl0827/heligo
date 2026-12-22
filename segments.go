package heligo

import (
	"image/color"
	"math"
	"time"

	"github.com/bclswl0827/heligo/internal/render"
)

type line = render.Line

func (s *rowSampler) lines(row int, opts PlotOptions, c color.Color) []line {
	s.flush()
	ratio := opts.ScaleFactor / math.MaxInt32
	s.xy = append(s.xy[:0], make([]render.Point, len(s.points))...)
	s.output = s.output[:0]
	for i := 0; i < len(s.points); {
		seg := s.points[i].segment
		mean := s.means[seg].value()
		start := i
		for i < len(s.points) && s.points[i].segment == seg {
			p := s.points[i]
			s.xy[i] = render.Point{X: float64(p.offset) / float64(time.Minute), Y: float64(row) + (p.value-mean)*ratio}
			i++
		}
		s.output = append(s.output, line{XYs: s.xy[start:i:i], Color: c, Width: opts.LineWidth})
	}
	return s.output
}
