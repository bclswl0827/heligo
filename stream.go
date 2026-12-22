package heligo

import (
	"context"
	"errors"
	"math"
	"slices"
	"time"
)

func (s *rowSampler) batch(ctx context.Context, start time.Time, points []PlotData) error {
	for i, p := range points {
		if i%1024 == 0 {
			if err := ctx.Err(); err != nil {
				return err
			}
		}
		if err := s.add(p.Time.Sub(start), p.Value); err != nil {
			return err
		}
	}
	return ctx.Err()
}

func (s *rowSampler) block(ctx context.Context, start time.Time, b SampleBlock) error {
	if b.SampleInterval <= 0 {
		return errors.New("sample interval must be positive")
	}
	offset := b.StartTime.Sub(start)
	for i, v := range b.Values {
		if offset >= s.span {
			break
		}
		if i%1024 == 0 {
			if err := ctx.Err(); err != nil {
				return err
			}
		}
		if err := s.add(offset, float64(v)); err != nil {
			return err
		}
		if offset > math.MaxInt64-b.SampleInterval {
			break
		}
		offset += b.SampleInterval
	}
	return ctx.Err()
}

// Provider access is serialized. Streaming callbacks finish consuming each
// batch before returning; only legacy providers hand off a whole owned row.
func (s *rowSampler) read(ctx context.Context, p Metadata, start time.Time) ([]PlotData, error) {
	end := start.Add(s.span)
	switch src := p.(type) {
	case BlockDataProvider:
		return nil, src.StreamBlocks(ctx, start, end, func(b SampleBlock) error { return s.block(ctx, start, b) })
	case StreamingDataProvider:
		return nil, src.StreamPlotData(ctx, start, end, func(data []PlotData) error { return s.batch(ctx, start, data) })
	default:
		return p.(DataProvider).GetPlotData(start, end)
	}
}

func (s *rowSampler) legacy(ctx context.Context, start time.Time, data []PlotData) error {
	compare := func(a, b PlotData) int { return a.Time.Compare(b.Time) }
	if !slices.IsSortedFunc(data, compare) {
		slices.SortStableFunc(data, compare)
	}
	return s.batch(ctx, start, data)
}
