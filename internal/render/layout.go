// Package render draws helicorder rows without retaining the complete plot.
package render

import (
	"context"
	"errors"
	"fmt"
	"image/color"
	"math"
	"strconv"
)

type Point struct{ X, Y float64 }
type Line struct {
	XYs   []Point
	Color color.Color
	Width float64
}

type Layout struct {
	Width, Height, Rows, Minutes   int
	Title                          string
	Transparent                    bool
	Left, Top, Right, Bottom, Font int
}

func NewLayout(w, h, rows, minutes int, title string, transparent bool) (Layout, error) {
	if w < 96 || h < 96 || w > 100000 || h > 100000 {
		return Layout{}, errors.New("output dimensions must be between 96 and 100000 pixels")
	}
	f := max(7, min(32, min(w, h)/50, w/16))
	// The original Gonum layout reserved 28.193 points above the data
	// and 47.449 below it. Round the total once for integer pixel bounds.
	// Keep this fixed rather than scaling the row pitch with the font.
	top, bottom := 28, 48
	if h < 152 { // Keep at least half of a thumbnail for the traces.
		top = h * 28 / 152
		bottom = h/2 - top
	}
	return Layout{w, h, rows, minutes, title, transparent, 6 * f, top, w - f, h - bottom, f}, nil
}

type Canvas interface {
	Grid(x1, y1, x2, y2 int) error
	Text(x, y, size int, label string, vertical bool) error
	Stroke(context.Context, Line) error
	Flush() error
	Close() error
}

func (l Layout) Project(p Point) Point {
	return Point{float64(l.Left) + p.X*float64(l.Right-l.Left)/float64(l.Minutes), float64(l.Top) + (float64(l.Rows)-p.Y)*float64(l.Bottom-l.Top)/float64(l.Rows)}
}

func (l Layout) titleSize() int {
	return min(20, l.Font*5/4, max(6, l.Width*3/(2*max(1, len([]rune(l.Title))))))
}

// WaveClip bounds waveforms. Horizontally it is the plot area. The first and
// last rows sit on the grid edges, so peaks may overshoot the grid by at
// most half a row pitch, and never into the title or minute labels.
func (l Layout) WaveClip() (left, top, right, bottom int) {
	half := float64(l.Bottom-l.Top) / float64(max(1, 2*l.Rows))
	// Measured Go Mono ink: descenders reach 0.6 em below the title center,
	// tick digits start 0.35 em above the label center. Keep 2 px clear.
	titleBottom := float64(l.titleY()) + 0.6*float64(l.titleSize()) + 2
	labelTop := float64(l.labelY()) - 0.35*float64(l.axisFont()) - 2
	top = int(math.Ceil(max(float64(l.Top)-half, titleBottom)))
	bottom = int(math.Floor(min(float64(l.Bottom)+half, labelTop)))
	return l.Left, min(max(0, top), l.Top), l.Right, max(min(l.Height, bottom), l.Bottom)
}

func (l Layout) titleY() int   { return l.Top * 5 / 14 }
func (l Layout) axisFont() int { return min(l.Font, 16) }
func (l Layout) labelY() int   { return l.Bottom + (l.Height-l.Bottom)/4 }

// DrawTitle runs after the rows so peaks above the first row do not hide it.
func (l Layout) DrawTitle(c Canvas) error {
	// Gonum placed the title baseline about 17 of the 28 top-margin points
	// down, leaving room for descenders above the first row. Centering at
	// Top/2 put the baseline 4 px lower and halved that gap.
	return c.Text(l.Width/2, l.titleY(), l.titleSize(), l.Title, false)
}

// Draw renders the axes and grid. Call DrawTitle after the waveforms.
func (l Layout) Draw(c Canvas) error {
	f := l.Font
	axisFont := l.axisFont()
	margin := l.Height - l.Bottom
	if err := c.Text((l.Left+l.Right)/2, l.Height-margin/4, axisFont, "TIME (MINUTES)", false); err != nil {
		return err
	}
	if err := c.Text(f, (l.Top+l.Bottom)/2, f, "TIME (UTC)", true); err != nil {
		return err
	}
	steps := min(l.Minutes, max(1, (l.Right-l.Left)/(3*f)))
	for l.Minutes%steps != 0 {
		steps--
	}
	for i := 0; i <= steps; i++ {
		x := l.Left + i*(l.Right-l.Left)/steps
		if err := c.Grid(x, l.Top, x, l.Bottom); err != nil {
			return err
		}
		if err := c.Text(x, l.labelY(), axisFont, strconv.Itoa(i*l.Minutes/steps), false); err != nil {
			return err
		}
	}
	hours := l.Rows * l.Minutes / 60
	step := max(1, int(math.Ceil(float64(hours*2*f)/float64(l.Bottom-l.Top))))
	for i := 0; i <= hours; i++ {
		if i%step != 0 && i != hours {
			continue
		}
		if i != hours && hours-i < step {
			continue
		}
		y := l.Top + i*(l.Bottom-l.Top)/hours
		if err := c.Grid(l.Left, y, l.Right, y); err != nil {
			return err
		}
		if err := c.Text(4*f, y, f, fmt.Sprintf("%02d:00", i), false); err != nil {
			return err
		}
	}
	return c.Flush()
}

// DrawLines never retains the caller's coordinate storage.
func DrawLines(ctx context.Context, c Canvas, lines []Line) error {
	for _, l := range lines {
		if err := ctx.Err(); err != nil {
			return err
		}
		if len(l.XYs) < 2 {
			continue
		}
		if err := c.Stroke(ctx, l); err != nil {
			return err
		}
	}
	return c.Flush()
}
