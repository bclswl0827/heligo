package heligo

import (
	"context"
	"errors"
	"fmt"
	"math"
	"time"
)

func (h *Helicorder) Plot(date time.Time, workers, maxSamples int, scaleFactor, lineWidth float64, colorScheme ColorScheme) error {
	return h.PlotContext(context.Background(), date, PlotOptions{Workers: workers, MaxSamples: maxSamples, ScaleFactor: scaleFactor, LineWidth: lineWidth, ColorScheme: colorScheme})
}

func (o PlotOptions) validate() error {
	if o.MaxSamples < 100 || o.Workers < 1 {
		return errors.New("MaxSamples must be at least 100 and Workers positive")
	}
	if !(o.LineWidth >= 0.1) || math.IsInf(o.LineWidth, 0) {
		return errors.New("invalid LineWidth")
	}
	if math.IsNaN(o.ScaleFactor) || math.IsInf(o.ScaleFactor, 0) {
		return errors.New("invalid ScaleFactor")
	}
	if o.Sampling != MinMax && o.Sampling != M4 {
		return errors.New("invalid Sampling")
	}
	return nil
}

func (h *Helicorder) plotTitle(date time.Time) string {
	p := h.dataProvider
	return fmt.Sprintf("%s / %s / %s %s %s %s", p.GetPlotName(), date.UTC().Format("Jan 2, 2006"), p.GetStation(), p.GetChannel(), p.GetNetwork(), p.GetLocation())
}

// PlotContext caches reduced coordinates for repeated Save, Bytes or WriteTo.
// A failed plot leaves the previous plot intact.
func (h *Helicorder) PlotContext(ctx context.Context, date time.Time, opts PlotOptions) error {
	if h == nil || h.dataProvider == nil {
		return errUninitialized
	}
	if err := opts.validate(); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	title := h.plotTitle(date)
	var lines []line
	err := h.rows(ctx, date, opts, func(s *rowSampler) error {
		lines = append(lines, s.output...)
		// Transfer ownership of coordinates to the cached plot.
		s.xy = nil
		return nil
	})
	if err == nil {
		h.title, h.lines = title, lines
	}
	return err
}

type slot struct {
	rowSampler
	done    chan error
	pending bool
}

// A fixed ring bounds in-flight work. Provider reads and output are serial;
// sorting and projection can overlap. Drain in input order before reusing a slot.
func (h *Helicorder) rows(parent context.Context, date time.Time, opts PlotOptions, emit func(*rowSampler) error) error {
	ctx, cancel := context.WithCancel(parent)
	midnight := date.UTC().Truncate(24 * time.Hour)
	group := int(time.Hour / h.minutesTickSpan)
	count := int(h.hoursTickSpan / h.minutesTickSpan)
	if opts.ColorScheme == nil {
		opts.ColorScheme = &defaultColorScheme{}
	}
	slots := make([]slot, min(count, opts.Workers))
	defer func() {
		cancel()
		for i := range slots {
			if slots[i].pending {
				<-slots[i].done
			}
		}
	}()
	for i := 0; i < count+len(slots); i++ {
		s := &slots[i%len(slots)]
		if s.pending {
			err := <-s.done
			s.pending = false
			if err != nil {
				return err
			}
			if err = ctx.Err(); err != nil {
				return err
			}
			if err = emit(&s.rowSampler); err != nil {
				return err
			}
		}
		if i >= count {
			continue
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		start := midnight.Add(time.Duration(i) * h.minutesTickSpan)
		s.reset(h.minutesTickSpan, opts)
		data, err := s.read(ctx, h.dataProvider, start)
		if err != nil {
			return err
		}
		if len(data) == 0 && len(s.means) == 0 {
			continue
		}
		c := opts.ColorScheme.GetColor(group, i%group)
		if c == nil {
			return errors.New("nil waveform color")
		}
		work := func() error {
			if len(data) > 0 {
				if err := s.legacy(ctx, start, data); err != nil {
					return err
				}
			}
			s.lines(count-i, opts, c)
			for _, p := range s.xy {
				if math.IsNaN(p.Y) || math.Abs(p.Y) > math.MaxFloat64/1000000 {
					return errors.New("waveform coordinate overflow")
				}
			}
			return ctx.Err()
		}
		if len(slots) == 1 {
			if err = work(); err != nil {
				return err
			}
			if err = emit(&s.rowSampler); err != nil {
				return err
			}
		} else {
			if s.done == nil {
				s.done = make(chan error, 1)
			}
			s.pending = true
			go func() { s.done <- work() }()
		}
	}
	return ctx.Err()
}
