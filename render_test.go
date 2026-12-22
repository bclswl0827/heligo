package heligo

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"image/color"
	"image/png"
	"io"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

type wave struct {
	meta
	hz int
}

func (w wave) GetPlotName() string { return "測試 <a> & b" }
func (w wave) StreamBlocks(ctx context.Context, start, end time.Time, yield func(SampleBlock) error) error {
	var buf [4096]int32
	for i := range buf {
		buf[i] = int32(i%31-15) * 1000000
	}
	interval := time.Second / time.Duration(w.hz)
	for start.Before(end) {
		if err := yield(SampleBlock{start, interval, buf[:]}); err != nil {
			return err
		}
		start = start.Add(time.Duration(len(buf)) * interval)
	}
	return nil
}

func TestStreamingFormats(t *testing.T) {
	h, err := New(wave{hz: 100}, time.Hour, 15*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	date := time.Unix(0, 0)
	o := RenderOptions{Width: 480, Height: 320, ScaleFactor: 10, Transparent: true, Format: SVG}
	var svg bytes.Buffer
	if err = h.Render(ctx, date, o, &svg); err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Labels []string `xml:"text"`
		Paths  []struct {
			D string `xml:"d,attr"`
		} `xml:"g>path"`
	}
	if err = xml.Unmarshal(svg.Bytes(), &doc); err != nil {
		t.Fatal(err)
	}
	if len(doc.Paths) != 4 || !strings.Contains(doc.Labels[len(doc.Labels)-1], "測試 <a> & b") {
		t.Fatal(doc.Labels, len(doc.Paths))
	}
	for _, p := range doc.Paths {
		if len(strings.Fields(p.D)) > 4*(480-7*7) {
			t.Error("automatic budget exceeded")
		}
	}
	if len(h.lines) != 0 {
		t.Fatal("Render populated cache")
	}
	o.Workers = 3
	o.Format = SVGZ
	var zipped bytes.Buffer
	if err = h.Render(ctx, date, o, &zipped); err != nil {
		t.Fatal(err)
	}
	z, err := gzip.NewReader(&zipped)
	if err != nil {
		t.Fatal(err)
	}
	got, err := io.ReadAll(z)
	if err != nil || !bytes.Equal(got, svg.Bytes()) {
		t.Fatal("gzip/order mismatch", err)
	}
	z.Close()
	o.Format = PNG
	o.PNGCompression = png.BestSpeed
	var b bytes.Buffer
	if err = h.Render(ctx, date, o, &b); err != nil {
		t.Fatal(err)
	}
	im, err := png.Decode(&b)
	if err != nil {
		t.Fatal(err)
	}
	if im.Bounds().Dx() != 480 || im.Bounds().Dy() != 320 {
		t.Fatal(im.Bounds())
	}
	if _, _, _, a := im.At(0, 0).RGBA(); a != 0 {
		t.Fatal("background not transparent")
	}
	colored := 0
	for y := 0; y < 320; y++ {
		for x := 0; x < 480; x++ {
			r, g, b, _ := im.At(x, y).RGBA()
			if int64(r)-int64(b) > 10000 || int64(b)-int64(g) > 10000 {
				colored++
				if x < 42 || x > 473 {
					t.Fatal("unclipped pixel", x, y)
				}
			}
		}
	}
	if colored < 100 {
		t.Fatal("missing waveform")
	}
}

// Peaks of the first and last rows may overshoot the grid edge, but only up
// to a bound that keeps them clear of the title and minute labels.
func TestEdgeRowsBounded(t *testing.T) {
	p := batches{read: func(ctx context.Context, start, end time.Time, yield func([]PlotData) error) error {
		if h := start.Hour(); (h != 0 && h != 23) || (h == 0 && start.Minute() != 0) || (h == 23 && start.Minute() != 45) {
			return nil
		}
		// Continuous 1 Hz data: a gap of 1s or more would split the trace.
		data := make([]PlotData, 180)
		for i := range data {
			v := 1e7
			if i%2 == 1 {
				v = -v
			}
			data[i] = PlotData{start.Add(time.Duration(i) * 999 * time.Millisecond), v}
		}
		return yield(data)
	}}
	h, err := New(p, 24*time.Hour, 15*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	l, err := h.layout(RenderOptions{Width: 1000, Height: 1000}, "")
	if err != nil {
		t.Fatal(err)
	}
	o := RenderOptions{Width: 1000, Height: 1000, Format: PNG, ScaleFactor: 500, Transparent: true}
	var buf bytes.Buffer
	if err = h.Render(context.Background(), time.Time{}, o, &buf); err != nil {
		t.Fatal(err)
	}
	im, err := png.Decode(&buf)
	if err != nil {
		t.Fatal(err)
	}
	_, clipTop, _, clipBottom := l.WaveClip()
	if clipTop >= l.Top || clipBottom <= l.Bottom {
		t.Fatalf("no overshoot allowed: clip %d-%d, grid %d-%d", clipTop, clipBottom, l.Top, l.Bottom)
	}
	above, below := 0, 0
	for y := 0; y < 1000; y++ {
		for x := l.Left; x <= l.Right; x++ {
			r, g, b, a := im.At(x, y).RGBA()
			if a == 0 || r == g && g == b {
				continue // Background, grid or text.
			}
			if y < clipTop || y > clipBottom {
				t.Fatalf("waveform pixel %d,%d outside bound %d-%d", x, y, clipTop, clipBottom)
			}
			if y < l.Top {
				above++
			}
			if y > l.Bottom {
				below++
			}
		}
	}
	if above == 0 || below == 0 {
		t.Fatalf("edge rows clipped: %d pixels above grid, %d below", above, below)
	}
	o.Format = SVG
	buf.Reset()
	if err = h.Render(context.Background(), time.Time{}, o, &buf); err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Clip struct {
			Y      int `xml:"y,attr"`
			Height int `xml:"height,attr"`
		} `xml:"defs>clipPath>rect"`
		Text []string `xml:"text"`
	}
	if err = xml.Unmarshal(buf.Bytes(), &doc); err != nil {
		t.Fatal(err)
	}
	if doc.Clip.Y != clipTop || doc.Clip.Y+doc.Clip.Height != clipBottom {
		t.Fatalf("SVG clip %+v, want %d-%d", doc.Clip, clipTop, clipBottom)
	}
	if len(doc.Text) == 0 || !strings.Contains(doc.Text[len(doc.Text)-1], "sta") {
		t.Fatal("title must be drawn after, and outside, the clipped waveform group")
	}
}

// Compare against the data canvas measured on the pre-renderer Gonum build.
func TestLegacyAmplitude(t *testing.T) {
	for _, minutes := range []int{15, 30} {
		for _, height := range []int{300, 1000, 2000} {
			p := batches{read: func(ctx context.Context, start, end time.Time, yield func([]PlotData) error) error {
				if start.Hour() != 12 || start.Minute() != 0 {
					return nil
				}
				return yield([]PlotData{{start, 2000000}, {start.Add(time.Millisecond), -2000000}})
			}}
			h, err := New(p, 24*time.Hour, time.Duration(minutes)*time.Minute)
			if err != nil {
				t.Fatal(err)
			}
			var buf bytes.Buffer
			if err = h.Render(context.Background(), time.Time{}, RenderOptions{Width: height, Height: height, Format: SVG, ScaleFactor: 500}, &buf); err != nil {
				t.Fatal(err)
			}
			var doc struct {
				Paths []struct {
					D string `xml:"d,attr"`
				} `xml:"g>path"`
			}
			if err = xml.Unmarshal(buf.Bytes(), &doc); err != nil || len(doc.Paths) != 1 {
				t.Fatal(err, len(doc.Paths))
			}
			coords := strings.Fields(doc.Paths[0].D)
			if len(coords) != 4 {
				t.Fatal(coords)
			}
			y1, err := strconv.ParseFloat(coords[1], 64)
			if err != nil {
				t.Fatal(err)
			}
			y2, err := strconv.ParseFloat(coords[3], 64)
			if err != nil {
				t.Fatal(err)
			}
			want := 4e6 * 500 / math.MaxInt32 * (float64(height) - 28.193359375 - 47.44921875) / float64(1440/minutes)
			if math.Abs(y2-y1-want) > .02 {
				t.Fatalf("%d min, height %d: peak-to-peak %.3f, want %.3f", minutes, height, y2-y1, want)
			}
		}
	}
}

func TestRowStreamingAndGaps(t *testing.T) {
	var out bytes.Buffer
	calls := 0
	p := batches{read: func(ctx context.Context, start, end time.Time, yield func([]PlotData) error) error {
		if strings.Count(out.String(), `stroke-opacity=`) != calls*2 {
			t.Fatal("previous row not flushed")
		}
		calls++
		for _, offset := range []time.Duration{0, 2 * time.Second} {
			t0 := start.Add(offset)
			if err := yield([]PlotData{{t0, 1}, {t0.Add(time.Millisecond), -1}}); err != nil {
				return err
			}
		}
		return nil
	}}
	h, _ := New(p, time.Hour, 15*time.Minute)
	err := h.Render(context.Background(), time.Time{}, RenderOptions{Width: 400, Height: 400, Format: SVG, ScaleFactor: math.MaxInt32}, &out)
	if err != nil || calls != 4 || strings.Count(out.String(), `stroke-opacity=`) != 8 {
		t.Fatal(err, calls)
	}
}

func TestCachedMatchesDirect(t *testing.T) {
	h, _ := New(wave{hz: 100}, time.Hour, 15*time.Minute)
	date := time.Unix(0, 0)
	if err := h.Plot(date, 2, 500, 10, 1, nil); err != nil {
		t.Fatal(err)
	}
	for _, format := range []string{SVG, PNG} {
		got, err := h.Bytes(400, format)
		if err != nil {
			t.Fatal(err)
		}
		var direct bytes.Buffer
		if err = h.Render(context.Background(), date, RenderOptions{Format: format, Width: 400, Height: 400, ScaleFactor: 10, MaxSamples: 500}, &direct); err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(got, direct.Bytes()) {
			t.Fatal("cached mismatch", format)
		}
	}
}

type writerFunc func([]byte) (int, error)

func (f writerFunc) Write(b []byte) (int, error) { return f(b) }
func TestInvalidInputs(t *testing.T) {
	var provider *blocks
	if _, err := New(provider, time.Hour, 15*time.Minute); err == nil {
		t.Fatal("accepted typed nil provider")
	}
	var zero Helicorder
	if err := zero.Plot(time.Time{}, 1, 100, 1, 1, nil); !errors.Is(err, errUninitialized) {
		t.Fatal(err)
	}
	if err := zero.Render(context.Background(), time.Time{}, RenderOptions{}, io.Discard); !errors.Is(err, errUninitialized) {
		t.Fatal(err)
	}
	if err := zero.WriteTo(400, SVG, io.Discard); !errors.Is(err, errUninitialized) {
		t.Fatal(err)
	}
	h, err := New(new(blocks), time.Hour, 15*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if err = h.WriteTo(400, "pdf", nil); err == nil {
		t.Fatal("accepted nil writer")
	}
	if err = h.WriteTo(-1, "pdf", io.Discard); err == nil {
		t.Fatal("accepted negative size")
	}
}

func TestCancelDuringFinalWrite(t *testing.T) {
	h, err := New(new(blocks), time.Hour, 15*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	err = h.Render(ctx, time.Time{}, RenderOptions{Width: 300, Height: 300, Format: SVG}, writerFunc(func(b []byte) (int, error) {
		if bytes.Contains(b, []byte("</svg>")) {
			cancel()
		}
		return len(b), nil
	}))
	if !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestRenderErrors(t *testing.T) {
	sentinel := errors.New("broken")
	h, _ := New(wave{hz: 100}, time.Hour, 15*time.Minute)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	o := RenderOptions{Width: 300, Height: 300, ScaleFactor: 10, Workers: 3}
	for _, format := range []string{SVG, SVGZ, PNG} {
		o.Format = format
		err := h.Render(ctx, time.Time{}, o, writerFunc(func([]byte) (int, error) { return 0, sentinel }))
		if !errors.Is(err, sentinel) {
			t.Fatal(err)
		}
	}
	o.Format = SVG
	err := h.Render(ctx, time.Time{}, o, writerFunc(func(b []byte) (int, error) { cancel(); return len(b), nil }))
	if !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "file.svg")
	if err = os.WriteFile(path, []byte("old"), 0600); err != nil {
		t.Fatal(err)
	}
	if err = h.RenderFile(ctx, time.Time{}, o, path); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(path); err != nil || string(b) != "old" {
		t.Fatal(err, string(b))
	}
	for _, bad := range []RenderOptions{{Width: -1, Height: 100, Format: SVG}, {Width: 100, Height: 100, Format: "bad"}, {Width: 100000, Height: 100000, Format: PNG}, {Width: 200, Height: 200, Format: PNG, PNGCompression: 12}} {
		if err = h.Render(context.Background(), time.Time{}, bad, io.Discard); err == nil {
			t.Fatal("accepted", bad)
		}
	}
}

// Same deterministic 24-hour signal and row budget for both backends.
type outputMeter struct {
	start time.Time
	first time.Duration
	size  int
}

func (m *outputMeter) Write(p []byte) (int, error) {
	if m.size == 0 {
		m.first = time.Since(m.start)
	}
	m.size += len(p)
	return len(p), nil
}

func benchmarkPlot(b *testing.B, format string, gonum bool) {
	h, _ := New(wave{hz: 100}, 24*time.Hour, 15*time.Minute)
	opts := RenderOptions{Width: 1000, Height: 1000, Format: format, ScaleFactor: 1, MaxSamples: 2000}
	b.ReportAllocs()
	var latency time.Duration
	var size int
	for i := 0; i < b.N; i++ {
		var dst = outputMeter{start: time.Now()}
		var err error
		if gonum {
			// 750 points at Gonum's default 96 dpi is 1000 pixels.
			width := 1.
			length := 1000
			if format == PNG {
				length = 750
				width = .75
			}
			if err = h.Plot(time.Time{}, 1, 2000, 1, width, nil); err == nil {
				err = h.writeExtra(length, format, &dst)
			}
		} else {
			err = h.Render(context.Background(), time.Time{}, opts, &dst)
		}
		if err != nil {
			b.Fatal(err)
		}
		latency += dst.first
		size = dst.size
	}
	b.ReportMetric(float64(size), "output-B")
	b.ReportMetric(float64(latency.Microseconds())/float64(b.N), "first-us")
}
func BenchmarkRenderConcurrent(b *testing.B) {
	h, _ := New(wave{hz: 100}, time.Hour, 15*time.Minute)
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			if err := h.Render(context.Background(), time.Time{}, RenderOptions{Width: 1000, Height: 1000, Format: SVG, ScaleFactor: 1}, io.Discard); err != nil {
				b.Error(err)
			}
		}
	})
}
func BenchmarkRender24Hours(b *testing.B) {
	for _, format := range []string{SVG, PNG} {
		b.Run(format, func(b *testing.B) { benchmarkPlot(b, format, false) })
	}
}
func BenchmarkRenderSizes(b *testing.B) {
	for _, size := range []int{1000, 2000, 4000} {
		for _, format := range []string{SVG, PNG} {
			b.Run(fmt.Sprintf("%s/%d", format, size), func(b *testing.B) {
				h, _ := New(wave{hz: 200}, time.Hour, 15*time.Minute)
				o := RenderOptions{Width: size, Height: size, Format: format, ScaleFactor: 1}
				b.ReportAllocs()
				for i := 0; i < b.N; i++ {
					if err := h.Render(context.Background(), time.Time{}, o, io.Discard); err != nil {
						b.Fatal(err)
					}
				}
			})
		}
	}
}

// Ensure color handling includes translucent non-premultiplied colors.
type translucent struct{}

func (translucent) GetColor(int, int) color.Color { return color.NRGBA{255, 0, 0, 128} }
func TestFlatColor(t *testing.T) {
	h, _ := New(new(blocks), time.Hour, 15*time.Minute)
	var buf bytes.Buffer
	if err := h.Render(context.Background(), time.Time{}, RenderOptions{Width: 200, Height: 200, Format: SVG, ColorScheme: translucent{}}, &buf); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(buf.String(), `stroke="#ff0000" stroke-opacity="0.502"`) {
		t.Fatal("wrong rgba")
	}
}
