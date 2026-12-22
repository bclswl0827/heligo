package main

import (
	"io"

	"github.com/bclswl0827/heligo"
	"github.com/bclswl0827/mseedio"
)

// Forward-only reader for an ordered, single-channel MiniSEED file. The
// record length and sample rate are read from each record.
type dataProviderImpl struct {
	reader  io.Reader
	header  mseedio.FixedSection
	pending heligo.SampleBlock
	record  []byte
	started bool
}
