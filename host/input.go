package main

import "encoding/binary"

// Input event kinds (first byte of a MsgInput payload).
const (
	InMouseAbs = 1 // x u16, y u16 (0..65535 across the streamed screen)
	InButton   = 2 // button u8 (0 left, 1 right, 2 middle), down u8, x u16, y u16
	InScroll   = 3 // dy i16, dx i16 (120 = one wheel notch)
	InKey      = 4 // vk u16 (Windows virtual-key code), down u8
	InText     = 5 // UTF-8 text
	InMouseRel = 6 // dx i16, dy i16
)

type Injector interface {
	MouseAbs(x, y uint16)
	MouseRel(dx, dy int16)
	Button(b uint8, down bool)
	Scroll(dy, dx int16)
	Key(vk uint16, down bool)
	Text(s string)
}

func handleInput(inj Injector, p []byte) {
	if len(p) == 0 {
		return
	}
	be := binary.BigEndian
	switch p[0] {
	case InMouseAbs:
		if len(p) >= 5 {
			inj.MouseAbs(be.Uint16(p[1:]), be.Uint16(p[3:]))
		}
	case InButton:
		if len(p) >= 7 {
			inj.MouseAbs(be.Uint16(p[3:]), be.Uint16(p[5:]))
			inj.Button(p[1], p[2] != 0)
		}
	case InScroll:
		if len(p) >= 5 {
			inj.Scroll(int16(be.Uint16(p[1:])), int16(be.Uint16(p[3:])))
		}
	case InKey:
		if len(p) >= 4 {
			inj.Key(be.Uint16(p[1:]), p[3] != 0)
		}
	case InText:
		if len(p) > 1 && len(p) < 512 {
			inj.Text(string(p[1:]))
		}
	case InMouseRel:
		if len(p) >= 5 {
			inj.MouseRel(int16(be.Uint16(p[1:])), int16(be.Uint16(p[3:])))
		}
	}
}
