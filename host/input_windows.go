package main

import (
	"syscall"
	"unicode/utf16"
	"unsafe"
)

var (
	user32       = syscall.NewLazyDLL("user32.dll")
	pSendInput   = user32.NewProc("SendInput")
	pGetMetrics  = user32.NewProc("GetSystemMetrics")
	pSetDPIAware = user32.NewProc("SetProcessDPIAware")
)

const (
	inputMouse    = 0
	inputKeyboard = 1

	mMove     = 0x0001
	mLDown    = 0x0002
	mLUp      = 0x0004
	mRDown    = 0x0008
	mRUp      = 0x0010
	mMDown    = 0x0020
	mMUp      = 0x0040
	mWheel    = 0x0800
	mHWheel   = 0x1000
	mAbsolute = 0x8000

	kKeyUp    = 0x0002
	kUnicode  = 0x0004
	kExtended = 0x0001
)

// INPUT is 40 bytes on amd64: type(4) + pad(4) + union(32).
type input struct {
	typ  uint32
	_    uint32
	data [32]byte
}

type mouseInput struct {
	dx, dy    int32
	mouseData uint32
	flags     uint32
	time      uint32
	extra     uintptr
}

type keybdInput struct {
	vk, scan uint16
	flags    uint32
	time     uint32
	extra    uintptr
}

func send(in []input) {
	if len(in) == 0 {
		return
	}
	pSendInput.Call(uintptr(len(in)), uintptr(unsafe.Pointer(&in[0])), unsafe.Sizeof(in[0]))
}

func mouse(dx, dy int32, data, flags uint32) input {
	var i input
	i.typ = inputMouse
	*(*mouseInput)(unsafe.Pointer(&i.data[0])) = mouseInput{dx: dx, dy: dy, mouseData: data, flags: flags}
	return i
}

func key(vk, scan uint16, flags uint32) input {
	var i input
	i.typ = inputKeyboard
	*(*keybdInput)(unsafe.Pointer(&i.data[0])) = keybdInput{vk: vk, scan: scan, flags: flags}
	return i
}

type winInjector struct{}

func newInjector() Injector { pSetDPIAware.Call(); return winInjector{} }

func (winInjector) MouseAbs(x, y uint16) {
	send([]input{mouse(int32(x), int32(y), 0, mMove|mAbsolute)})
}
func (winInjector) MouseRel(dx, dy int16) { send([]input{mouse(int32(dx), int32(dy), 0, mMove)}) }
func (winInjector) Button(b uint8, down bool) {
	var f uint32
	switch b {
	case 0:
		f = mLUp
		if down {
			f = mLDown
		}
	case 1:
		f = mRUp
		if down {
			f = mRDown
		}
	default:
		f = mMUp
		if down {
			f = mMDown
		}
	}
	send([]input{mouse(0, 0, 0, f)})
}
func (winInjector) Scroll(dy, dx int16) {
	var in []input
	if dy != 0 {
		in = append(in, mouse(0, 0, uint32(int32(dy)), mWheel))
	}
	if dx != 0 {
		in = append(in, mouse(0, 0, uint32(int32(dx)), mHWheel))
	}
	send(in)
}

var extendedVK = map[uint16]bool{0x21: true, 0x22: true, 0x23: true, 0x24: true, 0x25: true, 0x26: true,
	0x27: true, 0x28: true, 0x2D: true, 0x2E: true, 0x5B: true, 0x5C: true, 0xA3: true, 0xA5: true}

func (winInjector) Key(vk uint16, down bool) {
	var f uint32
	if !down {
		f |= kKeyUp
	}
	if extendedVK[vk] {
		f |= kExtended
	}
	send([]input{key(vk, 0, f)})
}
func (winInjector) Text(s string) {
	var in []input
	for _, u := range utf16.Encode([]rune(s)) {
		in = append(in, key(0, u, kUnicode), key(0, u, kUnicode|kKeyUp))
	}
	send(in)
}

func screenSize() (int, int) {
	w, _, _ := pGetMetrics.Call(0)
	h, _, _ := pGetMetrics.Call(1)
	if w == 0 || h == 0 {
		return 1920, 1080
	}
	return int(w), int(h)
}
