//go:build gonum

package heligo

import (
	"bytes"
	"testing"
	"time"
)

func TestPDF(t *testing.T) {
	h, _ := New(new(blocks), time.Hour, 15*time.Minute)
	if err := h.Plot(time.Time{}, 1, 100, 1, 1, nil); err != nil {
		t.Fatal(err)
	}
	pdf, err := h.Bytes(400, "pdf")
	if err != nil || !bytes.HasPrefix(pdf, []byte("%PDF")) {
		t.Fatal(err)
	}
}
func BenchmarkGonum24Hours(b *testing.B) {
	for _, format := range []string{SVG, PNG} {
		b.Run(format, func(b *testing.B) { benchmarkPlot(b, format, true) })
	}
}
