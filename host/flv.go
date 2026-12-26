package main

import (
	"bufio"
	"encoding/binary"
	"errors"
	"io"
)

// FLVReader turns ffmpeg's FLV output into Annex-B access units. Unlike a raw .h264
// stream, FLV marks where every frame ends, so a frame is sent the moment it is encoded
// instead of waiting for the next one to start (one frame less of delay).
type FLVReader struct {
	r      *bufio.Reader
	params []byte // SPS+PPS in Annex-B, put in front of every keyframe
	header bool
}

func NewFLVReader(r io.Reader) *FLVReader { return &FLVReader{r: bufio.NewReaderSize(r, 256*1024)} }

var flvStart = []byte{0, 0, 0, 1}

// Next returns the next access unit (Annex-B, keyframes carry SPS/PPS).
func (f *FLVReader) Next() ([]byte, error) {
	if !f.header {
		var h [13]byte // 9-byte header + PreviousTagSize0
		if _, err := io.ReadFull(f.r, h[:]); err != nil {
			return nil, err
		}
		if string(h[:3]) != "FLV" {
			return nil, errors.New("not flv")
		}
		if off := binary.BigEndian.Uint32(h[5:9]); off > 9 {
			if _, err := f.r.Discard(int(off - 9)); err != nil {
				return nil, err
			}
		}
		f.header = true
	}
	for {
		var th [11]byte
		if _, err := io.ReadFull(f.r, th[:]); err != nil {
			return nil, err
		}
		size := int(th[1])<<16 | int(th[2])<<8 | int(th[3])
		body := make([]byte, size+4) // + PreviousTagSize
		if _, err := io.ReadFull(f.r, body); err != nil {
			return nil, err
		}
		body = body[:size]
		if th[0] != 9 || len(body) < 5 || body[0]&0x0f != 7 { // video, AVC
			continue
		}
		key := body[0]>>4 == 1
		data := body[5:]
		switch body[1] {
		case 0: // AVCDecoderConfigurationRecord
			f.params = avccParams(data)
		case 1: // NAL units, 4-byte lengths
			var au []byte
			if key {
				au = append(au, f.params...)
			}
			for len(data) >= 4 {
				n := int(binary.BigEndian.Uint32(data))
				data = data[4:]
				if n <= 0 || n > len(data) {
					break
				}
				au = append(au, flvStart...)
				au = append(au, data[:n]...)
				data = data[n:]
			}
			if len(au) > 0 {
				return au, nil
			}
		}
	}
}

func avccParams(d []byte) []byte {
	if len(d) < 6 {
		return nil
	}
	var out []byte
	p := 5
	nsps := int(d[p] & 0x1f)
	p++
	for i := 0; i < nsps && p+2 <= len(d); i++ {
		n := int(binary.BigEndian.Uint16(d[p:]))
		p += 2
		if p+n > len(d) {
			return out
		}
		out = append(append(out, flvStart...), d[p:p+n]...)
		p += n
	}
	if p >= len(d) {
		return out
	}
	npps := int(d[p])
	p++
	for i := 0; i < npps && p+2 <= len(d); i++ {
		n := int(binary.BigEndian.Uint16(d[p:]))
		p += 2
		if p+n > len(d) {
			return out
		}
		out = append(append(out, flvStart...), d[p:p+n]...)
		p += n
	}
	return out
}
