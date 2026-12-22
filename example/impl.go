package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"strings"
	"time"

	"github.com/bclswl0827/heligo"
	"github.com/bclswl0827/mseedio"
)

// SEED requires records of at least 256 bytes. Read that much first to find
// Blockette 1000, then read the remainder of the record.
const (
	minRecordLength = 256
	maxRecordLength = 1 << 20
)

func (d *dataProviderImpl) GetPlotName() string { return "AnyShake Observer" }

// SEED pads codes with spaces; mseedio keeps the padding.
func (d *dataProviderImpl) GetStation() string  { return strings.TrimSpace(d.header.StationCode) }
func (d *dataProviderImpl) GetChannel() string  { return strings.TrimSpace(d.header.ChannelCode) }
func (d *dataProviderImpl) GetNetwork() string  { return strings.TrimSpace(d.header.NetworkCode) }
func (d *dataProviderImpl) GetLocation() string { return strings.TrimSpace(d.header.LocationCode) }

// sampleInterval converts the SEED sample rate factor and multiplier.
func sampleInterval(factor, multiplier int32) (time.Duration, error) {
	f, m := float64(factor), float64(multiplier)
	var rate float64
	switch {
	case factor > 0 && multiplier > 0:
		rate = f * m
	case factor > 0 && multiplier < 0:
		rate = -f / m
	case factor < 0 && multiplier > 0:
		rate = -m / f
	case factor < 0 && multiplier < 0:
		rate = 1 / (f * m)
	default:
		return 0, fmt.Errorf("unsupported sample rate factor %d, multiplier %d", factor, multiplier)
	}
	interval := time.Duration(math.Round(float64(time.Second) / rate))
	if interval <= 0 {
		return 0, fmt.Errorf("sample rate %g Hz is too high", rate)
	}
	return interval, nil
}

// recordLength finds Blockette 1000 in a record prefix. Like mseedio, use the
// first blockette offset (always 48) to detect the byte order.
func recordLength(head []byte) (int, error) {
	var order binary.ByteOrder = binary.BigEndian
	if order.Uint16(head[46:48]) != mseedio.FIXED_SECTION_LENGTH {
		order = binary.LittleEndian
		if order.Uint16(head[46:48]) != mseedio.FIXED_SECTION_LENGTH {
			return 0, errors.New("invalid MiniSEED fixed header")
		}
	}
	// Each blockette must advance, which also prevents cycles.
	for off := int(order.Uint16(head[46:48])); off != 0; {
		if off+7 > len(head) {
			return 0, errors.New("blockette 1000 is outside the first 256 bytes")
		}
		if order.Uint16(head[off:]) == 1000 {
			exp := int(head[off+6])
			if exp < 8 || exp > 20 {
				return 0, fmt.Errorf("invalid record length 2^%d", exp)
			}
			return 1 << exp, nil
		}
		next := int(order.Uint16(head[off+2:]))
		if next != 0 && next <= off {
			return 0, errors.New("invalid blockette chain")
		}
		off = next
	}
	return 0, errors.New("blockette 1000 not found")
}

func (d *dataProviderImpl) next() error {
	if cap(d.record) < minRecordLength {
		d.record = make([]byte, minRecordLength, 4096)
	}
	record := d.record[:minRecordLength]
	if _, err := io.ReadFull(d.reader, record); err != nil {
		return err
	}
	size, err := recordLength(record)
	if err != nil {
		return err
	}
	if size > maxRecordLength {
		return fmt.Errorf("record length %d is too large", size)
	}
	if cap(record) < size {
		record = append(make([]byte, 0, size), record...)
	}
	record = record[:size]
	if _, err := io.ReadFull(d.reader, record[minRecordLength:]); err != nil {
		if err == io.EOF {
			err = io.ErrUnexpectedEOF
		}
		return err
	}
	d.record = record

	// mseedio calls io.ReadAll internally, so pass exactly one record.
	var data mseedio.MiniSeedData
	if err := data.ReadFromReader(bytes.NewReader(record)); err != nil {
		return err
	}
	if len(data.Series) != 1 {
		return errors.New("expected one MiniSEED record")
	}
	rec := data.Series[0]
	if d.started && (rec.FixedSection.NetworkCode != d.header.NetworkCode ||
		rec.FixedSection.StationCode != d.header.StationCode ||
		rec.FixedSection.LocationCode != d.header.LocationCode ||
		rec.FixedSection.ChannelCode != d.header.ChannelCode) {
		return errors.New("example provider requires a single-channel MiniSEED file")
	}
	interval, err := sampleInterval(rec.FixedSection.SampleFactor, rec.FixedSection.SampleMultiplier)
	if err != nil {
		return err
	}
	if !rec.FixedSection.StartTime.After(d.pending.StartTime) && d.started {
		return errors.New("example provider requires records ordered by time")
	}
	d.header, d.started = rec.FixedSection, true

	// SampleBlock is integer-only. INT16, INT24, INT32, Steim-1 and Steim-2
	// decode to int32. Float and ASCII records need a PlotData provider.
	values := d.pending.Values[:0]
	for _, v := range rec.DataSection.Decoded {
		sample, ok := v.(int32)
		if !ok {
			return fmt.Errorf("encoding %d is not supported by the block example", rec.BlocketteSection.EncodingFormat)
		}
		values = append(values, sample)
	}
	d.pending = heligo.SampleBlock{StartTime: rec.FixedSection.StartTime, SampleInterval: interval, Values: values}
	return nil
}

func (d *dataProviderImpl) StreamBlocks(ctx context.Context, start, end time.Time, yield func(heligo.SampleBlock) error) error {
	for d.started && d.pending.StartTime.Before(end) {
		if err := ctx.Err(); err != nil {
			return err
		}
		b := d.pending
		nextTime := b.StartTime.Add(time.Duration(len(b.Values)) * b.SampleInterval)
		if nextTime.After(start) {
			if err := yield(b); err != nil {
				return err
			}
		}
		// Replay a partial record next row; heligo clips to [start,end).
		if nextTime.After(end) {
			return nil
		}
		if err := d.next(); err != nil {
			if err == io.EOF {
				d.started = false
				return nil
			}
			return err
		}
	}
	return nil
}
