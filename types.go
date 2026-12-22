package heligo

import (
	"context"
	"image/color"
	"image/png"
	"time"
)

type PlotData struct {
	Time  time.Time
	Value float64
}

// Metadata is common to all providers.
type Metadata interface {
	GetPlotName() string
	GetStation() string
	GetNetwork() string
	GetChannel() string
	GetLocation() string
}

// DataProvider is the original, whole-row interface.
type DataProvider interface {
	Metadata
	GetPlotData(start, end time.Time) ([]PlotData, error)
}

// StreamingDataProvider yields ordered batches in [start,end). Call yield
// synchronously, stop on error and reuse the buffer only after yield returns.
type StreamingDataProvider interface {
	Metadata
	StreamPlotData(ctx context.Context, start, end time.Time, yield func([]PlotData) error) error
}

// SampleBlock contains evenly spaced samples starting at StartTime.
type SampleBlock struct {
	StartTime      time.Time
	SampleInterval time.Duration
	Values         []int32
}

// BlockDataProvider follows the same callback contract as StreamingDataProvider.
// Blocks may straddle row boundaries; only samples in [start,end) are used.
type BlockDataProvider interface {
	Metadata
	StreamBlocks(ctx context.Context, start, end time.Time, yield func(SampleBlock) error) error
}

// Sampling selects the points kept in each time bucket.
type Sampling int

const (
	MinMax Sampling = iota // minimum and maximum
	M4                     // first, minimum, maximum and last
)

// PlotOptions controls row processing. MaxSamples bounds the whole row.
type PlotOptions struct {
	Workers, MaxSamples    int
	ScaleFactor, LineWidth float64
	ColorScheme            ColorScheme
	Sampling               Sampling
}

type Helicorder struct {
	// Cached only by Plot/PlotContext, never by Render.
	title string
	lines []line
	// hoursTickSpan is the number of hours
	// between ticks on the Y-axis
	hoursTickSpan time.Duration
	// minutesTickSpan is the number of minutes
	// between ticks on the X-axis
	minutesTickSpan time.Duration
	// Data provider interface
	// should implemented by user
	dataProvider Metadata
}

type ColorScheme interface {
	GetColor(groups, index int) color.Color
}

const (
	SVG  = "svg"
	SVGZ = "svgz"
	PNG  = "png"
)

// RenderOptions describes a single output. Sizes and line widths are in pixels.
// Zero Workers, LineWidth and MaxSamples select 1, 1 and automatic sampling.
type RenderOptions struct {
	Width, Height          int
	Format                 string
	Workers, MaxSamples    int
	ScaleFactor, LineWidth float64
	ColorScheme            ColorScheme
	Sampling               Sampling
	Transparent            bool
	PNGCompression         png.CompressionLevel
}
