package heligo

import (
	"context"
	"errors"
	"fmt"
	"math"
	"testing"
	"time"
)

type meta struct{}

func (meta) GetPlotName() string { return "test" }
func (meta) GetNetwork() string  { return "net" }
func (meta) GetStation() string  { return "sta" }
func (meta) GetChannel() string  { return "ch" }
func (meta) GetLocation() string { return "loc" }

type batches struct {
	meta
	read func(context.Context, time.Time, time.Time, func([]PlotData) error) error
}

func (p batches) StreamPlotData(ctx context.Context, start, end time.Time, yield func([]PlotData) error) error {
	return p.read(ctx, start, end, yield)
}

type legacyProvider struct{ meta }

func (legacyProvider) GetPlotData(start, end time.Time) ([]PlotData, error) {
	return []PlotData{{end, 99}, {start.Add(time.Millisecond), 2}, {start, 1}}, nil
}

type blocks struct {
	legacyProvider
	calls int
}

func (p *blocks) StreamBlocks(ctx context.Context, start, end time.Time, yield func(SampleBlock) error) error {
	p.calls++
	return yield(SampleBlock{start.Add(-time.Millisecond), time.Millisecond, []int32{99, 1, 2}})
}

func TestProviders(t *testing.T) {
	block := new(blocks)
	for _, p := range []Metadata{block, legacyProvider{}, batches{read: func(ctx context.Context, start, end time.Time, yield func([]PlotData) error) error {
		buf := []PlotData{{start, 1}}
		if err := yield(buf); err != nil {
			return err
		}
		buf[0] = PlotData{start.Add(time.Millisecond), 2}
		return yield(buf)
	}}} {
		h, err := New(p, time.Hour, 15*time.Minute)
		if err != nil {
			t.Fatal(err)
		}
		if err = h.Plot(time.Time{}, 2, 100, 1, 1, nil); err != nil {
			t.Fatal(err)
		}
		if _, err = h.Bytes(300, "svg"); err != nil {
			t.Fatal(err)
		}
	}
	if block.calls != 4 {
		t.Fatalf("block calls %d", block.calls)
	}
}

func TestSampler(t *testing.T) {
	for _, mode := range []Sampling{MinMax, M4} {
		var s rowSampler
		s.reset(time.Minute, PlotOptions{Sampling: mode, MaxSamples: 100})
		for i := 0; i < 120; i++ {
			v := 0.
			if i == 3 {
				v = 1000
			}
			if i == 112 {
				v = -500
			}
			if err := s.add(time.Duration(i)*time.Millisecond, v); err != nil {
				t.Fatal(err)
			}
		}
		s.flush()
		want := []float64{1000, -500}
		if mode == M4 {
			want = []float64{0, 1000, -500, 0}
		}
		if len(s.points) != len(want) {
			t.Fatal(s.points)
		}
		for i, v := range want {
			if s.points[i].value != v {
				t.Fatal(s.points)
			}
		}
		if s.means[0].value() != 500.0/120 {
			t.Fatal(s.means)
		}
	}
}

func TestGapAndBounds(t *testing.T) {
	var s rowSampler
	opts := PlotOptions{MaxSamples: 100, ScaleFactor: math.MaxInt32}
	s.reset(time.Minute, opts)
	ctx := context.Background()
	start := time.Unix(0, 0)
	for _, b := range []SampleBlock{
		{start.Add(-time.Millisecond), time.Millisecond, []int32{99, 1, 3}},
		{start.Add(time.Second + time.Millisecond), time.Millisecond, []int32{10, 14}},
		{start.Add(time.Minute), time.Millisecond, []int32{99}},
	} {
		if err := s.block(ctx, start, b); err != nil {
			t.Fatal(err)
		}
	}
	lines := s.lines(1, opts, nil)
	if len(lines) != 2 || len(lines[0].XYs) != 2 || lines[0].XYs[0].Y != 0 || lines[1].XYs[1].Y != 3 {
		t.Fatal(lines)
	}
	for _, mode := range []Sampling{MinMax, M4} {
		opts.Sampling = mode
		s.reset(15*time.Minute, opts)
		for i := 0; i < 900; i++ {
			for j := 0; j < 5; j++ {
				if err := s.add(time.Duration(i)*1100*time.Millisecond+time.Duration(j)*time.Millisecond, float64(j)); err != nil {
					t.Fatal(err)
				}
			}
		}
		s.flush()
		if len(s.points) > opts.MaxSamples || len(s.means) < 800 {
			t.Fatal(len(s.points), len(s.means))
		}
	}
}

func TestStreamFailure(t *testing.T) {
	sentinel := errors.New("provider failed")
	calls := 0
	p := batches{read: func(ctx context.Context, start, end time.Time, yield func([]PlotData) error) error {
		calls++
		if calls == 2 {
			return sentinel
		}
		return yield([]PlotData{{start, 1}})
	}}
	h, err := New(p, time.Hour, 15*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	opts := PlotOptions{MaxSamples: 100, Workers: 2, LineWidth: 1}
	if err = h.PlotContext(context.Background(), time.Time{}, opts); err != sentinel || h.title != "" {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err = h.PlotContext(ctx, time.Time{}, opts); !errors.Is(err, context.Canceled) || calls != 2 {
		t.Fatal(err)
	}
	var s rowSampler
	s.reset(time.Minute, opts)
	if err = s.add(time.Second, 1); err != nil {
		t.Fatal(err)
	}
	if err = s.add(0, 1); err == nil {
		t.Fatal("accepted reversed samples")
	}
	if err = s.block(context.Background(), time.Time{}, SampleBlock{}); err == nil {
		t.Fatal("accepted zero interval")
	}
}

func TestBlockReuse(t *testing.T) {
	var s rowSampler
	start := time.Unix(0, 0)
	block := SampleBlock{start, time.Millisecond, make([]int32, 4096)}
	allocs := testing.AllocsPerRun(20, func() {
		s.reset(time.Minute, PlotOptions{MaxSamples: 100})
		if err := s.block(context.Background(), start, block); err != nil {
			t.Fatal(err)
		}
		s.flush()
	})
	if allocs != 0 {
		t.Fatalf("warmed sampler allocated %v times per block", allocs)
	}
}

func BenchmarkBlockRow(b *testing.B) {
	for _, hz := range []int{100, 1000, 10000} {
		b.Run(fmt.Sprintf("%dHz", hz), func(b *testing.B) {
			ctx := context.Background()
			start := time.Unix(0, 0)
			values := make([]int32, 4096)
			opts := PlotOptions{MaxSamples: 10000, ScaleFactor: 500, LineWidth: 1}
			var s rowSampler
			b.ReportAllocs()
			b.ResetTimer()
			for n := 0; n < b.N; n++ {
				s.reset(15*time.Minute, opts)
				interval := time.Second / time.Duration(hz)
				for i := 0; i < hz*900; i += len(values) {
					if err := s.block(ctx, start, SampleBlock{start.Add(time.Duration(i) * interval), interval, values}); err != nil {
						b.Fatal(err)
					}
				}
				if len(s.lines(1, opts, nil)) != 1 {
					b.Fatal("missing line")
				}
			}
		})
	}
}
