package render

import (
	"context"
	"image"
	"image/color"
	"testing"
)

// A small pixel golden avoids depending on font hinting and PNG compression.
func TestWaveformGolden(t *testing.T) {
	// Without margins to overshoot into, waveforms are clipped to the grid.
	l := Layout{Height: 5, Left: 1, Top: 1, Right: 5, Bottom: 5, Rows: 4, Minutes: 4}
	r := raster{Layout: l, img: image.NewRGBA(image.Rect(0, 0, 7, 7))}
	for _, points := range [][]Point{{{2, 1e9}, {2, -1e9}}, {{0, 2}, {4, 2}}} {
		if err := r.Stroke(context.Background(), Line{XYs: points, Color: color.Black, Width: 1}); err != nil {
			t.Fatal(err)
		}
	}
	want := []string{".......", "...#...", "...#...", ".#####.", "...#...", "...#...", "......."}
	for y, row := range want {
		for x, p := range row {
			if (r.img.RGBAAt(x, y).A == 255) != (p == '#') {
				t.Fatalf("unexpected pixel %d,%d", x, y)
			}
		}
	}
}

// The overshoot bound must stay clear of the title and minute labels.
func TestWaveClipBounds(t *testing.T) {
	title := "AnyShake Observer / Dec 21, 2026 / TNN EHZ TW 00"
	for _, size := range []int{96, 120, 300, 1000, 2000, 4000} {
		for _, rows := range []int{24, 48, 96} {
			l, err := NewLayout(size, size, rows, 24*60/rows, title, false)
			if err != nil {
				t.Fatal(err)
			}
			_, top, _, bottom := l.WaveClip()
			titleInk := float64(l.titleY()) + 0.6*float64(l.titleSize())
			labelInk := float64(l.labelY()) - 0.35*float64(l.axisFont())
			if top > l.Top || bottom < l.Bottom || float64(top) < titleInk || float64(bottom) > labelInk {
				t.Errorf("size %d rows %d: clip %d-%d, grid %d-%d, title ink %.1f, label ink %.1f", size, rows, top, bottom, l.Top, l.Bottom, titleInk, labelInk)
			}
			if half := (l.Bottom - l.Top) / (2 * rows); l.Top-top > half+1 || bottom-l.Bottom > half+1 {
				t.Errorf("size %d rows %d: overshoot exceeds half a row (%d px)", size, rows, half)
			}
		}
	}
}
