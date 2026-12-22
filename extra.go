//go:build !gonum

package heligo

import (
	"fmt"
	"io"
)

func (*Helicorder) writeExtra(_ int, format string, _ io.Writer) error {
	return fmt.Errorf("unsupported format %q; use svg, svgz, png or build with -tags gonum for additional formats", format)
}
