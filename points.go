package heligo

import (
	"errors"
	"math"
	"time"

	"github.com/bclswl0827/heligo/internal/render"
)

// The row starts in lossless mode. On overflow, compact its prefix in
// place, then keep only the current bucket and completed extrema.
type sample struct {
	offset  time.Duration
	value   float64
	segment int
}

type rowSampler struct {
	xy                      []render.Point
	output                  []line
	span                    time.Duration
	limit, buckets          int
	points                  []sample
	means                   []average
	last                    time.Duration
	reduced, m4, highFirst  bool
	bucket                  int
	first, low, high, final sample
}

func (s *rowSampler) reset(span time.Duration, opts PlotOptions) {
	width := 2
	if opts.Sampling == M4 {
		width = 4
	}
	*s = rowSampler{xy: s.xy, output: s.output, span: span, limit: opts.MaxSamples, buckets: opts.MaxSamples / width,
		points: s.points[:0], means: s.means[:0], bucket: -1, m4: opts.Sampling == M4}
}

func (s *rowSampler) add(offset time.Duration, value float64) error {
	if offset < 0 || offset >= s.span {
		return nil
	}
	if math.IsNaN(value) || math.IsInf(value, 0) {
		return errors.New("non-finite sample")
	}
	if offset < s.last {
		return errors.New("stream samples must be ordered by time")
	}
	if len(s.means) == 0 || offset-s.last >= time.Second {
		s.means = append(s.means, average{})
	}
	s.last = offset
	segment := len(s.means) - 1
	s.means[segment].add(value)
	p := sample{offset, value, segment}
	if !s.reduced {
		if s.points == nil {
			// Allocate lazily so empty rows cost nothing. Cap the initial
			// reservation for callers setting a very large upper bound.
			s.points = make([]sample, 0, min(s.limit, 16384))
		}
		if len(s.points) < s.limit {
			s.points = append(s.points, p)
			return nil
		}
		raw := s.points
		s.points = s.points[:0]
		s.reduced = true
		// Each closed bucket emits at most as many points as it consumed.
		for _, v := range raw {
			s.aggregate(v)
		}
	}
	s.aggregate(p)
	return nil
}

func (s *rowSampler) aggregate(p sample) {
	i := int(float64(p.offset) * float64(s.buckets) / float64(s.span))
	if i != s.bucket {
		s.flush()
		s.bucket = i
		s.first, s.low, s.high = p, p, p
	}
	if p.value < s.low.value {
		s.low = p
		s.highFirst = true
	}
	// Prefer the last equal maximum to preserve flat lines.
	if p.value >= s.high.value {
		s.high = p
		s.highFirst = false
	}
	s.final = p
}

func (s *rowSampler) flush() {
	if s.bucket < 0 {
		return
	}
	a, b := s.low, s.high
	if s.highFirst {
		a, b = b, a
	}
	if s.m4 && s.first != a {
		s.points = append(s.points, s.first)
	}
	s.points = append(s.points, a)
	if a != b {
		s.points = append(s.points, b)
	}
	if s.m4 && s.final != b {
		s.points = append(s.points, s.final)
	}
	s.bucket = -1
}
