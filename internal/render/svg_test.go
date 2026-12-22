package render

import (
	"bytes"
	"encoding/base64"
	"strings"
	"testing"

	"golang.org/x/image/font/gofont/gomono"
)

func TestSVGUsesRasterFont(t *testing.T) {
	var out bytes.Buffer
	l, err := NewLayout(400, 400, 96, 15, "Test", false)
	if err != nil {
		t.Fatal(err)
	}
	c, err := NewSVG(&out, l, false)
	if err != nil {
		t.Fatal(err)
	}
	if err = l.Draw(c); err != nil {
		t.Fatal(err)
	}
	if err = l.DrawTitle(c); err != nil {
		t.Fatal(err)
	}
	if err = c.Close(); err != nil {
		t.Fatal(err)
	}
	svg := out.String()
	const prefix = "data:font/ttf;base64,"
	if strings.Count(svg, prefix) != 1 || !strings.Contains(svg, `font-family="HeligoMono,`) {
		t.Fatal("expected one embedded font used by labels")
	}
	_, tail, _ := strings.Cut(svg, prefix)
	data, _, _ := strings.Cut(tail, ")")
	decoded, err := base64.StdEncoding.DecodeString(data)
	if err != nil || !bytes.Equal(decoded, gomono.TTF) {
		t.Fatal("embedded font differs from PNG font", err)
	}
	t.Logf("embedded font: %d base64 bytes", len(data))
}
