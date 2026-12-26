package main

import "bytes"

var startCode = []byte{0, 0, 1}

// AUSplitter turns a raw Annex-B byte stream into complete access units.
// A new AU starts at an AUD/SPS/PPS/SEI or at a slice whose first_mb_in_slice == 0,
// once the current AU already holds a picture slice.
type AUSplitter struct {
	buf      []byte
	cur      []byte
	hasSlice bool
}

func (s *AUSplitter) Feed(data []byte, emit func(au []byte)) {
	s.buf = append(s.buf, data...)
	for {
		first := bytes.Index(s.buf, startCode)
		if first < 0 {
			return
		}
		next := bytes.Index(s.buf[first+3:], startCode)
		if next < 0 {
			if first > 0 { // keep from start code on
				s.buf = s.buf[first:]
			}
			return
		}
		end := first + 3 + next
		// a 4-byte start code's leading zero belongs to the next NAL
		if end > 0 && s.buf[end-1] == 0 {
			end--
		}
		nal := s.buf[first+3 : end]
		s.push(nal, emit)
		s.buf = s.buf[end:]
	}
}

func (s *AUSplitter) push(nal []byte, emit func([]byte)) {
	if len(nal) == 0 {
		return
	}
	t := nal[0] & 0x1f
	startsNew := false
	switch {
	case t == 9 || t == 7 || t == 8 || t == 6:
		startsNew = s.hasSlice
	case t == 1 || t == 5:
		// first_mb_in_slice is ue(v); value 0 is encoded as a single '1' bit
		if len(nal) > 1 && nal[1]&0x80 != 0 {
			startsNew = s.hasSlice
		}
	}
	if startsNew {
		emit(s.cur)
		s.cur = nil
		s.hasSlice = false
	}
	s.cur = append(s.cur, 0, 0, 0, 1)
	s.cur = append(s.cur, nal...)
	if t == 1 || t == 5 {
		s.hasSlice = true
	}
}

// Flush emits the pending AU (end of stream).
func (s *AUSplitter) Flush(emit func([]byte)) {
	if len(s.buf) > 3 {
		if i := bytes.Index(s.buf, startCode); i >= 0 {
			s.push(s.buf[i+3:], emit)
		}
	}
	s.buf = nil
	if len(s.cur) > 0 && s.hasSlice {
		emit(s.cur)
	}
	s.cur = nil
	s.hasSlice = false
}
