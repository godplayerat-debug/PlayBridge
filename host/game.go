package main

import (
	"encoding/binary"
	"errors"
	"io"
	"log"
	"net"
	"sync"
	"sync/atomic"
	"time"
)

// ---- Android game mode -------------------------------------------------------------
//
// The game runs inside an Android engine on this PC (LDPlayer, installed and driven by us).
// We stream only the engine's screen, and the phone's fingers are injected as real
// multi-touch inside Android through scrcpy-server's control channel (no mouse involved).

type Rect struct{ X, Y, W, H int }

// Toucher injects Android input.
type Toucher interface {
	Touch(action uint8, id uint8, nx, ny uint16) // nx, ny: 0..65535 across the Android screen
	Key(keycode int)                             // Android KEYCODE_* (down + up)
	Close()
}

var ErrNeedsEngine = errors.New("needs_engine")

// prepareGameFn is swapped out in tests.
var prepareGameFn = prepareGame

// Phone-side input kinds for game mode (MsgInput payloads).
const (
	InTouch = 7 // action u8 (0 down, 1 up, 2 move, 3 cancel), id u8, x u16, y u16
	InNav   = 8 // android keycode u16 (4 back, 3 home, 187 recent apps)
)

// scrcpy control protocol (scrcpy 5.2, server/.../control/ControlMessageReader.java)
const (
	scrcpyVersion       = "5.2"
	ctlInjectKeycode    = 0
	ctlInjectTouchEvent = 2
	akeyDown            = 0
	akeyUp              = 1
)

func encodeTouch(action uint8, pointerID uint64, x, y int32, w, h uint16, pressure uint16) []byte {
	b := make([]byte, 32)
	b[0] = ctlInjectTouchEvent
	b[1] = action
	binary.BigEndian.PutUint64(b[2:], pointerID)
	binary.BigEndian.PutUint32(b[10:], uint32(x))
	binary.BigEndian.PutUint32(b[14:], uint32(y))
	binary.BigEndian.PutUint16(b[18:], w)
	binary.BigEndian.PutUint16(b[20:], h)
	binary.BigEndian.PutUint16(b[22:], pressure)
	// action button (4) and buttons (4) stay 0 for fingers
	return b
}

func encodeKey(action uint8, keycode int32) []byte {
	b := make([]byte, 14)
	b[0] = ctlInjectKeycode
	b[1] = action
	binary.BigEndian.PutUint32(b[2:], uint32(keycode))
	return b // repeat 0, metastate 0
}

// scrcpyCtl is the control socket to scrcpy-server.
type scrcpyCtl struct {
	mu   sync.Mutex
	c    net.Conn
	w, h int // Android display size in its current orientation
	stop func()
	dead chan struct{}
	once sync.Once
}

func newScrcpyCtl(c net.Conn, w, h int, stop func()) *scrcpyCtl {
	s := &scrcpyCtl{c: c, w: w, h: h, stop: stop, dead: make(chan struct{})}
	go func() { io.Copy(io.Discard, c); close(s.dead) }() // drain device messages; EOF = server gone
	return s
}

// liveToucher keeps touch working when Android restarts under us (the engine was
// restarted, rotated or rebooted): a dead control channel is rebuilt in the background.
type liveToucher struct {
	mu     sync.Mutex
	cur    *scrcpyCtl
	redial func() (*scrcpyCtl, error)
	diag   func() // logs why the channel died
	closed bool
}

func newLiveToucher(first *scrcpyCtl, redial func() (*scrcpyCtl, error)) *liveToucher {
	t := &liveToucher{cur: first, redial: redial}
	go t.watch()
	return t
}

func (t *liveToucher) watch() {
	go func() {
		var ls, le int64
		for {
			time.Sleep(5 * time.Second)
			t.mu.Lock()
			closed, up := t.closed, t.cur != nil
			t.mu.Unlock()
			if closed {
				return
			}
			n, e := atomic.LoadInt64(&touchSent), atomic.LoadInt64(&touchErr)
			if n != ls || e != le || !up {
				log.Printf("game: touch messages %d (errors %d), channel up=%v", n-ls, e-le, up)
			}
			ls, le = n, e
		}
	}()
	for {
		t.mu.Lock()
		cur, closed := t.cur, t.closed
		t.mu.Unlock()
		if closed {
			return
		}
		if cur != nil {
			<-cur.dead
			cur.Close()
			log.Println("game: touch channel lost, reconnecting")
			if t.diag != nil {
				t.diag()
			}
		}
		t.mu.Lock()
		t.cur = nil
		closed = t.closed
		t.mu.Unlock()
		if closed {
			return
		}
		n, err := t.redial()
		if err != nil {
			log.Println("game: reconnect:", err)
			time.Sleep(2 * time.Second)
			continue
		}
		t.mu.Lock()
		if t.closed {
			t.mu.Unlock()
			n.Close()
			return
		}
		t.cur = n
		t.mu.Unlock()
		// Android may still think a finger from before is pressed (its UP died with the old
		// channel); a ghost finger turns every tap into a second-finger touch, so lift them all
		for id := 0; id < 10; id++ {
			n.Touch(1, uint8(id), 0, 0)
		}
		log.Println("game: touch reconnected")
	}
}

func (t *liveToucher) get() *scrcpyCtl { t.mu.Lock(); defer t.mu.Unlock(); return t.cur }
func (t *liveToucher) Touch(a uint8, id uint8, x, y uint16) {
	if c := t.get(); c != nil {
		c.Touch(a, id, x, y)
	}
}
func (t *liveToucher) Key(k int) {
	if c := t.get(); c != nil {
		c.Key(k)
	}
}
func (t *liveToucher) Close() {
	t.mu.Lock()
	t.closed = true
	c := t.cur
	t.mu.Unlock()
	if c != nil {
		for id := 0; id < 10; id++ { // phone left mid-touch: release every finger
			c.Touch(1, uint8(id), 0, 0)
		}
		c.Close()
	}
}

var touchSent, touchErr int64 // diagnostics, logged every few seconds while playing

func (s *scrcpyCtl) send(b []byte) {
	s.mu.Lock()
	s.c.SetWriteDeadline(time.Now().Add(2 * time.Second))
	_, err := s.c.Write(b)
	s.mu.Unlock()
	if err != nil {
		atomic.AddInt64(&touchErr, 1)
		log.Println("game: touch write:", err)
		s.c.Close() // makes the watcher rebuild the channel
		return
	}
	atomic.AddInt64(&touchSent, 1)
}

func (s *scrcpyCtl) Touch(action uint8, id uint8, nx, ny uint16) {
	if action > 3 {
		return
	}
	x := int32(int64(nx) * int64(s.w-1) / 65535)
	y := int32(int64(ny) * int64(s.h-1) / 65535)
	p := uint16(0xffff)
	if action == 1 || action == 3 {
		p = 0
	}
	s.send(encodeTouch(action, uint64(id), x, y, uint16(s.w), uint16(s.h), p))
}

func (s *scrcpyCtl) Key(code int) {
	s.send(encodeKey(akeyDown, int32(code)))
	s.send(encodeKey(akeyUp, int32(code)))
}

func (s *scrcpyCtl) Close() {
	s.once.Do(func() {
		s.c.Close()
		if s.stop != nil {
			s.stop()
		}
	})
}

// handleGameInput routes phone input in game mode.
func handleGameInput(t Toucher, p []byte) {
	if t == nil || len(p) == 0 {
		return
	}
	be := binary.BigEndian
	switch p[0] {
	case InTouch:
		if len(p) >= 7 {
			t.Touch(p[1], p[2], be.Uint16(p[3:]), be.Uint16(p[5:]))
		}
	case InNav:
		if len(p) >= 3 {
			if k := int(be.Uint16(p[1:])); k == 3 || k == 4 || k == 187 {
				t.Key(k)
			}
		}
	}
}

// landscapeSize picks the Android resolution that matches the phone's screen shape.
func landscapeSize(pw, ph int) (int, int) {
	if pw < ph {
		pw, ph = ph, pw
	}
	if ph == 0 {
		return 1280, 720
	}
	h := 720
	w := (h*pw/ph + 1) &^ 1
	if w > 2400 {
		w = 2400
	}
	if w < 960 {
		w = 960
	}
	return w, h
}
