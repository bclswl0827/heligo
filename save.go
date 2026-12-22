package heligo

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// RenderFile replaces path only after rendering and closing the file successfully.
// If Format is omitted it is inferred from the filename extension.
func (h *Helicorder) RenderFile(ctx context.Context, date time.Time, o RenderOptions, path string) error {
	ext := strings.TrimPrefix(filepath.Ext(path), ".")
	if o.Format == "" {
		o.Format = ext
	} else if ext != "" && !strings.EqualFold(ext, o.Format) {
		return errors.New("output extension does not match format")
	}
	return writeFile(path, func(w io.Writer) error { return h.Render(ctx, date, o, w) })
}
func (h *Helicorder) Save(size int, path string) error {
	format := strings.TrimPrefix(filepath.Ext(path), ".")
	return writeFile(path, func(w io.Writer) error { return h.WriteTo(size, format, w) })
}
func writeFile(path string, write func(io.Writer) error) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".heligo-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	err = write(f)
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}
