package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"io"
	"testing"
	"time"

	"github.com/bclswl0827/heligo"
)

func TestSampleInterval(t *testing.T) {
	for _, c := range []struct {
		factor, multiplier int32
		want               time.Duration
	}{
		{125, 1, 8 * time.Millisecond},
		{250, 1, 4 * time.Millisecond},
		{100, 2, 5 * time.Millisecond},
		{100, -2, 20 * time.Millisecond},
		{-10, 1, 10 * time.Second},
		{-10, -2, 20 * time.Second},
	} {
		got, err := sampleInterval(c.factor, c.multiplier)
		if err != nil || got != c.want {
			t.Errorf("%d/%d: got %v, %v; want %v", c.factor, c.multiplier, got, err, c.want)
		}
	}
	if _, err := sampleInterval(0, 1); err == nil {
		t.Fatal("accepted zero sample rate")
	}
}

// record builds a minimal INT32 record with Blockette 1000.
func record(order binary.ByteOrder, exp byte, start time.Time, factor int16, values []int32) []byte {
	b := make([]byte, 1<<exp)
	copy(b, "000001D TNN  00EHZTW")
	order.PutUint16(b[20:], uint16(start.Year()))
	order.PutUint16(b[22:], uint16(start.YearDay()))
	b[24], b[25], b[26] = byte(start.Hour()), byte(start.Minute()), byte(start.Second())
	order.PutUint16(b[28:], uint16(start.Nanosecond()/100000))
	order.PutUint16(b[30:], uint16(len(values)))
	order.PutUint16(b[32:], uint16(factor))
	order.PutUint16(b[34:], 1)
	b[39] = 1
	order.PutUint16(b[44:], 64)
	order.PutUint16(b[46:], 48)
	order.PutUint16(b[48:], 1000)
	b[52], b[54] = 3, exp
	if order == binary.BigEndian {
		b[53] = 1
	}
	for i, v := range values {
		order.PutUint32(b[64+4*i:], uint32(v))
	}
	return b
}

func TestProviderReadsRecordLengthAndRate(t *testing.T) {
	start := time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC)
	for _, order := range []binary.ByteOrder{binary.BigEndian, binary.LittleEndian} {
		var file bytes.Buffer
		file.Write(record(order, 11, start, 250, []int32{1, 2, 3}))
		file.Write(record(order, 9, start.Add(12*time.Millisecond), 250, []int32{4, 5}))
		p := &dataProviderImpl{reader: &file}
		if err := p.next(); err != nil {
			t.Fatal(err)
		}
		if p.GetStation() != "TNN" || p.GetLocation() != "00" {
			t.Fatalf("metadata not trimmed: %q %q", p.GetStation(), p.GetLocation())
		}
		var got []heligo.SampleBlock
		err := p.StreamBlocks(context.Background(), start, start.Add(time.Second), func(b heligo.SampleBlock) error {
			b.Values = append([]int32(nil), b.Values...)
			got = append(got, b)
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		if len(got) != 2 || got[0].SampleInterval != 4*time.Millisecond || len(got[1].Values) != 2 || got[1].Values[1] != 5 {
			t.Fatalf("%v: unexpected blocks %+v", order, got)
		}
	}
}

func TestProviderRejectsTruncatedRecord(t *testing.T) {
	b := record(binary.BigEndian, 11, time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), 250, []int32{1})
	p := &dataProviderImpl{reader: bytes.NewReader(b[:1024])}
	if err := p.next(); err != io.ErrUnexpectedEOF {
		t.Fatal(err)
	}
}
